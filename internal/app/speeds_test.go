package app

import (
	"context"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// What a benchmark measured still helps choose a computer after a restart
// (#1707), and is forgotten with the rest on a reset.
func TestBenchmarkSpeedsOutlastARestart(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	dir := t.TempDir()
	start := func() *App {
		a, err := New(Options{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := start()
	a.Benchmarks.Measured(contracts.BenchmarkSample{
		ModelID: "m1", PromptTokens: 4000, CompletionTokens: 128, PromptTokPerSec: 900, EvalTokPerSec: 60,
	})
	a.Benchmarks.Done(contracts.BenchmarkJob{})
	_ = a.Shutdown(context.Background())

	a = start()
	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
	node := a.Config.Get().NodeID
	if prefill, decode, ok := a.speeds.Rate(node, "m1"); !ok || prefill != 900 || decode != 60 {
		t.Fatalf("after a restart: %v %v %v", prefill, decode, ok)
	}
	a.speeds.Forget()
	a.saveSpeeds()
	a.loadSpeeds()
	if _, _, ok := a.speeds.Rate(node, "m1"); ok {
		t.Error("a forgotten speed came back")
	}
}
