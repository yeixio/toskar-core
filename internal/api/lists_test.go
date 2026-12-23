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
	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Every Member shares the lists, and a Visitor has none (#1364).
func TestSharedLists(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('kim', 'Kim', 'member'), ('sam', 'Sam', 'member'), ('gus', 'Gus', 'visitor')`); err != nil {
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
	srv.BindLists(lists.NewStore(db.SQL))
	call := func(person, method, path, body string, out any) int {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/lists"+path, strings.NewReader(body))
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
	expect := func(want, got int) {
		t.Helper()
		if got != want {
			t.Fatalf("status %d, want %d", got, want)
		}
	}
	expect(http.StatusForbidden, call("gus", http.MethodGet, "", "", nil))
	var all []contracts.SharedList
	expect(http.StatusOK, call("sam", http.MethodGet, "", "", &all))
	if len(all) != 1 || !all[0].Shopping {
		t.Fatalf("lists %+v", all)
	}
	shopping := "/" + all[0].ID
	expect(http.StatusForbidden, call("gus", http.MethodPost, shopping+"/items", `{"text":"Milk"}`, nil))
	var milk contracts.SharedListItem
	expect(http.StatusCreated, call("sam", http.MethodPost, shopping+"/items", `{"text":"Milk"}`, &milk))
	expect(http.StatusOK, call("kim", http.MethodPost, shopping+"/items", `{"text":"milk"}`, nil))
	expect(http.StatusBadRequest, call("kim", http.MethodPost, shopping+"/items", `{"text":" "}`, nil))
	item := shopping + "/items/" + milk.ID
	expect(http.StatusOK, call("kim", http.MethodPatch, item, `{"done":true}`, &milk))
	if !milk.Done || milk.AddedBy != "Sam" || milk.DoneBy != "Kim" {
		t.Fatalf("checked off %+v", milk)
	}
	expect(http.StatusNoContent, call("sam", http.MethodDelete, shopping+"/done", "", nil))
	expect(http.StatusNotFound, call("sam", http.MethodDelete, item, "", nil))

	var cabin contracts.SharedList
	expect(http.StatusCreated, call("sam", http.MethodPost, "", `{"name":"Cabin trip"}`, &cabin))
	expect(http.StatusConflict, call("kim", http.MethodPost, "", `{"name":"cabin trip list"}`, nil))
	expect(http.StatusForbidden, call("kim", http.MethodDelete, "/"+cabin.ID, "", nil))
	expect(http.StatusConflict, call("sam", http.MethodDelete, shopping, "", nil))
	expect(http.StatusNoContent, call("sam", http.MethodDelete, "/"+cabin.ID, "", nil))
	expect(http.StatusNotFound, call("sam", http.MethodPost, "/"+cabin.ID+"/items", `{"text":"Tent"}`, nil))
}
