package models

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestSplitParts(t *testing.T) {
	got := SplitParts("https://huggingface.co/ggml-org/Qwen4-GGUF/resolve/main/Q4_K_M/Qwen4-Q4_K_M-00001-of-00003.gguf?download=true")
	want := []string{
		"https://huggingface.co/ggml-org/Qwen4-GGUF/resolve/main/Q4_K_M/Qwen4-Q4_K_M-00002-of-00003.gguf?download=true",
		"https://huggingface.co/ggml-org/Qwen4-GGUF/resolve/main/Q4_K_M/Qwen4-Q4_K_M-00003-of-00003.gguf?download=true",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	for _, u := range []string{"https://x/m.gguf", "https://x/m-00002-of-00003.gguf", "https://x/m-00001-of-00001.gguf"} {
		if p := SplitParts(u); p != nil {
			t.Errorf("%s isn't the first of several parts, got %v", u, p)
		}
	}
}

func TestDownloadSplitModel(t *testing.T) {
	parts := map[string]string{
		"/m-00001-of-00003.gguf": "GGUF-first-part",
		"/m-00002-of-00003.gguf": "second",
		"/m-00003-of-00003.gguf": "third",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := parts[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	storage := NewStorage(db.SQL, filepath.Join(dir, "models"))
	dl := NewDownloader(storage, events.NewBus(8), db.SQL)
	first := srv.URL + "/m-00001-of-00003.gguf"
	entry := CatalogEntry{ID: "split-model", DisplayName: "Split", SizeBytes: 30, Source: contracts.ModelSource{URL: first}}
	for _, u := range SplitParts(first) {
		entry.Parts = append(entry.Parts, ModelFile{URL: u})
	}
	ctx := context.Background()
	if err := storage.UpsertCatalogEntry(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if err := dl.Download(ctx, entry); err != nil {
		t.Fatal(err)
	}
	installed, path, err := storage.IsInstalled(ctx, entry.ID)
	if err != nil || !installed {
		t.Fatalf("installed=%v err=%v", installed, err)
	}
	if want := filepath.Join(storage.SplitDir(entry.ID), "m-00001-of-00003.gguf"); path != want {
		t.Errorf("llama.cpp opens the first part: got %s, want %s", path, want)
	}
	for name, body := range parts {
		b, err := os.ReadFile(filepath.Join(storage.SplitDir(entry.ID), strings.TrimPrefix(name, "/")))
		if err != nil || string(b) != body {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	if err := storage.DeleteInstalled(ctx, entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(storage.SplitDir(entry.ID)); !os.IsNotExist(err) {
		t.Error("removing the model removes every part")
	}
}
