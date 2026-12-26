package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/wake"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Waking a paired computer (#1362): the computer with the best graphics
// card doesn't have to stay on all day. Toskar remembers what an awake
// computer says about itself, its network cards and its models, and wakes
// it over the local network when only it has the model a chat needs, or
// when a person asks. Off until an Admin turns it on for that computer.

const (
	// wakeWait is how long a computer gets to wake up and answer. Most are
	// back within 15 seconds; one that starts up from off takes longer.
	wakeWait = 90 * time.Second
	// wakeResend is how often the packet is sent again: a network drops
	// some, and a card misses one sent while the computer falls asleep.
	wakeResend = 10 * time.Second
	wakePoll   = 2 * time.Second
	// wakeFailedFor is how long a computer that didn't wake is left out, so
	// each message, and each part of one, doesn't wait for it again.
	wakeFailedFor = 2 * time.Minute

	// How often an awake computer is asked about itself: often enough that
	// a model installed on one that may be woken is known before it sleeps.
	wakeLearnOn  = 5 * time.Minute
	wakeLearnOff = time.Hour
	wakeLearn    = 30 * time.Second

	// awakeAfter is how long this computer stays awake after its last work
	// for a paired one. Windows sleeps again 2 minutes after a wake over
	// the network otherwise, in the middle of a chat.
	awakeAfter = 10 * time.Minute
)

// wakeState is the computers being woken, and what's known of the others.
type wakeState struct {
	mu      sync.Mutex
	running map[string]*wakeRun
	failed  map[string]time.Time
	learned map[string]time.Time
	// stop closes when Toskar does.
	stop <-chan struct{}
	// send replaces wake.Send, and wait and poll their constants, in tests.
	send       func([]wake.Card) error
	wait, poll time.Duration

	cardsMu sync.Mutex
	cards   []wake.Card
	cardsAt time.Time
}

// wakeRun is one computer being woken; err is set once done closes.
type wakeRun struct {
	done chan struct{}
	err  error
}

// wakeCards are this computer's own network cards, for paired ones. Asking
// Windows how they're set takes a second, so an answer holds for a while.
func (a *App) wakeCards() []wake.Card {
	a.wakes.cardsMu.Lock()
	defer a.wakes.cardsMu.Unlock()
	if a.wakes.cardsAt.IsZero() || time.Since(a.wakes.cardsAt) > wakeLearnOn {
		a.wakes.cards, a.wakes.cardsAt = wake.Cards(), time.Now()
	}
	return a.wakes.cards
}

// learnWakes keeps what paired computers say about themselves current,
// until ctx ends.
func (a *App) learnWakes(ctx context.Context) {
	a.wakes.mu.Lock()
	a.wakes.stop = ctx.Done()
	a.wakes.mu.Unlock()
	ticker := time.NewTicker(wakeLearn)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		list, err := a.Nodes.List(ctx)
		if err != nil {
			continue
		}
		for _, n := range list {
			if !reachablePeer(n) {
				continue
			}
			every := wakeLearnOff
			if n.Wake != nil && n.Wake.Enabled {
				every = wakeLearnOn
			}
			a.wakes.mu.Lock()
			due := time.Since(a.wakes.learned[n.ID]) >= every
			a.wakes.mu.Unlock()
			if due {
				a.learnWake(ctx, n)
			}
		}
	}
}

func reachablePeer(n contracts.Node) bool {
	return !n.IsLocal && n.Paired && n.Address != "" && n.Status == contracts.NodeStatusOnline
}

// learnWake asks one awake computer how to wake it, and which models it
// has when it may be.
func (a *App) learnWake(ctx context.Context, n contracts.Node) {
	a.wakes.mu.Lock()
	if a.wakes.learned == nil {
		a.wakes.learned = map[string]time.Time{}
	}
	a.wakes.learned[n.ID] = time.Now()
	a.wakes.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := a.peerClient(n)
	cards, err := client.Wake(ctx)
	if err != nil {
		// Its Toskar is older, or it just went away.
		return
	}
	info := nodes.WakeInfo{Cards: cards}
	if n.Wake != nil && n.Wake.Enabled {
		models, err := client.ListModels(ctx)
		if err != nil {
			return
		}
		for _, m := range models {
			if m.Installed {
				info.Models = append(info.Models, m)
			}
		}
	}
	if err := a.Nodes.RememberWake(ctx, n.ID, info); err != nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "remember how to wake a computer", "node_id", n.ID, "error", err)
	}
}

