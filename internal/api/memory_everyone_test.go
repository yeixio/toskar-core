package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/store"
)

// Only an Admin saves, changes, or takes back a memory for everyone (#1364).
func TestMemoryForEveryoneIsAdmins(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('ada', 'Ada', 'admin'), ('sam', 'Sam', 'member')`); err != nil {
		t.Fatal(err)
	}
	mgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Update(func(c *config.Config) { c.APIHost = "0.0.0.0" }); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{
		Config: mgr,
		People: auth.NewPeople(db.SQL),
		VerifyAPIKey: func(_ context.Context, secret string) (auth.APIKeyRecord, error) {
			id := strings.TrimPrefix(secret, "ygg_key_")
			return auth.APIKeyRecord{ID: "k-" + id, PersonID: id}, nil
		},
	})
	srv.BindMemory(muninn.NewStore(db.SQL))
	call := func(person, method, path, body string, out any) int {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer ygg_key_"+person)
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		if out != nil {
			if err := json.NewDecoder(rec.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code
	}
	const path = "/api/v1/memory"
	if code := call("sam", http.MethodPost, path, `{"content":"Bins go out on Tuesday","everyone":true}`, nil); code != http.StatusForbidden {
		t.Fatalf("a Member saved one for everyone: %d", code)
	}
	var m muninn.Memory
	if code := call("ada", http.MethodPost, path, `{"content":"Bins go out on Tuesday","everyone":true}`, &m); code != http.StatusCreated || !m.Everyone {
		t.Fatalf("an Admin's = %d %+v", code, m)
	}
	var list memoryList
	call("sam", http.MethodGet, path, "", &list)
	if len(list.Memories) != 0 || len(list.Everyone) != 1 {
		t.Fatalf("sam lists %+v", list)
	}
	for _, body := range []string{`{"content":"Bins go out on Friday"}`, `{"everyone":false}`} {
		if code := call("sam", http.MethodPatch, path+"/"+m.ID, body, nil); code != http.StatusForbidden {
			t.Errorf("a Member's %s = %d", body, code)
		}
	}
	if code := call("sam", http.MethodDelete, path+"/"+m.ID, "", nil); code != http.StatusForbidden {
		t.Errorf("a Member deleted it: %d", code)
	}
	var own muninn.Memory
	call("sam", http.MethodPost, path, `{"content":"I prefer tea"}`, &own)
	if code := call("sam", http.MethodPatch, path+"/"+own.ID, `{"everyone":true}`, nil); code != http.StatusForbidden {
		t.Errorf("a Member shared their own: %d", code)
	}
	// An Admin never reaches a Member's own memory by sharing it.
	if code := call("ada", http.MethodPatch, path+"/"+own.ID, `{"everyone":true}`, nil); code != http.StatusNotFound {
		t.Errorf("an Admin shared sam's memory: %d", code)
	}
	id := m.ID
	m = muninn.Memory{}
	if code := call("ada", http.MethodPatch, path+"/"+id, `{"everyone":false,"content":"Bins go out on Friday"}`, &m); code != http.StatusOK || m.Everyone || m.Content != "Bins go out on Friday" {
		t.Fatalf("taken back = %d %+v", code, m)
	}
	list = memoryList{}
	call("sam", http.MethodGet, path, "", &list)
	if len(list.Everyone) != 0 {
		t.Fatalf("sam still sees %+v", list.Everyone)
	}
}
