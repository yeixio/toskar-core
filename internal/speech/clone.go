package speech

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/voice"
)

// Voice cloning (#1319): an Admin makes a voice of their own from a short
// recording, and it reads aloud like any other voice. It's VoxCPM2
// (openbmb, Apache-2.0, 2B), which compared well with Kitten TTS 2's
// larger model in a side-by-side test and, unlike it, needs no sign-up
// and has no revenue cap. On a Mac with Apple silicon it runs on MLX, its
// 8-bit build; elsewhere on PyTorch, on the GPU when there is one. It runs
// in its own Python environment, installed only when an Admin asks.
// Whose voice is cloned is the Admin's responsibility.

// The model's Hugging Face repositories, at the commits tested.
const (
	CloneRepoMLX       = "mlx-community/VoxCPM2-8bit"
	cloneRevisionMLX   = "d52725898a0675703f7f9ddc5a4d1a3cdbb99032"
	CloneRepoTorch     = "openbmb/VoxCPM2"
	cloneRevisionTorch = "7936080b41163874f38610f46f438e2c0757f9fd"
)

// CloneURL is the model's page, with its license.
const CloneURL = "https://huggingface.co/" + CloneRepoTorch

// cloneUsesMLX is whether this computer runs the MLX build; a variable for
// tests.
var cloneUsesMLX = func() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

// CloneSpec is the cloning environment: mlx-audio on Apple silicon, the
// voxcpm package with the PyTorch build for the computer's GPU elsewhere.
func CloneSpec() pyenv.Spec {
	if cloneUsesMLX() {
		return pyenv.Spec{Name: "speech-voxcpm-mlx", Requirements: []string{"mlx-audio==0.6.12"}, InstallArgs: []string{"--no-cache"}}
	}
	return pyenv.Spec{Name: "speech-voxcpm", Requirements: cloneTorchRequirements, InstallArgs: []string{"--torch-backend=auto", "--no-cache"}}
}

// cloneTorchRequirements pin PyTorch too: voxcpm asks only for torch>=2.5,
// and PyTorch 2.16 took out torch.jit.script, which a package it loads
// still calls, so every sentence failed with "module 'torch.jit' has no
// attribute 'script'".
var cloneTorchRequirements = []string{"voxcpm==2.0.3", "torch==2.14.1"}

// cloneModel is the repository and revision downloaded here, and the files.
func cloneModel() (repo, revision string, files []string) {
	if cloneUsesMLX() {
		return CloneRepoMLX, cloneRevisionMLX, []string{"config.json", "model.safetensors", "special_tokens_map.json", "tokenizer.json", "tokenizer_config.json"}
	}
	return CloneRepoTorch, cloneRevisionTorch, []string{"config.json", "model.safetensors", "audiovae.pth", "special_tokens_map.json", "tokenizer.json", "tokenizer_config.json", "tokenization_voxcpm2.py"}
}

func cloneBackend() string {
	if cloneUsesMLX() {
		return "mlx"
	}
	return "torch"
}

// cloneLanguages are the languages VoxCPM2 speaks, from its model card.
var cloneLanguages = strings.Fields("ar da de el en es fi fr he hi id it ja km ko lo ms my nl no pl pt ru sv sw th tl tr vi zh")

func cloneSpeaksLanguage(lang string) bool {
	for _, l := range cloneLanguages {
		if l == lang {
			return true
		}
	}
	return false
}

// The length of a recording a voice is made from: VoxCPM2 needs a few
// seconds and gains little past 20, which is what's kept.
const (
	MinCloneSeconds  = 3
	MaxCloneSeconds  = 60
	KeptCloneSeconds = 20
	maxCloneName     = 40
	maxClonedVoices  = 50
)

// CloneVoiceRe is a cloned voice, such as clone:3f9a1c2b.
var CloneVoiceRe = regexp.MustCompile(`^clone:([a-f0-9]{8,32})$`)

// ClonedVoice is a voice made from a recording.
type ClonedVoice struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	// Seconds is how long the recording it was made from is.
	Seconds float64 `json:"seconds"`
}

