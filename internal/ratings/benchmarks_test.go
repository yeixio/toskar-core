package ratings

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// benchService is a ratings service that takes benchmarks, or, when old,
// one from before they were shared.
type benchService struct {
	old     bool
	bodies  []string
	deletes []string
}

func (f *benchService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case f.old:
		http.NotFound(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/benchmarks":
		b, _ := io.ReadAll(r.Body)
		f.bodies = append(f.bodies, string(b))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"key":"b1","created":true}`))
	case r.Method == http.MethodDelete:
		f.deletes = append(f.deletes, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

const benchModel = "qwen2.5-coder-7b-q4"

func finishedJob() contracts.BenchmarkJob {
	return contracts.BenchmarkJob{
		ID: "job", Status: contracts.BenchmarkCompleted,
		Request: contracts.BenchmarkRequest{ModelIDs: []string{benchModel, "local-file"}},
		Fingerprints: map[string]contracts.BenchmarkFingerprint{
			"usual": {ID: "usual", ModelID: benchModel, ModelSHA256: strings.Repeat("ab", 32), Runtime: "llama.cpp", RuntimeVersion: "b9946", Backend: "metal",
				Devices: []string{"Mike's Mac"}, LayersOffloaded: 29, LayersTotal: 29, Window: 16384, Processor: "Apple M4 Max", Adapters: []string{"my-secret-adapter"}},
			"split": {ID: "split", ModelID: benchModel, Runtime: "llama.cpp", Backend: "metal", LayersOffloaded: 7, LayersTotal: 29, Speculation: "off"},
		},
		Samples: []contracts.BenchmarkSample{
			{ModelID: benchModel, WorkloadID: "coding", PromptID: "coding-fn", Warmup: true, EvalTokPerSec: 1, Fingerprint: "usual"},
			{ModelID: benchModel, WorkloadID: "coding", PromptID: "coding-fn", EvalTokPerSec: 40, PromptTokPerSec: 400, TTFTMs: 200, MemoryBytes: 5 << 30, PromptTokens: 90, Fingerprint: "usual"},
			{ModelID: benchModel, WorkloadID: "coding", PromptID: "coding-bug", EvalTokPerSec: 50, PromptTokPerSec: 600, TTFTMs: 300, PromptTokens: 90, Fingerprint: "usual"},
			{ModelID: benchModel, WorkloadID: "coding", PromptID: "coding-bug", Error: "ran /Users/mike/secret.gguf", PromptTokens: 90, Fingerprint: "usual"},
			{ModelID: benchModel, WorkloadID: "My own plan", EvalTokPerSec: 50, Fingerprint: "usual"},
			{ModelID: benchModel, WorkloadID: "chat", EvalTokPerSec: 50, Fingerprint: "nobody knows"},
		},
		Points: []contracts.BenchmarkPoint{
			{ModelID: benchModel, Fingerprint: "usual", PromptTokens: 16384, Concurrency: 1, TokPerSec: 30, PromptTokPerSec: 700, WaitMs: 20000, MemoryBytes: 6 << 30},
			{ModelID: benchModel, Fingerprint: "usual", PromptTokens: 16384, Concurrency: 4, TokPerSec: 90},
		},
		Offloads: []contracts.BenchmarkOffload{{ModelID: benchModel, Fingerprint: "split", Layers: 7, TokPerSec: 5}},
	}
}

func TestShareBenchmark(t *testing.T) {
	fake := &benchService{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, _, records := newService(t, srv)
	ctx := context.Background()
	job := finishedJob()

	list, err := s.BenchmarkShares(ctx, job)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	// Looking sends nothing.
	if len(fake.bodies) != 0 || len(*records) != 0 {
		t.Fatalf("a preview left this computer: %v %v", fake.bodies, *records)
	}
	if !list[0].Shareable || list[1].Shareable || list[1].Reason == "" {
		t.Fatalf("shares: %+v", list)
	}
	want := []BenchmarkResult{
		{Workload: "coding", PromptBand: "0-8k", WindowBand: "8-32k", Speculation: "chat", Offload: "all", TokensPerSecond: 45, PromptTokensPerSecond: 500, TTFTMillis: 250, MemoryMB: 5120, Runs: 2, Failures: 1},
		{Workload: "long_prompt", PromptBand: "8-32k", WindowBand: "8-32k", Speculation: "chat", Offload: "all", TokensPerSecond: 30, PromptTokensPerSecond: 700, TTFTMillis: 20000, MemoryMB: 6144, Runs: 1},
	}
	if got := list[0].Sends.Results; !sameJSON(got, want) {
		t.Fatalf("results: %+v", got)
	}

	list, err = s.ShareBenchmark(ctx, job, nil)
	if err != nil || list[0].SharedAt == nil || list[1].SharedAt != nil {
		t.Fatalf("share: %v %+v", err, list)
	}
	if len(fake.bodies) != 1 || len(*records) != 1 || !strings.Contains((*records)[0], "Shared a benchmark of qwen2.5-coder-7b-instruct Q4_K_M") {
		t.Fatalf("sent %v, recorded %v", fake.bodies, *records)
	}
	// Exactly what was shown, and nothing that says who or what was asked.
	var sent map[string]any
	if err := json.Unmarshal([]byte(fake.bodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	for k := range sent {
		if !strings.Contains(" schema_version client_id model runtime hardware file_sha256 results app_version ", " "+k+" ") {
			t.Errorf("it sent %s", k)
		}
	}
	for _, no := range []string{"Mike", "secret", "own plan", "coding-fn", "M4 Max", "/Users"} {
		if strings.Contains(fake.bodies[0], no) {
			t.Errorf("%q left this computer: %s", no, fake.bodies[0])
		}
	}
	if !strings.Contains(fake.bodies[0], `"runtime":{"type":"llamacpp","backend":"metal","version":"b9946"}`) {
		t.Errorf("runtime: %s", fake.bodies[0])
	}

	// The same results aren't sent twice, and taking them back removes them.
	if _, err := s.ShareBenchmark(ctx, job, nil); err != nil || len(fake.bodies) != 1 {
		t.Fatalf("sent again: %v %d", err, len(fake.bodies))
	}
	if mine, err := s.SharedBenchmarks(ctx); err != nil || len(mine) != 1 || mine[0].ModelID != benchModel {
		t.Fatalf("shared: %v %+v", err, mine)
	}
	if err := s.WithdrawBenchmarks(ctx, benchModel); err != nil || len(fake.deletes) != 1 || fake.deletes[0] != "/v1/benchmarks/b1" {
		t.Fatalf("withdraw: %v %v", err, fake.deletes)
	}
	if err := s.WithdrawBenchmarks(ctx, benchModel); !errors.Is(err, ErrBenchmarkNotShared) {
		t.Fatalf("withdraw again: %v", err)
	}
	if list, _ := s.BenchmarkShares(ctx, job); list[0].SharedAt != nil {
		t.Fatal("a benchmark taken back still says shared")
	}
}

func TestShareBenchmarkRefusals(t *testing.T) {
	fake := &benchService{old: true}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, _, _ := newService(t, srv)
	ctx := context.Background()

	if _, err := s.ShareBenchmark(ctx, finishedJob(), nil); !errors.Is(err, ErrBenchmarkUnsupported) {
		t.Errorf("an older service: %v", err)
	}
	if mine, _ := s.SharedBenchmarks(ctx); len(mine) != 0 {
		t.Errorf("listed as shared: %+v", mine)
	}
	if _, err := s.ShareBenchmark(ctx, finishedJob(), []string{"local-file"}); !errors.Is(err, ErrBenchmarkNotShareable) {
		t.Errorf("a file from elsewhere: %v", err)
	}
	running := finishedJob()
	running.Status = contracts.BenchmarkRunning
	if _, err := s.BenchmarkShares(ctx, running); !errors.Is(err, ErrBenchmarkNotDone) {
		t.Errorf("a running one: %v", err)
	}
	srv.Close()
	var se *BenchmarkShareError
	if _, err := s.ShareBenchmark(ctx, finishedJob(), nil); !errors.As(err, &se) {
		t.Errorf("no connection: %v", err)
	}
}

// Every benchmark is shared only once the person chose that.
func TestBenchmarkDone(t *testing.T) {
	fake := &benchService{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, settings, _ := newService(t, srv)
	ctx := context.Background()
	if err := s.BenchmarkDone(ctx, finishedJob()); err != nil || len(fake.bodies) != 0 {
		t.Fatalf("shared without being asked: %v %v", err, fake.bodies)
	}
	if err := settings.SetBool(ctx, SettingShareBenchmarks, true); err != nil {
		t.Fatal(err)
	}
	if err := s.BenchmarkDone(ctx, finishedJob()); err != nil || len(fake.bodies) != 1 {
		t.Fatalf("not shared: %v %v", err, fake.bodies)
	}
}
