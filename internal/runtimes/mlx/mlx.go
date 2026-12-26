// Package mlx runs models in Apple's MLX format on a Mac with Apple silicon
// (#72), beside llama.cpp, which runs GGUF files everywhere. mlx-lm's server
// runs each model in a Python environment Toskar sets up the first time one
// starts; serve.py makes it answer as llama-server does, so llama.cpp's
// client talks to both.
package mlx

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/internal/procmem"
	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/runtimes/llamacpp"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// ID is the runtime's id, as a catalog entry's Runtime names it.
const ID = "mlx"

//go:embed serve.py
var serve string

// Version is the mlx-lm Toskar installs. serve.py changes how its server
// works inside, so a newer one is tried with it first; mlxmodel's list of
// architectures is this version's.
const Version = "0.32.2"

// Spec is the environment mlx-lm runs in.
func Spec() pyenv.Spec {
	return pyenv.Spec{Name: ID, Requirements: []string{"mlx-lm==" + Version, "mlx==0.33.0", "llguidance==1.11.0"}}
}

// Supported reports whether MLX runs on this computer: Apple silicon only.
func Supported() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

const (
	// loadFor bounds loading a model, which reads all of its weights.
	loadFor = 5 * time.Minute
	// stopFor is how long a server has to end by itself.
	stopFor = 1500 * time.Millisecond
	// residentFor is how long a measured memory stands.
	residentFor = 10 * time.Second
)

// Runtime runs MLX models.
type Runtime struct {
	// Python sets up the environment. It's nil until the app has one.
	Python  *pyenv.Manager
	logsDir string

	// python is the interpreter to use instead of Python's, for tests.
	python string

	// startMu makes starts wait for each other: two requests for a model
	// don't each load it.
	startMu sync.Mutex
	mu      sync.Mutex
	servers map[string]*server
	onExit  func(instanceID, modelID string, exitCode int, tail string)
}

// server is one mlx-lm server and the model it runs.
type server struct {
	model   pluginapi.RunningModel
	path    string
	cmd     *exec.Cmd
	stdin   io.Closer
	logPath string
	stopped bool
	exited  chan struct{}

	resident   uint64
	residentAt time.Time
}

// New returns the runtime; its servers' logs go in logsDir.
func New(logsDir string) *Runtime {
	return &Runtime{logsDir: logsDir, servers: map[string]*server{}}
}

func (r *Runtime) ID() string          { return ID }
func (r *Runtime) DisplayName() string { return "MLX" }

// Loads reports whether path is a model this runtime runs: a folder.
// llama.cpp's are files.
func (r *Runtime) Loads(path string) bool { return mlxmodel.Is(path) }

