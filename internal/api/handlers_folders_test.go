package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Choosing a folder lists folders, never files or hidden ones (#1581).
func TestListFolders(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"Backups", "alpha", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, localRequest(http.MethodGet, "/api/v1/folders?path="+url.QueryEscape(path), nil))
		return rec
	}
	rec := get(dir)
	var list contracts.FolderList
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if rec.Code != http.StatusOK || len(list.Folders) != 2 || list.Folders[0].Name != "alpha" || list.Folders[1].Path != filepath.Join(dir, "Backups") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if list.Parent != filepath.Dir(dir) {
		t.Errorf("parent %q", list.Parent)
	}
	if rec := get(filepath.Join(dir, "notes.txt")); rec.Code != http.StatusBadRequest {
		t.Errorf("a file listed: %d", rec.Code)
	}
	if rec := get("relative/path"); rec.Code != http.StatusBadRequest {
		t.Errorf("a relative path listed: %d", rec.Code)
	}
}
