package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A shared chat's page opens from another computer on the network without
// signing in; its link is the proof, and the chat's own routes still need
// a person (#1585).
func TestSharedChatOpensWithoutSigningIn(t *testing.T) {
	dir := t.TempDir()
	mgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Update(func(c *config.Config) { c.APIHost = "0.0.0.0" }); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{Config: mgr, ChatShares: &ChatSharer{
		Shared: func(_ context.Context, token string, _ *http.Request) (contracts.SharedChat, error) {
			if token != "good" {
				return contracts.SharedChat{}, contracts.NewError("NOT_FOUND", nil, context.Canceled)
			}
			return contracts.SharedChat{Title: "Trip plan", Messages: []contracts.SharedMessage{{Role: "user", Content: "hi"}}}, nil
		},
	}})
	do := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "192.168.1.40:5000"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		return rec
	}
	if rec := do("/api/v1/shared/good"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Trip plan") {
		t.Fatalf("shared page: %d %s", rec.Code, rec.Body)
	}
	if rec := do("/api/v1/shared/gone"); rec.Code != http.StatusNotFound {
		t.Fatalf("switched-off link: %d", rec.Code)
	}
	if rec := do("/api/v1/conversations/c1/share"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the chat's share settings without signing in: %d", rec.Code)
	}
}
