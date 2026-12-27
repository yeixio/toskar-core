package app

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/telemetry"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Stepping aside (#1363): the computer with the best graphics card is often
// someone's gaming PC. When a game, a video editor, or another program
// works the card, Toskar unloads its models from it, answers from another
// computer or the processor, and takes the card back once the other program
// is done. A model marked Always running stays. Training pauses meanwhile
// (#1705).

// asideSupported is where telemetry.ReadOthers can tell programs apart.
const asideSupported = runtime.GOOS == "linux" || runtime.GOOS == "windows"

// settingStepAside turns it off for this computer.
const settingStepAside = "step_aside"

const (
	// asideMemory is the graphics memory other programs must hold to count.
	// A desktop with a browser and a few apps holds 1 to 2 GB.
	asideMemory = 5 << 29
	// asideBusy is how busy they must keep the card, in percent, so a
	// program that only sits there doesn't count.
	asideBusy = 30
	// asideAfter is how long they must do both, so a page that loads or a
	// clip that plays for a moment doesn't unload a model.
	asideAfter = 20 * time.Second
	// asideGone is how long the memory must be free again before Toskar
	// takes the card back, so the time between two games doesn't.
	asideGone = 3 * time.Minute
	// asideQuiet is how long a program that keeps its memory must leave the
	// card alone, under asideIdle percent, before Toskar takes it back: a
	// game left paused, or an editor left open.
	asideQuiet = 15 * time.Minute
	asideIdle  = 10

	// How often the card is looked at: often while a model is loaded or
	// Toskar has stepped aside, and otherwise now and then, so a model isn't
	// loaded beside a game that runs already.
	asideCheckBusy = 10 * time.Second
	asideCheckIdle = 30 * time.Second
)

// asideState decides when to step aside and when to come back.
type asideState struct {
	mu sync.Mutex
	on bool
	// heavy, gone, and quiet are how long the card has looked that way.
	heavy, gone, quiet time.Duration
}

// observe counts a reading that covers the last dt, and reports a change.
func (s *asideState) observe(o telemetry.Others, dt time.Duration) (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		if o.MemoryBytes < asideMemory || o.BusyPercent < asideBusy {
			s.heavy = 0
			return false
		}
		if s.heavy += dt; s.heavy < asideAfter {
			return false
		}
		s.on, s.heavy, s.gone, s.quiet = true, 0, 0, 0
		return true
	}
	if o.MemoryBytes < asideMemory {
		s.gone += dt
	} else {
		s.gone = 0
	}
	if o.BusyPercent < asideIdle {
		s.quiet += dt
	} else {
		s.quiet = 0
	}
	if s.gone < asideGone && s.quiet < asideQuiet {
		return false
	}
	s.on, s.gone, s.quiet = false, 0, 0
	return true
}

// end comes back at once, such as when a person turns stepping aside off.
func (s *asideState) end() (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed = s.on
	s.on, s.heavy, s.gone, s.quiet = false, 0, 0, 0
	return changed
}

func (s *asideState) active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on
}

// steppingAside reports whether another program is using this computer's
// graphics card and Toskar leaves it alone.
func (a *App) steppingAside() bool { return a.aside.active() }

// canStepAside reports whether this computer has a graphics card of its own
// that Toskar can watch. A Mac's chip shares its memory with everything, and
// macOS doesn't say which program uses it.
func (a *App) canStepAside(ctx context.Context) bool {
	return asideSupported && a.hw != nil && a.dedicatedVRAM(ctx) > 0
}

func (a *App) stepsAside(ctx context.Context) bool {
	if a.Settings == nil {
		return false
	}
	on, err := a.Settings.GetBool(ctx, settingStepAside, true)
	return err == nil && on
}

