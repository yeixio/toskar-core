package benchmark

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// guesser writes 50 tokens a second, and 80 while it guesses ahead.
type guesser struct {
	mu     sync.Mutex
	with   string // what it guesses with, if it does
	starts []bool
	stops  int
	asked  []string // prompts of the current start
	reused bool
	tokens int
	onAsk  func(ctx context.Context, n int) error
	n      int
}

func (g *guesser) runner() *Runner {
	r := NewRunner()
	r.ModelPath = func(context.Context, string) (string, error) { return "/m.gguf", nil }
	guessing := false
	r.StartGuessing = func(_ context.Context, id, _ string, window int, guess bool) (pluginapi.RunningModel, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.starts, g.asked = append(g.starts, guess), nil
		m := pluginapi.RunningModel{ID: "i", ModelID: id, Context: window, Slots: 1}
		if guess {
			m.Guesses = g.with
		}
		guessing = m.Guesses != ""
		return m, nil
	}
	r.StopModel = func(context.Context, string) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.stops++
		return nil
	}
	r.Fingerprint = func(_ context.Context, id string, m pluginapi.RunningModel) contracts.BenchmarkFingerprint {
		return contracts.BenchmarkFingerprint{ModelID: id, Speculation: m.Guesses}
	}
	r.Chat = func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		g.mu.Lock()
		g.n++
		n := g.n
		g.reused = g.reused || slices.Contains(g.asked, req.Messages[0].Content)
		g.asked = append(g.asked, req.Messages[0].Content)
		m := &pluginapi.GenerationMetrics{CompletionTokens: g.tokens, EvalTokPerSec: 50}
		if guessing {
			m.EvalTokPerSec, m.DraftTokens, m.DraftAccepted = 80, 40, 30
		}
		g.mu.Unlock()
		if g.onAsk != nil {
			if err := g.onAsk(ctx, n); err != nil {
				return nil, err
			}
		}
		ch := make(chan pluginapi.ChatChunk, 2)
		ch <- pluginapi.ChatChunk{Content: "Dear"}
		ch <- pluginapi.ChatChunk{Done: true, Metrics: m}
		close(ch)
		return ch, nil
	}
	return r
}

func guessingJob(t *testing.T, r *Runner, runs int) *contracts.BenchmarkJob {
	t.Helper()
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: runs, Guessing: true})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Fatalf("status %s (%s), %d samples, progress %+v", got.Status, got.Error, len(got.Samples), got.Progress)
	}
	return got
}

func TestGuessingMeasuresOnAndOff(t *testing.T) {
	g := &guesser{with: pluginapi.GuessDraft, tokens: 200}
	got := guessingJob(t, g.runner(), 5) // no more than there are texts
	if !slices.Equal(g.starts, []bool{true, false}) || g.stops != 2 || g.n != 2*(1+3*3) || g.reused {
		t.Fatalf("starts %v, stops %d, %d requests, a text reused %v", g.starts, g.stops, g.n, g.reused)
	}
	if len(got.Guesses) != 6 || len(got.Fingerprints) != 2 {
		t.Fatalf("%d results, %d setups", len(got.Guesses), len(got.Fingerprints))
	}
	for i, p := range got.Guesses {
		want := contracts.BenchmarkGuess{ModelID: "m", Fingerprint: p.Fingerprint, Task: guessingTasks[i%3].id, TokPerSec: 50}
		if i < 3 {
			want.Guessing, want.With, want.TokPerSec, want.DraftTokens, want.DraftAccepted = true, "draft", 80, 120, 90
		}
		if p != want || p.Fingerprint == "" {
			t.Errorf("result %d is %+v", i, p)
		}
	}
}

// Each run has a text of its own, and room for all of it twice.
func TestGuessingTexts(t *testing.T) {
	var all []string
	for _, task := range guessingTasks {
		for _, p := range task.prompts {
			if slices.Contains(all, p) || strings.TrimSpace(p) == "" {
				t.Errorf("%s has a text twice, or an empty one", task.id)
			}
			// At most a token for every two letters.
			if len(p)/2+guessingAnswer > guessingWindow {
				t.Errorf("%s: %d letters are too many", task.id, len(p))
			}
			all = append(all, p)
		}
	}
}

func TestGuessingSaysWhyThereIsNothingToCompare(t *testing.T) {
	one := func(r *Runner, reason string) {
		t.Helper()
		got := guessingJob(t, r, 1)
		if len(got.Guesses) != 1 || got.Guesses[0].Reason != reason || !got.Guesses[0].Guessing {
			t.Errorf("want %s: %+v", reason, got.Guesses)
		}
	}
	g := &guesser{tokens: 200}
	one(g.runner(), contracts.BenchmarkPointNoGuessing)
	if len(g.starts) != 1 || g.stops != 1 || g.n != 0 {
		t.Errorf("starts %v, stops %d, %d requests", g.starts, g.stops, g.n)
	}
	r := (&guesser{with: "chat", tokens: 200}).runner()
	r.ModelWindow = func(context.Context, string) int { return 1024 }
	one(r, contracts.BenchmarkPointWindow)

	r = (&guesser{with: "chat", tokens: 200}).runner()
	r.StartGuessing = func(context.Context, string, string, int, bool) (pluginapi.RunningModel, error) {
		return pluginapi.RunningModel{}, errors.New("not enough memory")
	}
	if got := guessingJob(t, r, 1); len(got.Guesses) != 2 || got.Guesses[1].Reason != contracts.BenchmarkPointLoad || got.Guesses[1].Error != "not enough memory" {
		t.Errorf("no room: %+v", got.Guesses)
	}
	if got := guessingJob(t, (&guesser{with: "chat", tokens: 3}).runner(), 1); got.Guesses[0].Reason != contracts.BenchmarkPointShort {
		t.Errorf("short answers: %+v", got.Guesses[0])
	}
	g = &guesser{with: "chat", tokens: 200, onAsk: func(_ context.Context, n int) error {
		if n == 2 {
			return errors.New("out of memory")
		}
		return nil
	}}
	if got := guessingJob(t, g.runner(), 1); len(got.Guesses) != 6 || got.Guesses[0].Error != "out of memory" || got.Guesses[1].Reason != "" {
		t.Errorf("one failed: %+v", got.Guesses)
	}
	if _, err := NewRunner().Start(context.Background(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Guessing: true}); err == nil {
		t.Error("a runner that can't was started")
	}
}

// A chat of the person's goes first. Only the way it interrupted is measured
// again.
func TestGuessingStartsAWayAgainAfterAChat(t *testing.T) {
	var mu sync.Mutex
	var chat chan struct{}
	turns := 0
	g := &guesser{with: "chat", tokens: 200}
	g.onAsk = func(ctx context.Context, n int) error {
		if n != 7 { // the second request with guessing off, after its warm-up and one task
			return nil
		}
		mu.Lock()
		close(chat)
		mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	r := g.runner()
	r.Admit = func(context.Context, func(string)) (Turn, error) {
		mu.Lock()
		defer mu.Unlock()
		turns++
		chat = make(chan struct{})
		return Turn{Overtaken: chat}, nil
	}
	got := guessingJob(t, r, 1)
	if turns != 2 || !slices.Equal(g.starts, []bool{true, false, false}) || g.stops != 2 || len(got.Guesses) != 6 {
		t.Fatalf("%d turns on the computer, starts %v, stops %d, %+v", turns, g.starts, g.stops, got.Guesses)
	}
}
