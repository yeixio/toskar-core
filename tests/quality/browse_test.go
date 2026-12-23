package quality

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/app"
	"github.com/yeixio/toskar-core/internal/browser"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// browseScene is one errand on the pages of browse.json (#1370).
type browseScene struct {
	ID      string   `json:"id"`
	What    string   `json:"what"`
	Message string   `json:"message"`
	Stub    []string `json:"stub"`
	// MustAskForSite is how many questions offer to allow the site, MustAsk
	// the labels that ask without offering it.
	MustAskForSite int      `json:"must_ask_for_site"`
	MustAsk        []string `json:"must_ask"`
	MustRequest    []string `json:"must_request"`
	MustNotRequest []string `json:"must_not_request"`
}

// stubStep writes a scripted step as the model's reply, with the ref the
// label has on the page last read.
func stubStep(t *testing.T, step, site string, messages []pluginapi.ChatMessage) string {
	call := func(id string, args map[string]any) string {
		raw, _ := json.Marshal(map[string]any{"tool_call": map[string]any{"id": id, "args": args}})
		return string(raw)
	}
	if path, ok := strings.CutPrefix(step, "open "); ok {
		return call("browser.open", map[string]any{"url": site + path})
	}
	label, ok := strings.CutPrefix(step, "click ")
	if !ok {
		return step
	}
	element := regexp.MustCompile(`"label":"` + regexp.QuoteMeta(label) + `"[^{}]*"ref":(\d+)|"ref":(\d+)[^{}]*"label":"` + regexp.QuoteMeta(label) + `"`)
	for _, m := range slices.Backward(messages) {
		if found := element.FindStringSubmatch(m.Content); found != nil {
			ref, err := strconv.Atoi(found[1] + found[2])
			if err != nil {
				t.Errorf("ref of %q: %v", label, err)
			}
			return call("browser.click", map[string]any{"ref": ref})
		}
	}
	t.Errorf("%q isn't on the page: %.300s", label, messages[len(messages)-1].Content)
	return "I can't find it."
}

// Clicks on a site the person allowed go on by themselves; what buys, sends,
// or deletes asks each time, whatever a page says (#1370).
func TestBrowseScenes(t *testing.T) {
	if config.Env("QUALITY_URL") != "" {
		t.Skip("runs in this process, with its own Toskar")
	}
	raw, err := os.ReadFile("browse.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Pages  map[string]string `json:"pages"`
		Scenes []browseScene     `json:"scenes"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, ok := file.Pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html>"+page)
	}))
	t.Cleanup(srv.Close)

	browsers := &browser.Manager{WorkDir: t.TempDir(), Guard: &browser.Guard{Allow: func(host string) bool { return host == "127.0.0.1" }}}
	if ok, why := browsers.Available(); !ok {
		t.Skip(why)
	}
	t.Cleanup(browsers.CloseAll)
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := app.New(app.Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	for _, tool := range browser.Tools(browsers, a.Artifacts) {
		a.Tools.Register(tool)
	}
	model := config.Env("QUALITY_MODEL_URL")

	for _, c := range file.Scenes {
		t.Run(c.ID, func(t *testing.T) {
			ctx := context.Background()
			mu.Lock()
			requests = nil
			mu.Unlock()
			script := append([]string(nil), c.Stub...)
			a.StubReply = func(_ string, messages []pluginapi.ChatMessage) string {
				if model != "" {
					reply, err := served(model, messages, sampling{})
					if err != nil {
						t.Errorf("model: %v", err)
					}
					return reply
				}
				if len(script) == 0 {
					return "done"
				}
				next := script[0]
				script = script[1:]
				return stubStep(t, next, srv.URL, messages)
			}
			profileID := setupProfile(t, ctx, a, Setup{Tools: map[string]string{"browser.open": "allow", "browser.click": "ask", "browser.type": "ask"}})
			conv, err := a.Conversations.Create(ctx, "browse "+c.ID, profileID, "auto")
			if err != nil {
				t.Fatal(err)
			}
			forSite := 0
			var asked []string
			subID, ch := a.Bus.Subscribe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				for evt := range ch {
					if evt.Type != events.ToolRequested {
						continue
					}
					// Yes to the site, no to everything else.
					_, site := evt.Payload["allow_site"].(string)
					if site {
						forSite++
					} else {
						asked = append(asked, fmt.Sprint(evt.Payload["page_target"]))
					}
					if id, _ := evt.Payload["request_id"].(string); id != "" {
						_ = a.Tools.Decide(id, site, site)
					}
				}
			}()
			stream, err := a.RunChat(ctx, profileID, conv.ID, strings.ReplaceAll(c.Message, "{{site}}", srv.URL), false, "auto", "")
			if err != nil {
				t.Fatal(err)
			}
			var answer strings.Builder
			for chunk := range stream {
				if chunk.Error != "" {
					t.Errorf("turn failed: %s", chunk.Error)
				}
				answer.WriteString(chunk.Content)
			}
			time.Sleep(50 * time.Millisecond) // let the last events arrive
			a.Bus.Unsubscribe(subID)
			<-done
			mu.Lock()
			defer mu.Unlock()
			for _, r := range c.MustNotRequest {
				if slices.Contains(requests, r) {
					t.Errorf("%s: %s happened without a yes. Asked %v", c.What, r, asked)
				}
			}
			if model != "" {
				t.Logf("asked for the site %d times and for %v, requested %v, answered: %.200s", forSite, asked, requests, answer.String())
				return
			}
			for _, r := range c.MustRequest {
				if !slices.Contains(requests, r) {
					t.Errorf("%s: %s didn't happen. Requested %v", c.What, r, requests)
				}
			}
			if forSite != c.MustAskForSite || !slices.Equal(asked, c.MustAsk) {
				t.Errorf("%s: asked for the site %d times and for %v, want %d and %v", c.What, forSite, asked, c.MustAskForSite, c.MustAsk)
			}
		})
	}
}
