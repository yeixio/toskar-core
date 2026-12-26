package speech

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/pyenv"
)

// Kitten TTS 2 mini (#1304) is a voice engine an Admin chooses to install:
// 15 languages here and over 100 voices, many in languages where Piper sounds flat.
// The model, its voices, and the kittenml package are Apache-2.0; the
// larger Kitten TTS 2 is under another license and isn't offered (#1319).
// It runs in its own Python environment, since kittenml needs PyTorch for
// its English pronunciation, which the speech environment doesn't carry.

// KittenRepo is the model's Hugging Face repository, and kittenRevision the
// commit it's downloaded at, so what's installed is what was tested.
const (
	KittenRepo     = "KittenML/kitten-tts-2-mini"
	kittenRevision = "8e89ae2a718ee4bb893c67d67657e520e6112faf"
)

// KittenCredit is the credit shown wherever a Kitten voice is used.
const KittenCredit = "Powered by KittenML"

// KittenURL is the model's page, with its license.
const KittenURL = "https://huggingface.co/" + KittenRepo

// KittenRequirements are the Kitten environment's packages. kittenml's
// English needs spaCy's small English model, which it would otherwise
// download with pip on first use, which the environment hasn't got.
var KittenRequirements = []string{
	"kittenml==0.9.8",
	"en_core_web_sm @ https://github.com/explosion/spacy-models/releases/download/en_core_web_sm-3.8.0/en_core_web_sm-3.8.0-py3-none-any.whl",
}

// KittenSpec is Kitten's Python environment. PyTorch's CPU build is enough
// for the pronunciation model, and much smaller. Its packages aren't kept
// in uv's cache, which would hold a second 1.3 GB copy that removing Kitten
// leaves behind.
func KittenSpec() pyenv.Spec { return kittenSpecFor(KittenVersion()) }

// kittenSpecFor is the environment for one kittenml version. The version
// this Toskar was built with keeps the plain name; a newer one gets its own
// environment beside it, so the old one keeps speaking until the new one
// has read a test sentence (#1574).
func kittenSpecFor(version string) pyenv.Spec {
	name := "speech-kitten"
	reqs := KittenRequirements
	if version != "" && version != KittenPinned() {
		name += "-" + version
		reqs = append([]string(nil), KittenRequirements...)
		for i, r := range reqs {
			if strings.HasPrefix(r, "kittenml==") {
				reqs[i] = "kittenml==" + version
			}
		}
	}
	return pyenv.Spec{Name: name, Requirements: reqs, InstallArgs: []string{"--torch-backend=cpu", "--no-cache"}}
}

// KittenPinned is the kittenml version this Toskar was built with.
func KittenPinned() string {
	for _, r := range KittenRequirements {
		if v, ok := strings.CutPrefix(r, "kittenml=="); ok {
			return v
		}
	}
	return ""
}

// kittenVersion is the kittenml version in use, when an update moved it
// past the pinned one.
var kittenVersion atomic.Value

// SetKittenVersion sets the kittenml version in use; "" is the pinned one.
func SetKittenVersion(v string) { kittenVersion.Store(strings.TrimSpace(v)) }

// KittenVersion is the kittenml version in use.
func KittenVersion() string {
	if v, _ := kittenVersion.Load().(string); v != "" {
		return v
	}
	return KittenPinned()
}

// ErrKittenCanary is a newer Kitten that didn't read the test sentence, so
// the one before it stays.
var ErrKittenCanary = errors.New("the newer Kitten didn't read a test sentence")

