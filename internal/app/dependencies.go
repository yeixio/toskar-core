package app

import (
	"context"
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

// dependencyState is when each dependency was last checked and updated, and
// why the last try failed, while Toskar runs.
type dependencyState struct {
	mu       sync.Mutex
	checked  map[string]time.Time
	updated  map[string]time.Time
	problem  map[string]string
	updating map[string]bool
}

func (s *dependencyState) note(id string, checked bool, updated bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checked == nil {
		s.checked, s.updated, s.problem, s.updating = map[string]time.Time{}, map[string]time.Time{}, map[string]string{}, map[string]bool{}
	}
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
	for _, d := range []contracts.Dependency{a.llamaDependency(ctx), a.imagesDependency(), a.kittenDependency(), reolinkDependency()} {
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

func (a *App) imagesDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "sdcpp", Name: "stable-diffusion.cpp", Updates: "with_toskar", Wanted: imagegen.Release, State: "not_installed"}
	if a.Images != nil && a.Images.InstalledBuild() != "" {
		d.Installed, d.Version, d.State = true, imagegen.Release, "current"
	}
	return d
}

func (a *App) kittenDependency() contracts.Dependency {
	d := contracts.Dependency{ID: "kitten", Name: "Kitten TTS (" + speech.KittenCredit + ")", Updates: "with_toskar", State: "not_installed"}
	for _, r := range speech.KittenRequirements {
		if v, ok := strings.CutPrefix(r, "kittenml=="); ok {
			d.Wanted = v
		}
	}
	if a.python == nil {
		return d
	}
	st := a.python.Status(speech.KittenSpec())
	switch {
	case st.Installed:
		d.Installed, d.Version, d.State = true, d.Wanted, "current"
		if st.Bundled {
			d.Updates = "bundled"
		}
	case st.Stale:
		d.Installed, d.State = true, "update_ready"
		d.Problem = "Installs again the next time a voice is used."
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
	case "sdcpp", "kitten":
		return contracts.Dependency{}, ErrDependencyPinned
	default:
		return contracts.Dependency{}, ErrDependencyUnknown
	}
	if a.depState.begin(id) {
		go func() {
			defer a.depState.end(id)
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
			defer cancel()
			did, err := run(ctx)
			a.depState.note(id, true, did && err == nil, err)
		}()
	}
	for _, d := range a.Dependencies(ctx).Dependencies {
		if d.ID == id {
			return d, nil
		}
	}
	return contracts.Dependency{}, ErrDependencyUnknown
}
