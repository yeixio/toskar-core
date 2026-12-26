package speech

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/replylang"
)

//go:embed worker.py
var workerScript []byte

// Worker keeps Whisper and Piper loaded in one Python process for live
// voice mode (#795), so a turn waits only for the models, not for Python
// and the models to start, as each dictation or Read aloud job does. It
// starts on first use, starts again after a crash, and stops after it has
// been idle for IdleAfter, which frees its memory.
type Worker struct {
	Engine *Engine
	// IdleAfter is how long it's kept without a request; 0 is 10 minutes.
	IdleAfter time.Duration

	// Plain reads aloud in Piper's voices only, not Kokoro's natural ones.
	Plain bool
	// Client downloads Kokoro's model; nil is http.DefaultClient.
	Client *http.Client

	// Script replaces worker.py, for tests here and in other packages;
	// kokoroBase is Kokoro's download address, for tests.
	Script     []byte
	kokoroBase string

	// Choice is the voice an Admin chose for a language, "" for automatic
	// (#1304); nil is automatic for every language.
	Choice func(lang string) string
	// Persona is the persona the person under ctx picked (#1319), if any.
	Persona func(ctx context.Context) (Persona, bool)
	// Hold keeps the processes past IdleAfter while it says so; nil never
	// does. See ready.go.
	Hold func() bool

	mu sync.Mutex
	// procs are the speech environment's worker and Kitten's (#1304).
	procs   [envCount]*workerProc
	lastUse [envCount]time.Time
	closed  bool
	// fetching is while Kokoro downloads; kokoroFailed is when it last
	// couldn't download or speak, after which Piper reads for a while.
	fetching     bool
	kokoroFailed time.Time
	stopFetch    context.CancelFunc
	fetched      chan struct{}
	kitten       kittenJob
	clone        kittenJob
	// cloneErr is why a cloned voice last couldn't read, "" once one did.
	cloneErr string
	// clonePace is how long the last cloned sentences took to make per
	// second of speech, averaged; cloneDevice is where they were made.
	clonePace   float64
	cloneDevice string
	turn        turnJob
}

// The worker's environments: the speech environment, Kitten's own, and
// voice cloning's (#1319).
const (
	envSpeech = iota
	envKitten
	envClone
	envCount
)

// kokoroRetry is how long Piper reads after Kokoro fails before it's tried
// again.
const kokoroRetry = 10 * time.Minute

type workerProc struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	mu      sync.Mutex
	seq     int
	pending map[string]chan workerAnswer
	exited  chan struct{}
	stderr  *tailBuffer
}

type workerAnswer struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	// Probability is how sure Whisper is of Language, from 0 to 1.
	Probability float64 `json:"probability"`
	PCM         string  `json:"pcm"`
	Rate        int     `json:"rate"`
	// Finished is Smart Turn's answer: how likely the turn is over.
	Finished float64 `json:"finished"`
	Error    string  `json:"error"`
	ID       string  `json:"id"`
	// Device is where VoxCPM2 read: cuda (also AMD's ROCm), cpu, mps or mlx.
	Device string `json:"device"`
	// Sounds are the sounds a voice made, each a phonetic symbol and its
	// seconds, 0 when the voice doesn't time them.
	Sounds []Sound `json:"sounds"`
}

// Transcribe returns what pcm, 16-bit mono at 16 kHz, says. quality is
// fast or accurate, as for Engine.Transcribe.
func (w *Worker) Transcribe(ctx context.Context, pcm []byte, quality, language string) (string, error) {
	text, _, _, err := w.Hear(ctx, pcm, quality, language)
	return text, err
}

// Hear is Transcribe, and the language it was spoken in with how sure
// Whisper is of it, from 0 to 1 (#1322). With a language given, that's
// the language, at 1.
func (w *Worker) Hear(ctx context.Context, pcm []byte, quality, language string) (text, heard string, sure float64, err error) {
	return w.HearAmong(ctx, pcm, quality, language, nil)
}

