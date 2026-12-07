package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Each tool gets phrases that fit it (#1493).
func TestFillerKinds(t *testing.T) {
	for tool, want := range map[string]string{
		"internet.search": "web", "places.search": "web", "filesystem.read": "files",
		"spreadsheet.query": "data", "calendar.search": "calendar", "homeassistant.call": "home",
		"email.search": "messages", "git.log": "code", "image.generate": "media", "time.now": "other",
	} {
		if got := fillerKind(tool); got != want {
			t.Errorf("%s: %s, want %s", tool, got, want)
		}
	}
}

// 100+ phrases, every kind in every language, each a sentence of its own
// so it's spoken at once (#1493).
func TestFillerLibrary(t *testing.T) {
	total := 0
	for lang, set := range voiceFillers {
		for _, kind := range fillerKinds {
			list := set[kind]
			if len(list) < 6 {
				t.Errorf("%s %s has %d phrases", lang, kind, len(list))
			}
			seen := map[string]bool{}
			for _, s := range list {
				r := []rune(s)
				if !strings.ContainsRune(".!?。", r[len(r)-1]) {
					t.Errorf("%s %q doesn't end a sentence", lang, s)
				}
				if seen[s] {
					t.Errorf("%s %s has %q twice", lang, kind, s)
				}
				seen[s] = true
			}
			if lang == "en" {
				total += len(list)
			}
		}
	}
	if total < 100 {
		t.Fatalf("%d English phrases", total)
	}
}

// No phrase comes back until its pool is used up, never twice in a row,
// and a new chat doesn't open with the last one heard (#1493).
func TestFillersDontRepeat(t *testing.T) {
	ctx := context.Background()
	c := &voiceChat{ctx: ctx}
	none := contracts.VoiceFillers{}
	pool := voiceFillers["en"]["web"]
	said := map[string]bool{}
	for range pool {
		s := c.filler(none, "en", "web")
		if said[s] {
			t.Fatalf("%q again before the pool was used up", s)
		}
		said[s] = true
	}
	last := ""
	for i := 0; i < 40; i++ {
		s := c.filler(none, "en-US", "still")
		if s == last {
			t.Fatalf("%q twice in a row", s)
		}
		last = s
	}
	for i := 0; i < 20; i++ {
		next := &voiceChat{ctx: ctx}
		if s := next.filler(none, "en", "still"); s == last {
			t.Fatalf("a new chat opened with %q, the last one heard", s)
		} else {
			last = s
		}
	}
	if es := c.filler(none, "es-MX", "web"); !strings.ContainsAny(es, "áéíóúñ") && !strings.Contains(es, "busc") && !strings.Contains(es, "momento") {
		t.Fatalf("in Spanish: %q", es)
	}
	if got := c.filler(none, "sv", "files"); got == "" || !isASCII(got) {
		t.Fatalf("a language without phrases falls back to English: %q", got)
	}
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// A person's own phrases are added, or replace the built-in ones, in
// their language only (#1493).
func TestOwnFillers(t *testing.T) {
	own := contracts.VoiceFillers{Language: "en", Phrases: map[string][]string{"web": {"Let me ask the oracle."}}}
	if got := fillerPhrases(own, "en", "web"); len(got) != len(voiceFillers["en"]["web"])+1 {
		t.Fatalf("added: %d", len(got))
	}
	own.Replace = true
	if got := fillerPhrases(own, "en-GB", "web"); len(got) != 1 || got[0] != "Let me ask the oracle." {
		t.Fatalf("replaced: %q", got)
	}
	if got := fillerPhrases(own, "en", "files"); len(got) != len(voiceFillers["en"]["files"]) {
		t.Fatalf("a kind without own phrases keeps the built-in ones: %d", len(got))
	}
	if got := fillerPhrases(own, "de", "web"); len(got) != len(voiceFillers["de"]["web"]) {
		t.Fatalf("English phrases in a German answer: %q", got)
	}
	clean, err := cleanFillers(contracts.VoiceFillers{Phrases: map[string][]string{"still": {"  Nearly   there ", "Nearly there", ""}}})
	if err != nil || len(clean.Phrases["still"]) != 1 || clean.Phrases["still"][0] != "Nearly there." {
		t.Fatalf("cleaned: %v %v", clean, err)
	}
	if _, err := cleanFillers(contracts.VoiceFillers{Phrases: map[string][]string{"gossip": {"Ooh."}}}); err == nil {
		t.Fatal("an unknown kind was kept")
	}
}

func newFillerApp(t *testing.T) *App {
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	return a
}

// Own phrases are saved in settings and shown back (#1493).
func TestOwnFillersSetting(t *testing.T) {
	a := newFillerApp(t)
	ctx := context.Background()
	patch := map[string]any{"voice_fillers": map[string]any{"replace": true, "language": "en", "phrases": map[string]any{"web": []any{"Let me ask the oracle"}}}}
	if err := a.applySettingsPatch(ctx, patch); err != nil {
		t.Fatal(err)
	}
	view, err := a.settingsView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := view.VoiceFillers; !got.Replace || len(got.Phrases["web"]) != 1 || got.Phrases["web"][0] != "Let me ask the oracle." {
		t.Fatalf("saved: %+v", got)
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"voice_fillers": "lots"}); err == nil {
		t.Fatal("a string was taken")
	}
}

// A slow answer with no tool says nothing before it: the thinking bubbles
// keep the person company (#1493).
func TestNoFillerWithoutTool(t *testing.T) {
	a := newFillerApp(t)
	saved := stillAfter
	t.Cleanup(func() { stillAfter = saved })
	stillAfter = 20 * time.Millisecond
	a.StubReply = func(string, []pluginapi.ChatMessage) string {
		time.Sleep(300 * time.Millisecond)
		return "Otters hold hands while they sleep."
	}
	ctx := context.Background()
	chat := &voiceChat{app: a, ctx: ctx}
	var said strings.Builder
	if err := chat.Respond(ctx, "Tell me about otters.", func(s string) { said.WriteString(s) }); err != nil {
		t.Fatal(err)
	}
	<-chat.saving
	if got := said.String(); got != "Otters hold hands while they sleep." {
		t.Fatalf("a slow answer with no tool: %q", got)
	}
}
