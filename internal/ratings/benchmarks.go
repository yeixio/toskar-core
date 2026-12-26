package ratings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// SettingShareBenchmarks shares every benchmark once it's done (#964). Off
// by default; one benchmark can be shared on its own without it.
const SettingShareBenchmarks = "share_benchmarks"

// maxBenchmarkResults is the most the ratings service takes at once.
const maxBenchmarkResults = 32

// How a model guessed ahead, as the ratings service names it.
const (
	speculationNone = "none"
	speculationChat = "chat"
)

var (
	benchmarkBackends = []string{"metal", "cuda", "rocm", "vulkan", "sycl", "cpu"}
	benchmarkSum      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	// benchmarkWorkloads are the built-in workloads by the service's names.
	// Any other is left out, so a name someone made up never leaves.
	benchmarkWorkloads = map[string]string{
		"coding": "coding", "writing": "writing", "chat": "chat", "reasoning": "reasoning",
		"summarization": "summarization", "quick": "quick", "long_prompt": "long_prompt",
	}
)

// BenchmarkSends is exactly what sharing one model's benchmark sends,
// besides a random rating ID: numbers and fixed words.
type BenchmarkSends struct {
	Destination string `json:"destination"`
	// Model says the format, quantization, runtime, and backend too.
	Model          Identity          `json:"model"`
	RuntimeVersion string            `json:"runtime_version,omitempty"`
	Hardware       Hardware          `json:"hardware"`
	FileSHA256     string            `json:"file_sha256,omitempty"`
	AppVersion     string            `json:"app_version,omitempty"`
	Results        []BenchmarkResult `json:"results"`
}

// BenchmarkResult is the speed at one kind of question.
type BenchmarkResult struct {
	Workload string `json:"workload"`
	// PromptBand is how much the model read, and WindowBand its window, as
	// 0-8k, 8-32k, 32-128k, or 128k+.
	PromptBand string `json:"prompt_band"`
	WindowBand string `json:"window_band,omitempty"`
	// Speculation is how it guessed ahead: none, draft, mtp, or chat.
	Speculation string `json:"speculation"`
	// Offload is how much of it was on the graphics card: all, some, none.
	Offload               string  `json:"offload"`
	TokensPerSecond       float64 `json:"tokens_per_second"`
	PromptTokensPerSecond float64 `json:"prompt_tokens_per_second,omitempty"`
	TTFTMillis            int     `json:"ttft_ms,omitempty"`
	// MemoryMB is the most memory the model took, in MiB.
	MemoryMB int `json:"memory_mb,omitempty"`
	Runs     int `json:"runs"`
	Failures int `json:"failures,omitempty"`
}

// BenchmarkShare is what sharing a benchmark would send for one of its
// models, and whether that was done.
type BenchmarkShare struct {
	ModelID   string `json:"model_id"`
	ModelName string `json:"model_name"`
	// Shareable is false when its speeds can't be compared with others';
	// Reason says why.
	Shareable bool            `json:"shareable"`
	Reason    string          `json:"reason,omitempty"`
	Sends     *BenchmarkSends `json:"sends,omitempty"`
	// SharedAt is when exactly these results were shared.
	SharedAt *time.Time `json:"shared_at,omitempty"`
}

// SharedBenchmark is one the community has from this computer.
type SharedBenchmark struct {
	ModelID   string         `json:"model_id"`
	ModelName string         `json:"model_name"`
	Sent      BenchmarkSends `json:"sent"`
	SharedAt  time.Time      `json:"shared_at"`
}

// Errors of sharing benchmarks.
var (
	ErrBenchmarkNotDone      = errors.New("the benchmark isn't done, so there is nothing to share yet")
	ErrBenchmarkNotShareable = errors.New("nothing in this benchmark can be compared with others' results")
	ErrBenchmarkUnsupported  = errors.New("the ratings service doesn't take benchmarks yet")
	ErrBenchmarkNotShared    = errors.New("no benchmark of that model is shared")
)

// BenchmarkShareError is the ratings service not taking, or not taking back,
// a benchmark.
type BenchmarkShareError struct{ Err error }

func (e *BenchmarkShareError) Error() string {
	return "the ratings service could not be reached: " + e.Err.Error()
}
func (e *BenchmarkShareError) Unwrap() error { return e.Err }

// speculationOf is a fingerprint's guessing by the service's name, or false
// for one it doesn't know.
func speculationOf(f contracts.BenchmarkFingerprint) (string, bool) {
	switch f.Speculation {
	case "off":
		return speculationNone, true
	case "":
		return speculationChat, true
	case "draft", "mtp":
		return f.Speculation, true
	}
	return "", false
}