// asleep reports a paired computer that's off the network and may be woken.
func asleep(n contracts.Node) bool {
	return !n.IsLocal && n.Paired && n.Wake != nil && n.Wake.Enabled && n.Wake.Known && n.Status == contracts.NodeStatusOffline
}

// sleepingModels are the models a sleeping computer that may be woken had
// when it was last awake.
func (a *App) sleepingModels(ctx context.Context, n contracts.Node) []contracts.Model {
	info, err := a.Nodes.WakeInfo(ctx, n.ID)
	if err != nil {
		return nil
	}
	return info.Models
}

// didntWake reports a computer that was sent for a moment ago in vain.
func (a *App) didntWake(nodeID string) bool {
	a.wakes.mu.Lock()
	defer a.wakes.mu.Unlock()
	at, ok := a.wakes.failed[nodeID]
	return ok && time.Since(at) < wakeFailedFor
}

// startWake starts waking a computer, or joins the wake that's under way.
func (a *App) startWake(ctx context.Context, nodeID string) (*wakeRun, error) {
	info, err := a.Nodes.WakeInfo(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if len(info.Cards) == 0 {
		return nil, contracts.NewError("WAKE_UNKNOWN", nil, errors.New("Toskar doesn't know how to wake that computer yet. Turn it on once, with an up-to-date Toskar running")) //nolint:staticcheck // ST1005: sentence shown in the UI
	}
	a.wakes.mu.Lock()
	defer a.wakes.mu.Unlock()
	if run := a.wakes.running[nodeID]; run != nil {
		return run, nil
	}
	if a.wakes.running == nil {
		a.wakes.running = map[string]*wakeRun{}
	}
	if a.wakes.failed == nil {
		a.wakes.failed = map[string]time.Time{}
	}
	run := &wakeRun{done: make(chan struct{})}
	a.wakes.running[nodeID] = run
	stop := a.wakes.stop
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		// It wakes for whoever asked next, too, so it doesn't end with the
		// request that started it.
		err := a.wakeAndWait(context.WithoutCancel(ctx), stop, nodeID, info.Cards)
		a.wakes.mu.Lock()
		delete(a.wakes.running, nodeID)
		if delete(a.wakes.failed, nodeID); err != nil {
			a.wakes.failed[nodeID] = time.Now()
		}
		a.wakes.mu.Unlock()
		run.err = err
		close(run.done)
	}()
	return run, nil
}

// wakeAndWait sends the packet until the computer's Toskar answers.
func (a *App) wakeAndWait(ctx context.Context, stop <-chan struct{}, nodeID string, cards []wake.Card) error {
	send, wait, poll := wake.Send, wakeWait, wakePoll
	if a.wakes.send != nil {
		send, wait, poll = a.wakes.send, a.wakes.wait, a.wakes.poll
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "waking a computer", "node_id", nodeID)
	}
	started, sent := time.Now(), time.Time{}
	for {
		if time.Since(sent) >= wakeResend {
			if err := send(cards); err != nil {
				return err
			}
			sent = time.Now()
		}
		select {
		case <-stop:
			return context.Canceled
		case <-ctx.Done():
			if a.Logger != nil {
				a.Logger.InfoContext(ctx, "a computer didn't wake", "node_id", nodeID)
			}
			return fmt.Errorf("no answer within %s", wait)
		case <-ticker.C:
		}
		a.Nodes.RefreshPairedLiveness(ctx)
		if n, err := a.Nodes.Get(ctx, nodeID); err == nil && n.Status == contracts.NodeStatusOnline {
			if a.Logger != nil {
				a.Logger.InfoContext(ctx, "a computer woke up", "node_id", nodeID, "after", time.Since(started).Round(time.Second).String())
			}
			return nil
		}
	}
}

// waker hears how waking a computer for a turn goes: "waking", then
// "awake" or "failed". Placement wakes one only for a turn that has one.
type waker func(nodeID, state string)

type wakerKey struct{}

func withWaker(ctx context.Context, w waker) context.Context {
	return context.WithValue(ctx, wakerKey{}, w)
}

func wakerFrom(ctx context.Context) waker {
	w, _ := ctx.Value(wakerKey{}).(waker)
	return w
}

