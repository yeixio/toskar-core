package news

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The news in the App language (#794). toskar.ai writes it in English; the
// computer's own model translates each item when someone opens News in
// another language, in the background, and keeps it beside the copy. An item
// not translated yet, or that couldn't be, shows in English.

// What a view's Translation says.
const (
	// TranslationWorking: items are being translated; asking again shows more.
	TranslationWorking = "working"
	// TranslationFailed: some stay in English, as with no model to do it.
	TranslationFailed = "failed"
	// TranslationDone: every item it translates is in the language.
	TranslationDone = "done"
)

const (
	// translateMost is how many of the newest items are translated.
	translateMost = 30
	// translateRetry is how long after a failure another try starts.
	translateRetry = 15 * time.Minute
	// translateTimeout is how long one item may take, loading the model included.
	translateTimeout = 5 * time.Minute
	// longestTranslation bounds a translation, in times its source's length.
	longestTranslation = 4
)

// Translator translates the news into the languages the app is shown in.
type Translator struct {
	// Dir is where translations are kept, beside the news.
	Dir string
	// Translate writes text in lang, with the computer's own model.
	Translate func(ctx context.Context, text, lang string) (string, error)
	// Busy reports a chat being answered, which goes first. Nil means never.
	Busy func() bool
	Now  func() time.Time
	// Poll is how often Busy is asked again: a second when zero.
	Poll time.Duration

	mu      sync.Mutex
	working map[string]bool
	failed  map[string]time.Time
}

// translated is one item in another language. Of is its source, so an item
// toskar.ai rewrites is translated again.
type translated struct {
	Of      string `json:"of"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

func sourceOf(it Item) string {
	sum := sha256.Sum256([]byte(it.Title + "\n" + it.Summary))
	return hex.EncodeToString(sum[:12])
}

// Into is the view with the items translated so far, and starts on the rest.
// lang must be one of the app's languages.
func (t *Translator) Into(v View, lang string) View {
	if !v.Enabled || len(v.Items) == 0 || t.Translate == nil {
		return v
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	have := t.load(lang)
	items := make([]Item, len(v.Items))
	var missing []Item
	for i, it := range v.Items {
		items[i] = it
		if tr, ok := have[it.ID]; ok && tr.Of == sourceOf(it) {
			items[i].Title, items[i].Summary, items[i].Translated = tr.Title, tr.Summary, true
		} else if i < translateMost {
			missing = append(missing, it)
		}
	}
	v.Items = items
	switch {
	case len(missing) == 0:
		v.Translation = TranslationDone
	case t.working[lang]:
		v.Translation = TranslationWorking
	case t.now().Sub(t.failed[lang]) < translateRetry:
		v.Translation = TranslationFailed
	default:
		if t.working == nil {
			t.working, t.failed = map[string]bool{}, map[string]time.Time{}
		}
		t.working[lang] = true
		v.Translation = TranslationWorking
		keep := map[string]bool{}
		for _, it := range v.Items {
			keep[it.ID] = true
		}
		go t.run(missing, lang, keep)
	}
	return v
}

// run translates items one at a time, while nobody's chat is waiting, and
// stops at the first that fails: the next would too.
func (t *Translator) run(items []Item, lang string, keep map[string]bool) {
	var err error
	for _, it := range items {
		t.waitForQuiet()
		var tr translated
		if tr, err = t.one(it, lang); err != nil {
			break
		}
		t.mu.Lock()
		have := t.load(lang)
		have[it.ID] = tr
		// What's no longer in the news isn't kept.
		for id := range have {
			if !keep[id] {
				delete(have, id)
			}
		}
		err = t.save(lang, have)
		t.mu.Unlock()
		if err != nil {
			break
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.working, lang)
	if err != nil {
		t.failed[lang] = t.now()
	}
}

func (t *Translator) waitForQuiet() {
	poll := t.Poll
	if poll == 0 {
		poll = time.Second
	}
	for t.Busy != nil && t.Busy() {
		time.Sleep(poll)
	}
}

// one translates an item's title and summary together, so each has the
// other's context: the title on the first line, the summary below it.
func (t *Translator) one(it Item, lang string) (translated, error) {
	ctx, cancel := context.WithTimeout(context.Background(), translateTimeout)
	defer cancel()
	text := oneLine(it.Title) + "\n\n" + oneLine(it.Summary)
	out, err := t.Translate(ctx, text, lang)
	if err != nil {
		return translated{}, err
	}
	title, summary, ok := strings.Cut(strings.TrimSpace(out), "\n")
	tr := translated{Of: sourceOf(it), Title: strings.Trim(oneLine(title), "*# "), Summary: oneLine(summary)}
	if tr.Title == "" || (it.Summary != "" && (!ok || tr.Summary == "")) {
		return translated{}, errors.New("news: the model's translation has no title or no summary")
	}
	if utf8.RuneCountInString(out) > longestTranslation*utf8.RuneCountInString(text) {
		return translated{}, errors.New("news: the model wrote more than a translation")
	}
	return tr, nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (t *Translator) file(lang string) string {
	return filepath.Join(t.Dir, "news-"+lang+".json")
}

func (t *Translator) load(lang string) map[string]translated {
	out := map[string]translated{}
	if b, err := os.ReadFile(t.file(lang)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (t *Translator) save(lang string, all map[string]translated) error {
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(t.Dir, 0o700); err != nil {
		return err
	}
	tmp := t.file(lang) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, t.file(lang))
}

func (t *Translator) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}
