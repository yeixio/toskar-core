// Package clienttools runs an app's own functions as tools in a chat turn
// (#1593). The app sends them with the chat request; the model sees them as
// app.<name>; when it calls one, the turn sends a tool_call event on the
// chat's stream and waits until the app posts the result.
package clienttools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Source is the catalog source of client tools; ToolPrefix starts their ids.
const (
	SourcePrefix = tools.SourceClientPrefix
	ToolPrefix   = "app."
	// MaxTools is the most one request can send.
	MaxTools = 32
)

// Wait is how long a turn waits for the app to answer a call.
var Wait = 5 * time.Minute

var nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// Check says what is wrong with a request's tools, if anything.
func Check(list []contracts.ClientTool) error {
	if len(list) > MaxTools {
		return fmt.Errorf("send at most %d client_tools", MaxTools)
	}
	seen := map[string]bool{}
	for _, t := range list {
		if !nameRe.MatchString(t.Name) {
			return fmt.Errorf("client tool name %q: use letters, digits, and _, starting with a letter, at most 64", t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("client tool %q is sent twice", t.Name)
		}
		seen[t.Name] = true
		if strings.TrimSpace(t.Description) == "" {
			return fmt.Errorf("client tool %q needs a description, which the model reads to decide when to use it", t.Name)
		}
		if typ, ok := t.Parameters["type"]; ok && typ != "object" {
			return fmt.Errorf("client tool %q: parameters is a JSON Schema of type object", t.Name)
		}
	}
	return nil
}

// Hub holds the turns using client tools, and the tool behind each id.
type Hub struct {
	mu       sync.Mutex
	registry *tools.Registry
	// ids are the registered tools: their schema's hash and how many
	// turns use them.
	ids   map[string]*entry
	calls map[string]*Turn
}

type entry struct {
	hash string
	refs int
}

// NewHub registers client tools in registry as turns start.
func NewHub(registry *tools.Registry) *Hub {
	return &Hub{registry: registry, ids: map[string]*entry{}, calls: map[string]*Turn{}}
}

// Turn is one chat turn's client tools.
type Turn struct {
	hub    *Hub
	person string
	// names maps a tool id to the app's name for it.
	names   map[string]string
	ids     []string
	calls   chan contracts.ClientToolCall
	mu      sync.Mutex
	waiting map[string]chan contracts.ClientToolResult
	done    chan struct{}
	once    sync.Once
}

// Start registers a turn's tools for person; End takes them away again.
func (h *Hub) Start(person string, list []contracts.ClientTool) *Turn {
	t := &Turn{hub: h, person: person, names: map[string]string{}, calls: make(chan contracts.ClientToolCall, 4),
		waiting: map[string]chan contracts.ClientToolResult{}, done: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ct := range list {
		def := definition(ct)
		hash := hashOf(def)
		id := def.ID
		// The same name with other arguments, from another app's turn at
		// the same time, gets an id of its own.
		if e, ok := h.ids[id]; ok && e.hash != hash {
			id += "_" + hash[:6]
		}
		def.ID, def.Source = id, SourcePrefix+id
		if e, ok := h.ids[id]; ok {
			e.refs++
		} else {
			h.ids[id] = &entry{hash: hash, refs: 1}
			h.registry.Register(&tool{id: id, def: def})
			tools.SetConnected(SourcePrefix+id, []tools.Definition{def})
		}
		t.names[id] = ct.Name
		t.ids = append(t.ids, id)
	}
	return t
}

func definition(ct contracts.ClientTool) tools.Definition {
	raw, _ := json.Marshal(ct.Parameters)
	def := tools.Definition{
		ID: ToolPrefix + ct.Name, Name: ct.Name, Description: strings.TrimSpace(ct.Description),
		Capability: "client", Source: SourcePrefix + ToolPrefix + ct.Name, Schema: mcp.CompactSchema(raw),
		Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAllow,
	}
	if ct.ReadOnly {
		def.Risk = tools.RiskRead
	}
	return def
}

func hashOf(def tools.Definition) string {
	sum := sha256.Sum256([]byte(def.Description + "\x00" + def.Schema + "\x00" + def.Risk))
	return hex.EncodeToString(sum[:])
}

// IDs are the turn's tool ids, as the model sees them.
func (t *Turn) IDs() []string {
	if t == nil {
		return nil
	}
	return append([]string(nil), t.ids...)
}

// Calls are the calls for the app to run, sent on the chat's stream.
func (t *Turn) Calls() <-chan contracts.ClientToolCall { return t.calls }

// End takes the turn's tools away, and fails any call still waiting.
func (t *Turn) End() {
	t.once.Do(func() {
		close(t.done)
		h := t.hub
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, id := range t.ids {
			e := h.ids[id]
			if e == nil {
				continue
			}
			if e.refs--; e.refs <= 0 {
				delete(h.ids, id)
				h.registry.Unregister(id)
				tools.SetConnected(SourcePrefix+id, nil)
			}
		}
		for callID, c := range h.calls {
			if c == t {
				delete(h.calls, callID)
			}
		}
	})
}

// ErrNotFound is a result for a call no turn is waiting on.
var ErrNotFound = errors.New("no chat is waiting for that tool call; it may have finished or stopped")

// Answer gives a call's result to the turn waiting on it, when it's
// person's.
func (h *Hub) Answer(person string, res contracts.ClientToolResult) error {
	h.mu.Lock()
	t := h.calls[res.CallID]
	h.mu.Unlock()
	if t == nil || t.person != person {
		return ErrNotFound
	}
	t.mu.Lock()
	ch := t.waiting[res.CallID]
	delete(t.waiting, res.CallID)
	t.mu.Unlock()
	if ch == nil {
		return ErrNotFound
	}
	h.mu.Lock()
	delete(h.calls, res.CallID)
	h.mu.Unlock()
	ch <- res
	return nil
}

// call sends a call to the app and waits for its result.
func (t *Turn) call(ctx context.Context, id string, args map[string]any) (map[string]any, error) {
	name, ok := t.names[id]
	if !ok {
		return nil, fmt.Errorf("the tool %s belongs to another chat", id)
	}
	callID := "call_" + randomID()
	ch := make(chan contracts.ClientToolResult, 1)
	t.mu.Lock()
	t.waiting[callID] = ch
	t.mu.Unlock()
	t.hub.mu.Lock()
	t.hub.calls[callID] = t
	t.hub.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.waiting, callID)
		t.mu.Unlock()
		t.hub.mu.Lock()
		delete(t.hub.calls, callID)
		t.hub.mu.Unlock()
	}()
	if args == nil {
		args = map[string]any{}
	}
	select {
	case t.calls <- contracts.ClientToolCall{CallID: callID, Name: name, Arguments: args}:
	case <-t.done:
		return nil, errors.New("the chat ended")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	timer := time.NewTimer(Wait)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.Error != "" {
			return nil, errors.New(res.Error)
		}
		return resultMap(res.Result), nil
	case <-timer.C:
		return nil, fmt.Errorf("the app didn't answer %s within %s", name, Wait)
	case <-t.done:
		return nil, errors.New("the chat ended")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// resultMap is a result as a tool's: an object as it is, anything else
// under result.
func resultMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if s, ok := v.(string); ok {
		return map[string]any{"text": s}
	}
	return map[string]any{"result": v}
}

func randomID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// tool is a client tool in the registry: it runs in the turn that sent it.
type tool struct {
	id  string
	def tools.Definition
}

func (t *tool) ID() string          { return t.id }
func (t *tool) DisplayName() string { return t.def.Name }
func (t *tool) Description() string { return t.def.Description }

func (t *tool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	turn := From(ctx)
	if turn == nil {
		return nil, fmt.Errorf("the tool %s runs only in the chat of the app that sent it", t.id)
	}
	return turn.call(ctx, t.id, args)
}

type key struct{}

// With carries a turn's client tools.
func With(ctx context.Context, t *Turn) context.Context { return context.WithValue(ctx, key{}, t) }

// From is a turn's client tools, or nil.
func From(ctx context.Context) *Turn {
	t, _ := ctx.Value(key{}).(*Turn)
	return t
}

// IsClient reports a client tool's catalog source.
func IsClient(source string) bool { return strings.HasPrefix(source, SourcePrefix) }
