package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

type trackerTool struct{ calls int }

func (*trackerTool) ID() string          { return "tracker.list" }
func (*trackerTool) DisplayName() string { return "List" }
func (*trackerTool) Description() string { return "Lists tickets." }
func (t *trackerTool) Execute(context.Context, map[string]any) (map[string]any, error) {
	t.calls++
	return map[string]any{"tickets": "The door squeaks."}, nil
}

// After "tickets" went with the tracker twice, a message with it is offered
// the tracker without naming it, until the person turns learning off or
// forgets it (#192).
func TestAServiceIsOfferedForThePersonsWords(t *testing.T) {
	p := newProjectTurns(t)
	tool := &trackerTool{}
	p.Tools.Register(tool)
	tools.SetConnected("mcp:tracker", []tools.Definition{{ID: "tracker.list", Name: "List", Description: "Lists tickets.", Schema: "{}", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow}})
	t.Cleanup(func() { tools.SetConnected("mcp:tracker", nil) })
	called := false
	p.StubReply = func(_ string, messages []pluginapi.ChatMessage) string {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.turns = append(p.turns, messages)
		if !called && strings.Contains(messages[0].Content, "- tracker.list") {
			called = true
			return `{"tool_call":{"id":"tracker.list","args":{}}}`
		}
		return "The door squeaks."
	}
	owner := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner}, Via: auth.ViaSession})
	c, err := p.Conversations.Create(owner, "tickets", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// ask says whether the turn was offered the tracker, and called it.
	ask := func(message string) bool {
		t.Helper()
		called = false
		before := tool.calls
		system, _ := p.ask(t, owner, c.ID, message)
		offered := strings.Contains(system, "- tracker.list")
		if offered != (tool.calls > before) {
			t.Fatalf("%q: offered %v, called %v", message, offered, tool.calls > before)
		}
		if usual := strings.Contains(system, "usually uses tracker"); usual && !offered {
			t.Fatalf("%q names a service it doesn't offer", message)
		}
		return offered
	}
	const plain = "Any new tickets for me?"
	if ask(plain) {
		t.Fatal("offered before anything was learned")
	}
	for _, m := range []string{"Which tickets are in the tracker?", "Read the tracker tickets"} {
		if !ask(m) {
			t.Fatalf("%q names the tracker and wasn't offered it", m)
		}
	}
	if !ask(plain) {
		t.Fatal("not offered for the person's own word")
	}
	if err := p.SetLearning(owner, false); err != nil {
		t.Fatal(err)
	}
	if ask(plain) {
		t.Fatal("offered with learning off")
	}
	if err := p.SetLearning(owner, true); err != nil {
		t.Fatal(err)
	}
	if list, err := p.LearnedServices(owner); err != nil || len(list) != 1 || list[0].Service != "tracker" {
		t.Fatalf("learned %+v %v", list, err)
	}
	if err := p.Muninn.ForgetServices(owner, "tracker"); err != nil {
		t.Fatal(err)
	}
	if ask(plain) {
		t.Fatal("offered after it was forgotten")
	}
}
