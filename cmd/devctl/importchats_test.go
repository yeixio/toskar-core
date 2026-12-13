package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// import sends the export as it is, previews without saving, and puts the
// chats in a project named by name (#1578).
func TestImportCommand(t *testing.T) {
	file := filepath.Join(t.TempDir(), "conversations.json")
	if err := os.WriteFile(file, []byte(`[{"title":"Trip"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotBody, gotQuery string
	c := fakeDaemon(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"GET /api/v1/projects": reply(200, someProjects),
		"POST /api/v1/imports/chats": func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			gotBody, gotQuery = string(raw), r.URL.RawQuery
			if r.URL.Query().Get("preview") == "true" {
				reply(200, contracts.ChatImportPreview{Source: "chatgpt", Messages: 4, Chats: []contracts.ChatImportItem{{Index: 0, Title: "Trip", Messages: 4, UpdatedAt: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)}}})(w, r)
				return
			}
			reply(200, contracts.ChatImportResult{Source: "chatgpt", Imported: 1, Messages: 4})(w, r)
		},
	})

	var out bytes.Buffer
	if err := importCommand([]string{file, "--preview"}, c, &out); err != nil {
		t.Fatal(err)
	}
	if gotBody != `[{"title":"Trip"}]` || gotQuery != "preview=true" {
		t.Errorf("preview sent %q ?%s", gotBody, gotQuery)
	}
	if !strings.Contains(out.String(), "ChatGPT export: 1 chats, 4 messages. Nothing was saved.") || !strings.Contains(out.String(), "Trip") {
		t.Errorf("preview printed %q", out.String())
	}

	out.Reset()
	if err := importCommand([]string{"--project", "garden", file}, c, &out); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "project_id=p-garden" || !strings.Contains(out.String(), "Brought in 1 chats (4 messages) from ChatGPT.") {
		t.Errorf("import ?%s printed %q", gotQuery, out.String())
	}

	if err := importCommand([]string{"--project", "Kitchen", file}, c, &out); err == nil || !strings.Contains(err.Error(), "toskarctl projects") {
		t.Errorf("unknown project: %v", err)
	}
	if err := importCommand(nil, c, &out); err == nil || !strings.Contains(err.Error(), "usage: toskarctl import") {
		t.Errorf("no file: %v", err)
	}
	if err := importCommand([]string{filepath.Join(t.TempDir(), "missing.zip")}, c, &out); err == nil || !strings.Contains(err.Error(), "Can't open the export") {
		t.Errorf("missing file: %v", err)
	}
}