// offloadOf is how much of the model was on the graphics card, or false when
// the runtime didn't say.
func offloadOf(f contracts.BenchmarkFingerprint) (string, bool) {
	switch {
	case f.Backend == "cpu":
		return "none", true
	case f.LayersTotal == 0:
		return "", false
	case f.LayersOffloaded == 0:
		return "none", true
	case f.LayersOffloaded >= f.LayersTotal:
		return "all", true
	}
	return "some", true
}

// benchmarkResults are a model's speeds in a job, one per way it was run,
// and the setup they share. Only what others' computers can be compared on is
// kept: one request at a time, on this computer, as people use the model. A
// test with less of it on the card than fits, with tools, or with several
// computers isn't.
func benchmarkResults(job contracts.BenchmarkJob, modelID string) (contracts.BenchmarkFingerprint, []BenchmarkResult) {
	type sums struct {
		speed, prompt, wait float64
		prompts, waits      int
		runs, failures      int
		memory              uint64
	}
	var setup contracts.BenchmarkFingerprint
	got := map[BenchmarkResult]*sums{}
	var order []BenchmarkResult
	add := func(fingerprint, workload string, promptTokens int, speculation string, speed, prompt, wait float64, memory uint64, failed bool) {
		f, ok := job.Fingerprints[fingerprint]
		if !ok || !slices.Contains(benchmarkBackends, f.Backend) || workload == "" {
			return
		}
		offload, ok := offloadOf(f)
		if !ok {
			return
		}
		if speculation == "" {
			if speculation, ok = speculationOf(f); !ok {
				return
			}
		}
		if setup.Backend == "" {
			setup = f
		}
		// One submission is about one runtime and backend.
		if f.Backend != setup.Backend || f.Runtime != setup.Runtime {
			return
		}
		way := BenchmarkResult{Workload: workload, PromptBand: contextBand(promptTokens), Speculation: speculation, Offload: offload}
		if f.Window > 0 {
			way.WindowBand = contextBand(f.Window)
		}
		s := got[way]
		if s == nil {
			s = &sums{}
			got[way] = s
			order = append(order, way)
		}
		if failed || speed <= 0 {
			s.failures++
			return
		}
		s.runs++
		s.memory = max(s.memory, memory)
		s.speed += speed
		if prompt > 0 {
			s.prompt += prompt
			s.prompts++
		}
		if wait > 0 {
			s.wait += wait
			s.waits++
		}
	}
	for _, m := range job.Samples {
		if m.ModelID == modelID && !m.Warmup {
			add(m.Fingerprint, benchmarkWorkloads[m.WorkloadID], m.PromptTokens, "", m.EvalTokPerSec, m.PromptTokPerSec, m.TTFTMs, m.MemoryBytes, m.Error != "")
		}
	}
	for _, p := range job.Points {
		if p.ModelID == modelID && p.Concurrency == 1 && p.Reason == "" {
			add(p.Fingerprint, "long_prompt", max(p.MeasuredPromptTokens, p.PromptTokens), "", p.TokPerSec, p.PromptTokPerSec, p.WaitMs, p.MemoryBytes, p.Error != "")
		}
	}
	for _, t := range job.Turns {
		// The wait and reading speed depend on how much it remembered.
		if t.ModelID == modelID && t.Reason == "" {
			add(t.Fingerprint, "long_chat", t.PromptTokens, "", t.TokPerSec, 0, 0, 0, t.Error != "")
		}
	}
	for _, g := range job.Guesses {
		if g.ModelID != modelID || g.Reason != "" || g.Task != contracts.BenchmarkGuessNew {
			continue
		}
		how := speculationNone
		if g.Guessing {
			how = g.With
		}
		if slices.Contains([]string{speculationNone, "draft", "mtp", speculationChat}, how) {
			add(g.Fingerprint, "writing", 0, how, g.TokPerSec, 0, 0, 0, g.Error != "")
		}
	}
	var out []BenchmarkResult
	for _, way := range order {
		s := got[way]
		if s.runs == 0 || len(out) == maxBenchmarkResults {
			continue
		}
		way.TokensPerSecond = tenth(s.speed / float64(s.runs))
		if way.TokensPerSecond <= 0 {
			continue
		}
		if s.prompts > 0 {
			way.PromptTokensPerSecond = tenth(s.prompt / float64(s.prompts))
		}
		if s.waits > 0 {
			way.TTFTMillis = int(math.Round(s.wait / float64(s.waits)))
		}
		way.MemoryMB = int(s.memory >> 20)
		way.Runs, way.Failures = s.runs, s.failures
		out = append(out, way)
	}
	return setup, out
}

