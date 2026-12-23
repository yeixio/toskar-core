package benchmark

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// wrote is an answer whose first word came after wait, and then a token
// every gap.
func wrote(start time.Time, wait, gap time.Duration, tokens int) answer {
	a := answer{sent: start, prompt: 500, tokens: tokens}
	for i := range tokens {
		a.pieces = append(a.pieces, start.Add(wait+time.Duration(i)*gap))
	}
	return a
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > want*0.02 {
		t.Errorf("%s = %.2f, want about %.2f", what, got, want)
	}
}

func TestPointCountsOnlyFullTime(t *testing.T) {
	start := time.Now()
	// Two answers of 100 tokens at 50 a second each. The second starts a
	// second later, so they overlap for a second of the three.
	round := []answer{
		wrote(start, time.Second, 20*time.Millisecond, 100),
		wrote(start, 2*time.Second, 20*time.Millisecond, 100),
	}
	p := pointOf([][]answer{round, round}, 2)
	if p.Reason != "" {
		t.Fatalf("reason %q", p.Reason)
	}
	near(t, "together", p.TokPerSec, 100)
	near(t, "each", p.UserTokPerSec, 50)
	near(t, "read", p.PromptTokPerSec, 500)
	near(t, "wait", p.WaitMs, 1500)
	if p.Requests != 4 || p.MeasuredPromptTokens != 500 {
		t.Errorf("point %+v", p)
	}
}

func TestPointCountsPiecesOfSeveralTokens(t *testing.T) {
	a := wrote(time.Now(), time.Second, 20*time.Millisecond, 100)
	a.tokens = 200 // two tokens came with each piece
	p := pointOf([][]answer{{a}}, 1)
	near(t, "together", p.TokPerSec, 100)
	near(t, "each", p.UserTokPerSec, 100)
}

func TestPointSaysWhyItHasNoSpeed(t *testing.T) {
	start := time.Now()
	apart := []answer{wrote(start, 0, time.Millisecond, 10), wrote(start, time.Second, time.Millisecond, 10)}
	if p := pointOf([][]answer{apart}, 2); p.Reason != contracts.BenchmarkPointShort || p.TokPerSec != 0 {
		t.Errorf("apart: %+v", p)
	}
	failed := []answer{{err: errors.New("out of memory")}, apart[0]}
	if p := pointOf([][]answer{failed}, 2); p.Reason != contracts.BenchmarkPointFailed || p.Error != "out of memory" {
		t.Errorf("failed: %+v", p)
	}
}