// UpdateKitten installs kittenml version beside the one in use, reads a
// test sentence with it, and keeps it when that works. When it doesn't, the
// one before comes back and the new environment is removed. Kitten must
// be installed already.
func (w *Worker) UpdateKitten(ctx context.Context, version string) error {
	old := KittenVersion()
	if version == "" || version == old {
		return nil
	}
	if !w.Engine.kittenInstalled() {
		return errors.New("kitten isn't installed")
	}
	next := kittenSpecFor(version)
	if _, err := w.Engine.Python.Ensure(ctx, next, nil); err != nil {
		w.removeEnv(next.Name)
		return fmt.Errorf("couldn't install Kitten %s: %w", version, err)
	}
	SetKittenVersion(version)
	w.stopEnv(envKitten)
	audio, _, err := w.speakKitten(ctx, "Hello.", KittenVoiceID("en", w.firstKittenKey("en")))
	if err == nil && len(audio) == 0 {
		err = errors.New("no sound")
	}
	if err != nil {
		SetKittenVersion(old)
		w.stopEnv(envKitten)
		w.removeEnv(next.Name)
		return fmt.Errorf("%w (Kitten %s, so %s stays): %v", ErrKittenCanary, version, old, err)
	}
	if prev := kittenSpecFor(old).Name; prev != next.Name {
		w.removeEnv(prev)
	}
	return nil
}

func (w *Worker) removeEnv(name string) {
	if r, ok := w.Engine.Python.(interface{ Remove(string) error }); ok {
		_ = r.Remove(name)
	}
}

// kittenFiles are the files downloaded, about 140 MB: the ONNX model, the
// voices of the languages offered, and the pronunciation files, not the
// 4-bit model or the 327 MB PyTorch weights.
func kittenFiles() []string {
	files := []string{"config.json", "vocab.json", "kitten_tts_2_mini.onnx", "g2p/*", "g2p/**", "README.md"}
	for _, l := range kittenLanguages {
		files = append(files, "voices_"+l+".npz")
	}
	return files
}

// KittenVoiceRe is a Kitten voice, such as kitten:en:eleanor: its language
// and its key in the model's voices.
var KittenVoiceRe = regexp.MustCompile(`^kitten:([a-z]{2}):([a-z0-9_]{1,40})$`)

// KittenVoiceID is the voice name for a Kitten voice in lang.
func KittenVoiceID(lang, key string) string { return "kitten:" + lang + ":" + key }

// kittenDir holds the downloaded model.
func (e *Engine) kittenDir() string { return filepath.Join(e.Dir, "kitten-2-mini") }

// kittenReadyFile marks a finished download, with its revision.
func (e *Engine) kittenReadyFile() string { return filepath.Join(e.kittenDir(), ".toskar-ready") }

// KittenVoice is one of the model's voices.
type KittenVoice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Language    string `json:"language"`
}

