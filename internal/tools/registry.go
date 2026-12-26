package tools

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"time"

	"github.com/yeixio/toskar-core/internal/tools/filesystem"
	"github.com/yeixio/toskar-core/internal/tools/git"
	"github.com/yeixio/toskar-core/internal/tools/internet"
	"github.com/yeixio/toskar-core/internal/tools/terminal"
)

// PendingCall awaits user decision.
type PendingCall struct {
	ID       string
	ToolID   string
	Args     map[string]any
	Reason   string
	Response chan Decision
	// Asked is what tool.requested said, for an app that opens the chat later.
	Asked map[string]any
	// Person is who was asked.
	Person string
}

// Decision is the user's tool permission choice.
type Decision struct {
	Allow        bool
	AllowSession bool
}

// Registry manages tools and pending permission prompts.
type Registry struct {
	tools    map[string]Tool
	policy   *PolicyEngine
	bus      *events.Bus
	pending  map[string]*PendingCall
	disabled map[string]struct{}
	activity []Activity
	// observe, when set, hears each call just before it runs, such as to
	// record what leaves this computer (§63).
	observe func(ctx context.Context, toolID string, args map[string]any)
	// cache serves repeats of safe lookups (§36).
	cache ToolCache
	// auditLog records every call and what became of it (Gungnir §13).
	auditLog *AuditLog
	// blocked, when set, reports a tool that can't be used now whatever its
	// switch says, such as a web tool while nothing may leave this computer
	// (#232).
	blocked func(id string) bool
	mu      sync.Mutex
}

// SetAudit records every call in log.
func (r *Registry) SetAudit(log *AuditLog) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.auditLog = log
}

// audit records what became of a call.
func (r *Registry) audit(ctx context.Context, toolID, status, approval, summary string, started time.Time, err error, meta map[string]any) {
	r.mu.Lock()
	log := r.auditLog
	r.mu.Unlock()
	if log == nil {
		return
	}
	run := ToolRun{ToolID: toolID, Status: status, Approval: approval, Summary: summary, Source: egress.RunFrom(ctx).Source}
	if !started.IsZero() {
		run.DurationMS = time.Since(started).Milliseconds()
	}
	if err != nil {
		run.Error = err.Error()
	}
	run.ConversationID, _ = meta["conversation_id"].(string)
	run.TaskID, _ = meta["task_id"].(string)
	log.Record(ctx, run)
}

// ToolCache serves repeat calls of safe lookups, such as a web search made
// a minute ago (spec §36). It decides which tools and arguments it keeps.
type ToolCache interface {
	Lookup(toolID string, args map[string]any) (map[string]any, bool)
	Store(toolID string, args map[string]any, result map[string]any)
}

// SetCache sets the cache that serves repeat calls.
func (r *Registry) SetCache(c ToolCache) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache = c
}

// SetObserver sets a function that hears each call just before it runs.
func (r *Registry) SetObserver(f func(ctx context.Context, toolID string, args map[string]any)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observe = f
}