func TestSweepOf(t *testing.T) {
	s, err := sweepOf(contracts.BenchmarkSweep{Concurrency: []int{4, 1, 4}})
	if err != nil || len(s.Concurrency) != 2 || s.Concurrency[0] != 1 || len(s.PromptTokens) != 3 {
		t.Errorf("sweep %+v, %v", s, err)
	}
	for _, bad := range []contracts.BenchmarkSweep{
		{Concurrency: []int{0}}, {Concurrency: []int{100}}, {PromptTokens: []int{5}}, {PromptTokens: []int{1 << 20}},
		{Concurrency: []int{1, 2, 3, 4, 5, 6, 7}},
	} {
		if _, err := sweepOf(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestFingerprintID(t *testing.T) {
	a := contracts.BenchmarkFingerprint{ModelID: "m", RuntimeVersion: "b1", Slots: 4}
	b := a
	b.ID = "old"
	if fingerprintID(a) != fingerprintID(b) {
		t.Error("the id itself changed the id")
	}
	b.RuntimeVersion = "b2"
	if fingerprintID(a) == fingerprintID(b) {
		t.Error("another build has the same id")
	}
}

// fakeModel takes slots requests at once, reads a prompt at once, and
// writes a token to each every millisecond.
type fakeModel struct {
	mu      sync.Mutex
	starts  [][2]int // window, slots
	stops   int
	texts   map[string]bool
	lengths []int
	slots   chan struct{}
	tooMany int // starts with this many slots or more fail
}

func (f *fakeModel) runner() *Runner {
	r := NewRunner()
	r.ModelPath = func(context.Context, string) (string, error) { return "/m.gguf", nil }
	r.StartSized = func(_ context.Context, id, _ string, window, slots int) (pluginapi.RunningModel, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.starts = append(f.starts, [2]int{window, slots})
		if f.tooMany > 0 && slots >= f.tooMany {
			return pluginapi.RunningModel{}, errors.New("not enough memory")
		}
		f.slots = make(chan struct{}, slots)
		return pluginapi.RunningModel{ID: "i", ModelID: id, Context: window, Slots: slots}, nil
	}
	r.StopModel = func(context.Context, string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.stops++
		return nil
	}
	r.MaxSlots = 4
	r.Fingerprint = func(_ context.Context, id string, m pluginapi.RunningModel) contracts.BenchmarkFingerprint {
		return contracts.BenchmarkFingerprint{ModelID: id, Window: m.Context, Slots: m.Slots}
	}
	r.Chat = func(_ context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		text := req.Messages[0].Content
		prompt := strings.Count(text, "Shipment") * 30
		f.mu.Lock()
		if f.texts == nil {
			f.texts = map[string]bool{}
		}
		if f.texts[text] {
			f.mu.Unlock()
			return nil, errors.New("the same prompt twice")
		}
		f.texts[text] = true
		f.lengths = append(f.lengths, prompt)
		slots := f.slots
		f.mu.Unlock()
		ch := make(chan pluginapi.ChatChunk)
		go func() {
			defer close(ch)
			slots <- struct{}{}
			defer func() { <-slots }()
			for range 40 {
				time.Sleep(time.Millisecond)
				ch <- pluginapi.ChatChunk{Content: "x"}
			}
			ch <- pluginapi.ChatChunk{Done: true, Metrics: &pluginapi.GenerationMetrics{
				PromptTokens: prompt, CompletionTokens: 40, PromptTokPerSec: 900, EvalTokPerSec: 800}}
		}()
		return ch, nil
	}
	return r
}

func finish(t *testing.T, r *Runner, req contracts.BenchmarkRequest) *contracts.BenchmarkJob {
	t.Helper()
	job, err := r.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		got, err := r.Get(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.CompletedAt != nil {
			return got
		}
	}
	t.Fatal("timeout")
	return nil
}

func TestSweepMeasuresEveryPoint(t *testing.T) {
	f := &fakeModel{}
	r := f.runner()
	learned := 0
	r.Measured = func(s contracts.BenchmarkSample) {
		if s.PromptTokPerSec == 900 && s.EvalTokPerSec == 800 {
			learned++
		}
	}
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 2, Sweep: &contracts.BenchmarkSweep{}})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || len(got.Points) != 12 {
		t.Fatalf("status %s (%s), %d samples, %d points", got.Status, got.Error, len(got.Samples), len(got.Points))
	}
	if got.Progress.CompletedSteps != got.Progress.TotalSteps || got.Progress.TotalSteps != 3*(1+4*2) {
		t.Errorf("progress %+v", got.Progress)
	}
	for _, p := range got.Points {
		if p.Reason != "" || p.TokPerSec <= 0 || p.UserTokPerSec <= 0 || p.WaitMs <= 0 || p.Requests != 2*p.Concurrency || p.Slots != 4 {
			t.Errorf("point %+v", p)
		}
		if math.Abs(float64(p.MeasuredPromptTokens-p.PromptTokens)) > 60 {
			t.Errorf("asked for %d tokens, measured %d", p.PromptTokens, p.MeasuredPromptTokens)
		}
		if f := got.Fingerprints[p.Fingerprint]; f.ID == "" || f.ID != p.Fingerprint || f.Slots != 4 {
			t.Errorf("fingerprint %q: %+v", p.Fingerprint, f)
		}
	}
	// Each length has its own window, so its own fingerprint, and the model
	// is stopped after each.
	if len(got.Fingerprints) != 3 || f.stops != 3 || len(f.starts) != 3 || f.starts[0][0] >= f.starts[1][0] {
		t.Errorf("fingerprints %d, stops %d, starts %v", len(got.Fingerprints), f.stops, f.starts)
	}
	if learned != 6 {
		t.Errorf("placement learned from %d requests, want the 6 that ran alone", learned)
	}
}

func TestSweepTakesFewerAtOnceWhenTheyDontFit(t *testing.T) {
	f := &fakeModel{tooMany: 2}
	got := finish(t, f.runner(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 1,
		Sweep: &contracts.BenchmarkSweep{Concurrency: []int{1, 4}, PromptTokens: []int{512}}})
	if len(f.starts) != 3 || len(got.Points) != 2 || got.Points[1].Slots != 1 || got.Points[1].Reason != "" {
		t.Errorf("starts %v, points %+v", f.starts, got.Points)
	}
}

func TestSweepSkipsWhatDoesNotFit(t *testing.T) {
	f := &fakeModel{tooMany: 1}
	r := f.runner()
	r.ModelWindow = func(context.Context, string) int { return 4096 }
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 1,
		Sweep: &contracts.BenchmarkSweep{Concurrency: []int{1, 2}, PromptTokens: []int{512, 4096}}})
	if got.Status != contracts.BenchmarkCompleted || len(got.Points) != 4 {
		t.Fatalf("status %s, points %+v", got.Status, got.Points)
	}
	if p := got.Points[0]; p.Reason != contracts.BenchmarkPointLoad || p.Error != "not enough memory" {
		t.Errorf("point %+v", p)
	}
	if p := got.Points[3]; p.Reason != contracts.BenchmarkPointWindow {
		t.Errorf("point %+v", p)
	}
	if got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Errorf("progress %+v", got.Progress)
	}
}

