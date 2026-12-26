package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/locale"
	modelhealth "github.com/yeixio/toskar-core/internal/models/health"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/turnopts"
)

// A turn can wait for the model it chose instead of moving to another one:
// some requests only suit that model, and the graphics card is often only
// busy with someone else's answer. It waits in two places. Before the model
// starts, while models writing other answers hold the memory it needs; and
// after it fails, by trying the same model again, further apart each time.

const (
	// modelWaitMost is how long a turn waits for its model before it says
	// that the model couldn't answer.
	modelWaitMost = time.Hour
	// modelWaitOther is how often a failure that isn't about memory is
	// tried again: more of the same rarely mends a model that's broken.
	modelWaitOther = 3
	// modelWaitLongest is the longest pause between tries.
	modelWaitLongest = time.Minute
)

// modelWaitFirst is the first pause between tries; tests shorten it.
var modelWaitFirst = 5 * time.Second

// roomPoll is how often a waiting model start looks for room again.
const roomPoll = 2 * time.Second

// eventModelWait tells a chat's page that its turn waits for its model.
const eventModelWait = "chat.waiting_for_model"

// waitsForModel reports a turn that keeps to its model: the request asked
// for it by naming a model, or its profile always does.
func waitsForModel(ctx context.Context, profile profiles.Profile, modelID string) bool {
	if profile.Orchestration.Fallback == profiles.FallbackWait {
		return true
	}
	return turnopts.WaitForModelFrom(ctx) && modelID != "" && modelID != huginn.AutoModelID
}

// modelPatience decides whether a turn tries its model again after a
// failure, and after how long.
type modelPatience struct {
	since time.Time
	tries int
}

// next is the pause before the next try, or false to give up. fits says the
// model could run here with the memory to itself.
func (p *modelPatience) next(errText string, fits bool, now time.Time) (time.Duration, bool) {
	if p.since.IsZero() {
		p.since = now
	}
	memory := modelhealth.OutOfMemory(errText)
	if !memory {
		switch code, _ := chatErrorCode(errText); code {
		case "RUNTIME_NOT_INSTALLED", "MODEL_NOT_INSTALLED", "NO_MODEL_ASSIGNED", "NO_MODEL_INSTALLED",
			"CONTEXT_TOO_LONG", "EXTERNAL_OFFLINE_PROFILE", "EXTERNAL_LOCAL_ONLY":
			// Waiting changes none of these.
			return 0, false
		}
	}
	p.tries++
	if (!memory || !fits) && p.tries > modelWaitOther {
		return 0, false
	}
	if now.Sub(p.since) >= modelWaitMost {
		return 0, false
	}
	pause := modelWaitFirst
	for i := 1; i < p.tries && pause < modelWaitLongest; i++ {
		pause *= 2
	}
	return min(pause, modelWaitLongest), true
}

// fitsAlone reports whether this computer has the memory for modelID when
// nothing else uses it. Unknown sizes count as fitting.
func (a *App) fitsAlone(ctx context.Context, modelID string) bool {
	total := a.memoryTotal(ctx)
	if a.Models == nil || total == 0 {
		return true
	}
	m, err := a.Models.Get(ctx, modelID)
	return err != nil || m.MemoryNeeded <= total
}

// roomWaiter hears that a model start waits for room ("waiting", with the
// models in its way) and that the wait is over ("done").
type roomWaiter func(state, modelID string, behind []string)

type roomWaiterKey struct{}

func withRoomWaiter(ctx context.Context, w roomWaiter) context.Context {
	return context.WithValue(ctx, roomWaiterKey{}, w)
}

func roomWaiterFrom(ctx context.Context) roomWaiter {
	w, _ := ctx.Value(roomWaiterKey{}).(roomWaiter)
	return w
}

// gpuInTheWay is the models writing an answer, or loading for one, that keep
// a model needing need bytes from fitting on a card of vram bytes. Idle ones
// are unloaded for it, and models kept running never leave, so neither is
// worth waiting for.
func gpuInTheWay(running []gpuModel, need, vram uint64) []gpuModel {
	if vram == 0 || need == 0 {
		return nil
	}
	want := min(need, vram-min(vram, gpuHeadroom))
	held := uint64(0)
	var busy []gpuModel
	for _, m := range running {
		if !m.Stays {
			continue
		}
		held += m.GPU
		if !m.Pinned && m.GPU > 0 {
			busy = append(busy, m)
		}
	}
	if held+want <= vram {
		return nil
	}
	return busy
}

// waitForRoom holds a model start, for a turn that waits for its model,
// until the models answering others leave it room on the graphics card.
// Started beside them it would run on the processor or fail.
func (a *App) waitForRoom(ctx context.Context, modelID string) error {
	tell := roomWaiterFrom(ctx)
	if tell == nil {
		return nil
	}
	return waitForRoom(ctx, modelID, tell, roomPoll, modelWaitMost, func() []string { return a.modelsInTheWay(ctx, modelID) })
}