// Activity is a short diagnostics record. It does not include file contents.
type Activity struct {
	ToolID     string    `json:"tool_id"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
	Error      string    `json:"error,omitempty"`
	At         time.Time `json:"at"`
}

// NewRegistry registers built-in tools.
func NewRegistry(workspace string, bus *events.Bus) *Registry {
	r := &Registry{
		tools:    make(map[string]Tool),
		policy:   NewPolicyEngine(),
		bus:      bus,
		pending:  make(map[string]*PendingCall),
		disabled: map[string]struct{}{},
	}
	for _, t := range []Tool{
		internet.NewSearch(nil),
		internet.NewOpen(nil),
		filesystem.NewSearch(workspace),
		filesystem.NewRead(workspace),
		filesystem.NewWrite(workspace),
		terminal.New(),
		git.NewStatus(workspace),
		git.NewDiff(workspace),
		git.NewLog(workspace),
		git.NewShow(workspace),
		git.NewAdd(workspace),
		git.NewCommit(workspace),
		git.NewPush(workspace),
	} {
		r.tools[t.ID()] = t
	}
	return r
}

// Register adds a tool that needs app services, such as files.create.
func (r *Registry) Register(t Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.ID()] = t
}

// Unregister removes a tool, such as one of a disconnected service.
func (r *Registry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, id)
}

func (r *Registry) List() []Tool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	return out
}

func (r *Registry) Get(id string) (Tool, error) {
	r.mu.Lock()
	t, ok := r.tools[Canonical(id)]
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("tool %q not found", id)
	}
	return t, nil
}

// Execute runs a tool respecting policy; may block on pending approval.
// meta is merged into tool.* event payloads (e.g. conversation_id, task_id).
func (r *Registry) Execute(ctx context.Context, toolID string, args map[string]any, policy string, reason string, meta map[string]any) (map[string]any, error) {
	if f := formatFor(toolID); f != "" {
		// pdf.create and the like are files.create in that format.
		withFormat := make(map[string]any, len(args)+1)
		for k, v := range args {
			withFormat[k] = v
		}
		withFormat["format"] = f
		args = withFormat
	}
	toolID = Canonical(toolID)
	t, err := r.Get(toolID)
	if err != nil {
		return nil, err
	}
	if b := r.blocker(); b != nil && b(toolID) {
		err := outbound.Program()
		if err == nil {
			err = fmt.Errorf("tool %q is not available now", toolID)
		}
		r.record(Activity{ToolID: toolID, Status: "disabled", Error: err.Error(), At: time.Now()})
		r.audit(ctx, toolID, RunRefused, "", activitySummary(args), time.Time{}, err, meta)
		return nil, err
	}
	if r.IsDisabled(toolID) {
		err := fmt.Errorf("tool %q is disabled", toolID)
		r.record(Activity{ToolID: toolID, Status: "disabled", Error: err.Error(), At: time.Now()})
		r.audit(ctx, toolID, RunDisabled, "", activitySummary(args), time.Time{}, err, meta)
		return nil, err
	}
	if def, ok := Lookup(toolID); ok {
		var argErr error
		if args, argErr = CheckArgs(def, args); argErr != nil {
			r.record(Activity{ToolID: toolID, Status: "malformed", Summary: activitySummary(args), Error: argErr.Error(), At: time.Now()})
			r.bus.PublishFor(ctx, events.New(events.ToolFailed, mergeMeta(meta, map[string]any{
				"tool_id": toolID, "error": argErr.Error(), "malformed": true, "kind": ErrKindInvalid,
			})))
			r.audit(ctx, toolID, RunRefused, "", activitySummary(args), time.Time{}, argErr, meta)
			return nil, argErr
		}
	}
	if err := implausibleCall(toolID, args); err != nil {
		r.record(Activity{ToolID: toolID, Status: "malformed", Summary: activitySummary(args), Error: err.Error(), At: time.Now()})
		r.bus.PublishFor(ctx, events.New(events.ToolFailed, mergeMeta(meta, map[string]any{
			"tool_id": toolID, "error": err.Error(), "malformed": true,
		})))
		r.audit(ctx, toolID, RunRefused, "", activitySummary(args), time.Time{}, err, meta)
		return nil, err
	}
	// A task changes things as the person says, whatever a profile allows for
	// chat, and "always in this chat" is theirs to give (#1017).
	if policy == PolicyAllow && turnopts.LongCommandsFrom(ctx) && changesInTask(ctx, toolID, args) {
		policy = PolicyAsk
	}
	// The other way too: with the terminal on Ask, the default since #1206,
	// a task's reading and testing still run, so a fix-and-test loop can.
	// Ask each time asks for every command.
	if toolID == "terminal" && policy == PolicyAsk && turnopts.LongCommandsFrom(ctx) && !changesInTask(ctx, toolID, args) {
		policy = PolicyAllow
	}
	scope := SessionScope(meta)
	allowed, needsPrompt, err := r.policy.Decide(toolID, policy, scope)
	if err != nil {
		r.audit(ctx, toolID, RunDenied, "", activitySummary(args), time.Time{}, err, meta)
		return nil, err
	}
	approval := ApprovedByProfile
	if allowed && policy != PolicyAllow {
		// Allowed for this chat by an earlier answer.
		approval = ApprovedSession
	}
	// A click or typing is allowed for a site, not everywhere (#1370): that
	// yes counts even after the page was read, and never for what may buy,
	// send, post, or delete.
	siteTool, bySite := t.(SiteTool)
	var on OnSite
	if bySite && needsPrompt {
		on = siteTool.OnSite(ctx, args)
		if on.Site != "" && !on.Asks && r.policy.allowedIn(scope, siteScope(on.Site)) {
			allowed, needsPrompt = true, false
			approval = ApprovedSession
		} else {
			meta = mergeMeta(meta, map[string]any{"page_site": on.Site, "page_target": on.Target, "always_asks": true})
			if on.Site != "" && !on.Asks && scope != "" && !nobodyToAsk(meta) {
				meta = mergeMeta(meta, map[string]any{"allow_site": on.Site})
			}
		}
	}
	// What a command does decides over any earlier yes (#1017): a command
	// that can't be undone, or can't be read, asks each time, and with nobody
	// to ask it doesn't run.
	var always CommandRisk
	if toolID == "terminal" {
		command, _ := args["command"].(string)
		var why string
		if always, why = ClassifyCommand(command); always.AlwaysAsks() {
			if nobodyToAsk(meta) {
				err := fmt.Errorf("tool %q: %s: %w", toolID, why, ErrNeedsApproval)
				r.audit(ctx, toolID, RunDenied, "", recordOf(args), time.Time{}, err, meta)
				return nil, err
			}
			allowed, needsPrompt = false, true
			reason = why
			meta = mergeMeta(meta, map[string]any{"always_asks": true, "cant_undo": always == CommandDestructive})
		}
	}
	if policy == PolicyAskEachTime {
		meta = mergeMeta(meta, map[string]any{"always_asks": true, "after_outside": true})
	}
	// Asking someone to take over a page needs someone there (#1370).
	if toolID == "browser.handover" && nobodyToAsk(meta) {
		err := fmt.Errorf("tool %q: nobody is here to take over: %w", toolID, ErrNeedsApproval)
		r.audit(ctx, toolID, RunDenied, "", recordOf(args), time.Time{}, err, meta)
		return nil, err
	}
	if needsPrompt {
		decision, err := r.requestApproval(ctx, toolID, args, reason, meta)
		if err != nil {
			r.audit(ctx, toolID, RunDenied, "", recordOf(args), time.Time{}, err, meta)
			return nil, err
		}
		if !decision.Allow {
			err := fmt.Errorf("tool %q denied by user", toolID)
			r.audit(ctx, toolID, RunDenied, ApprovedByYou, recordOf(args), time.Time{}, err, meta)
			return nil, err
		}
		approval = ApprovedByYou
		switch {
		case !decision.AllowSession:
		case bySite:
			if on.Site != "" && !on.Asks {
				r.policy.AllowSession(scope, siteScope(on.Site))
				approval = ApprovedSession
			}
		case policy != PolicyAskEachTime && !always.AlwaysAsks():
			r.policy.AllowSession(scope, toolID)
			approval = ApprovedSession
		}
	} else if !allowed {
		err := fmt.Errorf("tool %q not allowed", toolID)
		r.audit(ctx, toolID, RunDenied, "", recordOf(args), time.Time{}, err, meta)
		return nil, err
	}

	summary := activitySummary(args)
	started := time.Now()
	r.mu.Lock()
	cache := r.cache
	r.mu.Unlock()
	if cache != nil {
		// A repeat is answered from the cache: the tool does not run, and
		// nothing leaves this computer.
		if result, ok := cache.Lookup(toolID, args); ok {
			r.record(Activity{ToolID: toolID, Status: "cached", Summary: summary, At: started})
			r.bus.PublishFor(ctx, events.New(events.ToolCompleted, mergeMeta(meta, map[string]any{
				"tool_id": toolID, "duration_ms": int64(0), "summary": summary, "cached": true,
			})))
			runlog.From(ctx).CacheHit(toolID)
			r.audit(ctx, toolID, RunCached, approval, recordOf(args), started, nil, meta)
			return result, nil
		}
	}
	r.record(Activity{ToolID: toolID, Status: "started", Summary: summary, At: started})
	r.bus.PublishFor(ctx, events.New(events.ToolStarted, mergeMeta(meta, map[string]any{"tool_id": toolID, "summary": summary})))
	// Every call has a time limit; cancelling the turn stops it sooner.
	callCtx, cancel := context.WithTimeout(ctx, TurnTimeout(ctx, toolID))
	if turnopts.LongCommandsFrom(ctx) {
		callCtx = turnopts.WithCommandOutput(callCtx, func(text string) {
			r.bus.PublishFor(ctx, events.New(events.ToolOutput, mergeMeta(meta, map[string]any{"tool_id": toolID, "text": text})))
		})
	}
	r.mu.Lock()
	observe := r.observe
	r.mu.Unlock()
	if observe != nil {
		observe(ctx, toolID, args)
	}
	result, err := t.Execute(callCtx, args)
	cancel()
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		r.record(Activity{ToolID: toolID, Status: "failed", Summary: summary, DurationMS: elapsed, Error: err.Error(), At: time.Now()})
		r.bus.PublishFor(ctx, events.New(events.ToolFailed, mergeMeta(meta, map[string]any{
			"tool_id": toolID, "error": err.Error(), "kind": ErrorKind(err), "duration_ms": elapsed, "summary": summary,
		})))
		r.audit(ctx, toolID, RunFailed, approval, recordOf(args), started, err, meta)
		return nil, err
	}
	if cache != nil {
		cache.Store(toolID, args, result)
	}
	r.record(Activity{ToolID: toolID, Status: "completed", Summary: summary, DurationMS: elapsed, At: time.Now()})
	completed := map[string]any{"tool_id": toolID, "duration_ms": elapsed, "summary": summary}
	if code, ok := result["exit"].(int); ok && code != 0 {
		completed["exit"] = code
	}
	r.bus.PublishFor(ctx, events.New(events.ToolCompleted, mergeMeta(meta, completed)))
	// A command that ran and failed: a tool that worked, and a result to keep.
	if code, ok := result["exit"].(int); ok && code != 0 {
		r.audit(ctx, toolID, RunFailed, approval, recordOf(args), started, fmt.Errorf("exit %d", code), meta)
		return result, nil
	}
	r.audit(ctx, toolID, RunCompleted, approval, recordOf(args), started, nil, meta)
	return result, nil
}

// Confirm asks the person to allow something Core does itself, as a tool's
// call asks: applying a swarm's changes to their folder (#1135), for one.
// policy decides as a tool's does, "allow for this session" holds for the
// chat, and with nobody to ask it fails with ErrNeedsApproval. Nothing runs
// here: on nil the caller goes ahead, and the audit log keeps the answer.
func (r *Registry) Confirm(ctx context.Context, actionID string, args map[string]any, policy, reason string, meta map[string]any) error {
	scope := SessionScope(meta)
	allowed, needsPrompt, err := r.policy.Decide(actionID, policy, scope)
	if err != nil {
		r.audit(ctx, actionID, RunDenied, "", activitySummary(args), time.Time{}, err, meta)
		return err
	}
	approval := ApprovedByProfile
	if allowed && policy != PolicyAllow {
		approval = ApprovedSession
	}
	switch {
	case needsPrompt && nobodyToAsk(meta):
		err := fmt.Errorf("%s: %w", actionID, ErrNeedsApproval)
		r.audit(ctx, actionID, RunDenied, "", activitySummary(args), time.Time{}, err, meta)
		return err
	case needsPrompt:
		decision, err := r.requestApproval(ctx, actionID, args, reason, meta)
		if err != nil {
			r.audit(ctx, actionID, RunDenied, "", activitySummary(args), time.Time{}, err, meta)
			return err
		}
		if !decision.Allow {
			err := fmt.Errorf("%s denied by user", actionID)
			r.audit(ctx, actionID, RunDenied, ApprovedByYou, activitySummary(args), time.Time{}, err, meta)
			return err
		}
		approval = ApprovedByYou
		if decision.AllowSession && policy != PolicyAskEachTime {
			r.policy.AllowSession(scope, actionID)
			approval = ApprovedSession
		}
	case !allowed:
		err := fmt.Errorf("%s not allowed", actionID)
		r.audit(ctx, actionID, RunDenied, "", activitySummary(args), time.Time{}, err, meta)
		return err
	}
	r.audit(ctx, actionID, RunCompleted, approval, activitySummary(args), time.Now(), nil, meta)
	return nil
}

// changesInTask says a call in a task should ask first: anything that changes
// things, apart from code run in its sandbox.
func changesInTask(ctx context.Context, toolID string, args map[string]any) bool {
	if toolID == "terminal" {
		command, _ := args["command"].(string)
		return !RunsFreelyInTask(command, turnopts.ProjectFrom(ctx))
	}
	def, ok := Lookup(toolID)
	return ok && def.Risk == RiskWrite && toolID != "code.execute"
}

// OnSite is where on the web a call would act: the site, what it's called
// there, and whether it asks each time, as it may buy, send, post, or delete.
type OnSite struct {
	Site   string
	Target string
	Asks   bool
}

// SiteTool is a tool that's allowed for a site at a time.
type SiteTool interface {
	OnSite(ctx context.Context, args map[string]any) OnSite
}

// siteScope is a site among what a chat allows. No tool's id has a space.
func siteScope(site string) string { return "site " + site }

// nobodyToAsk reports a call with no one there to answer: an automation, or
// the settings page's test of a tool.
func nobodyToAsk(meta map[string]any) bool {
	_, automation := meta["automation_id"]
	_, test := meta["test"]
	return automation || test
}

// recordOf is what the audit log keeps of a call: as activitySummary, with a
// command whole, since what ran is the point of the record (#1017).
func recordOf(args map[string]any) string {
	if command, ok := args["command"].(string); ok && strings.TrimSpace(command) != "" {
		if r := []rune(strings.TrimSpace(command)); len(r) > 2000 {
			return string(r[:2000]) + "…"
		}
		return strings.TrimSpace(command)
	}
	return activitySummary(args)
}

func activitySummary(args map[string]any) string {
	for _, key := range []string{"query", "url", "path", "command"} {
		if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
			value = strings.TrimSpace(value)
			if len(value) > 160 {
				value = value[:160] + "…"
			}
			return value
		}
	}
	return ""
}

// SetBlocked sets what decides that a tool can't be used now.
func (r *Registry) SetBlocked(f func(id string) bool) {
	r.mu.Lock()
	r.blocked = f
	r.mu.Unlock()
}

func (r *Registry) blocker() func(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.blocked
}

// IsDisabled reports a tool that's turned off, or can't be used now.
func (r *Registry) IsDisabled(id string) bool {
	r.mu.Lock()
	_, ok := r.disabled[id]
	b := r.blocked
	r.mu.Unlock()
	return ok || (b != nil && b(id))
}

func (r *Registry) SetEnabled(id string, enabled bool) error {
	if _, ok := Lookup(id); !ok {
		return fmt.Errorf("tool %q not found", id)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if enabled {
		delete(r.disabled, id)
	} else {
		r.disabled[id] = struct{}{}
	}
	return nil
}

// Disabled is every tool that's turned off, or can't be used now.
func (r *Registry) Disabled() map[string]struct{} {
	out := r.TurnedOff()
	if b := r.blocker(); b != nil {
		for _, def := range Catalog() {
			if b(def.ID) {
				out[def.ID] = struct{}{}
			}
		}
	}
	return out
}

// TurnedOff is every tool an Admin turned off.
func (r *Registry) TurnedOff() map[string]struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]struct{}, len(r.disabled))
	for id := range r.disabled {
		out[id] = struct{}{}
	}
	return out
}

func (r *Registry) Recent() []Activity {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Activity, len(r.activity))
	copy(out, r.activity)
	return out
}

// Note appends a diagnostics record that does not include file contents.
func (r *Registry) Note(item Activity) {
	if item.At.IsZero() {
		item.At = time.Now()
	}
	r.record(item)
}

func (r *Registry) record(item Activity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activity = append(r.activity, item)
	if len(r.activity) > 50 {
		r.activity = r.activity[len(r.activity)-50:]
	}
}

func (r *Registry) requestApproval(ctx context.Context, toolID string, args map[string]any, reason string, meta map[string]any) (Decision, error) {
	id := uuid.NewString()
	resp := make(chan Decision, 1)
	payload := mergeMeta(meta, map[string]any{
		"request_id": id,
		"tool_id":    toolID,
		"args":       sanitizeArgs(args),
		"reason":     reason,
	})
	pc := &PendingCall{ID: id, ToolID: toolID, Args: args, Reason: reason, Response: resp, Asked: payload, Person: auth.PersonID(ctx)}
	r.mu.Lock()
	r.pending[id] = pc
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
	}()

	r.bus.PublishFor(ctx, events.New(events.ToolRequested, payload))

	select {
	case <-ctx.Done():
		return Decision{}, ctx.Err()
	case d := <-resp:
		return d, nil
	}
}

// Decide resolves a pending tool call from the API.
func (r *Registry) Decide(requestID string, allow, allowSession bool) error {
	r.mu.Lock()
	pc, ok := r.pending[requestID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("pending request %q not found", requestID)
	}
	select {
	case pc.Response <- Decision{Allow: allow, AllowSession: allowSession}:
		evt := events.New(events.ToolDecided, map[string]any{
			"request_id":      requestID,
			"tool_id":         pc.ToolID,
			"allow":           allow,
			"conversation_id": pc.Asked["conversation_id"],
		})
		if id, ok := pc.Asked["swarm_id"]; ok {
			evt.Payload["swarm_id"] = id
		}
		evt.Person = pc.Person
		r.bus.Publish(evt)
		return nil
	default:
		return fmt.Errorf("request %q already resolved", requestID)
	}
}

// Waiting is what a chat's tools are waiting to hear from this person, as
// tool.requested said it (#1017).
func (r *Registry) Waiting(conversationID, person string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var asked []map[string]any
	for _, pc := range r.pending {
		if pc.Person == person && pc.Asked["conversation_id"] == conversationID {
			asked = append(asked, pc.Asked)
		}
	}
	return asked
}

// WaitingInSwarm is what every agent of a swarm is waiting to hear from this
// person (#1135), so one place can show each question. Each carries its
// agent, for clients to group them by.
func (r *Registry) WaitingInSwarm(swarmID, person string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	asked := []map[string]any{}
	if swarmID == "" {
		return asked
	}
	for _, pc := range r.pending {
		if pc.Person == person && pc.Asked["swarm_id"] == swarmID {
			asked = append(asked, pc.Asked)
		}
	}
	return asked
}

func mergeMeta(meta, base map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(meta))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range meta {
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return out
}

// sanitizeArgs truncates long string values so prompts never dump huge payloads.
func sanitizeArgs(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		switch s := v.(type) {
		case string:
			if len(s) > 500 {
				out[k] = s[:500] + "…"
			} else {
				out[k] = s
			}
		default:
			out[k] = v
		}
	}
	return out
}