// watchOthers steps aside and comes back until ctx ends.
func (a *App) watchOthers(ctx context.Context) {
	if a.stubInference || a.Runtimes == nil || !a.canStepAside(ctx) {
		return
	}
	last := time.Now()
	for {
		wait := asideCheckIdle
		if a.steppingAside() || a.modelsLoaded(ctx) || a.isTraining() {
			wait = asideCheckBusy
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		now := time.Now()
		// A computer that slept didn't have a game running all that time.
		dt := min(now.Sub(last), 2*wait)
		last = now
		a.checkOthers(ctx, dt)
	}
}

func (a *App) modelsLoaded(ctx context.Context) bool {
	running, err := a.Runtimes.ListRunning(ctx, runtimes.Local)
	return err == nil && len(running) > 0
}

// checkOthers takes one look at the card and does what follows from it.
func (a *App) checkOthers(ctx context.Context, dt time.Duration) {
	switch {
	case !a.stepsAside(ctx):
		if a.aside.end() {
			a.cameBack(ctx)
		}
	case a.usingCard(ctx):
		// Toskar's own work can't be told from others', so what was so
		// before stays so until it ends.
	default:
		others, ok := a.readOthers(ctx)
		// A game that starts during training is noticed where the graphics
		// driver tells whose work is whose.
		if a.isTraining() && !a.Training.Paused() && !others.Apart {
			break
		}
		if ok && a.aside.observe(others, dt) {
			if a.steppingAside() {
				if a.Logger != nil {
					a.Logger.InfoContext(ctx, "another program is using the graphics card; stepping aside", "memory_bytes", others.MemoryBytes, "busy_percent", others.BusyPercent)
				}
			} else {
				a.cameBack(ctx)
			}
		}
	}
	a.settleAside(ctx)
}

// readOthers is what programs other than this Toskar, and others running on
// this computer, do with the card.
func (a *App) readOthers(ctx context.Context) (telemetry.Others, bool) {
	if a.othersReader != nil {
		return a.othersReader(ctx)
	}
	own := []int{os.Getpid()}
	for _, i := range a.otherInstances() {
		own = append(own, i.PID)
	}
	return telemetry.ReadOthers(ctx, own)
}

// usingCard reports whether Toskar is working the graphics card now, other
// than by training: a model on it is writing or loading, or a picture or
// clip is being made.
func (a *App) usingCard(ctx context.Context) bool {
	if _, _, making := a.media.running(); making {
		return true
	}
	running, err := a.Runtimes.ListRunning(ctx, runtimes.Local)
	if err != nil {
		return false
	}
	generating := a.generatingNow()
	for _, r := range running {
		if !r.OnProcessor && (generating[r.ModelID] || a.loadingNow(r.ModelID) || a.benchmarking(r.ModelID)) {
			return true
		}
	}
	return false
}

// benchmarking reports whether a benchmark is measuring modelID. It keeps its
// model until it's done: unloading it would fail the requests being measured
// (#1337).
func (a *App) benchmarking(modelID string) bool {
	return a.Benchmarks != nil && a.Benchmarks.Measuring(modelID)
}

func (a *App) generatingNow() map[string]bool {
	if a.Health == nil {
		return nil
	}
	return a.Health.Generating()
}

// settleAside puts the loaded models where they belong: off the card while
// Toskar steps aside, and off the processor once it has come back. One
// that's writing an answer finishes it first; the next look gets it.
func (a *App) settleAside(ctx context.Context) {
	aside := a.steppingAside()
	running, err := a.Runtimes.ListRunning(ctx, runtimes.Local)
	if err != nil {
		return
	}
	generating := a.generatingNow()
	for _, r := range running {
		if r.OnProcessor == aside || generating[r.ModelID] || a.loadingNow(r.ModelID) || a.benchmarking(r.ModelID) {
			continue
		}
		// One just handed to a request is about to write.
		if t, ok := runtimeLastUsed.Load(r.ModelID); ok && time.Since(t.(time.Time)) < 5*time.Second {
			continue
		}
		reason := "step_aside"
		if !aside {
			reason = "stepped_back"
		} else if a.alwaysRunning(ctx, r.ModelID) {
			continue
		}
		if err := a.stopModelLocal(ctx, r.ID); err != nil {
			if a.Logger != nil {
				a.Logger.WarnContext(ctx, "unload to step aside", "model", r.ModelID, "error", err)
			}
			continue
		}
		if a.Logger != nil {
			a.Logger.InfoContext(ctx, "unloaded a model", "model", r.ModelID, "reason", reason)
		}
		if a.Bus != nil {
			a.Bus.Publish(events.New(events.ModelUnloaded, map[string]any{
				"model_id": r.ModelID, "instance_id": r.ID, "reason": reason,
			}))
		}
	}
}

// cameBack takes the card back: the models Toskar keeps ready load again.
func (a *App) cameBack(ctx context.Context) {
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "the graphics card is free again")
	}
	a.settleAside(ctx)
	if a.isTraining() {
		// Paused training goes on, and has the card first.
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.keepPinnedLoaded(ctx)
		a.readyMainModel(ctx)
	}()
}

// asidePlacement is how stepping aside changed where a turn runs.
type asidePlacement struct {
	// Busy is the computer whose card another program is using, or "".
	Busy string
	// Moved is set when another computer answers for it; otherwise it
	// answers on its processor.
	Moved bool
}

// asideInstead is the model to answer an Auto turn with while this computer
// steps aside, and why: one that a free computer has, or else one small
// enough for the processor. It's not ok when modelID is as good as any: a
// free computer has it, it stays on the card here, or nothing smaller is
// installed.
func (a *App) asideInstead(ctx context.Context, lang, modelID string, profile profiles.Profile, execution string) (id, reason string, ok bool) {
	if !a.steppingAside() || a.alwaysRunning(ctx, modelID) {
		return "", "", false
	}
	known := a.installedModels(ctx)
	var elsewhere []string
	if execution != "local" && profile.NodePolicy.Remote != "off" && (execution == "automatic" || profile.NodePolicy.Mode != "prefer_local") {
		elsewhere = a.modelsOnFreeComputers(ctx)
	}
	next, ok := huginn.WhileAside(modelID, known, elsewhere)
	if !ok {
		return "", "", false
	}
	return next.ID, locale.T(lang, "chat:steps.asideModel", map[string]any{"model": huginn.Name(next)}), true
}

// modelsOnFreeComputers are the models installed on paired computers whose
// graphics card is free.
func (a *App) modelsOnFreeComputers(ctx context.Context) []string {
	if a.Nodes == nil {
		return nil
	}
	list, err := a.Nodes.List(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range list {
		if n.IsLocal || !n.Paired || n.Address == "" || n.Status != contracts.NodeStatusOnline || n.SteppingAside || n.Training {
			continue
		}
		models, err := a.peerClient(n).ListModels(ctx)
		if err != nil {
			continue
		}
		for _, m := range models {
			if m.Installed {
				out = append(out, m.ID)
			}
		}
	}
	return out
}

// noteAside says once per turn that a game or another program has a
// computer's graphics card: which computer answered instead, or that the
// answer came from the processor.
func (e *chatExecEnv) noteAside(p asidePlacement, nodeID string) {
	if p.Busy == "" {
		return
	}
	e.mu.Lock()
	noted := e.asideNoted
	e.asideNoted = true
	e.mu.Unlock()
	if noted {
		return
	}
	key, params := "chat:steps.asideProcessor", map[string]any{"busy": e.app.nodeDisplayName(p.Busy)}
	if p.Moved {
		key, params["computer"] = "chat:steps.asideMoved", e.app.nodeDisplayName(nodeID)
	}
	e.trace.sharing(locale.T(e.trace.lang, key, params))
}
