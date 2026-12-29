package simple

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// thinkingEnv streams a reasoning model's thinking, then its answer.
type thinkingEnv struct {
	scriptedEnv
	emitted []map[string]any
}

func (e *thinkingEnv) Generate(ctx context.Context, role string, messages []pluginapi.ChatMessage) (<-chan pluginapi.ChatChunk, error) {
	ch := make(chan pluginapi.ChatChunk, 4)
	ch <- pluginapi.ChatChunk{Reasoning: "17 × 23: 17 × 20 is 340, "}
	ch <- pluginapi.ChatChunk{Reasoning: "17 × 3 is 51, so 391."}
	ch <- pluginapi.ChatChunk{Content: "391", Done: true}
	close(ch)
	return ch, nil
}

func (e *thinkingEnv) Emit(eventType string, payload map[string]any) {
	if eventType == EventReasoning {
		e.emitted = append(e.emitted, payload)
	}
}

// A reasoning model's thinking says it's reasoning, then how long it took,
// and is never part of the answer (#701).
func TestReasoningIsShownNotAnswered(t *testing.T) {
	env := &thinkingEnv{}
	text, _, err := generate(context.Background(), env, "primary", nil, true)
	if err != nil || text != "391" {
		t.Fatalf("answer = %q, %v", text, err)
	}
	if len(env.emitted) != 2 || env.emitted[0]["state"] != "started" || env.emitted[1]["state"] != "done" {
		t.Fatalf("events = %v", env.emitted)
	}
	done := env.emitted[1]
	if done["answer"] != true || done["text"] != "17 × 23: 17 × 20 is 340, 17 × 3 is 51, so 391." {
		t.Fatalf("done = %v", done)
	}
	if _, ok := done["ms"].(int64); !ok {
		t.Fatalf("ms = %#v", done["ms"])
	}

	// A check or helper call says how long, but keeps no text.
	env.emitted = nil
	if _, _, err := generateText(context.Background(), env, "reviewer", nil); err != nil {
		t.Fatal(err)
	}
	if len(env.emitted) != 2 || env.emitted[1]["text"] != nil || env.emitted[1]["answer"] != nil {
		t.Fatalf("helper events = %v", env.emitted)
	}

	// A model that doesn't think says nothing.
	plain := &scriptedEnv{replies: []string{"hi"}}
	if text, _, _ := generate(context.Background(), plain, "primary", nil, true); text != "hi" {
		t.Fatalf("plain = %q", text)
	}
}

// planningEnv is a reasoning model that thinks before each step.
type planningEnv struct{ scriptedEnv }

func (e *planningEnv) Generate(ctx context.Context, role string, messages []pluginapi.ChatMessage) (<-chan pluginapi.ChatChunk, error) {
	inner, err := e.scriptedEnv.Generate(ctx, role, messages)
	if err != nil {
		return nil, err
	}
	ch := make(chan pluginapi.ChatChunk, 8)
	ch <- pluginapi.ChatChunk{Reasoning: "My secret plan."}
	for c := range inner {
		ch <- c
	}
	close(ch)
	return ch, nil
}

// A tool step's thinking doesn't go back to the model with the step: on the
// quality set it helped no model and took at least twice as long (#1316).
func TestAStepsThinkingIsNotSentBack(t *testing.T) {
	env := &planningEnv{scriptedEnv{replies: []string{
		`{"tool_call":{"id":"internet.search","args":{"query":"Juneau weather"}}}`,
		"It is 48 F and cloudy in Juneau.",
	}}}
	events, err := New().Run(context.Background(), contracts.Task{Prompt: "weather"}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "internet.search", Policy: "ask"}},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	if len(env.seen) < 2 {
		t.Fatalf("asked %d times", len(env.seen))
	}
	for _, m := range env.seen[1] {
		if m.Reasoning != "" || strings.Contains(m.Content, "secret plan") {
			t.Fatalf("sent back %+v", m)
		}
	}
}
