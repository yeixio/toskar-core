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
	"github.com/yeixio/toskar-core/internal/private"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Private items (#453) answer their own person's browser and phone, and no
// one else, nor any app's key.
func TestPrivateItems(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('ada', 'Ada', 'admin'), ('sam', 'Sam', 'member'), ('gus', 'Gus', 'visitor')`); err != nil {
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
			kind, id, _ := strings.Cut(strings.TrimPrefix(secret, "ygg_"), "_")
			if kind != "device" {
				kind = ""
			}
			return auth.APIKeyRecord{ID: "k-" + id, PersonID: id, Kind: kind}, nil
		},
	})
	items := private.NewStore(db.SQL, auth.NewSecretStore(dir))
	t.Cleanup(items.Close)
	srv.BindPrivate(items)
	call := func(want int, key, method, path, body string, out any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/private"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer ygg_"+key)
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s %s as %s: %d %s, want %d", method, path, key, rec.Code, rec.Body, want)
		}
		if out != nil {
			if err := json.NewDecoder(rec.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const sam = "device_sam"
	var item contracts.PrivateItem
	call(http.StatusCreated, sam, http.MethodPost, "/items", `{"kind":"checklist","title":"Packing","entries":[{"text":"tent","done":false}]}`, &item)
	call(http.StatusBadRequest, sam, http.MethodPost, "/items", `{"kind":"recipe","title":"Soup"}`, nil)
	call(http.StatusBadRequest, sam, http.MethodPost, "/items", `{"kind":"note","title":"Soup","tags":["`+strings.Repeat("a", 41)+`"]}`, nil)
	call(http.StatusBadRequest, sam, http.MethodPost, "/items", `{"kind":"table","rows":[["`+strings.Repeat("a", 201)+`"]]}`, nil)

	// An Admin's phone, a Visitor's, and Sam's own API key.
	call(http.StatusNotFound, "device_ada", http.MethodGet, "/items/"+item.ID, "", nil)
	call(http.StatusNotFound, "device_ada", http.MethodDelete, "/items/"+item.ID, "", nil)
	call(http.StatusForbidden, "device_gus", http.MethodGet, "/items", "", nil)
	call(http.StatusForbidden, "app_sam", http.MethodGet, "/items", "", nil)
	call(http.StatusForbidden, "app_sam", http.MethodPost, "/unlock", `{"passphrase":"a long passphrase"}`, nil)

	call(http.StatusOK, sam, http.MethodPut, "/items/"+item.ID, `{"kind":"checklist","title":"Camping","entries":[{"text":"tent","done":true}],"pinned":true}`, &item)
	if item.Title != "Camping" || !item.Pinned || !item.Entries[0].Done {
		t.Errorf("changed to %+v", item)
	}

	var recovery contracts.PrivateRecovery
	call(http.StatusOK, sam, http.MethodPut, "/passphrase", `{"passphrase":"a long passphrase"}`, &recovery)
	var st contracts.PrivateStatus
	call(http.StatusOK, sam, http.MethodPost, "/lock", "", &st)
	if !st.Passphrase || !st.Locked || recovery.RecoveryCode == "" {
		t.Errorf("status %+v, recovery %q", st, recovery.RecoveryCode)
	}
	call(http.StatusLocked, sam, http.MethodGet, "/items", "", nil)
	call(http.StatusForbidden, sam, http.MethodPost, "/unlock", `{"passphrase":"wrong"}`, nil)
	call(http.StatusOK, sam, http.MethodPost, "/unlock", `{"passphrase":"`+recovery.RecoveryCode+`"}`, nil)
	var all []contracts.PrivateItem
	call(http.StatusOK, sam, http.MethodGet, "/items", "", &all)
	if len(all) != 1 {
		t.Errorf("items %+v", all)
	}
	var gone contracts.PrivateDeleted
	call(http.StatusOK, sam, http.MethodPost, "/items/delete", `{"ids":["`+item.ID+`","none"]}`, &gone)
	if gone.Deleted != 1 {
		t.Errorf("deleted %d", gone.Deleted)
	}
	// A phone can't delete everything and the key.
	call(http.StatusForbidden, sam, http.MethodDelete, "", "", nil)
}
