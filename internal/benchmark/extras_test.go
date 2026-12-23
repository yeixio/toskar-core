package benchmark

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

const someTools = "\nAvailable tools:\n- files.read {\"path\":\"string\"} — Read a file."

func extrasJob(t *testing.T, r *Runner) *contracts.BenchmarkJob {
	t.Helper()
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 2, Extras: true})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Fatalf("status %s (%s), %d samples, progress %+v", got.Status, got.Error, len(got.Samples), got.Progress)
	}
	return got
}

// seeing makes the fake's models take pictures.
func seeing(r *Runner) {
	start := r.StartSized
	r.StartSized = func(ctx context.Context, id, path string, window, slots int) (pluginapi.RunningModel, error) {
		m, err := start(ctx, id, path, window, slots)
		m.Projector = "/m.mmproj.gguf"
		return m, err
	}
}

func TestExtrasMeasureEachKind(t *testing.T) {
	f, c := &fakeModel{}, &chatty{}
	r := f.runner()
	seeing(r)
	r.Chat = c.chat
	r.ToolsPrompt = func(context.Context, string) string { return someTools }
	shaped := 0
	r.Shape = func(_ context.Context, id string, req pluginapi.ChatRequest) pluginapi.ChatRequest {
		if id == "m" {
			shaped++
		}
		return req
	}
	got := extrasJob(t, r)
	// A warm-up, then two runs of two messages for each kind.
	if len(got.Extras) != 3 || len(c.asked) != 1+3*2*2 || shaped != 3*2*2 || len(f.starts) != 1 || f.stops != 1 {
		t.Fatalf("%d results, %d requests, %d shaped, starts %v, stops %d", len(got.Extras), len(c.asked), shaped, f.starts, f.stops)
	}
	for i, e := range got.Extras {
		if e.With != extraKinds[i] || e.Reason != "" || e.PromptTokens <= 0 || e.TokPerSec <= 0 || e.WaitMs < 0 || e.NextWaitMs < 0 || e.Fingerprint == "" {
			t.Errorf("result %+v", e)
		}
	}
	systems, pictures := map[string]int{}, map[string]int{}
	for i, messages := range c.asked[1:] {
		kind, next := extraKinds[i/4], i%2 == 1
		if (len(messages) == 4) != next || messages[0].Role != "system" {
			t.Fatalf("request %d has %d messages", i, len(messages))
		}
		if strings.Contains(messages[0].Content, someTools) != (kind == contracts.BenchmarkExtraTools) {
			t.Errorf("request %d, %s: %q", i, kind, messages[0].Content)
		}
		if (len(messages[1].Images) == 1) != (kind == contracts.BenchmarkExtraPicture) {
			t.Errorf("request %d, %s, has %d pictures", i, kind, len(messages[1].Images))
		}
		systems[messages[0].Content]++
		for _, p := range messages[1].Images {
			pictures[p]++
		}
	}
	// Every chat is new, and its two messages share what was read.
	if len(systems) != 6 || len(pictures) != 2 {
		t.Errorf("%d chats, %d pictures", len(systems), len(pictures))
	}
}

func TestExtrasSayWhatTheModelCannotDo(t *testing.T) {
	f, c := &fakeModel{}, &chatty{}
	r := f.runner()
	r.Chat = c.chat
	got := extrasJob(t, r)
	if len(got.Extras) != 3 || got.Extras[0].Reason != "" || got.Extras[1].Reason != contracts.BenchmarkPointNoTools || got.Extras[2].Reason != contracts.BenchmarkPointNoPictures {
		t.Errorf("%+v", got.Extras)
	}
	// Tools too long for a small window are said, and the rest is measured.
	r.ToolsPrompt = func(context.Context, string) string { return strings.Repeat("tool ", 4000) }
	r.ModelWindow = func(context.Context, string) int { return 4096 }
	got = extrasJob(t, r)
	if got.Extras[0].Reason != "" || got.Extras[1].Reason != contracts.BenchmarkPointWindow {
		t.Errorf("%+v", got.Extras)
	}
	c.failAt = len(c.asked) + 3 // the plain question's next message
	if got = extrasJob(t, r); got.Extras[0].Reason != contracts.BenchmarkPointFailed || got.Extras[0].Error != "out of memory" {
		t.Errorf("%+v", got.Extras[0])
	}
	if got := extrasJob(t, (&fakeModel{tooMany: 1}).runner()); len(got.Extras) != 1 || got.Extras[0].Reason != contracts.BenchmarkPointLoad || got.Extras[0].With != "" {
		t.Errorf("%+v", got.Extras)
	}
}