// HearAmong is Hear, choosing only among languages, such as en and es, when
// language is "" (#1494): the household's languages, so a word or two
// isn't heard as one nobody there speaks. sure is then shared among them.
func (w *Worker) HearAmong(ctx context.Context, pcm []byte, quality, language string, languages []string) (text, heard string, sure float64, err error) {
	for _, l := range languages {
		if !languageRe.MatchString(l) {
			return "", "", 0, fmt.Errorf("language must be a code such as en or de")
		}
	}
	if language != "" && !languageRe.MatchString(language) {
		return "", "", 0, fmt.Errorf("language must be a code such as en or de")
	}
	model := models[quality]
	if model == "" {
		model = models["fast"]
	}
	w.Engine.beforeWhisper(ctx, model)
	a, err := w.ask(ctx, envSpeech, map[string]any{"op": "transcribe", "pcm": base64.StdEncoding.EncodeToString(pcm), "model": model,
		"models_dir": filepath.Join(w.Engine.Dir, "whisper"), "language": language, "languages": languages})
	if language != "" {
		return a.Text, language, 1, err
	}
	return a.Text, a.Language, a.Probability, err
}

// Speak reads text aloud in voice, or the language's voice when it's
// empty, and returns 16-bit mono PCM at rate. Kokoro reads the languages it
// speaks, once its model is downloaded (in the background, on first use);
// Piper reads the rest, and reads while Kokoro downloads or when it fails.
func (w *Worker) Speak(ctx context.Context, text, voice, language string) (pcm []byte, rate int, err error) {
	if text == "" {
		return nil, 0, errors.New("text required")
	}
	if n := len([]rune(text)); n > maxTextRunes {
		return nil, 0, fmt.Errorf("the text is longer than %d characters", maxTextRunes)
	}
	asked := voice != ""
	ctx, voice = w.persona(ctx, text, voice, language)
	if voice == "" {
		if chosen := w.chosen(text, language); chosen != "" {
			pcm, rate, err := w.Speak(ctx, text, chosen, language)
			// A chosen voice that can't read now leaves it to the
			// automatic one.
			if err == nil || ctx.Err() != nil {
				return pcm, rate, err
			}
			gaveWay(ctx)
		}
	}
	if m := CloneVoiceRe.FindStringSubmatch(voice); m != nil {
		if w.updateStaleCloning() && asked {
			return nil, 0, errors.New("voice cloning is updating; try again in a few minutes")
		}
		if w.Engine.cloneInstalled() && w.Engine.clonedVoiceName(voice) != "" {
			pcm, rate, err := w.speakClone(ctx, text, voice)
			w.cloneSpoke(err)
			// A cloned voice asked for by name, such as Preview, says
			// why it can't read; a persona's or a language's gives way
			// below, and the Voice settings show why (#1319).
			if err == nil || ctx.Err() != nil || asked {
				return pcm, rate, err
			}
		}
		// Cloning was removed, the voice deleted, or it failed: the
		// language's automatic voice reads.
		gaveWay(ctx)
		voice = ""
	}
	if KittenVoiceRe.MatchString(voice) {
		if w.Engine.kittenInstalled() {
			return w.speakKitten(ctx, text, voice)
		}
		// Kitten was removed: the voice's language's automatic voice reads.
		gaveWay(ctx)
		voice, language = "", KittenVoiceRe.FindStringSubmatch(voice)[1]
	}
	if kokoroRe.MatchString(voice) {
		// A Kokoro voice Kokoro can't read yet: Piper reads its language.
		if w.kokoroUsable() {
			return w.speakKokoro(ctx, text, voice, true)
		}
		gaveWay(ctx)
		voice, language = "", kokoroLangs[voice[0]]
	}
	if voice == "" {
		lang := language
		if lang == "" {
			lang, _ = replylang.Detect(text)
		}
		if lang == "" {
			lang = "en"
		}
		_, kokoro := NaturalVoiceFor(lang)
		kokoro = kokoro && !w.Plain
		if kokoro && w.kokoroUsable() {
			v, _ := NaturalVoiceFor(lang)
			pcm, rate, err := w.speakKokoro(ctx, text, v, false)
			if err == nil || ctx.Err() != nil {
				return pcm, rate, err
			}
		}
		if kokoro {
			// Piper reads until Kokoro can.
			gaveWay(ctx)
		}
		// Kitten, when installed, reads the languages Kokoro doesn't.
		if v := w.Engine.kittenSpeaks(lang); v != "" && !kokoro {
			pcm, rate, err := w.speakKitten(ctx, text, v)
			if err == nil || ctx.Err() != nil {
				return pcm, rate, err
			}
		}
	}
	voice, err = voiceFor(text, voice, language)
	if err != nil {
		return nil, 0, err
	}
	if !voiceRe.MatchString(voice) {
		return nil, 0, fmt.Errorf("%q is not a Piper or Kokoro voice name, such as %s or af_heart", voice, DefaultVoice)
	}
	w.Engine.beforeVoice(ctx, voice)
	a, err := w.ask(ctx, envSpeech, withSpeed(ctx, map[string]any{"op": "speak", "text": text, "voice": voice, "voices_dir": filepath.Join(w.Engine.Dir, "voices")}))
	if err != nil {
		return nil, 0, err
	}
	return decodePCM(ctx, a)
}

