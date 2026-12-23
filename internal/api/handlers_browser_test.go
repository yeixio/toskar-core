package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A chat's browser is its person's to watch, use, and close (#1370).
func TestChatBrowser(t *testing.T) {
	mine := func(id string) error {
		if id != "mine" {
			return errors.New("not found")
		}
		return nil
	}
	var after int64
	var done []bool
	var typed []contracts.BrowserInput
	closed := 0
	srv := NewServer(Dependencies{
		BrowserView: func(_ context.Context, id string, a int64, _ time.Duration) (contracts.BrowserView, error) {
			after = a
			return contracts.BrowserView{Open: true, Version: 8}, mine(id)
		},
		TakeOverBrowser: func(_ context.Context, id string) (contracts.BrowserView, error) {
			return contracts.BrowserView{Open: true, TakenOver: true}, mine(id)
		},
		HandBackBrowser: func(_ context.Context, id string, d bool) (contracts.BrowserView, error) {
			done = append(done, d)
			return contracts.BrowserView{Open: true}, mine(id)
		},
		BrowserInput: func(_ context.Context, id string, events []contracts.BrowserInput) error {
			if len(events) == 0 {
				return contracts.NewError("BROWSER_NOT_TAKEN_OVER", nil, errors.New("take over first"))
			}
			typed = events
			return mine(id)
		},
		CloseBrowser: func(_ context.Context, id string) error { closed++; return mine(id) },
	})
	do := func(h http.HandlerFunc, method, id, query, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/x"+query, strings.NewReader(body))
		h(rec, mux.SetURLVars(r, map[string]string{"id": id}))
		return rec
	}
	if rec := do(srv.handleBrowserView, "GET", "mine", "?after=7", ""); rec.Code != 200 || after != 7 || !strings.Contains(rec.Body.String(), `"version":8`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("view: %d after %d %s", rec.Code, after, rec.Body)
	}
	if rec := do(srv.handleTakeOverBrowser, "POST", "mine", "", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"taken_over":true`) {
		t.Errorf("take over: %d %s", rec.Code, rec.Body)
	}
	do(srv.handleHandBackBrowser, "POST", "mine", "", "")
	do(srv.handleHandBackBrowser, "POST", "mine", "", `{"done":false}`)
	if len(done) != 2 || !done[0] || done[1] {
		t.Errorf("hand back: %v", done)
	}
	if rec := do(srv.handleBrowserInput, "POST", "mine", "", `{"events":[{"type":"text","text":"hi"}]}`); rec.Code != 204 || len(typed) != 1 || typed[0].Text != "hi" {
		t.Errorf("input: %d %v", rec.Code, typed)
	}
	if rec := do(srv.handleBrowserInput, "POST", "mine", "", `{"events":[]}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "BROWSER_NOT_TAKEN_OVER") {
		t.Errorf("input before taking over: %d %s", rec.Code, rec.Body)
	}
	if rec := do(srv.handleCloseBrowser, "DELETE", "mine", "", ""); rec.Code != 204 || closed != 1 {
		t.Errorf("close: %d", rec.Code)
	}
	for name, h := range map[string]http.HandlerFunc{"view": srv.handleBrowserView, "take over": srv.handleTakeOverBrowser, "hand back": srv.handleHandBackBrowser, "close": srv.handleCloseBrowser} {
		if rec := do(h, "POST", "theirs", "", ""); rec.Code != 404 {
			t.Errorf("%s of someone else's chat: %d", name, rec.Code)
		}
	}
	if rec := do(srv.handleBrowserInput, "POST", "theirs", "", `{"events":[{"type":"back"}]}`); rec.Code != 404 {
		t.Errorf("input to someone else's chat: %d", rec.Code)
	}
}
