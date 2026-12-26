package events

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/reqid"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Event is a structured Heimdall event.
type Event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Timestamp time.Time      `json:"timestamp"`
	TaskID    string         `json:"task_id,omitempty"`
	NodeID    string         `json:"node_id,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
	// Contract is the client contract the event is written in (§68).
	Contract string `json:"contract"`
	// RequestID is the HTTP request the event came from, the same as in
	// daemon.log and the X-Request-Id answer header (#71).
	RequestID string `json:"request_id,omitempty"`
	// Person is whose chat, task, tool call, memory, automation, or
	// notification this is (#206); only they see it. It isn't sent.
	Person string `json:"-"`
}

// For is the event as person's.
func (e Event) For(person string) Event {
	e.Person = person
	return e
}

// During is the event as part of the request ctx belongs to (#71).
func (e Event) During(ctx context.Context) Event {
	e.RequestID = reqid.Use(ctx)
	return e
}

// personalTypes are the kinds of event that belong to someone: what they
// asked, what was said, and what was done for them.
var personalTypes = []string{
	"chat.", "task.", "tool.", "agent.", "plan.", "orchestration.",
	"memory.", "automation.", "notification.", "artifact.", "swarm.",
}

// Personal reports whether events of this type belong to someone.
func Personal(eventType string) bool {
	for _, prefix := range personalTypes {
		if strings.HasPrefix(eventType, prefix) {
			return true
		}
	}
	return false
}

// VisibleTo reports whether person may see the event: anything about the
// computers and models, and their own. A personal event nobody was named
// for goes to the Owner, whose everything was before people (#206).
func (e Event) VisibleTo(person, owner string) bool {
	if !Personal(e.Type) {
		return true
	}
	if e.Person == "" {
		return person == owner
	}
	return e.Person == person
}

// Common event type constants.
const (
	TaskCreated   = "task.created"
	TaskStarted   = "task.started"
	TaskCompleted = "task.completed"
	TaskFailed    = "task.failed"

	AutomationStarted   = "automation.started"
	AutomationCompleted = "automation.completed"
	AutomationFailed    = "automation.failed"

	AgentStarted   = "agent.started"
	AgentMessage   = "agent.message"
	AgentCompleted = "agent.completed"

	ModelDownloadStarted   = "model.download.started"
	ModelDownloadProgress  = "model.download.progress"
	ModelDownloadCompleted = "model.download.completed"
	ModelDownloadFailed    = "model.download.failed"
	ModelLoadStarted       = "model.load.started"
	ModelLoadCompleted     = "model.load.completed"
	// ModelUnloaded reports a model the idle sweeper stopped.
	ModelUnloaded         = "model.unloaded"
	ModelHealthDegraded   = "model.health.degraded"
	ModelHealthFailed     = "model.health.failed"
	ModelCleanupStarted   = "model.cleanup.started"
	ModelCleanupCompleted = "model.cleanup.completed"
	ModelCleanupFailed    = "model.cleanup.failed"

	ToolRequested = "tool.requested"
	ToolStarted   = "tool.started"
	ToolCompleted = "tool.completed"
	// ToolProgress is how far a picture or clip has got (#706): stage, step
	// and steps, and seconds_left.
	ToolProgress = "tool.progress"
	// ToolOutput is what a command in a task has written so far (#1017):
	// text, which can stop partway through a line.
	ToolOutput = "tool.output"
	// ToolDecided is a waiting tool getting its answer (#1017), so any other
	// app showing the question can put it away: request_id and allow.
	ToolDecided = "tool.decided"
	ToolFailed  = "tool.failed"
	ToolParsed  = "tool.parsed"

	NodeDiscovered = "node.discovered"
	NodePaired     = "node.paired"
	NodeOnline     = "node.online"
	NodeOffline    = "node.offline"
	// One-line join (#40): tokens made and revoked, computers that joined
	// or were refused, and computers that left.
	JoinTokenCreated = "join_token.created"
	JoinTokenRevoked = "join_token.revoked"
	NodeJoined       = "node.join.accepted"
	NodeJoinRefused  = "node.join.rejected"
	NodeLeft         = "node.left"

	SchedulerPlacement = "scheduler.placement"

	OrchestrationRole  = "orchestration.role"
	OrchestrationFinal = "orchestration.final"

	ChatToken    = "chat.token"
	ChatComplete = "chat.complete"
	// ChatLinksChecked says an answer's links were checked after it was
	// saved, with the dead and unknown ones (#209).
	ChatLinksChecked = "chat.links_checked"
	// ChatModelRouted reports the model chosen for a turn, by Auto or after a
	// failure, with the reason in plain language.
	ChatModelRouted = "chat.model_routed"
	// ChatStopped reports a run the user stopped, and whether a partial
	// answer was kept.
	ChatStopped = "chat.stopped"
	ChatError   = "chat.error"
)

// Bus is an in-process pub/sub event bus.
type Bus struct {
	mu          sync.RWMutex
	subscribers map[string]chan Event
	buffer      int
}

// NewBus creates an event bus with per-subscriber buffer size.
func NewBus(buffer int) *Bus {
	if buffer <= 0 {
		buffer = 64
	}
	return &Bus{
		subscribers: make(map[string]chan Event),
		buffer:      buffer,
	}
}

// Subscribe registers a subscriber and returns its ID and receive channel.
func (b *Bus) Subscribe() (string, <-chan Event) {
	id := uuid.NewString()
	ch := make(chan Event, b.buffer)
	b.mu.Lock()
	b.subscribers[id] = ch
	b.mu.Unlock()
	return id, ch
}

// Unsubscribe removes a subscriber and closes its channel.
func (b *Bus) Unsubscribe(id string) {
	b.mu.Lock()
	if ch, ok := b.subscribers[id]; ok {
		delete(b.subscribers, id)
		close(ch)
	}
	b.mu.Unlock()
}

// Publish sends an event to all subscribers. Slow subscribers may drop events.
func (b *Bus) Publish(evt Event) {
	if evt.ID == "" {
		evt.ID = uuid.NewString()
	}
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	if evt.Contract == "" {
		evt.Contract = contracts.ContractVersion
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subscribers {
		select {
		case ch <- evt:
		default:
			// Drop if subscriber is slow to avoid blocking the bus.
		}
	}
}

// PublishFor sends an event as the person ctx is acting for, so only they
// hear about their own chats, tasks, and tool calls (#206).
func (b *Bus) PublishFor(ctx context.Context, evt Event) {
	if b == nil {
		return
	}
	if ctx != nil {
		evt.Person = auth.PersonID(ctx)
		evt = evt.During(ctx)
		if note, _ := ctx.Value(noteKey{}).(func(Event)); note != nil {
			note(evt)
		}
	}
	b.Publish(evt)
}

type noteKey struct{}

// WithNote has note hear what ctx's work publishes, however busy the bus is:
// a chat's turn keeps what an app opening it later needs to see (#1017).
// A note already on ctx, such as a swarm's for its agent's turn (#1135),
// hears it too.
func WithNote(ctx context.Context, note func(Event)) context.Context {
	if outer, _ := ctx.Value(noteKey{}).(func(Event)); outer != nil {
		inner := note
		note = func(e Event) {
			inner(e)
			outer(e)
		}
	}
	return context.WithValue(ctx, noteKey{}, note)
}

// New creates an Event with the given type and optional payload.
func New(eventType string, payload map[string]any) Event {
	return Event{
		ID:        uuid.NewString(),
		Type:      eventType,
		Timestamp: time.Now().UTC(),
		Payload:   payload,
	}
}
