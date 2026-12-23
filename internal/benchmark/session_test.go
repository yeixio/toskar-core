package benchmark

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// chatty answers a conversation, counting a token for every four letters of
// it, and remembers what it read before.
type chatty struct {
	mu     sync.Mutex
	asked  [][]pluginapi.ChatMessage
	failAt int
}

func (c *chatty) chat(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cached := 0
	if len(req.Messages) > 1 && len(c.asked) > 0 {
		cached = size(c.asked[len(c.asked)-1])
	}
	c.asked = append(c.asked, req.Messages)
	if c.failAt > 0 && len(c.asked) == c.failAt {
		return nil, errors.New("out of memory")
	}
	ch := make(chan pluginapi.ChatChunk)
	go func() {
		defer close(ch)
		ch <- pluginapi.ChatChunk{Reasoning: "hm"}
		for range 10 {
			time.Sleep(time.Millisecond)
			ch <- pluginapi.ChatChunk{Content: "word "}
		}
		ch <- pluginapi.ChatChunk{Done: true, Metrics: &pluginapi.GenerationMetrics{PromptTokens: size(req.Messages), CachedTokens: cached, CompletionTokens: 11}}
	}()
	return ch, nil
}

func size(m []pluginapi.ChatMessage) int {
	n := 0
	for _, x := range m {
		n += len(x.Content) / 4
	}
	return n
}

func sessionJob(t *testing.T, r *Runner, turns int) *contracts.BenchmarkJob {
	t.Helper()
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Session: &contracts.BenchmarkSession{Turns: turns}})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Fatalf("status %s (%s), %d samples, progress %+v", got.Status, got.Error, len(got.Samples), got.Progress)
	}
	return got
}

// A long chat is one conversation: every message carries the ones before it,
// with the model's own answers and without its thinking.
func TestSessionMeasuresEveryMessage(t *testing.T) {
	f, c := &fakeModel{}, &chatty{}
	r := f.runner()
	r.Chat = c.chat
	got := sessionJob(t, r, 0)
	if len(got.Turns) != defaultSessionTurns || len(c.asked) != 1+defaultSessionTurns || len(f.starts) != 1 || f.starts[0][1] != 1 || f.stops != 1 {
		t.Fatalf("%d turns, %d requests, starts %v, stops %d", len(got.Turns), len(c.asked), f.starts, f.stops)
	}
	for i, p := range got.Turns {
		if p.Turn != i+1 || p.Reason != "" || p.TokPerSec <= 0 || p.WaitMs < 0 || p.Fingerprint == "" {
			t.Errorf("turn %+v", p)
		}
		if i > 0 && (p.PromptTokens <= got.Turns[i-1].PromptTokens || p.CachedTokens != got.Turns[i-1].PromptTokens) {
			t.Errorf("turn %d has %d tokens, %d remembered, after %d", p.Turn, p.PromptTokens, p.CachedTokens, got.Turns[i-1].PromptTokens)
		}
	}
	last := c.asked[len(c.asked)-1]
	if len(last) != 2*defaultSessionTurns-1 || last[1].Role != "assistant" || !strings.HasPrefix(last[1].Content, "word") || strings.Contains(last[1].Content, "hm") {
		t.Fatalf("the last request has %d messages, the first answer %q", len(last), last[1].Content)
	}
	var said []string
	for i := 0; i < len(last); i += 2 {
		if slices.Contains(said, last[i].Content) || !strings.Contains(last[i].Content, "Shipment") {
			t.Errorf("message %d repeats an earlier one, or carries nothing: %q", i, last[i].Content)
		}
		said = append(said, last[i].Content)
	}
}

// A model with a short window has as long a chat as fits it, and one too
// short for any says so.
func TestSessionFitsTheModelsWindow(t *testing.T) {
	for _, tc := range []struct{ window, atLeast, atMost int }{{4096, 6, 23}, {2048, 1, 1}} {
		f, c := &fakeModel{}, &chatty{}
		r := f.runner()
		r.Chat = c.chat
		r.ModelWindow = func(context.Context, string) int { return tc.window }
		got := sessionJob(t, r, 24)
		if n := len(got.Turns); n < tc.atLeast || n > tc.atMost {
			t.Errorf("window %d: %d turns", tc.window, n)
		}
		if tc.window == 2048 {
			if got.Turns[0].Reason != contracts.BenchmarkPointWindow || len(f.starts) != 0 {
				t.Errorf("too short a window: %+v, starts %v", got.Turns, f.starts)
			}
			continue
		}
		if last := got.Turns[len(got.Turns)-1]; last.PromptTokens+sweepAnswer > tc.window || f.starts[0][0] != tc.window {
			t.Errorf("window %d: %+v, starts %v", tc.window, last, f.starts)
		}
	}
}

func TestSessionStopsWhereItFails(t *testing.T) {
	f, c := &fakeModel{}, &chatty{failAt: 4} // the warm-up, two messages, then this
	r := f.runner()
	r.Chat = c.chat
	got := sessionJob(t, r, 10)
	if len(got.Turns) != 3 || got.Turns[2].Reason != contracts.BenchmarkPointFailed || got.Turns[2].Error != "out of memory" || f.stops != 1 {
		t.Errorf("turns %+v, stops %d", got.Turns, f.stops)
	}
	f = &fakeModel{tooMany: 1}
	if got := sessionJob(t, f.runner(), 10); len(got.Turns) != 1 || got.Turns[0].Reason != contracts.BenchmarkPointLoad {
		t.Errorf("no room: %+v", got.Turns)
	}
}

// A chat of the person's goes first, and the long chat then starts again
// from its first message.
func TestSessionStartsAgainAfterAChat(t *testing.T) {
	f, c := &fakeModel{}, &chatty{}
	r := f.runner()
	var mu sync.Mutex
	turns, asked := 0, 0
	var chat chan struct{}
	r.Admit = func(context.Context, func(string)) (Turn, error) {
		mu.Lock()
		defer mu.Unlock()
		turns++
		chat = make(chan struct{})
		return Turn{Overtaken: chat}, nil
	}
	r.Chat = func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		mu.Lock()
		if asked++; asked == 5 {
			close(chat)
			mu.Unlock()
			<-ctx.Done()
			return nil, ctx.Err()
		}
		mu.Unlock()
		return c.chat(ctx, req)
	}
	got := sessionJob(t, r, 6)
	if turns != 2 || len(f.starts) != 2 || len(got.Turns) != 6 || f.stops != 1 {
		t.Fatalf("%d turns on the computer, starts %v, stops %d, %d messages", turns, f.starts, f.stops, len(got.Turns))
	}
	for i, p := range got.Turns {
		if p.Turn != i+1 || p.Reason != "" {
			t.Errorf("turn %+v", p)
		}
	}
}

func TestSessionOf(t *testing.T) {
	for _, bad := range []int{-1, 1, 101} {
		if _, err := NewRunner().Start(context.Background(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Session: &contracts.BenchmarkSession{Turns: bad}}); err == nil {
			t.Errorf("%d messages were accepted", bad)
		}
		if _, err := sessionOf(contracts.BenchmarkSession{Turns: bad}); err == nil {
			t.Errorf("%d messages were accepted", bad)
		}
	}
}
