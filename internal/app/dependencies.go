package app

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// settingDependencyUpdates keeps the programs Toskar installs up to date by
// themselves (#1564). On by default; it replaces TOSKAR_RUNTIME_UPDATES,
// which still turns updates off whatever it says.
const settingDependencyUpdates = "dependency_updates"

// ErrDependencyUnknown is a dependency ID that isn't one.
var ErrDependencyUnknown = contracts.Errorf("DEPENDENCY_UNKNOWN", nil, "no such dependency")

// ErrDependencyPinned is a dependency that a Toskar update brings, so it
// can't be updated now.
var ErrDependencyPinned = contracts.Errorf("DEPENDENCY_NOT_UPDATABLE", nil, "this program is updated with Toskar")

// ErrDependencyUpdatesValue is an updates value other than automatic or off.
var ErrDependencyUpdatesValue = contracts.Errorf("DEPENDENCY_UPDATES_INVALID", nil, "updates is automatic or off")

// settingDependencyTimes keeps when each dependency was last checked and
// updated across restarts (#1574): JSON, id to dependencyTimes.
const settingDependencyTimes = "dependency_times"

// settingDependencyUpdatesFor is dependency_updates for one dependency
// (#1574): dependency_updates:<id>, on unless turned off.
func settingDependencyUpdatesFor(id string) string { return settingDependencyUpdates + ":" + id }

// automaticDependencies are the ones Toskar updates by itself.
var automaticDependencies = map[string]bool{"llamacpp": true, "reolink-cli": true, "kitten": true, "sdcpp": true, "python": true}

type dependencyTimes struct {
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// dependencyState is when each dependency was last checked and updated, and
// why the last try failed.
type dependencyState struct {
	mu       sync.Mutex
	loaded   bool
	checked  map[string]time.Time
	updated  map[string]time.Time
	problem  map[string]string
	updating map[string]bool
}

func (s *dependencyState) init() {
	if s.checked == nil {
		s.checked, s.updated, s.problem, s.updating = map[string]time.Time{}, map[string]time.Time{}, map[string]string{}, map[string]bool{}
	}
}

func (s *dependencyState) note(id string, checked bool, updated bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	now := time.Now().UTC()
	if checked {
		s.checked[id] = now
	}
	if updated {
		s.updated[id] = now
	}
	if err != nil {
		s.problem[id] = err.Error()
	} else if checked || updated {
		delete(s.problem, id)
	}
}

// begin marks id as updating, and reports false when it already is.
func (s *dependencyState) begin(id string) bool {
	s.note(id, false, false, nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.updating[id] {
		return false
	}
	s.updating[id] = true
	return true
}

func (s *dependencyState) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.updating, id)
}

func (s *dependencyState) fill(d *contracts.Dependency) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.checked[d.ID]; ok {
		d.CheckedAt = &t
	}
	if t, ok := s.updated[d.ID]; ok {
		d.UpdatedAt = &t
	}
	if p := s.problem[d.ID]; p != "" && d.Problem == "" {
		d.Problem = p
		if d.State == "current" {
			d.State = "failed"
		}
	}
	if s.updating[d.ID] {
		d.State = "updating"
		d.CanUpdate = false
	}
}

// times is what's saved in dependency_times.
func (s *dependencyState) times() map[string]dependencyTimes {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]dependencyTimes{}
	for id, t := range s.checked {
		t := t
		v := out[id]
		v.CheckedAt = &t
		out[id] = v
	}
	for id, t := range s.updated {
		t := t
		v := out[id]
		v.UpdatedAt = &t
		out[id] = v
	}
	return out
}

// restore fills in the saved times, once, without replacing newer ones.
func (s *dependencyState) restore(saved map[string]dependencyTimes) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	s.loaded = true
	for id, t := range saved {
		if t.CheckedAt != nil && s.checked[id].Before(*t.CheckedAt) {
			s.checked[id] = *t.CheckedAt
		}
		if t.UpdatedAt != nil && s.updated[id].Before(*t.UpdatedAt) {
			s.updated[id] = *t.UpdatedAt
		}
	}
}

func (s *dependencyState) isLoaded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loaded
}

// loadDependencyTimes reads dependency_times the first time it's needed.
func (a *App) loadDependencyTimes(ctx context.Context) {
	if a.depState.isLoaded() || a.Settings == nil {
		return
	}
	saved := map[string]dependencyTimes{}
	if raw, ok, err := a.Settings.Get(ctx, settingDependencyTimes); err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &saved)
	}
	a.depState.restore(saved)
}

