package gjallarhorn

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/locale"
)

type recordingChannel struct {
	mu   sync.Mutex
	got  []Notification
	name string
}

func (c *recordingChannel) Name() string { return c.name }

func (c *recordingChannel) Deliver(_ context.Context, n Notification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, n)
	return nil
}

func modelReady() *locale.Message {
	return &locale.Message{
		Title: locale.Key("notifications:notices.modelReady", nil),
		Body:  []locale.Text{locale.Key("notifications:notices.modelReadyBody", map[string]any{"model": "Qwen 2.5 7B"})},
	}
}

// A notice is stored with its message and English text, and written in the
// App language where it leaves the app: desktop notices, email, push, and
// webhooks (multilingual spec §22).
func TestNoticesAreWrittenInTheAppLanguage(t *testing.T) {
	ctx := context.Background()
	hub, _ := newHub(t)
	desktop := &recordingChannel{name: "desktop"}
	hub.channels["desktop"] = desktop
	settings := &memSettings{m: map[string]string{"ui_locale": "de"}}
	hub.SetSettings(settings)

	n, err := hub.Notify(ctx, Request{Category: CategoryModel, Severity: SeveritySuccess, Message: modelReady(), Channels: []string{"desktop"}})
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Model ready" || n.Body != "Qwen 2.5 7B finished downloading and is ready to use." {
		t.Fatalf("stored English text = %q / %q", n.Title, n.Body)
	}
	stored, err := hub.Get(ctx, n.ID)
	if err != nil || stored.Message == nil || stored.Message.Title.Key != "notifications:notices.modelReady" {
		t.Fatalf("stored message = %+v %v", stored.Message, err)
	}

	if len(desktop.got) != 1 {
		t.Fatalf("desktop got %d notices", len(desktop.got))
	}
	german := desktop.got[0]
	if german.Title == "Model ready" || german.Title == "" || !strings.Contains(german.Body, "Qwen 2.5 7B") {
		t.Fatalf("desktop notice is not in German: %q / %q", german.Title, german.Body)
	}

	// Email, push, and webhooks write their own words in the App language too.
	german.RepeatCount = 3
	email := string(emailMessage(EmailConfig{From: "y@example.com", To: []string{"me@example.com"}}, german, hub.now()))
	if strings.Contains(email, "Sent by Toskar") || !strings.Contains(email, "Toskar") {
		t.Fatalf("email footer is not in German:\n%s", email)
	}
	push := ntfyMessageFor(NtfyConfig{Topic: "t"}, german)
	if push.Message == "You have a new Toskar notification." {
		t.Fatalf("private push text is not in German: %q", push.Message)
	}
	payload := payloadFor(german)
	if payload.Language != "de" || payload.Message == nil || payload.Title != german.Title {
		t.Fatalf("webhook payload = %+v", payload)
	}

	// With the system language, text that leaves the app is in English.
	settings.m["ui_locale"] = ""
	if got := hub.localized(ctx, stored); got.Title != "Model ready" || payloadFor(got).Language != "en" {
		t.Fatalf("system language = %q, %q", got.Title, payloadFor(got).Language)
	}
}

// A notice written as text, such as an automation's result, keeps its text.
func TestTextNoticesStayAsTheyAre(t *testing.T) {
	ctx := context.Background()
	hub, _ := newHub(t)
	hub.SetSettings(&memSettings{m: map[string]string{"ui_locale": "ja"}})
	n, err := hub.Notify(ctx, Request{Title: "Morning price", Body: "The laptop is $420."})
	if err != nil {
		t.Fatal(err)
	}
	if got := hub.localized(ctx, n); got.Title != "Morning price" || got.Body != "The laptop is $420." {
		t.Fatalf("text notice = %q / %q", got.Title, got.Body)
	}
}