// wakeFor wakes a computer for a turn and waits for it.
func (a *App) wakeFor(ctx context.Context, nodeID string, tell waker) error {
	run, err := a.startWake(ctx, nodeID)
	if err != nil {
		a.wakes.mu.Lock()
		defer a.wakes.mu.Unlock()
		if a.wakes.failed == nil {
			a.wakes.failed = map[string]time.Time{}
		}
		a.wakes.failed[nodeID] = time.Now()
		return err
	}
	tell(nodeID, "waking")
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-run.done:
	}
	if run.err != nil {
		tell(nodeID, "failed")
		return run.err
	}
	tell(nodeID, "awake")
	return nil
}

// didntWakeErr says that the only computer with a model didn't wake.
func didntWakeErr(name string) error {
	return contracts.NewError("COMPUTER_DIDNT_WAKE", map[string]any{"computer": name},
		fmt.Errorf("%s didn't wake up. Turn it on, or choose a model that another computer has", name))
}

// noteWaking says that a computer is being woken for this turn, while the
// person waits and in the answer's steps.
func (e *chatExecEnv) noteWaking(nodeID, state string) {
	name := e.app.nodeDisplayName(nodeID)
	e.Emit(eventWaking, map[string]any{"node_id": nodeID, "node_name": name, "state": state})
	switch state {
	case "awake":
		e.trace.sharing(locale.T(e.trace.lang, "chat:steps.woke", map[string]any{"computer": name}))
	case "failed":
		e.trace.sharing(locale.T(e.trace.lang, "chat:steps.didntWake", map[string]any{"computer": name}))
	}
}

// eventWaking tells a chat's page that a computer is being woken for it.
const eventWaking = "chat.waking"

// updateNode changes how a paired computer is used.
func (a *App) updateNode(ctx context.Context, nodeID string, patch contracts.NodePatch) (contracts.Node, error) {
	if patch.WakeWhenNeeded != nil {
		if err := a.Nodes.SetWake(ctx, nodeID, *patch.WakeWhenNeeded); err != nil {
			return contracts.Node{}, err
		}
	}
	n, err := a.findPairedNode(ctx, nodeID)
	if err != nil {
		return contracts.Node{}, contracts.NewError("NODE_NOT_FOUND", nil, err)
	}
	if patch.WakeWhenNeeded != nil && *patch.WakeWhenNeeded && reachablePeer(n) {
		// It may sleep before the next look, and the page says right away
		// whether its network card is set for it.
		a.learnWake(ctx, n)
		return a.findPairedNode(ctx, nodeID)
	}
	return n, nil
}

// wakeNode wakes a paired computer because a person asked; the page sees it
// come online. An Admin may wake any; others, those Toskar wakes by itself.
func (a *App) wakeNode(ctx context.Context, nodeID string) error {
	n, err := a.findPairedNode(ctx, nodeID)
	if err != nil {
		return contracts.NewError("NODE_NOT_FOUND", nil, err)
	}
	if (n.Wake == nil || !n.Wake.Enabled) && !auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin) {
		return contracts.NewError("ROLE_REQUIRED", map[string]any{"role": string(auth.RoleAdmin)}, errors.New("waking this computer needs the admin role"))
	}
	if n.Status == contracts.NodeStatusOnline {
		return nil
	}
	_, err = a.startWake(ctx, nodeID)
	return err
}

// stayAwake keeps this computer from sleeping while it works for a paired
// one, and for a while after.
type stayAwake struct {
	mu      sync.Mutex
	working int
	release func()
	timer   *time.Timer
	// keep replaces wake.KeepAwake, and after awakeAfter, in tests.
	keep  func() func()
	after time.Duration
}

// begin counts work until the returned function is called.
func (s *stayAwake) begin() func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.working++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.release == nil {
		keep := s.keep
		if keep == nil {
			keep = wake.KeepAwake
		}
		s.release = keep()
	}
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.working--; s.working > 0 || s.release == nil {
			return
		}
		after := s.after
		if after == 0 {
			after = awakeAfter
		}
		var t *time.Timer
		t = time.AfterFunc(after, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.timer == t {
				s.end()
			}
		})
		s.timer = t
	})
}

// end lets the computer sleep; s.mu is held.
func (s *stayAwake) end() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.release != nil {
		s.release()
		s.release = nil
	}
}

func (s *stayAwake) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end()
}

// hasModel reports whether id is among models.
func hasModel(models []contracts.Model, id string) bool {
	return slices.ContainsFunc(models, func(m contracts.Model) bool { return m.ID == id })
}
