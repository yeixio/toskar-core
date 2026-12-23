package browser

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Browsing together (#1370): a person watches the page Toskar is on, takes
// over to sign in or fill what Toskar never types, and hands it back.

const (
	viewWidth, viewHeight = 1280, 900

	// frameEvery spaces the pictures of a page that never stops moving.
	frameEvery = 100 * time.Millisecond
	// watchedFor is how long after the last look pictures are still taken.
	watchedFor = 15 * time.Second
	// personIdle is how long a page a person took over is kept without them
	// touching it.
	personIdle = 30 * time.Minute
)

// askLimit is how long Toskar waits for someone who's watching to take over,
// and seenLimit how long for someone to be watching at all.
var (
	askLimit  = 25 * time.Minute
	seenLimit = 45 * time.Second
)

// What Toskar is doing on a page.
const (
	DoingOpen  = "opening"
	DoingClick = "clicking"
	DoingType  = "typing"
	DoingRead  = "reading"
)

var (
	// ErrNotOpen is a chat without an open page.
	ErrNotOpen = contracts.NewError("BROWSER_NOT_OPEN", nil, errors.New("no page is open in this chat's browser"))
	// ErrNotTakenOver is a click or key while Toskar has the page.
	ErrNotTakenOver = contracts.NewError("BROWSER_NOT_TAKEN_OVER", nil, errors.New("take over the page before using it"))
)

// live is what a chat's browser shows, for as long as it's open.
type live struct {
	mu   sync.Mutex
	view contracts.BrowserView
	// frameAt is the version the picture is from.
	frameAt int64
	// changed is closed, and replaced, with each change.
	changed chan struct{}
	// handBack is open while a person has the page.
	handBack chan struct{}
	// answered is open while Toskar asks someone to take over.
	answered chan bool
	// touched is set once a person has had the page, until Toskar reads it
	// again: what it knew of the page may be wrong.
	touched bool
	// casting is set while the browser sends pictures; looking counts those
	// waiting for a change, and looked is when someone last did.
	casting bool
	looking int
	looked  time.Time
}

func newLive() *live { return &live{changed: make(chan struct{})} }

// change alters what's shown and tells those who wait.
func (l *live) change(fn func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fn()
	l.changedLocked()
}

func (l *live) changedLocked() {
	l.view.Version++
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *live) watched() bool {
	return l.looking > 0 || time.Since(l.looked) < watchedFor
}

// person is the channel that closes when the person hands the page back, or
// nil when Toskar has it.
func (l *live) person() chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.handBack
}

// takeTouched reports, once, that a person used the page.
func (l *live) takeTouched() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	was := l.touched
	l.touched = false
	return was
}

// closed lets go of everyone who waits for the page.
func (l *live) closed() {
	l.change(func() {
		l.view = contracts.BrowserView{Version: l.view.Version}
		l.casting = false
		if l.handBack != nil {
			close(l.handBack)
			l.handBack = nil
		}
		if l.answered != nil {
			close(l.answered)
			l.answered = nil
		}
	})
}

// open returns the chat's browser if it has one.
func (m *Manager) open(key string) (*session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[key]
	return s, ok && s.ctx.Err() == nil
}

// View is what the chat's page looks like now. With after, the version last
// seen, it waits up to wait for something newer, and has a picture only when
// that's newer too.
func (m *Manager) View(ctx context.Context, key string, after int64, wait time.Duration) contracts.BrowserView {
	s, ok := m.open(key)
	if !ok {
		return contracts.BrowserView{}
	}
	l := s.live
	l.mu.Lock()
	l.looking++
	start := !l.casting
	l.casting = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.looking--
		l.looked = time.Now()
		l.mu.Unlock()
	}()
	if start {
		s.cast()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		l.mu.Lock()
		v, frameAt, changed := l.view, l.frameAt, l.changed
		l.mu.Unlock()
		if v.Version > after || !v.Open {
			if frameAt <= after {
				v.Frame = ""
			}
			return v
		}
		select {
		case <-changed:
		case <-ctx.Done():
			v.Frame = ""
			return v
		case <-timer.C:
			v.Frame = ""
			return v
		}
	}
}

// do sends the page commands beside whatever Toskar does there.
func (s *session) do(limit time.Duration, actions ...chromedp.Action) error {
	c := chromedp.FromContext(s.ctx)
	if c == nil || c.Target == nil {
		return ErrNotOpen
	}
	ctx, cancel := context.WithTimeout(s.ctx, limit)
	defer cancel()
	return chromedp.Tasks(actions).Do(cdp.WithExecutor(ctx, c.Target))
}

// cast asks the browser for a picture whenever the page changes.
func (s *session) cast() {
	err := s.do(5*time.Second, page.StartScreencast().WithFormat(page.ScreencastFormatJpeg).WithQuality(60).
		WithMaxWidth(viewWidth).WithMaxHeight(viewHeight))
	if err != nil {
		s.live.mu.Lock()
		s.live.casting = false
		s.live.mu.Unlock()
	}
}