// noteDependency records a check or update and saves the times.
func (a *App) noteDependency(ctx context.Context, id string, checked, updated bool, err error) {
	a.loadDependencyTimes(ctx)
	a.depState.note(id, checked, updated, err)
	if a.Settings == nil || (!checked && !updated) {
		return
	}
	if raw, err := json.Marshal(a.depState.times()); err == nil {
		_ = a.Settings.Set(context.WithoutCancel(ctx), settingDependencyTimes, string(raw))
	}
}

// dependencyUpdatesOn reports whether Toskar updates this dependency by
// itself: automatic updates are on, and not turned off for it.
func (a *App) dependencyUpdatesOn(ctx context.Context, id string) bool {
	if !a.automaticDependencyUpdates(ctx) {
		return false
	}
	if a.Settings == nil {
		return true
	}
	on, err := a.Settings.GetBool(ctx, settingDependencyUpdatesFor(id), true)
	return err != nil || on
}

// SetDependencyUpdates turns automatic updates on or off for one
// dependency (#1574): updates is automatic or off.
func (a *App) SetDependencyUpdates(ctx context.Context, id, updates string) (contracts.Dependency, error) {
	if !automaticDependencies[id] {
		for _, d := range a.Dependencies(ctx).Dependencies {
			if d.ID == id {
				return contracts.Dependency{}, ErrDependencyPinned
			}
		}
		return contracts.Dependency{}, ErrDependencyUnknown
	}
	if updates != "automatic" && updates != "off" {
		return contracts.Dependency{}, ErrDependencyUpdatesValue
	}
	if a.Settings == nil {
		return contracts.Dependency{}, ErrDependencyUnknown
	}
	if err := a.Settings.SetBool(ctx, settingDependencyUpdatesFor(id), updates == "automatic"); err != nil {
		return contracts.Dependency{}, err
	}
	for _, d := range a.Dependencies(ctx).Dependencies {
		if d.ID == id {
			return d, nil
		}
	}
	return contracts.Dependency{}, ErrDependencyUnknown
}

// dependencyUpdatesForcedOff reports whether TOSKAR_RUNTIME_UPDATES=off
// turns automatic updates off.
func dependencyUpdatesForcedOff() bool {
	switch strings.ToLower(strings.TrimSpace(config.Env("RUNTIME_UPDATES"))) {
	case "off", "0", "false", "no":
		return true
	}
	return false
}

// automaticDependencyUpdates reports whether Toskar keeps its dependencies
// up to date by itself now.
func (a *App) automaticDependencyUpdates(ctx context.Context) bool {
	if dependencyUpdatesForcedOff() {
		return false
	}
	if a.Settings == nil {
		return true
	}
	on, err := a.Settings.GetBool(ctx, settingDependencyUpdates, true)
	return err != nil || on
}

// Dependencies lists the programs Toskar installs, their versions, and how
// each is kept up to date, for Settings › About (#1564).
func (a *App) Dependencies(ctx context.Context) contracts.Dependencies {
	out := contracts.Dependencies{
		AutomaticUpdates: a.automaticDependencyUpdates(ctx),
		ForcedOff:        dependencyUpdatesForcedOff(),
		Dependencies:     []contracts.Dependency{},
	}
	a.loadDependencyTimes(ctx)
	for _, d := range []contracts.Dependency{a.llamaDependency(ctx), a.imagesDependency(), a.kittenDependency(), a.pythonDependency(), reolinkDependency()} {
		if d.Updates == "automatic" && a.Settings != nil {
			if on, err := a.Settings.GetBool(ctx, settingDependencyUpdatesFor(d.ID), true); err == nil && !on {
				d.Updates = "off"
			}
		}
		a.depState.fill(&d)
		out.Dependencies = append(out.Dependencies, d)
	}
	return out
}

func (a *App) llamaRuntime() (runtimes.Runtime, bool) {
	if a.Runtimes == nil {
		return nil, false
	}
	rt, err := a.Runtimes.Get("llamacpp")
	return rt, err == nil
}

func (a *App) llamaDependency(ctx context.Context) contracts.Dependency {
	d := contracts.Dependency{ID: "llamacpp", Name: "llama.cpp", Updates: "automatic", State: "not_installed"}
	rt, ok := a.llamaRuntime()
	if !ok {
		return d
	}
	det, err := rt.Detect(ctx)
	if err != nil || !det.Installed {
		return d
	}
	d.Installed, d.Version, d.State = true, det.Version, "current"
	_, d.CanUpdate = rt.(runtimes.Updatable)
	return d
}