func waitForRoom(ctx context.Context, modelID string, tell roomWaiter, every, most time.Duration, inTheWay func() []string) error {
	deadline := time.Now().Add(most)
	told := ""
	for {
		behind := inTheWay()
		if len(behind) == 0 || !time.Now().Before(deadline) {
			if told != "" {
				tell("done", modelID, nil)
			}
			return ctx.Err()
		}
		if key := strings.Join(behind, "\n"); key != told {
			told = key
			tell("waiting", modelID, behind)
		}
		if !pauseFor(ctx, every) {
			return ctx.Err()
		}
	}
}

// pauseFor waits d, or returns false when ctx ends first.
func pauseFor(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// modelsInTheWay is the models modelID, which isn't loaded, has to wait for.
func (a *App) modelsInTheWay(ctx context.Context, modelID string) []string {
	running, need, vram, ok := a.gpuModelsBeside(ctx, modelID)
	if !ok {
		return nil
	}
	var ids []string
	for _, m := range gpuInTheWay(running, need, vram) {
		ids = append(ids, m.ModelID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// unloadIdleFor unloads the idle models on this computer after modelID ran
// out of memory beside them, so its next try has more room. Models kept
// running, answering, or loading stay.
func (a *App) unloadIdleFor(ctx context.Context, modelID string) {
	if a.Runtimes == nil || a.stubInference {
		return
	}
	views, err := a.localRunningViews(ctx)
	if err != nil {
		return
	}
	for _, m := range a.gpuModels(ctx, views) {
		if m.ModelID != modelID && !m.Stays {
			a.unloadForRoom(ctx, m, modelID)
		}
	}
}

// noteModelWait says that the turn waits for its model: to the page while it
// does, and once in the answer's steps.
func (e *chatExecEnv) noteModelWait(state, modelID string, behind []string) {
	names := make([]string, len(behind))
	for i, id := range behind {
		names[i] = e.app.modelName(id)
	}
	name := e.app.modelName(modelID)
	e.Emit(eventModelWait, map[string]any{"model_id": modelID, "model_name": name, "state": state, "behind": names})
	e.mu.Lock()
	first := !e.waited
	e.waited = true
	e.mu.Unlock()
	if first {
		e.trace.sharing(locale.T(e.trace.lang, "chat:steps.waitedForModel", map[string]any{"model": name}))
	}
}

// waitedForModel reports whether the turn had to wait for its model.
func (e *chatExecEnv) waitedForModel() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.waited
}

// tryAgain places the turn afresh for another try with the same model, on
// any computer that has it.
func (e *chatExecEnv) tryAgain() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.excluded = nil
	e.lastModel = ""
	e.roleNodes = nil
	e.roleModels = nil
	e.usedNodes = nil
}

// keepsGoing reports a turn that goes on when the page that asked closes:
// deep research (#1583), and one that waits for its model, in a saved chat.
// Only Stop ends it.
func keepsGoing(ctx context.Context, conversationID string, waits bool) bool {
	return researchInBackground(ctx, conversationID) || (waits && conversationID != "" && turnopts.From(ctx) == nil)
}

// answerReadyNotice tells the person that the answer they left waiting for
// its model is written.
func (a *App) answerReadyNotice(ctx context.Context, conversationID, title string) {
	if a.Notifications == nil {
		return
	}
	m := notice("answerReadyUntitled", nil, "answerReadyBody", nil)
	if title != "" {
		m = notice("answerReady", map[string]any{"title": title}, "answerReadyBody", nil)
	}
	_, _ = a.Notifications.Notify(context.WithoutCancel(ctx), gjallarhorn.Request{
		SourceType: "chat",
		SourceID:   conversationID,
		Category:   gjallarhorn.CategoryAutomation,
		Severity:   gjallarhorn.SeveritySuccess,
		Link:       chatLink(conversationID),
		Message:    m,
		Channels:   []string{"desktop"},
	})
}

// unloadForRoom stops one idle model to make room for forModel.
func (a *App) unloadForRoom(ctx context.Context, m gpuModel, forModel string) {
	if err := a.stopModelLocal(ctx, m.InstanceID); err != nil {
		if a.Logger != nil {
			a.Logger.WarnContext(ctx, "unload for room on the graphics card", "model_id", m.ModelID, "for", forModel, "error", err)
		}
		return
	}
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "unloaded a model for room on the graphics card", "model", m.ModelID, "for", forModel, "gpu_bytes", m.GPU)
	}
	if a.Bus != nil {
		a.Bus.Publish(events.New(events.ModelUnloaded, map[string]any{
			"model_id": m.ModelID, "instance_id": m.InstanceID, "reason": "gpu_room",
		}))
	}
}
