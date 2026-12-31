package speech

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/yeixio/toskar-core/internal/replylang"
)

// Keeping the voice ready: a visitor at a door can't wait for a voice to
// load, about ten seconds for a cloned one, so whoever answers a door has
// the worker held (Worker.Hold) and loaded ahead (Readying). What's only
// held gives its memory back at once when something else needs it.

type readyingKey struct{}

// Readying marks what's asked of the worker under ctx as loading ahead of
// need, not use: it doesn't start IdleAfter again.
func Readying(ctx context.Context) context.Context {
	return context.WithValue(ctx, readyingKey{}, true)
}

func readying(ctx context.Context) bool {
	on, _ := ctx.Value(readyingKey{}).(bool)
	return on
}

type gaveWayKey struct{}

// NoteGaveWay has Speak set gave when another voice read in place of the
// one wanted, which couldn't then: a caller that keeps what was read
// shouldn't keep that.
func NoteGaveWay(ctx context.Context, gave *atomic.Bool) context.Context {
	return context.WithValue(ctx, gaveWayKey{}, gave)
}

func gaveWay(ctx context.Context) {
	if gave, ok := ctx.Value(gaveWayKey{}).(*atomic.Bool); ok {
		gave.Store(true)
	}
}

// chosen is the voice an Admin chose for the language text is read in, or
// "" for automatic.
func (w *Worker) chosen(text, language string) string {
	if w.Choice == nil {
		return ""
	}
	if language == "" {
		language, _ = replylang.Detect(text)
	}
	if language == "" {
		// A sentence of only names or titles doesn't say its language;
		// it's read as English, as the automatic voice would.
		language = "en"
	}
	base, _, _ := strings.Cut(strings.ToLower(language), "-")
	return w.Choice(base)
}

// Wanted is the voice Speak would read text in, and its speed (0 is
// normal): voice itself, or else the person's persona's or the language's
// chosen one. "" is the language's automatic voice.
func (w *Worker) Wanted(ctx context.Context, text, voice, language string) (string, float64) {
	ctx, voice = w.persona(ctx, text, voice, language)
	if voice == "" {
		voice = w.chosen(text, language)
	}
	return voice, speedOf(ctx)
}

// Running reports whether the processes that hear, and that read voice in
// language, are both up.
func (w *Worker) Running(voice, language string) bool {
	if voice == "" {
		base, _, _ := strings.Cut(strings.ToLower(language), "-")
		voice = w.automaticVoice(base)
	}
	env := envSpeech
	switch {
	case CloneVoiceRe.MatchString(voice):
		env = envClone
	case KittenVoiceRe.MatchString(voice):
		env = envKitten
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range []int{envSpeech, env} {
		p := w.procs[e]
		if p == nil {
			return false
		}
		select {
		case <-p.exited:
			return false
		default:
		}
	}
	return true
}

// StopIdle stops now the processes nobody has used for IdleAfter, which
// only Hold was keeping.
func (w *Worker) StopIdle() {
	w.mu.Lock()
	procs := w.procs
	w.mu.Unlock()
	for env, p := range procs {
		if p != nil {
			w.stopIdle(env, p)
		}
	}
}