// speakKokoro reads text in a Kokoro voice. A failure that isn't a cancel
// turns Kokoro off for a while; asked is whether the person chose it.
func (w *Worker) speakKokoro(ctx context.Context, text, voice string, asked bool) ([]byte, int, error) {
	dir := w.Engine.kokoroDir()
	a, err := w.ask(ctx, envSpeech, withSpeed(ctx, map[string]any{"op": "speak", "engine": "kokoro", "text": text, "voice": voice,
		"lang": kokoroLangs[voice[0]], "model": filepath.Join(dir, kokoroFiles[0].Name), "voices": filepath.Join(dir, kokoroFiles[1].Name)}))
	if err == nil {
		return decodePCM(ctx, a)
	}
	if ctx.Err() == nil && !asked {
		w.mu.Lock()
		w.kokoroFailed = time.Now()
		w.mu.Unlock()
	}
	return nil, 0, err
}

func decodePCM(ctx context.Context, a workerAnswer) ([]byte, int, error) {
	pcm, err := base64.StdEncoding.DecodeString(a.PCM)
	if err != nil {
		return nil, 0, fmt.Errorf("speech returned something unexpected: %w", err)
	}
	if made, ok := ctx.Value(soundsKey{}).(*[]Sound); ok {
		*made = a.Sounds
	}
	return pcm, a.Rate, nil
}

// kokoroUsable is whether Kokoro can read now. When its model isn't
// downloaded, it starts downloading it and says no.
func (w *Worker) kokoroUsable() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Plain || w.closed || w.fetching || (!w.kokoroFailed.IsZero() && time.Since(w.kokoroFailed) < kokoroRetry) {
		return false
	}
	dir := w.Engine.kokoroDir()
	if kokoroReady(dir) {
		return true
	}
	w.fetching = true
	client, base := w.Client, w.kokoroBase
	if client == nil {
		client = http.DefaultClient
	}
	if base == "" {
		base = kokoroRelease
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.stopFetch, w.fetched = cancel, make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		defer cancel()
		w.Engine.fetching(ctx, hostOf(base), "Kokoro, live voice's natural voice: its model and voices")
		err := fetchKokoro(ctx, client, base, dir)
		w.mu.Lock()
		w.fetching = false
		if err != nil {
			w.kokoroFailed = time.Now()
		}
		w.mu.Unlock()
	}(w.fetched)
	return false
}

// Close stops the worker.
func (w *Worker) Close() {
	w.mu.Lock()
	procs := w.procs
	w.procs, w.closed = [envCount]*workerProc{}, true
	stopFetch, fetched := w.stopFetch, w.fetched
	w.mu.Unlock()
	if stopFetch != nil {
		stopFetch()
		<-fetched
	}
	for _, j := range []*kittenJob{&w.kitten, &w.clone} {
		j.mu.Lock()
		cancel, done := j.cancel, j.done
		j.mu.Unlock()
		if cancel != nil {
			cancel()
			<-done
		}
	}
	for _, p := range procs {
		if p != nil {
			p.stop()
		}
	}
}

// stopEnv stops one environment's worker; it starts again when asked.
func (w *Worker) stopEnv(env int) {
	w.mu.Lock()
	p := w.procs[env]
	w.procs[env] = nil
	w.mu.Unlock()
	if p != nil {
		p.stop()
	}
}

func (w *Worker) ask(ctx context.Context, env int, req map[string]any) (workerAnswer, error) {
	p, err := w.running(ctx, env)
	if err != nil {
		return workerAnswer{}, err
	}
	p.mu.Lock()
	p.seq++
	id := strconv.Itoa(p.seq)
	answer := make(chan workerAnswer, 1)
	p.pending[id] = answer
	req["id"] = id
	line, _ := json.Marshal(req)
	_, err = p.stdin.Write(append(line, '\n'))
	p.mu.Unlock()
	if err != nil {
		p.forget(id)
		return workerAnswer{}, fmt.Errorf("speech stopped: %s", p.stderr.last(err))
	}
	select {
	case a := <-answer:
		w.touch(ctx, env)
		if a.Error != "" {
			return a, fmt.Errorf("speech failed: %s", a.Error)
		}
		return a, nil
	case <-p.exited:
		return workerAnswer{}, fmt.Errorf("speech stopped: %s", p.stderr.last(errors.New("the worker exited")))
	case <-ctx.Done():
		// The worker still answers; the answer is dropped.
		p.forget(id)
		return workerAnswer{}, ctx.Err()
	}
}