// imagesDependency is stable-diffusion.cpp. Since #1574 it updates by
// itself between Toskar releases, through a test picture first.
func (a *App) imagesDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "sdcpp", Name: "stable-diffusion.cpp", Updates: "automatic", Wanted: imagegen.ActiveRelease(), State: "not_installed"}
	if a.Images != nil && a.Images.InstalledBuild() != "" {
		d.Installed, d.Version, d.State = true, imagegen.ActiveRelease(), "current"
		d.CanUpdate = a.imagesUpdatable()
	}
	return d
}

// kittenDependency is Kitten TTS. Since #1574 it updates by itself between
// Toskar releases, through a test sentence first, unless Toskar's installer
// brought it.
func (a *App) kittenDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "kitten", Name: "Kitten TTS (" + speech.KittenCredit + ")", Updates: "automatic", Wanted: speech.KittenVersion(), State: "not_installed"}
	if a.python == nil {
		return d
	}
	st := a.python.Status(speech.KittenSpec())
	switch {
	case st.Installed:
		d.Installed, d.Version, d.State = true, d.Wanted, "current"
		d.CanUpdate = a.voiceWorker != nil && !st.Bundled
		if st.Bundled {
			d.Updates = "bundled"
		}
	case st.Stale:
		d.Installed, d.State = true, "update_ready"
		d.Problem = "Installs again the next time a voice is used."
	}
	return d
}

// pythonDependency is the Python packages behind listening, voices, code
// runs and Mac training. Since #1574 they move to newer releases between
// Toskar releases, once they import.
func (a *App) pythonDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "python", Name: "Python packages", Updates: "automatic", State: "not_installed"}
	if a.pythonInstalledHere() {
		d.Installed, d.State, d.CanUpdate = true, "current", true
	}
	return d
}

func reolinkDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "reolink-cli", Name: "reolink-cli", Updates: "automatic", Wanted: connectors.ReolinkCLIVersion, State: "not_installed"}
	v, canInstall := connectors.ReolinkCLIInstalled()
	if v == "" {
		return d
	}
	d.Installed, d.Version, d.State = true, v, "current"
	if v != connectors.ReolinkCLIVersion {
		d.State = "update_ready"
		d.CanUpdate = canInstall
	}
	return d
}

// UpdateDependency starts Update now for one dependency and answers with
// it; the update keeps going in the background.
func (a *App) UpdateDependency(ctx context.Context, id string) (contracts.Dependency, error) {
	var run func(context.Context) (bool, error)
	switch id {
	case "llamacpp":
		rt, ok := a.llamaRuntime()
		u, can := rt.(runtimes.Updatable)
		if !ok || !can {
			return contracts.Dependency{}, ErrDependencyPinned
		}
		run = func(ctx context.Context) (bool, error) {
			did, err := u.UpdateRelease(ctx)
			if did {
				a.invalidateCapabilities()
			}
			return did, err
		}
	case "reolink-cli":
		run = func(ctx context.Context) (bool, error) {
			if v, _ := connectors.ReolinkCLIInstalled(); v == connectors.ReolinkCLIVersion {
				return false, nil
			}
			return true, connectors.InstallReolinkCLI(ctx)
		}
	case "kitten":
		if !a.kittenUpdatable() {
			return contracts.Dependency{}, ErrDependencyPinned
		}
		run = a.updateKitten
	case "python":
		if !a.pythonInstalledHere() {
			return contracts.Dependency{}, ErrDependencyPinned
		}
		run = a.updatePython
	case "sdcpp":
		if !a.imagesUpdatable() {
			return contracts.Dependency{}, ErrDependencyPinned
		}
		run = a.updateImages
	default:
		return contracts.Dependency{}, ErrDependencyUnknown
	}
	if a.depState.begin(id) {
		go func() {
			defer a.depState.end(id)
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
			defer cancel()
			did, err := run(ctx)
			a.noteDependency(ctx, id, true, did && err == nil, err)
		}()
	}
	for _, d := range a.Dependencies(ctx).Dependencies {
		if d.ID == id {
			return d, nil
		}
	}
	return contracts.Dependency{}, ErrDependencyUnknown
}