func tenth(v float64) float64 { return math.Round(v*10) / 10 }

// benchmarkSends is what sharing a model's part of a job sends, or an error
// saying why it can't be.
func (s *Service) benchmarkSends(ctx context.Context, job contracts.BenchmarkJob, m contracts.Model) (*BenchmarkSends, error) {
	setup, results := benchmarkResults(job, m.ID)
	if len(results) == 0 {
		return nil, ErrBenchmarkNotShareable
	}
	inv, err := s.Hardware(ctx)
	if err != nil {
		return nil, err
	}
	h, ok := Normalize(inv)
	if !ok {
		return nil, errors.New("results are compared on macOS, Linux, and Windows computers with arm64 or x86-64 processors")
	}
	id, err := Identify(m, setup.Backend)
	if err != nil {
		return nil, err
	}
	if r := strings.ReplaceAll(strings.ToLower(setup.Runtime), ".", ""); r != "" && r != id.Runtime {
		if !slices.Contains([]string{"llamacpp", "mlx", "vllm"}, r) {
			return nil, ErrBenchmarkNotShareable
		}
		id.Runtime = r
	}
	out := &BenchmarkSends{Destination: s.Client.ServiceHost(), Model: id, Hardware: h, RuntimeVersion: appVersion(setup.RuntimeVersion),
		AppVersion: appVersion(s.AppVersion), Results: results}
	if benchmarkSum.MatchString(setup.ModelSHA256) {
		out.FileSHA256 = setup.ModelSHA256
	}
	return out, nil
}

// BenchmarkShares is what sharing a finished benchmark sends, model by model.
func (s *Service) BenchmarkShares(ctx context.Context, job contracts.BenchmarkJob) ([]BenchmarkShare, error) {
	if job.Status != contracts.BenchmarkCompleted {
		return nil, ErrBenchmarkNotDone
	}
	shared, err := s.SharedBenchmarks(ctx)
	if err != nil {
		return nil, err
	}
	out := []BenchmarkShare{}
	for _, id := range job.Request.ModelIDs {
		b := BenchmarkShare{ModelID: id, ModelName: id}
		m, ok := s.model(ctx, id)
		if !ok {
			b.Reason = ErrNoModel.Error()
			out = append(out, b)
			continue
		}
		if m.DisplayName != "" {
			b.ModelName = m.DisplayName
		}
		if b.Sends, err = s.benchmarkSends(ctx, job, m); err != nil {
			b.Reason = err.Error()
			out = append(out, b)
			continue
		}
		b.Shareable = true
		for _, was := range shared {
			if was.ModelID == id && sameJSON(was.Sent, *b.Sends) {
				at := was.SharedAt
				b.SharedAt = &at
			}
		}
		out = append(out, b)
	}
	return out, nil
}

func sameJSON(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && string(x) == string(y)
}

// ShareBenchmark sends a finished benchmark's results for the models named,
// or all that can be compared when none are, and answers as BenchmarkShares.
func (s *Service) ShareBenchmark(ctx context.Context, job contracts.BenchmarkJob, modelIDs []string) ([]BenchmarkShare, error) {
	list, err := s.BenchmarkShares(ctx, job)
	if err != nil {
		return nil, err
	}
	client, err := s.clientID(ctx)
	if err != nil {
		return nil, err
	}
	sent := 0
	for i := range list {
		b := &list[i]
		if !b.Shareable || (len(modelIDs) > 0 && !slices.Contains(modelIDs, b.ModelID)) {
			continue
		}
		if b.SharedAt == nil {
			at, err := s.sendBenchmark(ctx, client, *b)
			if err != nil {
				return nil, err
			}
			b.SharedAt = &at
		}
		sent++
	}
	if sent == 0 {
		return nil, ErrBenchmarkNotShareable
	}
	return list, nil
}

