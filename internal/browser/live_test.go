package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const signIn = `<!doctype html><html><head><title>Sign in</title><style>body{margin:0}input,button,a{position:absolute;left:0;width:300px;height:40px;box-sizing:border-box}</style></head>
<body><form action="/account" method="post"><input style="top:0" name="user" placeholder="Email"><input style="top:50px" type="password" name="pw" placeholder="Password"><button style="top:100px">Sign in</button></form>
<a style="top:150px" target="_blank" href="/terms">Terms</a><button style="top:200px" onclick="window.open('/help')">Help</button></body></html>`

// signInSite is a site whose sign-in a person has to do.
func signInSite(t *testing.T) (*Manager, string, context.Context) {
	t.Helper()
	m := &Manager{WorkDir: t.TempDir(), Guard: &Guard{Allow: func(host string) bool { return host == "127.0.0.1" }}}
	if ok, why := m.Available(); !ok {
		t.Skip(why)
	}
	limit := startLimit
	startLimit = 2 * time.Minute
	t.Cleanup(func() { startLimit = limit })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, signIn)
		case "/account":
			if r.FormValue("user") != "fern@example.com" || r.FormValue("pw") != "Hunter 2é" {
				http.Error(w, fmt.Sprintf("wrong: %q %q", r.FormValue("user"), r.FormValue("pw")), http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `<html><head><title>Account</title></head><body><main><p>Welcome back</p><a href="/terms">Orders</a></main></body></html>`)
		case "/terms", "/help":
			fmt.Fprintf(w, `<html><head><title>%s</title></head><body><main>Words</main></body></html>`, strings.TrimPrefix(r.URL.Path, "/"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(m.CloseAll)
	return m, srv.URL, artifacts.WithConversation(context.Background(), "c1")
}

func click(x, y float64) []contracts.BrowserInput {
	return []contracts.BrowserInput{{Type: "move", X: x, Y: y}, {Type: "down", X: x, Y: y, Clicks: 1}, {Type: "up", X: x, Y: y, Clicks: 1}}
}

// until looks at the page until it's as wanted.
func until(t *testing.T, m *Manager, key, what string, want func(contracts.BrowserView) bool) contracts.BrowserView {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	var v contracts.BrowserView
	after := int64(0)
	for time.Now().Before(deadline) {
		v = m.View(context.Background(), key, after, time.Second)
		if want(v) {
			return v
		}
		if after = v.Version; !v.Open {
			time.Sleep(10 * time.Millisecond)
		}
	}
	v.Frame = fmt.Sprint(len(v.Frame), " bytes")
	t.Fatalf("%s: %+v", what, v)
	return v
}

// A person watches Toskar's page, is asked to sign in, takes over, types
// what Toskar never does, and hands the page back (#1370).
func TestBrowseTogether(t *testing.T) {
	m, base, ctx := signInSite(t)
	const k = "c1"
	if v := m.View(ctx, k, 0, time.Second); v.Open {
		t.Fatalf("open before anything was: %+v", v)
	}
	s, err := m.Open(ctx, k, base+"/")
	if err != nil {
		t.Fatal(err)
	}
	v := until(t, m, k, "a picture", func(v contracts.BrowserView) bool { return v.Frame != "" && v.Title == "Sign in" })
	if raw, err := base64.StdEncoding.DecodeString(v.Frame); err != nil || len(raw) < 1000 || string(raw[:2]) != "\xff\xd8" {
		t.Fatalf("the picture is no JPEG: %d bytes, %v", len(raw), err)
	}
	if v.URL != base+"/" || v.Width != viewWidth || v.TakenOver || v.Doing != "" {
		t.Fatalf("view %+v", v)
	}
	// Nothing new: it waits, then answers without a picture.
	if again := m.View(ctx, k, 1<<40, 50*time.Millisecond); again.Frame != "" || !again.Open {
		t.Fatalf("nothing new %+v", again)
	}
	if err := m.Input(k, click(10, 10)); !errors.Is(err, ErrNotTakenOver) {
		t.Fatalf("clicked while Toskar has the page: %v", err)
	}

	type result struct {
		out map[string]any
		err error
	}
	handed := make(chan result, 1)
	go func() {
		out, err := HandoverTool{tool{m}}.Execute(ctx, map[string]any{"reason": "Sign in to your account"})
		handed <- result{out, err}
	}()
	until(t, m, k, "asked", func(v contracts.BrowserView) bool { return v.Asked == "Sign in to your account" })
	if v, err := m.TakeOver(ctx, k); err != nil || !v.TakenOver {
		t.Fatalf("take over %+v, %v", v, err)
	}
	// Toskar waits while the person has the page.
	stale := make(chan result, 1)
	email := refOf(t, s, "Email")
	go func() {
		out, err := TypeTool{tool{m}}.Execute(ctx, map[string]any{"ref": email, "text": "toskar", "submit": true})
		stale <- result{out, err}
	}()

	var keys []contracts.BrowserInput
	keys = append(keys, click(100, 20)...)
	keys = append(keys, contracts.BrowserInput{Type: "text", Text: "fern@example.com"},
		contracts.BrowserInput{Type: "keydown", Key: "Tab", Code: "Tab", KeyCode: 9}, contracts.BrowserInput{Type: "keyup", Key: "Tab", Code: "Tab", KeyCode: 9})
	for _, r := range "Hunter 2é" {
		keys = append(keys, contracts.BrowserInput{Type: "keydown", Key: string(r), Text: string(r)}, contracts.BrowserInput{Type: "keyup", Key: string(r)})
	}
	keys = append(keys, contracts.BrowserInput{Type: "keydown", Key: "Enter", Code: "Enter", KeyCode: 13, Text: "\r"}, contracts.BrowserInput{Type: "keyup", Key: "Enter", Code: "Enter", KeyCode: 13})
	if err := m.Input(k, keys); err != nil {
		t.Fatal(err)
	}
	until(t, m, k, "signed in", func(v contracts.BrowserView) bool { return v.Title == "Account" })
	select {
	case r := <-handed:
		t.Fatalf("went on before the page was handed back: %+v", r)
	case r := <-stale:
		t.Fatalf("typed while the person had the page: %+v", r)
	default:
	}
	if v, err := m.HandBack(k, true); err != nil || v.TakenOver || v.Asked != "" {
		t.Fatalf("hand back %+v, %v", v, err)
	}
	r, late := <-handed, <-stale
	if r.err != nil || r.out["handed_back"] != true || r.out["title"] != "Account" || !strings.Contains(fmt.Sprint(r.out["text"]), "Welcome back") {
		t.Fatalf("after the hand back: %+v", r)
	}
	// The step it had planned was for the page before.
	if late.err == nil && late.out["not_done"] == nil {
		t.Fatalf("a step planned before the hand back was done: %+v", late)
	}
	// It goes on, signed in.
	s, _, _ = func() (Snapshot, bool, error) { s, err := m.Open(ctx, k, base+"/"); return s, true, err }()
	if s.Title != "Sign in" {
		t.Fatalf("after: %q", s.Title)
	}
	m.Close(k)
	if v := m.View(ctx, k, 0, time.Second); v.Open {
		t.Fatalf("open after closing: %+v", v)
	}
}

// Links and scripts that open a new window use the one page there is.
func TestNewWindowsUseThePage(t *testing.T) {
	m, base, ctx := signInSite(t)
	for label, want := range map[string]string{"Terms": "terms", "Help": "help"} {
		s, err := m.Open(ctx, "c1", base+"/")
		if err != nil {
			t.Fatal(err)
		}
		if s, err = m.Click(ctx, "c1", refOf(t, s, label)); err != nil || s.Title != want {
			t.Errorf("%s went to %q, %v", label, s.Title, err)
		}
	}
}

// With nobody watching, or someone who'd rather not, Toskar isn't left
// waiting.
func TestAskWithoutAnAnswer(t *testing.T) {
	m, base, ctx := signInSite(t)
	seen, ask := seenLimit, askLimit
	seenLimit = 100 * time.Millisecond
	t.Cleanup(func() { seenLimit, askLimit = seen, ask })
	if _, _, err := m.Ask(ctx, "c1", "Sign in"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("asked without a page: %v", err)
	}
	if _, err := m.Open(ctx, "c1", base+"/"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Ask(ctx, "c1", "Sign in"); err == nil || !strings.Contains(err.Error(), "isn't watching") {
		t.Fatalf("nobody watching: %v", err)
	}
	m.View(ctx, "c1", 0, 0)
	declined := make(chan error, 1)
	go func() {
		s, done, err := m.Ask(ctx, "c1", "Sign in")
		if err == nil && (done || s.Title != "Sign in") {
			err = fmt.Errorf("done %v on %q", done, s.Title)
		}
		declined <- err
	}()
	until(t, m, "c1", "asked", func(v contracts.BrowserView) bool { return v.Asked != "" })
	if _, err := m.HandBack("c1", false); err != nil {
		t.Fatal(err)
	}
	if err := <-declined; err != nil {
		t.Fatal(err)
	}
	// Closing the browser ends the question too.
	go func() { _, _, err := m.Ask(ctx, "c1", "Sign in"); declined <- err }()
	until(t, m, "c1", "asked again", func(v contracts.BrowserView) bool { return v.Asked != "" })
	m.Close("c1")
	if err := <-declined; err == nil {
		t.Fatal("went on without a browser")
	}
	if _, err := m.TakeOver(ctx, "c1"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("took over nothing: %v", err)
	}
}