type kittenConfig struct {
	Languages map[string]json.RawMessage `json:"languages"`
	Voices    map[string][]struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"voices"`
}

// kittenVoices reads the model's voices, by language; nil when it isn't
// installed.
func (e *Engine) kittenVoices() map[string][]KittenVoice {
	if !e.kittenInstalled() {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(e.kittenDir(), "config.json"))
	if err != nil {
		return nil
	}
	var c kittenConfig
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	out := map[string][]KittenVoice{}
	for lang := range c.Languages {
		if !kittenSpeaksLanguage(lang) {
			continue
		}
		for _, v := range c.Voices[lang] {
			if !KittenVoiceRe.MatchString(KittenVoiceID(lang, v.Key)) {
				continue
			}
			out[lang] = append(out[lang], KittenVoice{ID: KittenVoiceID(lang, v.Key), Name: v.Name, Description: v.Description, Language: lang})
		}
	}
	return out
}

// kittenInstalled is whether the environment and the model are both here.
func (e *Engine) kittenInstalled() bool {
	b, err := os.ReadFile(e.kittenReadyFile())
	if err != nil || strings.TrimSpace(string(b)) != kittenRevision {
		return false
	}
	st, ok := e.Python.(interface{ Status(pyenv.Spec) pyenv.Status })
	return ok && st.Status(KittenSpec()).Installed
}

// kittenSpeaks is the Kitten voice for lang, the first of its voices, or
// "" when Kitten isn't installed or doesn't speak it.
func (e *Engine) kittenSpeaks(lang string) string {
	base, _, _ := strings.Cut(strings.ToLower(lang), "-")
	vs := e.kittenVoices()[base]
	if len(vs) == 0 {
		return ""
	}
	return vs[0].ID
}

// KittenState is where Kitten's install is.
type KittenState string

const (
	KittenAbsent     KittenState = "not_installed"
	KittenInstalling KittenState = "installing"
	KittenInstalled  KittenState = "installed"
	KittenFailed     KittenState = "failed"
)

// KittenStatus is Kitten's install, for the Voice settings.
type KittenStatus struct {
	State KittenState `json:"state"`
	// Stage is what an install is doing: program, voices, warming, or
	// listening.
	Stage string `json:"stage,omitempty"`
	Error string `json:"error,omitempty"`
	// Unavailable is why it can't be installed here.
	Unavailable string `json:"unavailable,omitempty"`
	Credit      string `json:"credit"`
	URL         string `json:"url"`
	License     string `json:"license"`
	// Languages are the languages it speaks once installed.
	Languages []string `json:"languages"`
}

// kittenLanguages are the languages Kitten TTS 2 mini speaks here. Its
// Japanese needs pyopenjtalk, which has no wheel for macOS and is built
// with a C++ compiler most computers don't have, so it's left out (#1319).
var kittenLanguages = strings.Fields("da de en es fi fr hi it ko nl pt ru sv sw tr")

func kittenSpeaksLanguage(lang string) bool {
	for _, l := range kittenLanguages {
		if l == lang {
			return true
		}
	}
	return false
}

// kittenJob is an install in progress, or the last one's failure.
type kittenJob struct {
	mu      sync.Mutex
	running bool
	stage   string
	err     string
	cancel  context.CancelFunc
	done    chan struct{}
}

// KittenStatus reports Kitten's install.
func (w *Worker) KittenStatus() KittenStatus {
	st := KittenStatus{State: KittenAbsent, Credit: KittenCredit, URL: KittenURL, License: "Apache-2.0", Languages: kittenLanguages}
	j := &w.kitten
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case j.running:
		st.State, st.Stage = KittenInstalling, j.stage
	case w.Engine.kittenInstalled():
		st.State = KittenInstalled
	case j.err != "":
		st.State, st.Error = KittenFailed, j.err
	}
	if st.State != KittenInstalled {
		st.Unavailable = w.Engine.Python.Unavailable(KittenSpec())
	}
	return st
}

// InstallKitten starts installing Kitten in the background: its Python
// environment, then the model. It does nothing while an install runs.
func (w *Worker) InstallKitten() error {
	if why := w.Engine.Python.Unavailable(KittenSpec()); why != "" {
		return errors.New(why)
	}
	j := &w.kitten
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running || w.Engine.kittenInstalled() {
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
		err := w.installKitten(ctx, func(stage string) {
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

func (w *Worker) installKitten(ctx context.Context, stage func(string)) error {
	if _, err := w.Engine.Python.Ensure(ctx, KittenSpec(), nil); err != nil {
		return fmt.Errorf("couldn't install Kitten's program: %w", err)
	}
	stage("voices")
	dir := w.Engine.kittenDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	w.Engine.fetching(ctx, "Hugging Face Hub", "Kitten voices ("+KittenRepo+")")
	if err := outbound.Program(); err != nil {
		return err
	}
	if _, err := w.ask(ctx, envKitten, map[string]any{"op": "fetch", "repo": KittenRepo, "revision": kittenRevision,
		"dir": dir, "patterns": kittenFiles()}); err != nil {
		return fmt.Errorf("couldn't download Kitten's voices: %w", err)
	}
	if err := os.WriteFile(w.Engine.kittenReadyFile(), []byte(kittenRevision+"\n"), 0o600); err != nil {
		return err
	}
	// The first English sentence loads the pronunciation models and
	// compiles the program, about 20 seconds once: done here, so the first
	// visitor at the door isn't kept waiting. A failure here isn't the
	// install's; speaking says so later.
	stage("warming")
	_, _, _ = w.speakKitten(ctx, "Hello.", KittenVoiceID("en", w.firstKittenKey("en")))
	// Live voice also listens: a second of silence sets up the speech
	// program and downloads its listening model now, so installing Kitten
	// leaves voice mode ready instead of a first turn that waits for
	// downloads (#667). Like warming, a failure here isn't the install's.
	stage("listening")
	_, _ = w.Transcribe(ctx, make([]byte, 2*16000), "fast", "en")
	return nil
}

// firstKittenKey is lang's first Kitten voice's key.
func (w *Worker) firstKittenKey(lang string) string {
	if vs := w.Engine.kittenVoices()[lang]; len(vs) > 0 {
		return KittenVoiceRe.FindStringSubmatch(vs[0].ID)[2]
	}
	return ""
}

// RemoveKitten stops Kitten and deletes its model and environment.
func (w *Worker) RemoveKitten() error {
	j := &w.kitten
	j.mu.Lock()
	cancel, done := j.cancel, j.done
	j.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	w.stopEnv(envKitten)
	j.mu.Lock()
	j.err = ""
	j.mu.Unlock()
	if err := os.RemoveAll(w.Engine.kittenDir()); err != nil {
		return err
	}
	if r, ok := w.Engine.Python.(interface{ Remove(string) error }); ok {
		return r.Remove(KittenSpec().Name)
	}
	return nil
}

// speakKitten reads text in a Kitten voice.
func (w *Worker) speakKitten(ctx context.Context, text, voice string) ([]byte, int, error) {
	m := KittenVoiceRe.FindStringSubmatch(voice)
	if m == nil {
		return nil, 0, fmt.Errorf("%q is not a Kitten voice", voice)
	}
	key := m[2]
	name := key
	for _, v := range w.Engine.kittenVoices()[m[1]] {
		if v.ID == voice {
			name = v.Name
		}
	}
	a, err := w.ask(ctx, envKitten, withSpeed(ctx, map[string]any{"op": "speak", "engine": "kitten", "text": text, "voice": name,
		"lang": m[1], "model": w.Engine.kittenDir()}))
	if err != nil {
		return nil, 0, err
	}
	return decodePCM(ctx, a)
}

// VoiceChoice is a language and the voices it can be read in, for the
// Voice settings.
type VoiceChoice struct {
	Language string `json:"language"`
	// Voice is the voice an Admin chose, "" for automatic.
	Voice string `json:"voice"`
	// Automatic is the voice used when none is chosen.
	Automatic string        `json:"automatic"`
	Voices    []VoiceOption `json:"voices"`
}

// VoiceOption is one voice to choose from.
type VoiceOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Engine is clone, kitten, kokoro, or piper.
	Engine string `json:"engine"`
	// Standard is a voice named only for the recordings it was made from,
	// such as Piper's news_tts or mls: Name is then "Standard", which the
	// apps say in their language (#1342).
	Standard bool `json:"standard,omitempty"`
}

// VoiceChoices are the languages read-aloud speaks and their voices, with
// the voice chosen for each by chosen.
func (w *Worker) VoiceChoices(chosen func(lang string) string) []VoiceChoice {
	langs := map[string]bool{}
	for l := range voices {
		langs[l] = true
	}
	kitten := w.Engine.kittenVoices()
	// Voices made from a recording read every language cloning speaks
	// that read-aloud has (#1319), once cloning is installed.
	cloning, cloned := w.Engine.cloneInstalled(), w.Engine.clonedVoices()
	for l := range kitten {
		langs[l] = true
	}
	out := make([]VoiceChoice, 0, len(langs))
	for l := range langs {
		c := VoiceChoice{Language: l, Automatic: w.automaticVoice(l)}
		if chosen != nil {
			c.Voice = chosen(l)
		}
		for _, v := range kitten[l] {
			c.Voices = append(c.Voices, VoiceOption{ID: v.ID, Name: v.Name, Description: v.Description, Engine: "kitten"})
		}
		if cloning && cloneSpeaksLanguage(l) {
			for _, v := range cloned {
				c.Voices = append(c.Voices, VoiceOption{ID: v.ID, Name: v.Name, Engine: "clone"})
			}
		}
		if v, ok := naturalVoices[l]; ok && !w.Plain {
			c.Voices = append(c.Voices, VoiceOption{ID: v, Name: kokoroName(v), Engine: "kokoro"})
		}
		if v, ok := voices[l]; ok {
			opt := VoiceOption{ID: v, Name: piperName(v), Engine: "piper"}
			if datasetVoice(v) {
				opt.Name, opt.Standard = "Standard", true
			}
			c.Voices = append(c.Voices, opt)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Language < out[j].Language })
	return out
}

// ValidVoice says whether voice can be chosen for lang.
func (w *Worker) ValidVoice(lang, voice string) bool {
	for _, c := range w.VoiceChoices(nil) {
		if c.Language != lang {
			continue
		}
		for _, v := range c.Voices {
			if v.ID == voice {
				return true
			}
		}
	}
	return false
}

// automaticVoice is the voice lang is read in when none is chosen: Kokoro
// where it speaks the language, then Kitten when it's installed, then
// Piper.
func (w *Worker) automaticVoice(lang string) string {
	if v, ok := NaturalVoiceFor(lang); ok && !w.Plain {
		return v
	}
	if v := w.Engine.kittenSpeaks(lang); v != "" {
		return v
	}
	v, _ := VoiceFor(lang)
	return v
}

// datasetSpeakers are Piper voices named for the recordings they were made
// from, not a speaker: "Mls" or "News tts" mean nothing to people (#1342).
var datasetSpeakers = map[string]bool{
	"news_tts": true, "mls": true, "kss": true, "nst": true, "dfki": true, "vais1000": true,
	"ukrainian_tts": true, "davefx": true, "talesyntese": true,
}

// datasetVoice reports a Piper voice named for its recordings.
func datasetVoice(v string) bool {
	parts := strings.Split(v, "-")
	return len(parts) >= 2 && datasetSpeakers[parts[1]]
}

// kokoroName is a Kokoro voice's name: af_heart is Heart.
func kokoroName(v string) string {
	_, n, _ := strings.Cut(v, "_")
	return titleWord(n)
}

// piperName is a Piper voice's name: de_DE-thorsten-medium is Thorsten.
func piperName(v string) string {
	parts := strings.Split(v, "-")
	if len(parts) < 2 {
		return v
	}
	return titleWord(strings.ReplaceAll(parts[1], "_", " "))
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// VoiceSettings are the Voice settings: Kitten's install and each
// language's voice.
type VoiceSettings struct {
	Kitten KittenStatus `json:"kitten"`
	// Cloning is making voices from recordings (#1319).
	Cloning   CloneStatus   `json:"cloning"`
	Languages []VoiceChoice `json:"languages"`
	// Needs are the models voice mode and the doorbell still need on this
	// computer, each with one to install (#667).
	Needs []ModelNeed `json:"needs"`
}

// ModelNeed is a kind of model nothing installed here does: chat, to answer
// in voice mode, or vision, to look at a camera. Model is the one that fits
// this computer best to install, or empty when none fits.
type ModelNeed struct {
	Ability   string `json:"ability"`
	Model     string `json:"model,omitempty"`
	Name      string `json:"name,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// Settings is the Voice settings, with the voices chosen by chosen.
func (w *Worker) Settings(chosen func(lang string) string) VoiceSettings {
	return VoiceSettings{Kitten: w.KittenStatus(), Cloning: w.CloneStatus(), Languages: w.VoiceChoices(chosen), Needs: []ModelNeed{}}
}