// OnProcessExit hears of a server that ended without being stopped.
func (r *Runtime) OnProcessExit(fn func(instanceID, modelID string, exitCode int, tail string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onExit = fn
}

// interpreter is the environment's Python, or "" when it isn't set up.
func (r *Runtime) interpreter() string {
	if r.python != "" {
		return r.python
	}
	if r.Python == nil {
		return ""
	}
	return r.Python.Status(Spec()).Python
}

// Installed reports whether the environment is set up.
func (r *Runtime) Installed() bool { return r.interpreter() != "" }

func (r *Runtime) Detect(context.Context) (pluginapi.RuntimeDetection, error) {
	py := r.interpreter()
	if py == "" {
		return pluginapi.RuntimeDetection{Message: "Toskar sets it up when the first MLX model starts"}, nil
	}
	return pluginapi.RuntimeDetection{Installed: true, Version: Version, Path: py, Backends: []string{"metal"}}, nil
}

func (r *Runtime) Install(ctx context.Context, _ pluginapi.InstallOptions) error {
	if r.python != "" {
		return nil
	}
	if r.Python == nil {
		return errors.New("no Python environments are available")
	}
	_, err := r.Python.Ensure(ctx, Spec(), nil)
	return err
}

// Update does nothing: mlx-lm moves with Toskar's releases (Version).
func (r *Runtime) Update(context.Context) error { return nil }

func (r *Runtime) Capabilities(context.Context) (pluginapi.RuntimeCapabilities, error) {
	return pluginapi.RuntimeCapabilities{Backends: []string{"metal"}, SupportsStreaming: true, SupportsTools: true, SupportsGPU: true}, nil
}

func (r *Runtime) Health(context.Context) error {
	if !r.Installed() {
		return errors.New("MLX isn't set up yet")
	}
	return nil
}

// StartModel starts a chat model, or returns the server that already runs
// it with the window and slots asked for.
func (r *Runtime) StartModel(ctx context.Context, cfg pluginapi.ModelStartConfig) (pluginapi.RunningModel, error) {
	if cfg.Mode != "" {
		return pluginapi.RunningModel{}, fmt.Errorf("an MLX model only chats; %s needs a GGUF model", cfg.Mode)
	}
	if len(cfg.Adapters) > 0 {
		return pluginapi.RunningModel{}, errors.New("a trained AI's adapter works with a GGUF model, not an MLX one")
	}
	details, err := mlxmodel.Inspect(cfg.ModelPath)
	if err != nil {
		return pluginapi.RunningModel{}, pluginapi.LoadFailed(err)
	}
	if !mlxmodel.Supported(details.Architecture) {
		return pluginapi.RunningModel{}, pluginapi.LoadFailed(fmt.Errorf("mlx-lm %s doesn't run %s models yet", Version, details.Architecture))
	}
	py := r.interpreter()
	if py == "" {
		return pluginapi.RunningModel{}, errors.New("MLX isn't set up yet")
	}

	r.startMu.Lock()
	defer r.startMu.Unlock()
	for _, m := range r.running() {
		if m.ModelID != cfg.ModelID || m.Status != "running" {
			continue
		}
		// A start that asks for no window or slots takes it as it runs.
		if (cfg.Context <= 0 || m.Context == cfg.Context) && (cfg.Slots <= 0 || m.Slots == slots(cfg)) {
			return m, nil
		}
		_ = r.StopModel(ctx, m.ID)
	}

	s, err := r.launch(py, cfg, details)
	if err != nil {
		return pluginapi.RunningModel{}, err
	}
	if err := waitReady(ctx, s); err != nil {
		_ = r.StopModel(context.WithoutCancel(ctx), s.model.ID)
		if ctx.Err() != nil {
			return pluginapi.RunningModel{}, ctx.Err()
		}
		return pluginapi.RunningModel{}, pluginapi.LoadFailed(err)
	}
	return s.model, nil
}

// slots is how many requests a model answers at once, as for llama.cpp.
func slots(cfg pluginapi.ModelStartConfig) int { return min(max(cfg.Slots, 1), llamacpp.MaxSlots) }

func (r *Runtime) launch(py string, cfg pluginapi.ModelStartConfig, d mlxmodel.Details) (*server, error) {
	window := cfg.Context
	if window <= 0 {
		window = llamacpp.ContextWindow(int(min(d.ContextLength, 1<<31-1)))
	}
	port := cfg.Port
	if port == 0 {
		var err error
		if port, err = freePort(); err != nil {
			return nil, err
		}
	}
	id := uuid.NewString()
	s := &server{
		path: cfg.ModelPath, exited: make(chan struct{}),
		logPath: filepath.Join(r.logsDir, "mlx-"+id+".log"),
		model: pluginapi.RunningModel{
			ID: id, ModelID: cfg.ModelID, Endpoint: fmt.Sprintf("http://127.0.0.1:%d", port), Status: "running",
			RuntimeID: ID, Context: window, Slots: slots(cfg),
			// MLX keeps the whole model in the memory the GPU shares.
			Acceleration: &pluginapi.Acceleration{Backend: "metal", LayersOffloaded: d.Layers, LayersTotal: d.Layers},
		},
	}
	logFile, err := os.Create(s.logPath)
	if err != nil {
		return nil, err
	}
	defer logFile.Close() // the server has its own handle
	// -I: nothing beside the script or in the person's own Python is imported.
	s.cmd = exec.Command(py, "-I", "-u", "-c", serve, cfg.ModelPath, strconv.Itoa(port), strconv.Itoa(window), strconv.Itoa(s.model.Slots))
	s.cmd.Dir = r.logsDir
	s.cmd.Stdout, s.cmd.Stderr = logFile, logFile
	// The server ends when this closes, as it does if Toskar is killed.
	if s.stdin, err = s.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mlx-lm: %w", err)
	}
	// Text that spells one of the model's control tokens stays text (#829).
	if tokens, err := mlxmodel.ControlTokens(cfg.ModelPath); err == nil {
		llamacpp.RegisterControl(s.model.Endpoint, tokens)
	}
	r.mu.Lock()
	r.servers[id] = s
	r.mu.Unlock()
	go r.watch(s)
	return s, nil
}