// A push reaches one person's phones, so it's written in their own App
// language, or the install's until they choose one (#1405).
func TestPushesAreWrittenInTheirPersonsLanguage(t *testing.T) {
	ctx := context.Background()
	hub, _ := newHub(t)
	settings := &memSettings{m: map[string]string{"ui_locale": "de", "ui_locale@sam": "fr"}}
	hub.SetSettings(settings)
	n := Notification{Message: modelReady(), PersonID: "sam"}
	if got := hub.localizedFor(ctx, n); got.lang != "fr" {
		t.Fatalf("Sam's push is in %q", got.lang)
	}
	n.PersonID = "ana"
	if got := hub.localizedFor(ctx, n); got.lang != "de" {
		t.Fatalf("Ana's push is in %q, not the install's", got.lang)
	}
	n.PersonID = "sam"
	if got := hub.localized(ctx, n); got.lang != "de" {
		t.Fatalf("email and webhooks are in %q, not the install's", got.lang)
	}
}

// A notice a model wrote in its owner's language reaches a destination the
// household shares in the install's, translated once (#1470); one in the
// install's language already, or from the catalog, goes as it is.
func TestModelWrittenNoticesAreTranslatedForSharedDestinations(t *testing.T) {
	ctx := context.Background()
	hub, _ := newHub(t)
	hub.SetSettings(&memSettings{m: map[string]string{"ui_locale": "de", "ui_locale@sam": "fr"}})
	calls := 0
	hub.SetTranslator(func(_ context.Context, text, lang string) (string, error) {
		calls++
		return "[" + lang + "] " + text, nil
	})
	n := Notification{ID: "n1", PersonID: "sam", Title: "Visite", Body: "Un livreur a déposé un colis."}
	got := hub.shared(ctx, n)
	if got.Body != "[de] Un livreur a déposé un colis." || got.Title != "[de] Visite" {
		t.Fatalf("shared copy: %q / %q", got.Title, got.Body)
	}
	hub.shared(ctx, n)
	if calls != 2 {
		t.Fatalf("translated %d times, want once per part", calls)
	}
	if got := hub.shared(ctx, Notification{ID: "n2", PersonID: "ana", Body: "Ein Paket kam."}); got.Body != "Ein Paket kam." {
		t.Fatalf("already in the install's language, yet %q", got.Body)
	}
	if got := hub.shared(ctx, Notification{ID: "n3", PersonID: "sam", Message: modelReady()}); strings.HasPrefix(got.Body, "[") {
		t.Fatalf("a catalog notice was translated: %q", got.Body)
	}
}

// An automation's own words reach a shared destination in the install's
// language even for the Owner, whose language is the install's: a model
// can write in English for a German household, and an automation's notice
// carries its words inside a catalog message (#1470, found in the 1.16
// simulator run).
func TestAutomationWordsAreTranslatedForTheOwner(t *testing.T) {
	ctx := context.Background()
	hub, _ := newHub(t)
	hub.SetSettings(&memSettings{m: map[string]string{"ui_locale": "de"}})
	hub.SetTranslator(func(_ context.Context, text, lang string) (string, error) {
		return "[" + lang + "] " + text, nil
	})
	words := "Please remember to drink water today."
	n := Notification{ID: "n1", PersonID: auth.OwnerID, Message: &locale.Message{
		Title: locale.Key("notifications:notices.automationUnnamed", nil),
		Body:  []locale.Text{locale.Literal(words)},
	}}
	got := hub.shared(ctx, n)
	if !strings.Contains(got.Body, "[de] "+words) {
		t.Fatalf("the automation's words: %q", got.Body)
	}
	if strings.HasPrefix(got.Title, "[") {
		t.Fatalf("the catalog title was translated: %q", got.Title)
	}
	if got := hub.shared(ctx, Notification{ID: "n2", PersonID: auth.OwnerID, Body: "Bitte denk daran, heute Wasser zu trinken."}); strings.HasPrefix(got.Body, "[") {
		t.Fatalf("German words were translated: %q", got.Body)
	}
}
