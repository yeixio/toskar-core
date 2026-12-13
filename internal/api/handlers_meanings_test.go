package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/store"
)

func TestDataMeaningsThroughAPI(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := NewServer(Dependencies{})
	srv.BindKnowledge(mimir.NewStore(db.SQL, t.TempDir()))
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, localRequest(method, path, strings.NewReader(body)))
		return rec
	}
	rec := do(http.MethodPost, "/api/v1/knowledge/sources", `{"kind":"text","filename":"orders.csv","text":"id,status\n1,3\n"}`)
	var src mimir.Source
	_ = json.Unmarshal(rec.Body.Bytes(), &src)
	base := "/api/v1/knowledge/sources/" + src.ID + "/meanings"

	if rec = do(http.MethodGet, base, ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body)
	}
	rec = do(http.MethodPut, base, `{"term":"active","meaning":"status = 3"}`)
	var first mimir.Meaning
	_ = json.Unmarshal(rec.Body.Bytes(), &first)
	if rec.Code != http.StatusOK || first.ID == "" || first.Meaning != "status = 3" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	// Saving the same word again edits it and keeps its id.
	rec = do(http.MethodPut, base, `{"term":"active","meaning":"status IN (3, 4)"}`)
	var edited mimir.Meaning
	_ = json.Unmarshal(rec.Body.Bytes(), &edited)
	if edited.ID != first.ID {
		t.Fatalf("edit changed the id: %s then %s", first.ID, edited.ID)
	}
	if rec = do(http.MethodPut, base, `{"term":"","meaning":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty word: %d", rec.Code)
	}
	rec = do(http.MethodGet, base, "")
	var list []mimir.Meaning
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].Meaning != "status IN (3, 4)" {
		t.Fatalf("list: %s", rec.Body)
	}
	if rec = do(http.MethodDelete, base+"/"+first.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d", rec.Code)
	}
	if rec = do(http.MethodGet, base, ""); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("after forget: %s", rec.Body)
	}
	// What it meant before is kept, so it can be brought back (#1587).
	rec = do(http.MethodGet, base+"/versions?term=active", "")
	var versions []mimir.MeaningVersion
	_ = json.Unmarshal(rec.Body.Bytes(), &versions)
	if rec.Code != http.StatusOK || len(versions) != 2 || !versions[0].Forgotten || versions[1].Meaning != "status = 3" {
		t.Fatalf("versions: %d %s", rec.Code, rec.Body)
	}
	if rec = do(http.MethodGet, base+"/versions", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("versions without a word: %d", rec.Code)
	}
	if rec = do(http.MethodGet, "/api/v1/knowledge/sources/nope/meanings", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown source: %d", rec.Code)
	}
}