// CloneStatus is cloning's install and the voices made, for the Voice
// settings.
type CloneStatus struct {
	State       KittenState   `json:"state"`
	Stage       string        `json:"stage,omitempty"`
	Error       string        `json:"error,omitempty"`
	Unavailable string        `json:"unavailable,omitempty"`
	Model       string        `json:"model"`
	URL         string        `json:"url"`
	License     string        `json:"license"`
	Languages   []string      `json:"languages"`
	Voices      []ClonedVoice `json:"voices"`
	// SpeakError is why a cloned voice last couldn't read, when it then
	// gave way to the language's own voice.
	SpeakError string `json:"speak_error,omitempty"`
	// Pace is how many seconds a cloned voice took to make each second of
	// its speech, over the last sentences it read; above 1 it can't keep up
	// with itself, and voice mode pauses between sentences (#1319). 0
	// before any has read.
	Pace float64 `json:"pace,omitempty"`
	// Device is where they were made: gpu, cpu or mlx (Apple silicon).
	Device string `json:"device,omitempty"`
}

// cloneSpoke keeps why a cloned voice couldn't read, or clears it.
func (w *Worker) cloneSpoke(err error) {
	msg := ""
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		msg = err.Error()
	} else if err != nil {
		return
	}
	w.mu.Lock()
	w.cloneErr = msg
	w.mu.Unlock()
}

func (e *Engine) cloneDir() string       { return filepath.Join(e.Dir, "voxcpm2") }
func (e *Engine) cloneReadyFile() string { return filepath.Join(e.cloneDir(), ".toskar-ready") }
func (e *Engine) clonedDir() string      { return filepath.Join(e.Dir, "cloned-voices") }

// cloneInstalled is whether the environment and the model are both here.
func (e *Engine) cloneInstalled() bool {
	_, rev, _ := cloneModel()
	b, err := os.ReadFile(e.cloneReadyFile())
	if err != nil || strings.TrimSpace(string(b)) != rev {
		return false
	}
	st, ok := e.Python.(interface{ Status(pyenv.Spec) pyenv.Status })
	return ok && st.Status(CloneSpec()).Installed
}

// CloneGPUReserveMiB is the graphics card memory to leave free for voice
// cloning when it's installed and runs through PyTorch: VoxCPM2 in
// bfloat16 holds about 4 GB, and more while it reads. On Apple silicon it
// runs through MLX in shared memory, so it reserves none.
func (e *Engine) CloneGPUReserveMiB() int {
	if cloneUsesMLX() || !e.cloneInstalled() {
		return 0
	}
	return 6144
}