func TestSweepStopsTheModelWhenCancelled(t *testing.T) {
	f := &fakeModel{}
	r := f.runner()
	job, err := r.Start(context.Background(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 5, Sweep: &contracts.BenchmarkSweep{}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := r.Cancel(job.ID); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if got, _ := r.Get(job.ID); got.CompletedAt != nil {
			f.mu.Lock()
			defer f.mu.Unlock()
			if got.Status != contracts.BenchmarkCancelled || f.stops != 1 {
				t.Errorf("status %s, stops %d", got.Status, f.stops)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timeout")
}

// A chat that starts during a sweep goes first (#1707): what's being
// measured is dropped at once, and after the chat the sweep starts the model
// again and measures only what's left.
func TestSweepGoesOnAfterAChat(t *testing.T) {
	for name, at := range map[string]int{"warm-up": 1, "first round": 2, "third round": 4, "the last request": 7} {
		t.Run(name, func(t *testing.T) {
			f := &fakeModel{}
			r := f.runner()
			var mu sync.Mutex
			turns, released, stopsAtTurn := 0, 0, 0
			var chat chan struct{}
			r.Admit = func(context.Context, func(string)) (Turn, error) {
				mu.Lock()
				defer mu.Unlock()
				turns++
				chat = make(chan struct{})
				f.mu.Lock()
				stopsAtTurn = f.stops
				f.mu.Unlock()
				return Turn{Release: func() { mu.Lock(); released++; mu.Unlock() }, Overtaken: chat}, nil
			}
			fake, asked := r.Chat, 0
			r.Chat = func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
				mu.Lock()
				asked++
				if asked == at {
					// The chat has the model restarted, so the request never
					// ends by itself.
					close(chat)
					mu.Unlock()
					<-ctx.Done()
					return nil, ctx.Err()
				}
				mu.Unlock()
				return fake(ctx, req)
			}
			got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 2,
				Sweep: &contracts.BenchmarkSweep{Concurrency: []int{1, 2}, PromptTokens: []int{512}}})
			if got.Status != contracts.BenchmarkCompleted || len(got.Points) != 2 {
				t.Fatalf("status %s (%s), points %+v", got.Status, got.Error, got.Points)
			}
			for i, p := range got.Points {
				if p.Concurrency != i+1 || p.Reason != "" || p.Requests != 2*p.Concurrency {
					t.Errorf("point %+v", p)
				}
			}
			if got.Progress.CompletedSteps != got.Progress.TotalSteps {
				t.Errorf("progress %+v", got.Progress)
			}
			if turns != 2 || released != 2 || len(f.starts) != 2 {
				t.Errorf("%d turns, %d released, starts %v", turns, released, f.starts)
			}
			if stopsAtTurn != 0 {
				t.Error("the model was stopped while the chat may have been using it")
			}
		})
	}
}

// A start that fails because a chat took the memory isn't the model's fault.
func TestSweepStartsAgainWhenAChatTookTheMemory(t *testing.T) {
	f := &fakeModel{}
	r := f.runner()
	var chat chan struct{}
	r.Admit = func(context.Context, func(string)) (Turn, error) {
		chat = make(chan struct{})
		return Turn{Overtaken: chat}, nil
	}
	start, starts := r.StartSized, 0
	r.StartSized = func(ctx context.Context, id, path string, window, slots int) (pluginapi.RunningModel, error) {
		if starts++; starts == 1 {
			close(chat)
			return pluginapi.RunningModel{}, errors.New("not enough memory")
		}
		return start(ctx, id, path, window, slots)
	}
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 1,
		Sweep: &contracts.BenchmarkSweep{Concurrency: []int{4}, PromptTokens: []int{512}}})
	if starts != 2 || len(got.Points) != 1 || got.Points[0].Reason != "" || got.Points[0].Slots != 4 {
		t.Errorf("%d starts, points %+v", starts, got.Points)
	}
}

func TestSweepNeedsSizedStarts(t *testing.T) {
	r := NewRunner()
	if _, err := r.Start(context.Background(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Sweep: &contracts.BenchmarkSweep{}}); err == nil {
		t.Error("accepted")
	}
}
