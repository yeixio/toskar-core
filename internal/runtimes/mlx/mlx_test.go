package mlx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/leakcheck"
	"github.com/yeixio/toskar-core/internal/mlxmodel/mlxtest"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/runtimes/llamacpp"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// fakeEnv makes the test binary act as Python running serve.py: "ok"
// serves, "broken" fails to load, and "dies" ends when asked to on /die.
const fakeEnv = "TOSKAR_FAKE_MLX"

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeEnv); mode != "" {
		runFake(mode)
		return
	}
	leakcheck.Main(m)
}

func runFake(mode string) {
	args := os.Args[len(os.Args)-4:] // model, port, window, slots
	if mode == "broken" {
		_, _ = os.Stderr.WriteString("Traceback:\nValueError: Missing 3 parameters\n")
		os.Exit(1)
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/die", func(http.ResponseWriter, *http.Request) { os.Exit(3) })
	_ = http.ListenAndServe("127.0.0.1:"+args[1], mux)
}

func newFake(t *testing.T, mode string) (*Runtime, string) {
	t.Helper()
	t.Setenv(fakeEnv, mode)
	r := New(t.TempDir())
	r.python = os.Args[0]
	dir := filepath.Join(t.TempDir(), "Qwen3-8B-4bit")
	mlxtest.Model(t, dir)
	t.Cleanup(func() {
		for _, m := range r.running() {
			_ = r.StopModel(context.Background(), m.ID)
		}
	})
	return r, dir
}

func TestStartAndStop(t *testing.T) {
	r, dir := newFake(t, "ok")
	ctx := context.Background()
	cfg := pluginapi.ModelStartConfig{ModelID: "qwen", ModelPath: dir, Context: 16384}
	m, err := r.StartModel(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if m.RuntimeID != ID || m.Context != 16384 || m.Slots != 1 || m.Acceleration.Backend != "metal" || m.Acceleration.LayersOffloaded != 36 {
		t.Fatalf("started %+v", m)
	}
	// The same model as asked for is reused; another window starts it again.
	if again, err := r.StartModel(ctx, cfg); err != nil || again.ID != m.ID {
		t.Fatalf("again: %+v, %v", again, err)
	}
	cfg.Context, cfg.Slots = 32768, 2
	bigger, err := r.StartModel(ctx, cfg)
	if err != nil || bigger.ID == m.ID || bigger.Slots != 2 {
		t.Fatalf("bigger: %+v, %v", bigger, err)
	}
	running, err := r.ListRunning(ctx)
	if err != nil || len(running) != 1 || running[0].ID != bigger.ID {
		t.Fatalf("running %+v, %v", running, err)
	}
	if err := r.StopModel(ctx, bigger.ID); err != nil {
		t.Fatal(err)
	}
	if running, _ := r.ListRunning(ctx); len(running) != 0 {
		t.Fatalf("still running %+v", running)
	}
	if err := r.StopModel(ctx, bigger.ID); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("stopped twice: %v", err)
	}
}

func TestLoadFailure(t *testing.T) {
	r, dir := newFake(t, "broken")
	_, err := r.StartModel(context.Background(), pluginapi.ModelStartConfig{ModelID: "qwen", ModelPath: dir})
	if !errors.Is(err, pluginapi.ErrLoadFailed) || !strings.Contains(err.Error(), "Missing 3 parameters") {
		t.Fatalf("err = %v", err)
	}
	if running, _ := r.ListRunning(context.Background()); len(running) != 0 {
		t.Fatalf("running %+v", running)
	}
}

func TestExitIsReported(t *testing.T) {
	r, dir := newFake(t, "dies")
	gone := make(chan int, 1)
	r.OnProcessExit(func(_, modelID string, code int, _ string) {
		if modelID == "qwen" {
			gone <- code
		}
	})
	m, err := r.StartModel(context.Background(), pluginapi.ModelStartConfig{ModelID: "qwen", ModelPath: dir})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	if resp, err := client.Get(m.Endpoint + "/die"); err == nil {
		resp.Body.Close()
	}
	select {
	case code := <-gone:
		if code != 3 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the exit wasn't reported")
	}
}

func TestRefusals(t *testing.T) {
	r, dir := newFake(t, "ok")
	other := filepath.Join(t.TempDir(), "New-4bit")
	mlxtest.Write(t, other, map[string]string{"config.json": `{"model_type":"from_next_year"}`, "model.safetensors": string(mlxtest.Weights("mlx", 9))})
	for name, cfg := range map[string]pluginapi.ModelStartConfig{
		"embedding":        {ModelPath: dir, Mode: pluginapi.ModeEmbedding},
		"adapter":          {ModelPath: dir, Adapters: []pluginapi.Adapter{{ID: "a"}}},
		"new architecture": {ModelPath: other},
		"no model":         {ModelPath: filepath.Join(dir, "gone")},
	} {
		if m, err := r.StartModel(context.Background(), cfg); err == nil {
			t.Errorf("%s started: %+v", name, m)
		}
	}
}

// Local sends a model to the runtime of its format, and sees them all.
func TestLocalPicksTheRuntime(t *testing.T) {
	r, dir := newFake(t, "ok")
	reg := runtimes.NewRegistry()
	reg.Register(llamacpp.New(t.TempDir(), t.TempDir()))
	reg.Register(r)
	m := runtimes.NewManager(reg, nil, nil, nil)
	if rt, err := m.RuntimeFor(dir); err != nil || rt.ID() != ID {
		t.Fatalf("folder: %v, %v", rt, err)
	}
	if rt, err := m.RuntimeFor(filepath.Join(dir, "x.gguf")); err != nil || rt.ID() != "llamacpp" {
		t.Fatalf("file: %v, %v", rt, err)
	}
	ctx := context.Background()
	started, err := r.StartModel(ctx, pluginapi.ModelStartConfig{ModelID: "qwen", ModelPath: dir})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := m.ListRunning(ctx, runtimes.Local); err != nil || len(list) != 1 || list[0].ID != started.ID {
		t.Fatalf("running %+v, %v", list, err)
	}
	if err := m.StopModel(ctx, runtimes.Local, started.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.StopModel(ctx, runtimes.Local, started.ID); err == nil {
		t.Fatal("stopped twice")
	}
}

// TestServe runs serve.py with a real mlx-lm, on any computer it installs
// on: TOSKAR_TEST_MLX_PYTHON is its Python, and TOSKAR_TEST_MLX_MODEL a
// model's folder with a window of at least 1,024 tokens.
func TestServe(t *testing.T) {
	python, model := os.Getenv("TOSKAR_TEST_MLX_PYTHON"), os.Getenv("TOSKAR_TEST_MLX_MODEL")
	if python == "" || model == "" {
		t.Skip("set TOSKAR_TEST_MLX_PYTHON and TOSKAR_TEST_MLX_MODEL to run")
	}
	r := New(t.TempDir())
	r.python = python
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	m, err := r.StartModel(ctx, pluginapi.ModelStartConfig{ModelID: "m", ModelPath: model, Context: 1024, Slots: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.StopModel(ctx, m.ID) }()
	defer http.DefaultClient.CloseIdleConnections()

	if n, err := llamacpp.Window(ctx, m.Endpoint); err != nil || n != 1024 {
		t.Errorf("window %d, %v", n, err)
	}
	if n, err := llamacpp.Tokenize(ctx, m.Endpoint, "hello world"); err != nil || n < 1 {
		t.Errorf("tokens %d, %v", n, err)
	}
	chat := func(text string) (chunks int, last pluginapi.ChatChunk) {
		ch, err := llamacpp.NewClient().Chat(ctx, pluginapi.ChatRequest{
			ModelEndpoint: m.Endpoint, Stream: true, MaxTokens: 8, NoThinking: true,
			Messages: []pluginapi.ChatMessage{{Role: "user", Content: text}},
		})
		if err != nil {
			return 0, pluginapi.ChatChunk{Error: err.Error()}
		}
		for c := range ch {
			chunks++
			last = c
		}
		return chunks, last
	}
	if n, last := chat("hello"); n < 2 || last.Error != "" || last.Metrics == nil || last.Metrics.PromptTokens < 5 || last.Metrics.CompletionTokens == 0 || last.Metrics.PromptMs <= 0 {
		t.Errorf("chat: %d chunks, %+v, %+v", n, last, last.Metrics)
	}
	if _, last := chat(strings.Repeat("hello world ", 2000)); !strings.Contains(last.Error, "window of 1024") {
		t.Errorf("too long: %+v", last)
	}

	// An answer held to a schema is JSON of that shape, whatever the model
	// would write (#1709), and several at once keep to their own.
	var held sync.WaitGroup
	for range 3 {
		held.Go(func() {
			ch, err := llamacpp.NewClient().Chat(ctx, pluginapi.ChatRequest{
				ModelEndpoint: m.Endpoint, Stream: true, MaxTokens: 700, NoThinking: true,
				Messages:       []pluginapi.ChatMessage{{Role: "user", Content: "hello"}},
				ResponseSchema: json.RawMessage(`{"type":"object","properties":{"city":{"enum":["Juneau","Oslo"]},"days":{"type":"integer","minimum":1,"maximum":9}},"required":["city","days"],"additionalProperties":false}`),
			})
			if err != nil {
				t.Error(err)
				return
			}
			var text strings.Builder
			for c := range ch {
				text.WriteString(c.Content)
				if c.Error != "" {
					t.Error(c.Error)
				}
			}
			var got struct {
				City string `json:"city"`
				Days int    `json:"days"`
			}
			if err := json.Unmarshal([]byte(text.String()), &got); err != nil || (got.City != "Juneau" && got.City != "Oslo") || got.Days < 1 {
				t.Errorf("held to a schema: %q, %v", text.String(), err)
			}
		})
	}
	held.Wait()

	// A web page can't use it, and a request can't name another model.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.Endpoint+"/v1/models", nil)
	req.Header.Set("Origin", "https://example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("a web page got %d", resp.StatusCode)
	}
	body := `{"model":"someone/else","max_tokens":2,"messages":[{"role":"user","content":"hi"}]}`
	resp, err = http.Post(m.Endpoint+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Choices []any `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK || len(out.Choices) != 1 {
		t.Errorf("naming another model: %d, %v", resp.StatusCode, err)
	}
}