// clonedVoices are the voices made here, oldest first.
func (e *Engine) clonedVoices() []ClonedVoice {
	entries, _ := os.ReadDir(e.clonedDir())
	out := []ClonedVoice{}
	for _, d := range entries {
		raw, err := os.ReadFile(filepath.Join(e.clonedDir(), d.Name(), "voice.json"))
		if err != nil {
			continue
		}
		var v ClonedVoice
		if json.Unmarshal(raw, &v) != nil || !CloneVoiceRe.MatchString(v.ID) || v.ID != "clone:"+d.Name() {
			continue
		}
		if _, err := os.Stat(e.clonedReference(v.ID)); err != nil {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// clonedReference is the recording a cloned voice reads from.
func (e *Engine) clonedReference(id string) string {
	m := CloneVoiceRe.FindStringSubmatch(id)
	if m == nil {
		return ""
	}
	return filepath.Join(e.clonedDir(), m[1], "reference.wav")
}

// CloneStatus reports cloning's install and its voices.
func (w *Worker) CloneStatus() CloneStatus {
	w.updateStaleCloning()
	repo, _, _ := cloneModel()
	st := CloneStatus{State: KittenAbsent, Model: repo, URL: CloneURL, License: "Apache-2.0", Languages: cloneLanguages, Voices: w.Engine.clonedVoices()}
	w.mu.Lock()
	st.SpeakError = w.cloneErr
	st.Pace, st.Device = math.Round(w.clonePace*100)/100, w.cloneDevice
	w.mu.Unlock()
	j := &w.clone
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case j.running:
		st.State, st.Stage = KittenInstalling, j.stage
	case w.Engine.cloneInstalled():
		st.State = KittenInstalled
	case j.err != "":
		st.State, st.Error = KittenFailed, j.err
	}
	if st.State != KittenInstalled {
		st.Unavailable = w.Engine.Python.Unavailable(CloneSpec())
	}
	return st
}

// InstallCloning starts installing cloning in the background: its Python
// environment, then the model, about 3 GB. It does nothing while an
// install runs.
func (w *Worker) InstallCloning() error {
	if why := w.Engine.Python.Unavailable(CloneSpec()); why != "" {
		return errors.New(why)
	}
	j := &w.clone
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running || w.Engine.cloneInstalled() {
		return nil
	}
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return errors.New("speech is stopping")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.running, j.stage, j.err, j.cancel, j.done = true, "program", "", cancel, make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		defer cancel()
		err := w.installCloning(ctx, func(stage string) {
			j.mu.Lock()
			j.stage = stage
			j.mu.Unlock()
		})
		j.mu.Lock()
		j.running, j.stage = false, ""
		if err != nil {
			j.err = err.Error()
		}
		j.mu.Unlock()
	}(j.done)
	return nil
}

func (w *Worker) installCloning(ctx context.Context, stage func(string)) error {
	if _, err := w.Engine.Python.Ensure(ctx, CloneSpec(), nil); err != nil {
		return fmt.Errorf("couldn't install voice cloning's program: %w", err)
	}
	stage("model")
	dir := w.Engine.cloneDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	repo, rev, files := cloneModel()
	w.Engine.fetching(ctx, "Hugging Face Hub", "voice cloning model ("+repo+")")
	if err := outbound.Program(); err != nil {
		return err
	}
	if _, err := w.ask(ctx, envClone, map[string]any{"op": "fetch", "repo": repo, "revision": rev, "dir": dir, "patterns": files}); err != nil {
		return fmt.Errorf("couldn't download the voice cloning model: %w", err)
	}
	if err := os.WriteFile(w.Engine.cloneReadyFile(), []byte(rev+"\n"), 0o600); err != nil {
		return err
	}
	// The first sentence loads the model, so the first one read in a
	// cloned voice isn't kept waiting. A failure here isn't the
	// install's; speaking says so later.
	stage("warming")
	w.warmCloning(ctx)
	return nil
}

// warmCloning reads a sentence in the model's own voice, then one cloned
// from that, since reading from a recording loads more than reading
// without one does: the first sentence in a cloned voice then takes about
// a second instead of ten.
func (w *Worker) warmCloning(ctx context.Context) {
	pcm, rate, err := w.speakClone(ctx, "Hello, this is a short sentence to warm up with.", "")
	w.cloneSpoke(err)
	if err != nil {
		return
	}
	ref := filepath.Join(w.Engine.cloneDir(), "warm.wav")
	if os.WriteFile(ref, voice.WAV(voice.DecodePCM16(pcm), rate), 0o600) != nil {
		return
	}
	defer func() { _ = os.Remove(ref) }()
	_, _ = w.ask(ctx, envClone, map[string]any{"op": "speak", "engine": "voxcpm", "backend": cloneBackend(), "text": "Hello.", "model": w.Engine.cloneDir(), "reference": ref})
}

// updateStaleCloning installs cloning's program again when the model is
// here but the program was built from other requirements, as after a
// Toskar update changes them, so the voices made keep reading without the
// user pressing Install. It reports whether that install is running.
func (w *Worker) updateStaleCloning() bool {
	j := &w.clone
	j.mu.Lock()
	running, failed := j.running, j.err != ""
	j.mu.Unlock()
	if running {
		return true
	}
	_, rev, _ := cloneModel()
	b, err := os.ReadFile(w.Engine.cloneReadyFile())
	if failed || err != nil || strings.TrimSpace(string(b)) != rev {
		return false
	}
	st, ok := w.Engine.Python.(interface{ Status(pyenv.Spec) pyenv.Status })
	if !ok || !st.Status(CloneSpec()).Stale {
		return false
	}
	return w.InstallCloning() == nil
}

// RemoveCloning stops cloning and deletes its model and environment. The
// voices made are kept, so installing it again brings them back.
func (w *Worker) RemoveCloning() error {
	j := &w.clone
	j.mu.Lock()
	cancel, done := j.cancel, j.done
	j.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	w.stopEnv(envClone)
	j.mu.Lock()
	j.err = ""
	j.mu.Unlock()
	if err := os.RemoveAll(w.Engine.cloneDir()); err != nil {
		return err
	}
	if r, ok := w.Engine.Python.(interface{ Remove(string) error }); ok {
		return r.Remove(CloneSpec().Name)
	}
	return nil
}

// AddClonedVoice keeps wav, a mono 16-bit WAV recording of one person
// speaking, as a voice named name.
func (w *Worker) AddClonedVoice(name string, wav []byte, seconds float64) (ClonedVoice, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxCloneName {
		return ClonedVoice{}, fmt.Errorf("a voice needs a name of up to %d characters", maxCloneName)
	}
	if seconds < MinCloneSeconds {
		return ClonedVoice{}, fmt.Errorf("the recording must be at least %d seconds long", MinCloneSeconds)
	}
	if len(w.Engine.clonedVoices()) >= maxClonedVoices {
		return ClonedVoice{}, fmt.Errorf("there can be up to %d voices made from recordings", maxClonedVoices)
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return ClonedVoice{}, err
	}
	key := hex.EncodeToString(b)
	v := ClonedVoice{ID: "clone:" + key, Name: name, Created: time.Now().UTC(), Seconds: seconds}
	dir := filepath.Join(w.Engine.clonedDir(), key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ClonedVoice{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "reference.wav"), wav, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return ClonedVoice{}, err
	}
	raw, _ := json.Marshal(v)
	if err := os.WriteFile(filepath.Join(dir, "voice.json"), raw, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return ClonedVoice{}, err
	}
	return v, nil
}

// RemoveClonedVoice deletes a voice made from a recording, and the
// recording.
func (w *Worker) RemoveClonedVoice(id string) error {
	m := CloneVoiceRe.FindStringSubmatch(id)
	if m == nil {
		return fmt.Errorf("%q is not a voice made from a recording", id)
	}
	dir := filepath.Join(w.Engine.clonedDir(), m[1])
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("there's no voice %q", id)
	}
	return os.RemoveAll(dir)
}