func (s *Service) sendBenchmark(ctx context.Context, client string, b BenchmarkShare) (time.Time, error) {
	v := b.Sends
	s.record(ctx, v.Destination, fmt.Sprintf("Shared a benchmark of %s %s on %s: %d speeds", v.Model.ID, v.Model.Quantization, v.Hardware.Key(), len(v.Results)))
	key, err := s.Client.SubmitBenchmark(ctx, client, *v)
	if err != nil {
		return time.Time{}, err
	}
	sent, err := json.Marshal(v)
	if err != nil {
		return time.Time{}, err
	}
	at := s.now().UTC().Truncate(time.Second)
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO shared_benchmarks (remote_key, model_id, model_name, sent, shared_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(remote_key) DO UPDATE SET model_id = excluded.model_id, model_name = excluded.model_name, sent = excluded.sent, shared_at = excluded.shared_at`,
		key, b.ModelID, b.ModelName, string(sent), at.Format(time.RFC3339))
	return at, err
}

// BenchmarkDone shares a benchmark that just finished when the person chose
// to share every one.
func (s *Service) BenchmarkDone(ctx context.Context, job contracts.BenchmarkJob) error {
	if on, err := s.Settings.GetBool(ctx, SettingShareBenchmarks, false); err != nil || !on || job.Status != contracts.BenchmarkCompleted {
		return err
	}
	_, err := s.ShareBenchmark(ctx, job, nil)
	if errors.Is(err, ErrBenchmarkNotShareable) {
		return nil
	}
	return err
}

// SharedBenchmarks are the ones the community has from this computer,
// newest first.
func (s *Service) SharedBenchmarks(ctx context.Context) ([]SharedBenchmark, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT model_id, model_name, sent, shared_at FROM shared_benchmarks ORDER BY shared_at DESC, model_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SharedBenchmark{}
	for rows.Next() {
		var b SharedBenchmark
		var sent, at string
		if err := rows.Scan(&b.ModelID, &b.ModelName, &sent, &at); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(sent), &b.Sent); err != nil {
			return nil, err
		}
		b.SharedAt, _ = time.Parse(time.RFC3339, at)
		out = append(out, b)
	}
	return out, rows.Err()
}

// WithdrawBenchmarks takes back every shared benchmark of a model.
func (s *Service) WithdrawBenchmarks(ctx context.Context, modelID string) error {
	keys, err := s.benchmarkKeys(ctx, modelID)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return ErrBenchmarkNotShared
	}
	client, err := s.clientID(ctx)
	if err != nil {
		return err
	}
	for _, key := range keys {
		s.record(ctx, s.Client.ServiceHost(), "Removed a shared benchmark")
		if err := s.Client.RemoveBenchmark(ctx, key, client); err != nil {
			return &BenchmarkShareError{Err: err}
		}
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM shared_benchmarks WHERE remote_key = ?`, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) benchmarkKeys(ctx context.Context, modelID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT remote_key FROM shared_benchmarks WHERE model_id = ?`, modelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// benchmark is one submission, in the ratings service's schema version 1.
type benchmark struct {
	SchemaVersion int    `json:"schema_version"`
	ClientID      string `json:"client_id"`
	Model         model  `json:"model"`
	Runtime       struct {
		runtime
		Version string `json:"version,omitempty"`
	} `json:"runtime"`
	Hardware   Hardware          `json:"hardware"`
	FileSHA256 string            `json:"file_sha256,omitempty"`
	Results    []BenchmarkResult `json:"results"`
	AppVersion string            `json:"app_version,omitempty"`
}

// SubmitBenchmark sends a benchmark, replacing this client's earlier one of
// the same configuration, and returns its key.
func (c *Client) SubmitBenchmark(ctx context.Context, clientID string, v BenchmarkSends) (string, error) {
	b := benchmark{SchemaVersion: 1, ClientID: clientID, Hardware: v.Hardware, FileSHA256: v.FileSHA256, Results: v.Results, AppVersion: v.AppVersion,
		Model: model{ID: v.Model.ID, Format: v.Model.Format, Quantization: v.Model.Quantization}}
	b.Runtime.Type, b.Runtime.Backend, b.Runtime.Version = v.Model.Runtime, v.Model.Backend, v.RuntimeVersion
	var out struct {
		Key string `json:"key"`
	}
	err := c.do(ctx, http.MethodPost, c.service()+"/v1/benchmarks", b, nil, &out)
	var se *StatusError
	switch {
	case errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusMethodNotAllowed):
		return "", ErrBenchmarkUnsupported
	case err != nil:
		return "", &BenchmarkShareError{Err: err}
	case out.Key == "":
		return "", &BenchmarkShareError{Err: errors.New("it did not return a key")}
	}
	return out.Key, nil
}

// RemoveBenchmark deletes a shared benchmark. One already gone is not an
// error.
func (c *Client) RemoveBenchmark(ctx context.Context, key, clientID string) error {
	err := c.do(ctx, http.MethodDelete, c.service()+"/v1/benchmarks/"+url.PathEscape(key), nil, http.Header{"X-Ratings-Client": {clientID}}, nil)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return nil
	}
	return err
}