// watch waits for s to end; it's the only Wait.
func (r *Runtime) watch(s *server) {
	_ = s.cmd.Wait()
	llamacpp.ForgetControl(s.model.Endpoint)
	r.mu.Lock()
	delete(r.servers, s.model.ID)
	stopped, onExit := s.stopped, r.onExit
	r.mu.Unlock()
	close(s.exited)
	if !stopped && onExit != nil {
		onExit(s.model.ID, s.model.ModelID, s.cmd.ProcessState.ExitCode(), logTail(s.logPath))
	}
}

func (r *Runtime) StopModel(_ context.Context, id string) error {
	r.mu.Lock()
	s := r.servers[id]
	if s != nil {
		s.stopped = true
	}
	r.mu.Unlock()
	if s == nil {
		return fmt.Errorf("instance %q not found", id)
	}
	_ = s.stdin.Close()
	select {
	case <-s.exited:
		return nil
	case <-time.After(stopFor):
	}
	_ = s.cmd.Process.Kill()
	<-s.exited
	return nil
}

func (r *Runtime) running() []pluginapi.RunningModel {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]pluginapi.RunningModel, 0, len(r.servers))
	for _, s := range r.servers {
		if !s.stopped {
			out = append(out, s.model)
		}
	}
	slices.SortFunc(out, func(a, b pluginapi.RunningModel) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (r *Runtime) ListRunning(context.Context) ([]pluginapi.RunningModel, error) {
	out := r.running()
	for i := range out {
		out[i].ResidentBytes = r.residentOf(out[i].ID)
	}
	return out, nil
}

// residentOf is the memory a server holds, measured at most every
// residentFor: on a Mac measuring runs a program.
func (r *Runtime) residentOf(id string) uint64 {
	r.mu.Lock()
	s := r.servers[id]
	if s == nil || time.Since(s.residentAt) < residentFor {
		defer r.mu.Unlock()
		if s == nil {
			return 0
		}
		return s.resident
	}
	r.mu.Unlock()
	n, err := procmem.Resident(s.cmd.Process.Pid)
	if err != nil {
		n = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s.resident, s.residentAt = n, time.Now()
	return n
}

// waitReady waits until the model is loaded, or its server ends.
func waitReady(ctx context.Context, s *server) error {
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	deadline := time.After(loadFor)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.model.Endpoint+"/health", nil)
		if err != nil {
			return err
		}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.exited:
			return fmt.Errorf("mlx-lm stopped while loading the model: %s", lastLine(logTail(s.logPath)))
		case <-deadline:
			return fmt.Errorf("the model didn't load in %d minutes", int(loadFor.Minutes()))
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// logTail is the end of a server's log.
func logTail(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 800 {
		_, _ = f.Seek(-800, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, 800))
	return string(b)
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
