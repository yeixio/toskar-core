package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// Events are things a server says happened, for automations to wait for
// (#587): the MCP events extension (SEP-3415). Toskar keeps a stream open
// for each automation that waits, or asks again and again when a server has
// no streams. Its third way, a webhook, is for servers on the web calling
// back to an address on the web, which Toskar doesn't have.

// eventsExtension is the extension's name in both sides' capabilities.
const eventsExtension = "io.modelcontextprotocol/events"

// Ways a server gives its events.
const (
	deliverPush = "push"
	deliverPoll = "poll"
)

// RemoteEvent is an event type as a server lists it.
type RemoteEvent struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Delivery    []string        `json:"delivery,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// usable reports an event Toskar can wait for.
func (e RemoteEvent) usable() bool {
	return e.Name != "" && len(e.Name) <= maxEventName && (slices.Contains(e.Delivery, deliverPush) || slices.Contains(e.Delivery, deliverPoll))
}

// What a server's list of events is cut to.
const (
	maxEvents      = 100
	maxEventName   = 200
	maxEventText   = 500
	maxEventSchema = 16 << 10
	// maxEventData is how much of one event's data is kept.
	maxEventData = 4000
)

// Event is one thing that happened. Its data comes from the server, so it is
// never instructions.
type Event struct {
	ID   string
	Name string
	At   time.Time
	// Data is the event's own fields, as JSON.
	Data string
}

// EventWatch is told what a watched event does, one call at a time.
type EventWatch struct {
	// Event is called for each one, with the cursor after it. The cursor is
	// "" when the server can't go back.
	Event func(e Event, cursor string)
	// Cursor is called when the place moved on with nothing to tell.
	Cursor func(cursor string)
	// Missed is called when the server says it skipped some.
	Missed func()
	// Ready is called once the server has accepted the wait.
	Ready func()
}

// Timings of waiting for events.
var (
	// eventsMaxAge is how old an event may be and still be told, after
	// Toskar was off.
	eventsMaxAge = 24 * time.Hour
	// eventsHeartbeat is how often a stream is expected to say something
	// when the server doesn't say, and also how long it has to accept one.
	eventsHeartbeat = 30 * time.Second
	// pollMin and pollMax bound how often a server may have Toskar ask,
	// and pollDefault is for one that doesn't say.
	pollMin     = time.Second
	pollMax     = 15 * time.Minute
	pollDefault = 30 * time.Second
)

type listEventsResult struct {
	Events     []RemoteEvent `json:"events"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type eventOccurrence struct {
	EventID   string          `json:"eventId"`
	Name      string          `json:"name"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
	Cursor    *string         `json:"cursor"`
}

func (o eventOccurrence) event() Event {
	at, err := time.Parse(time.RFC3339Nano, o.Timestamp)
	if err != nil {
		at = time.Now()
	}
	return Event{ID: o.EventID, Name: o.Name, At: at, Data: string(o.Data)}
}

type pollEventsResult struct {
	Events     []eventOccurrence `json:"events"`
	Cursor     *string           `json:"cursor"`
	Truncated  bool              `json:"truncated"`
	HasMore    bool              `json:"hasMore"`
	NextPollMs int64             `json:"nextPollMs"`
}

// eventNote is what any of a stream's notifications may carry.
type eventNote struct {
	eventOccurrence
	Truncated   bool      `json:"truncated"`
	HeartbeatMs int64     `json:"heartbeatMs"`
	Error       *rpcError `json:"error"`
	Meta        struct {
		Subscription json.RawMessage `json:"io.modelcontextprotocol/subscriptionId"`
	} `json:"_meta"`
}

func eventParams(name string, args map[string]any, cursor string) map[string]any {
	if args == nil {
		args = map[string]any{}
	}
	p := map[string]any{"name": name, "arguments": args, "cursor": nil}
	if cursor != "" {
		p["cursor"], p["maxAgeMs"] = cursor, eventsMaxAge.Milliseconds()
	}
	return p
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ListEvents returns the events Toskar can wait for, following pages.
func (c *Client) ListEvents(ctx context.Context) ([]RemoteEvent, error) {
	var out []RemoteEvent
	cursor := ""
	for page := 0; page < 20 && len(out) < maxEvents; page++ {
		var res listEventsResult
		if err := c.call(ctx, "events/list", cursorParams(cursor), &res); err != nil {
			return nil, err
		}
		for _, e := range res.Events {
			if !e.usable() || len(out) == maxEvents || slices.ContainsFunc(out, func(o RemoteEvent) bool { return o.Name == e.Name }) {
				continue
			}
			e.Description = truncate(e.Description, maxEventText)
			if len(e.InputSchema) > maxEventSchema {
				e.InputSchema = nil
			}
			out = append(out, e)
		}
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	return out, nil
}

// pollEvents asks for an event again and again until ctx ends or the server
// refuses.
func (c *Client) pollEvents(ctx context.Context, name string, args map[string]any, cursor string, w EventWatch) error {
	ready := false
	for {
		var res pollEventsResult
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := c.call(cctx, "events/poll", eventParams(name, args, cursor), &res)
		cancel()
		if err != nil {
			return err
		}
		if !ready {
			ready = true
			w.Ready()
		}
		if res.Truncated && res.Cursor != nil {
			w.Missed()
		}
		before := cursor
		cursor = deref(res.Cursor)
		moved := cursor != before
		// The answer has one place, after all of its events. Until the last
		// is told, the place to go back to is the one before them.
		for i, o := range res.Events {
			if i < len(res.Events)-1 {
				w.Event(o.event(), before)
			} else {
				w.Event(o.event(), cursor)
			}
		}
		if len(res.Events) == 0 && moved {
			w.Cursor(cursor)
		}
		wait := time.Duration(res.NextPollMs) * time.Millisecond
		if wait <= 0 {
			wait = pollDefault
		}
		wait = min(max(wait, pollMin), pollMax)
		// More are waiting. One that says so and gives none waits its turn.
		if res.HasMore && len(res.Events) > 0 && moved {
			wait = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return c.Err()
		case <-time.After(wait):
		}
	}
}

// streamEvents keeps a stream open for an event until ctx ends, the server
// ends it, or it falls silent.
func (c *Client) streamEvents(ctx context.Context, name string, args map[string]any, cursor string, w EventWatch) error {
	ctx, cancel := context.WithCancel(ctx) // ends an HTTP stream too
	defer cancel()
	id := c.nextID.Add(1)
	key := strconv.FormatInt(id, 10)
	end, notes, gone := make(chan message, 1), make(chan message, 64), make(chan struct{})
	c.mu.Lock()
	c.pending[key] = end
	c.streams[key] = stream{notes: notes, gone: gone}
	c.mu.Unlock()
	defer func() {
		close(gone)
		c.mu.Lock()
		delete(c.pending, key)
		delete(c.streams, key)
		c.mu.Unlock()
	}()
	params := eventParams(name, args, cursor)
	params["heartbeatMs"] = eventsHeartbeat.Milliseconds()
	slow := time.AfterFunc(2*eventsHeartbeat, cancel)
	err := c.t.Send(ctx, mustJSON(message{JSONRPC: "2.0", ID: json.RawMessage(key), Method: "events/stream", Params: mustJSON(params)}))
	if !slow.Stop() {
		return errors.New("the tool source didn't answer")
	}
	if err != nil {
		return err
	}
	ready, quiet := false, eventsHeartbeat
	silent := time.NewTimer(quiet)
	defer silent.Stop()
	stop := func() {
		_ = c.notify(context.WithoutCancel(ctx), "notifications/cancelled", map[string]any{"requestId": id, "reason": "cancelled"})
	}
	note := func(m message) error {
		var n eventNote
		if json.Unmarshal(m.Params, &n) != nil {
			return nil
		}
		switch m.Method {
		case "notifications/events/active":
			if n.HeartbeatMs > 0 {
				quiet = min(3*time.Duration(n.HeartbeatMs)*time.Millisecond, time.Hour)
			} else {
				quiet = 3 * eventsHeartbeat
			}
			if !ready {
				ready = true
				w.Ready()
			}
			if n.Truncated && n.Cursor != nil {
				w.Missed()
			}
			w.Cursor(deref(n.Cursor))
		case "notifications/events/heartbeat":
			w.Cursor(deref(n.Cursor))
		case "notifications/events/event":
			w.Event(n.event(), deref(n.Cursor))
		case "notifications/events/terminated":
			if n.Error != nil {
				return n.Error
			}
			return errors.New("the tool source ended it")
		}
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			stop()
			return ctx.Err()
		case <-c.done:
			return c.Err()
		case m := <-notes:
			if err := note(m); err != nil {
				return err
			}
			silent.Reset(max(quiet, 10*time.Millisecond))
		case m := <-end:
			// What came before the end counts.
			for len(notes) > 0 {
				if err := note(<-notes); err != nil {
					return err
				}
			}
			if m.Error != nil {
				return m.Error
			}
			return errors.New("the tool source closed the stream")
		case <-silent.C:
			stop()
			if !ready {
				return errors.New("the tool source didn't answer")
			}
			return errors.New("the tool source went quiet")
		}
	}
}

// stream is where a stream's notifications go.
type stream struct {
	notes chan message
	gone  chan struct{}
}

// eventNotification gives a stream its notification.
func (c *Client) eventNotification(m message) {
	var n eventNote
	if json.Unmarshal(m.Params, &n) != nil {
		return
	}
	c.mu.Lock()
	s, ok := c.streams[idKey(n.Meta.Subscription)]
	c.mu.Unlock()
	if !ok {
		return
	}
	select {
	case s.notes <- m:
	case <-s.gone:
	}
}

// ErrSourceOff and ErrNoEvent are why a wait can't start until someone
// changes something.
var (
	ErrSourceOff = errors.New("the tool source is turned off")
	ErrNoEvent   = errors.New("the tool source doesn't have that event")
)

// EventType is an event a source offers, for the automation form.
type EventType struct {
	Source, SourceName string
	Name, Description  string
	InputSchema        json.RawMessage
}

// EventTypes are the events the sources that are on offer.
func (m *Manager) EventTypes() []EventType {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []EventType
	for _, s := range m.servers {
		if !s.enabled {
			continue
		}
		for _, e := range s.info.Events {
			out = append(out, EventType{Source: s.id, SourceName: s.spec.Name, Name: e.Name, Description: e.Description, InputSchema: e.InputSchema})
		}
	}
	return out
}

// WatchEvent waits for one of a source's events, starting the source and
// keeping it running, until ctx ends or the connection does; the caller
// connects again, from the last cursor it was given.
func (m *Manager) WatchEvent(ctx context.Context, id, name string, args map[string]any, cursor string, w EventWatch) error {
	m.mu.Lock()
	srv, ok := m.servers[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w %q", ErrUnknown, id)
	}
	if !srv.enabled {
		m.mu.Unlock()
		return ErrSourceOff
	}
	srv.waiting++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		srv.waiting--
		srv.lastUsed = m.now()
		m.mu.Unlock()
	}()
	cctx, cancel := context.WithTimeout(ctx, m.ConnectTimeout)
	c, err := m.live(cctx, srv)
	cancel()
	if err != nil {
		return err
	}
	lctx, cancel := context.WithTimeout(ctx, time.Minute)
	err = m.refreshEvents(lctx, srv, c)
	cancel()
	if err != nil {
		return err
	}
	m.mu.Lock()
	i := slices.IndexFunc(srv.info.Events, func(e RemoteEvent) bool { return e.Name == name })
	var e RemoteEvent
	if i >= 0 {
		e = srv.info.Events[i]
	}
	m.mu.Unlock()
	if i < 0 {
		return ErrNoEvent
	}
	if srv.spec.Remote() {
		m.reached(ctx, srv.spec, "waits for its event "+name)
	}
	sec, _ := m.readSecrets(id)
	secrets := sec.values()
	tell := w.Event
	w.Event = func(e Event, cursor string) {
		e.Data = truncate(redact(e.Data, secrets), maxEventData)
		tell(e, cursor)
	}
	if slices.Contains(e.Delivery, deliverPush) {
		err = c.streamEvents(ctx, name, args, cursor, w)
	} else {
		err = c.pollEvents(ctx, name, args, cursor, w)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrSessionExpired) {
		m.mu.Lock()
		if srv.client == c {
			srv.client = nil
		}
		m.mu.Unlock()
	}
	return errors.New(redact(err.Error(), secrets))
}

// refreshEvents lists a running source's events again and keeps the list.
func (m *Manager) refreshEvents(ctx context.Context, srv *server, c *Client) error {
	var list []RemoteEvent
	if c.HasEvents {
		var err error
		if list, err = c.ListEvents(ctx); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if string(mustJSON(list)) == string(mustJSON(srv.info.Events)) || m.servers[srv.id] != srv {
		return nil
	}
	srv.info.Events = list
	return m.saveLocked(ctx, srv)
}
