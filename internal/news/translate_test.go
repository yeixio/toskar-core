package news

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func twoItems() View {
	return View{Enabled: true, Items: []Item{
		{ID: "a", Title: "New model", Summary: "It is small."},
		{ID: "b", Title: "New runtime", Summary: "It is fast."},
	}}
}

// settle asks until the translation isn't being worked on.
func settle(t *testing.T, tr *Translator, v View, lang string) View {
	t.Helper()
	for range 500 {
		if out := tr.Into(v, lang); out.Translation != TranslationWorking {
			return out
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("still translating")
	return View{}
}

func shout(_ context.Context, text, lang string) (string, error) {
	return "**" + lang + "** " + strings.ToUpper(text), nil
}

// The news shows in English at once, then in the App language, which is
// kept: a restart translates nothing again, and a rewritten item is redone.
func TestTranslatesTheNews(t *testing.T) {
	dir := t.TempDir()
	tr := &Translator{Dir: dir, Translate: shout}
	first := tr.Into(twoItems(), "fr")
	if first.Translation != TranslationWorking || first.Items[0].Title != "New model" || first.Items[0].Translated {
		t.Fatalf("first: %+v", first)
	}
	v := settle(t, tr, twoItems(), "fr")
	if v.Translation != TranslationDone || !v.Items[1].Translated || v.Items[1].Title != "fr** NEW RUNTIME" || v.Items[1].Summary != "IT IS FAST." {
		t.Fatalf("done: %+v", v)
	}

	var mu sync.Mutex
	var asked []string
	again := &Translator{Dir: dir, Translate: func(ctx context.Context, text, lang string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, text)
		return shout(ctx, text, lang)
	}}
	changed := twoItems()
	changed.Items[1].Summary = "It is faster."
	if v := settle(t, again, changed, "fr"); v.Translation != TranslationDone || v.Items[1].Summary != "IT IS FASTER." {
		t.Fatalf("changed: %+v", v)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"New runtime\n\nIt is faster."}) {
		t.Fatalf("asked %q", asked)
	}
}

// With no model, or one that answers with something else, the news stays in
// English, says so, and isn't tried again at every look.
func TestUntranslatedNewsStaysInEnglish(t *testing.T) {
	for name, answer := range map[string]func() (string, error){
		"no model":     func() (string, error) { return "", errors.New("no model installed") },
		"nothing":      func() (string, error) { return " ", nil },
		"title only":   func() (string, error) { return "Titre", nil },
		"an essay":     func() (string, error) { return "Titre\n\n" + strings.Repeat("bla ", 100), nil },
		"blank lines":  func() (string, error) { return "Titre\n\n\n", nil },
		"no title yet": func() (string, error) { return "**\n\nRésumé", nil },
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			var mu sync.Mutex
			tries := 0
			tr := &Translator{Dir: t.TempDir(), Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
				Translate: func(context.Context, string, string) (string, error) {
					mu.Lock()
					defer mu.Unlock()
					tries++
					return answer()
				}}
			v := settle(t, tr, twoItems(), "fr")
			if v.Translation != TranslationFailed || v.Items[0].Title != "New model" || v.Items[0].Translated {
				t.Fatalf("%+v", v)
			}
			tr.Into(twoItems(), "fr")
			mu.Lock()
			if tries != 1 {
				t.Errorf("tried %d times", tries)
			}
			now = now.Add(translateRetry + time.Second)
			mu.Unlock()
			if v := tr.Into(twoItems(), "fr"); v.Translation != TranslationWorking {
				t.Errorf("not tried again later: %+v", v)
			}
			settle(t, tr, twoItems(), "fr")
		})
	}
}

// Someone's chat goes first.
func TestTranslationWaitsForChats(t *testing.T) {
	var mu sync.Mutex
	busy, during := true, false
	tr := &Translator{Dir: t.TempDir(), Poll: time.Millisecond,
		Busy: func() bool { mu.Lock(); defer mu.Unlock(); return busy },
		Translate: func(ctx context.Context, text, lang string) (string, error) {
			mu.Lock()
			during = during || busy
			mu.Unlock()
			return shout(ctx, text, lang)
		}}
	tr.Into(twoItems(), "fr")
	time.Sleep(20 * time.Millisecond)
	if v := tr.Into(twoItems(), "fr"); v.Translation != TranslationWorking || v.Items[0].Translated {
		t.Fatalf("while busy: %+v", v)
	}
	mu.Lock()
	busy = false
	mu.Unlock()
	settle(t, tr, twoItems(), "fr")
	if during {
		t.Fatal("translated while a chat was being answered")
	}
}

// News that's off has nothing to translate.
func TestOffIsNotTranslated(t *testing.T) {
	tr := &Translator{Dir: t.TempDir(), Translate: shout}
	if v := tr.Into(View{Items: []Item{}}, "fr"); v.Translation != "" {
		t.Fatalf("%+v", v)
	}
}