func (w *Worker) touch(ctx context.Context, env int) {
	if readying(ctx) {
		return
	}
	w.mu.Lock()
	w.lastUse[env] = time.Now()
	w.mu.Unlock()
}

// running is an environment's worker process, started when there's none.
func (w *Worker) running(ctx context.Context, env int) (*workerProc, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, errors.New("speech is stopping")
	}
	if p := w.procs[env]; p != nil {
		select {
		case <-p.exited:
			w.procs[env] = nil
		default:
			if !readying(ctx) {
				w.lastUse[env] = time.Now()
			}
			return p, nil
		}
	}
	e := w.Engine
	var py string
	var err error
	if env == envKitten || env == envClone {
		// Kitten's and cloning's environments are installed by their
		// Install, never here.
		spec, what := KittenSpec(), "kitten isn't installed"
		if env == envClone {
			spec, what = CloneSpec(), "voice cloning isn't installed"
		}
		st, ok := e.Python.(interface{ Status(pyenv.Spec) pyenv.Status })
		if !ok || !st.Status(spec).Installed {
			return nil, errors.New(what)
		}
		py = st.Status(spec).Python
	} else {
		py, err = e.ensure(ctx)
	}
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return nil, err
	}
	script := w.Script
	if script == nil {
		script = workerScript
	}
	path := filepath.Join(e.Dir, "worker.py")
	if err := os.WriteFile(path, script, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command(py, "-u", path)
	cmd.Dir = e.Dir
	cmd.Env = append(append(os.Environ(), e.Python.Env()...), "HF_HOME="+filepath.Join(e.Dir, "hf"), "HF_HUB_DISABLE_TELEMETRY=1", "HF_HUB_DISABLE_PROGRESS_BARS=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &workerProc{cmd: cmd, stdin: stdin, pending: map[string]chan workerAnswer{}, exited: make(chan struct{}), stderr: &tailBuffer{max: 4096}}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("speech couldn't start: %w", err)
	}
	go p.read(stdout)
	w.procs[env], w.lastUse[env] = p, time.Now()
	if readying(ctx) {
		// Nobody has used it yet, so it stops as soon as it isn't held.
		w.lastUse[env] = time.Time{}
	}
	go w.stopWhenIdle(env, p)
	return p, nil
}

func (p *workerProc) read(stdout io.Reader) {
	defer func() {
		_ = p.cmd.Wait()
		close(p.exited)
	}()
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 256<<20)
	for sc.Scan() {
		var a workerAnswer
		if json.Unmarshal(sc.Bytes(), &a) != nil {
			continue
		}
		p.mu.Lock()
		ch := p.pending[a.ID]
		delete(p.pending, a.ID)
		p.mu.Unlock()
		if ch != nil {
			ch <- a
		}
	}
}

func (p *workerProc) forget(id string) {
	p.mu.Lock()
	delete(p.pending, id)
	p.mu.Unlock()
}

func (p *workerProc) stop() {
	_ = p.stdin.Close()
	select {
	case <-p.exited:
	case <-time.After(3 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
}

func (w *Worker) idleAfter() time.Duration {
	if w.IdleAfter > 0 {
		return w.IdleAfter
	}
	return 10 * time.Minute
}

func (w *Worker) stopWhenIdle(env int, p *workerProc) {
	idle := w.idleAfter()
	tick := idle / 4
	if tick > time.Minute {
		tick = time.Minute
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-p.exited:
			return
		case <-t.C:
		}
		if w.Hold != nil && w.Hold() {
			continue
		}
		if w.stopIdle(env, p) {
			return
		}
	}
}

// stopIdle stops env's process p when nobody has used it for IdleAfter.
func (w *Worker) stopIdle(env int, p *workerProc) bool {
	w.mu.Lock()
	p.mu.Lock()
	busy := len(p.pending) > 0
	p.mu.Unlock()
	if w.procs[env] != p || busy || time.Since(w.lastUse[env]) < w.idleAfter() {
		w.mu.Unlock()
		return false
	}
	w.procs[env] = nil
	w.mu.Unlock()
	p.stop()
	return true
}

// tailBuffer keeps the end of the worker's error output, to say why it
// stopped.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) last(err error) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return lastLine(string(t.b), err)
}