// clonedVoiceName is a cloned voice's name, "" when there's no such voice.
func (e *Engine) clonedVoiceName(id string) string {
	for _, v := range e.clonedVoices() {
		if v.ID == id {
			return v.Name
		}
	}
	return ""
}

// speakClone reads text in a cloned voice; an empty voice reads in the
// model's own.
func (w *Worker) speakClone(ctx context.Context, text, voice string) ([]byte, int, error) {
	req := map[string]any{"op": "speak", "engine": "voxcpm", "backend": cloneBackend(), "text": text, "model": w.Engine.cloneDir()}
	if voice != "" {
		ref := w.Engine.clonedReference(voice)
		if ref == "" || w.Engine.clonedVoiceName(voice) == "" {
			return nil, 0, fmt.Errorf("there's no voice %q", voice)
		}
		req["reference"] = ref
	}
	started := time.Now()
	a, err := w.ask(ctx, envClone, req)
	if err != nil {
		return nil, 0, err
	}
	pcm, rate, err := decodePCM(ctx, a)
	if err == nil && voice != "" {
		w.clonePaced(time.Since(started), len(pcm), rate, a.Device)
	}
	return pcm, rate, err
}

// clonePaced keeps how fast cloned sentences are made. Sentences under a
// second are left out: loading and setup dominate them.
func (w *Worker) clonePaced(took time.Duration, pcmBytes, rate int, device string) {
	if rate <= 0 {
		return
	}
	spoken := float64(pcmBytes/2) / float64(rate)
	if spoken < 1 {
		return
	}
	pace := took.Seconds() / spoken
	switch device {
	case "cuda", "hip":
		device = "gpu"
	case "":
		device = map[bool]string{true: "mlx", false: "cpu"}[cloneUsesMLX()]
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.clonePace == 0 || w.cloneDevice != device {
		w.clonePace = pace
	} else {
		w.clonePace = 0.6*w.clonePace + 0.4*pace
	}
	w.cloneDevice = device
}
