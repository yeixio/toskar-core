package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Event triggers (#587): while an enabled automation waits for something a
// plugin or other tool source says happened, Toskar keeps asking that source
// for it and runs the automation with what it was told. Each automation has
// a wait of its own, with its own place in the source's events, so what
// happened while Toskar was off is told once it's back. Events that come
// while the automation runs or cools down wait for its next run.

const (
	// eventsHeld is how many events wait for an automation's next run, and
	// eventsPerRun how many one run is told about.
	eventsHeld   = 200
	eventsPerRun = 20
	// eventTextPerRun keeps a run's note short enough for a small model.
	eventTextPerRun = 12000
	// eventsSeen is how many event IDs are kept to tell none twice.
	eventsSeen = 200
)

var (
	// eventRunRetry is how long to wait when a run can't start yet.
	eventRunRetry = 2 * time.Second
	// eventPlaceEvery is how often a place that moved on with nothing to
	// tell is saved.
	eventPlaceEvery = time.Minute
)

// eventTriggers keeps a wait for each automation with an event trigger.
type eventTriggers struct {
	app *App
	mu  sync.Mutex
	// waits are by automation ID.
	waits map[string]*eventWait
}

// eventWait is one automation's wait.
type eventWait struct {
	key    string
	cancel context.CancelFunc
	done   chan struct{}

	app        *App
	automation automations.Automation

	mu      sync.Mutex
	problem error
	pending []heldEvent
	// lost says some events were skipped, by the source or here.
	lost bool
	// place is the source's newest place, and saved what's in the database.
	place string
	saved eventState
	wake  chan struct{}
}

type heldEvent struct {
	mcp.Event
	place string
}

// eventState is what an automation keeps of its event trigger.
type eventState struct {
	Cursor string   `json:"cursor,omitempty"`
	Seen   []string `json:"seen,omitempty"`
}

// loop keeps the waits as the automations are, until ctx ends.
func (e *eventTriggers) loop(ctx context.Context) {
	ctx = auth.WithSystem(ctx)
	tick := time.NewTicker(deviceRecheck)
	defer tick.Stop()
	defer func() {
		// ctx has ended them; their places stay saved.
		for _, w := range e.all() {
			<-w.done
		}
	}()
	for {
		e.follow(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (e *eventTriggers) all() map[string]*eventWait {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]*eventWait, len(e.waits))
	for id, w := range e.waits {
		out[id] = w
	}
	return out
}

// follow starts the waits enabled automations need and stops the others.
func (e *eventTriggers) follow(ctx context.Context) {
	list, err := e.app.Automations.DeviceTriggered(ctx)
	if err != nil {
		return
	}
	want := map[string]automations.Automation{}
	for _, a := range list {
		if _, _, ok := a.Trigger.PluginEvent(); ok {
			want[a.ID] = a
		}
	}
	for id, w := range e.all() {
		if a, ok := want[id]; ok && triggerKey(a) == w.key {
			delete(want, id)
			continue
		}
		w.cancel()
		<-w.done
		if ctx.Err() != nil {
			return
		}
		e.mu.Lock()
		delete(e.waits, id)
		e.mu.Unlock()
		// One that's turned back on, or waits for something else, starts
		// from then rather than from here.
		_ = e.app.Automations.SetWatchState(ctx, id, nil)
		if a, ok := want[id]; ok {
			a.WatchState = nil
			want[id] = a
		}
	}
	for id, a := range want {
		w := &eventWait{key: triggerKey(a), done: make(chan struct{}), app: e.app, automation: a, wake: make(chan struct{}, 1)}
		_ = json.Unmarshal(a.WatchState, &w.saved)
		w.place = w.saved.Cursor
		wctx, cancel := context.WithCancel(ctx)
		w.cancel = cancel
		e.mu.Lock()
		if e.waits == nil {
			e.waits = map[string]*eventWait{}
		}
		e.waits[id] = w
		e.mu.Unlock()
		go func() {
			defer close(w.done)
			defer cancel()
			var wg sync.WaitGroup
			wg.Go(func() { w.watch(wctx) })
			w.runs(wctx)
			wg.Wait()
		}()
	}
}

func triggerKey(a automations.Automation) string {
	raw, _ := json.Marshal(a.Trigger)
	return string(raw)
}

// problemOf is why an automation's wait isn't getting events now.
func (e *eventTriggers) problemOf(id string) error {
	e.mu.Lock()
	w := e.waits[id]
	e.mu.Unlock()
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.problem
}

// watch waits for the event, connecting again after a drop.
func (w *eventWait) watch(ctx context.Context) {
	source, event, _ := w.automation.Trigger.PluginEvent()
	backoff := deviceBackoff
	for ctx.Err() == nil {
		started := time.Now()
		w.mu.Lock()
		from := w.place
		w.mu.Unlock()
		err := w.app.MCP.WatchEvent(ctx, source, event, w.automation.Trigger.Arguments, from, mcp.EventWatch{
			Event: w.happened, Cursor: w.moved, Missed: w.missed,
			Ready: func() { w.setProblem(nil) },
		})
		if ctx.Err() != nil {
			return
		}
		var wait time.Duration
		switch {
		case errors.Is(err, mcp.ErrUnknown):
			err, wait = contracts.NewError("EVENT_SOURCE_GONE", nil, errors.New("its plugin or tool source was removed")), deviceRecheck
		case errors.Is(err, mcp.ErrSourceOff):
			err, wait = contracts.NewError("EVENT_SOURCE_OFF", nil, errors.New("its plugin or tool source is turned off")), deviceRecheck
		case errors.Is(err, mcp.ErrNoEvent):
			err, wait = contracts.NewError("EVENT_GONE", map[string]any{"event": event}, fmt.Errorf("its plugin or tool source no longer has the event %s", event)), deviceBackoffMax
		default:
			if w.app.Logger != nil {
				w.app.Logger.WarnContext(ctx, "waiting for an event stopped", "automation", w.automation.ID, "source", source, "error", err)
			}
			err = contracts.NewError("EVENT_WAIT_FAILED", map[string]any{"reason": err.Error()}, fmt.Errorf("its plugin or tool source couldn't be asked: %w", err))
			wait, backoff = deviceRetry(backoff, time.Since(started))
		}
		w.setProblem(err)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

func (w *eventWait) setProblem(err error) {
	w.mu.Lock()
	w.problem = err
	w.mu.Unlock()
}

// happened holds an event for the next run, unless it was told before.
func (w *eventWait) happened(e mcp.Event, place string) {
	w.mu.Lock()
	w.place = place
	known := e.ID != "" && (slices.Contains(w.saved.Seen, e.ID) || slices.ContainsFunc(w.pending, func(h heldEvent) bool { return h.ID == e.ID }))
	if !known {
		w.pending = append(w.pending, heldEvent{Event: e, place: place})
		if len(w.pending) > eventsHeld {
			w.pending, w.lost = w.pending[1:], true
		}
	}
	w.mu.Unlock()
	w.poke()
}

func (w *eventWait) moved(place string) {
	w.mu.Lock()
	w.place = place
	w.mu.Unlock()
	w.poke()
}

func (w *eventWait) missed() {
	w.mu.Lock()
	w.lost = true
	w.mu.Unlock()
}

func (w *eventWait) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// runs starts the automation with the events it waits for, at most once per
// cooldown, and keeps its place.
func (w *eventWait) runs(ctx context.Context) {
	var next, saved time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-timer.C:
		}
		now := time.Now()
		w.mu.Lock()
		waiting, idle := len(w.pending) > 0, len(w.pending) == 0 && w.place != w.saved.Cursor
		first := w.saved.Cursor == ""
		w.mu.Unlock()
		switch {
		case waiting && now.Before(next):
			timer.Reset(next.Sub(now))
		case waiting:
			if w.run(ctx) {
				next, saved = time.Now().Add(w.automation.Trigger.DeviceCooldown()), time.Now()
				timer.Reset(time.Until(next))
			} else {
				timer.Reset(eventRunRetry)
			}
		case idle && (first || now.Sub(saved) >= eventPlaceEvery):
			w.mu.Lock()
			if len(w.pending) == 0 {
				w.saved.Cursor = w.place
			}
			state := w.saved
			w.mu.Unlock()
			w.save(ctx, state)
			saved = now
		case idle:
			timer.Reset(eventPlaceEvery - now.Sub(saved))
		}
	}
}

// run starts one run with the oldest events, and reports whether it did.
// Their place is saved only then, so a run that couldn't start is told of
// them later, even after a restart.
func (w *eventWait) run(ctx context.Context) bool {
	w.mu.Lock()
	batch, lost := takeEvents(w.pending), w.lost
	w.mu.Unlock()
	name := w.automation.Trigger.Device
	if source, _, ok := w.automation.Trigger.PluginEvent(); ok {
		if v, ok := w.app.MCP.Get(source); ok {
			name = v.Name
		}
	}
	_, err := w.app.AutomationRunner.RunWith(ctx, w.automation.ID, automations.Found{Changed: true, Summary: eventsNote(name, batch, lost)})
	if err != nil {
		if !errors.Is(err, automations.ErrRunning) && !errors.Is(err, automations.ErrHeld) && ctx.Err() == nil && w.app.Logger != nil {
			w.app.Logger.WarnContext(ctx, "event trigger run failed to start", "automation", w.automation.ID, "error", err)
		}
		return false
	}
	w.mu.Lock()
	// More may have come, and the oldest may have been dropped for them.
	last := batch[len(batch)-1]
	w.pending = slices.DeleteFunc(w.pending, func(h heldEvent) bool {
		return slices.ContainsFunc(batch, func(b heldEvent) bool { return b == h })
	})
	w.lost = w.lost && !lost
	w.saved.Cursor = last.place
	if len(w.pending) == 0 {
		w.saved.Cursor = w.place
	}
	for _, b := range batch {
		if b.ID != "" {
			w.saved.Seen = append(w.saved.Seen, b.ID)
		}
	}
	if n := len(w.saved.Seen); n > eventsSeen {
		w.saved.Seen = slices.Clone(w.saved.Seen[n-eventsSeen:])
	}
	state := w.saved
	w.mu.Unlock()
	w.save(ctx, state)
	return true
}

func (w *eventWait) save(ctx context.Context, state eventState) {
	raw, err := json.Marshal(state)
	if err == nil {
		err = w.app.Automations.SetWatchState(context.WithoutCancel(ctx), w.automation.ID, raw)
	}
	if err != nil && w.app.Logger != nil {
		w.app.Logger.WarnContext(ctx, "save an event trigger's place", "automation", w.automation.ID, "error", err)
	}
}

// takeEvents are the oldest events that fit in one run's note.
func takeEvents(pending []heldEvent) []heldEvent {
	size := 0
	for i, h := range pending {
		size += len(h.Data)
		if i == eventsPerRun || i > 0 && size > eventTextPerRun {
			return slices.Clone(pending[:i])
		}
	}
	return slices.Clone(pending)
}

// eventsNote tells the run what happened.
func eventsNote(source string, events []heldEvent, lost bool) string {
	var b strings.Builder
	if lost {
		b.WriteString("Some earlier events were skipped, so this list may not be complete.\n\n")
	}
	for i, e := range events {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "From %s, the event %s, at %s:\n%s", source, e.Name, e.At.Local().Format("2006-01-02 15:04:05"), e.Data)
	}
	return b.String()
}

// listAutomations and automationDetail are the automations with why nothing
// can start one now.
func (a *App) listAutomations(ctx context.Context) ([]automations.Automation, error) {
	list, err := a.Automations.List(ctx)
	for i := range list {
		a.addTriggerError(&list[i])
	}
	return list, err
}

func (a *App) automationDetail(ctx context.Context, id string) (automations.Detail, error) {
	d, err := a.Automations.History(ctx, id)
	if err == nil {
		a.addTriggerError(&d.Automation)
	}
	return d, err
}

func (a *App) addTriggerError(auto *automations.Automation) {
	if !auto.Enabled {
		return
	}
	err := a.events.problemOf(auto.ID)
	if err == nil {
		return
	}
	auto.TriggerError = err.Error()
	var coded *contracts.CodedError
	if errors.As(err, &coded) {
		auto.TriggerErrorCode, auto.TriggerErrorDetails = coded.Code, coded.Params
	}
}