// onFrame keeps a picture and asks for the next, while someone looks.
func (s *session) onFrame(e *page.EventScreencastFrame) {
	l := s.live
	l.mu.Lock()
	more := l.watched()
	l.view.Frame = e.Data
	if e.Metadata != nil {
		l.view.Width, l.view.Height = e.Metadata.DeviceWidth, e.Metadata.DeviceHeight
	}
	l.changedLocked()
	l.frameAt = l.view.Version
	l.casting = more
	l.mu.Unlock()
	if !more {
		_ = s.do(5*time.Second, page.StopScreencast())
		return
	}
	select {
	case <-time.After(frameEvery):
	case <-s.ctx.Done():
		return
	}
	_ = s.do(5*time.Second, page.ScreencastFrameAck(e.SessionID))
}

// where updates the address and title shown.
func (s *session) where() (address string) {
	var at struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if s.do(5*time.Second, chromedp.Evaluate(`({url: location.href, title: document.title})`, &at)) != nil {
		return ""
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if s.live.view.Open && (at.URL != s.live.view.URL || at.Title != s.live.view.Title) {
		s.live.view.URL, s.live.view.Title = at.URL, at.Title
		s.live.changedLocked()
	}
	return at.URL
}

// onLoad notes where the page went. Toskar notes its own steps; a page the
// person goes to is recorded here, for What left this computer.
func (m *Manager) onLoad(s *session) {
	address := s.where()
	if address == "" || s.live.person() == nil {
		return
	}
	s.live.mu.Lock()
	by := s.by
	s.live.mu.Unlock()
	if by != nil {
		m.opened(by, address)
	}
}

// onPopup keeps everything on the one page people and Toskar see: a new
// window's address opens there instead, checked like any other.
func (m *Manager) onPopup(s *session, info *target.Info) {
	c := chromedp.FromContext(s.ctx)
	if c == nil || c.Target == nil || c.Browser == nil || info.Type != "page" || info.OpenerID != c.Target.TargetID {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	_ = target.CloseTarget(info.TargetID).Do(cdp.WithExecutor(ctx, c.Browser))
	if strings.HasPrefix(info.URL, "http") && m.Guard.CheckURL(ctx, info.URL) == nil {
		_, _, _, _, _ = page.Navigate(info.URL).Do(cdp.WithExecutor(ctx, c.Target))
	}
}

// onePage makes links and scripts that ask for a new window use this one.
const onePage = `(() => {
  window.open = u => { if (u) location.href = new URL(u, location.href).href; return window };
  document.addEventListener('click', e => {
    const a = e.target && e.target.closest && e.target.closest('a[target],area[target]');
    if (a) a.removeAttribute('target');
  }, true);
  document.addEventListener('submit', e => { if (e.target && e.target.removeAttribute) e.target.removeAttribute('target') }, true);
})()`

// TakeOver gives the chat's page to the person, once Toskar has finished
// the step it's on. by is theirs, for what the page then loads.
func (m *Manager) TakeOver(by context.Context, key string) (contracts.BrowserView, error) {
	s, ok := m.open(key)
	if !ok {
		return contracts.BrowserView{}, ErrNotOpen
	}
	l := s.live
	l.mu.Lock()
	if l.handBack == nil {
		l.handBack = make(chan struct{})
	}
	s.by = context.WithoutCancel(by)
	l.view.TakenOver, l.view.Doing, l.view.Target = true, "", ""
	l.changedLocked()
	l.mu.Unlock()
	s.touch()
	// Toskar's step has the lock until it's done.
	s.mu.Lock()
	defer s.mu.Unlock()
	return m.look(s), nil
}

// HandBack returns the page to Toskar. Without done, the person didn't do
// what Toskar asked.
func (m *Manager) HandBack(key string, done bool) (contracts.BrowserView, error) {
	s, ok := m.open(key)
	if !ok {
		return contracts.BrowserView{}, ErrNotOpen
	}
	s.where()
	l := s.live
	l.mu.Lock()
	if l.handBack != nil {
		close(l.handBack)
		l.handBack = nil
		l.touched = true
	}
	if l.answered != nil {
		l.answered <- done
		close(l.answered)
		l.answered = nil
	}
	l.view.TakenOver, l.view.Asked = false, ""
	l.changedLocked()
	l.mu.Unlock()
	s.touch()
	return m.look(s), nil
}

func (m *Manager) look(s *session) contracts.BrowserView {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	v := s.live.view
	v.Frame = ""
	return v
}

// waitForPerson waits until nobody has taken over the page.
func (s *session) waitForPerson(ctx context.Context) error {
	for {
		back := s.live.person()
		if back == nil {
			return nil
		}
		select {
		case <-back:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Ask asks whoever is watching to take over, such as to sign in, and waits
// until they hand the page back. done is false when they'd rather not.
func (m *Manager) Ask(ctx context.Context, key, what string) (snap Snapshot, done bool, err error) {
	s, ok := m.open(key)
	if !ok {
		return Snapshot{}, false, ErrNotOpen
	}
	l := s.live
	answered := make(chan bool, 1)
	l.change(func() {
		if l.answered != nil {
			close(l.answered)
		}
		l.answered = answered
		l.view.Asked, l.view.Doing, l.view.Target = what, "", ""
	})
	stop := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.answered == answered {
			l.answered = nil
			l.view.Asked = ""
			l.changedLocked()
		}
	}
	limit := time.NewTimer(askLimit)
	defer limit.Stop()
	unseen := time.NewTimer(seenLimit)
	defer unseen.Stop()
	for waiting := true; waiting; {
		select {
		case answer, ok := <-answered:
			if !ok {
				return Snapshot{}, false, errors.New("the browser was closed while the user was asked")
			}
			done, waiting = answer, false
		case <-ctx.Done():
			stop()
			return Snapshot{}, false, ctx.Err()
		case <-limit.C:
			stop()
			return Snapshot{}, false, errors.New("the user didn't take over in time; tell them what is needed, and stop here")
		case <-unseen.C:
			l.mu.Lock()
			seen := l.watched() || l.handBack != nil
			l.mu.Unlock()
			if !seen {
				stop()
				return Snapshot{}, false, errors.New("the user isn't watching the page, so they can't take over; ask them to open this chat in Toskar on a computer, and say what is needed")
			}
			unseen.Reset(seenLimit)
		}
	}
	err = m.run(ctx, key, step{doing: DoingRead}, 30*time.Second, func(ctx context.Context) error {
		l.takeTouched()
		snap, err = m.snapshot(ctx)
		return err
	})
	return snap, done, err
}

// Input sends the person's clicks and keys to the page they took over.
func (m *Manager) Input(key string, events []contracts.BrowserInput) error {
	s, ok := m.open(key)
	if !ok {
		return ErrNotOpen
	}
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	s.touch()
	for _, e := range events {
		// Handed back or closed meanwhile.
		if s.live.person() == nil {
			return ErrNotTakenOver
		}
		action, err := inputAction(e)
		if err != nil {
			return err
		}
		if err := s.do(10*time.Second, action); err != nil {
			return contracts.Errorf("BROWSER_INPUT_FAILED", nil, "the page didn't take that: %w", err)
		}
	}
	return nil
}

func inputAction(e contracts.BrowserInput) (chromedp.Action, error) {
	mods := input.Modifier(e.Modifiers)
	switch e.Type {
	case "move":
		p := input.DispatchMouseEvent(input.MouseMoved, e.X, e.Y).WithModifiers(mods)
		if e.Button != "" {
			// Dragging, such as over text.
			p = p.WithButton(button(e.Button)).WithButtons(buttons(e.Button))
		}
		return p, nil
	case "down":
		return input.DispatchMouseEvent(input.MousePressed, e.X, e.Y).WithModifiers(mods).WithButton(button(e.Button)).
			WithButtons(buttons(e.Button)).WithClickCount(max(1, min(e.Clicks, 3))), nil
	case "up":
		return input.DispatchMouseEvent(input.MouseReleased, e.X, e.Y).WithModifiers(mods).WithButton(button(e.Button)).
			WithClickCount(max(1, min(e.Clicks, 3))), nil
	case "wheel":
		return input.DispatchMouseEvent(input.MouseWheel, e.X, e.Y).WithModifiers(mods).WithDeltaX(e.DX).WithDeltaY(e.DY), nil
	case "keydown", "keyup":
		kind := input.KeyUp
		text := ""
		if e.Type == "keydown" {
			// A key that types nothing, such as an arrow, is a raw one.
			kind = input.KeyRawDown
			if text = e.Text; text != "" {
				kind = input.KeyDown
			}
		}
		p := input.DispatchKeyEvent(kind).WithModifiers(mods).WithKey(e.Key).WithCode(e.Code).
			WithWindowsVirtualKeyCode(e.KeyCode).WithNativeVirtualKeyCode(e.KeyCode)
		if e.Type == "keydown" && e.Modifiers&6 != 0 && strings.EqualFold(e.Key, "a") {
			// Select all, whichever key this computer uses for it.
			p = p.WithCommands([]string{"selectAll"})
		}
		if text != "" {
			p = p.WithText(text).WithUnmodifiedText(text)
		}
		return p, nil
	case "text":
		return input.InsertText(e.Text), nil
	case "back":
		return chromedp.ActionFunc(func(ctx context.Context) error {
			at, entries, err := page.GetNavigationHistory().Do(ctx)
			// The first entry is the empty page the browser starts with.
			if err != nil || at < 2 || int(at) > len(entries) {
				return err
			}
			return page.NavigateToHistoryEntry(entries[at-1].ID).Do(ctx)
		}), nil
	case "reload":
		return page.Reload(), nil
	}
	return nil, contracts.Errorf("BROWSER_INPUT_FAILED", nil, "unknown input %q", e.Type)
}

func button(name string) input.MouseButton {
	switch name {
	case "right":
		return input.Right
	case "middle":
		return input.Middle
	}
	return input.Left
}

func buttons(name string) int64 {
	switch name {
	case "right":
		return 2
	case "middle":
		return 4
	}
	return 1
}

// step is what an action does, for whoever watches.
type step struct {
	doing string
	// target is what it does it to: a site, or a button's text.
	target string
}

func siteOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Hostname()
	}
	return ""
}
