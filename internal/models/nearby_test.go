package models

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// brokenBody is a computer that goes away partway: what it sent, then err.
type brokenBody struct {
	io.Reader
	err error
}

func (b brokenBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		err = b.err
	}
	return n, err
}

// stuckBody sends nothing until its request ends.
type stuckBody struct{ ctx context.Context }

func (b stuckBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func TestNearbyDownload(t *testing.T) {
	// Regression: toskar-core#1084
	patience := nearbyPatience
	nearbyPatience = 50 * time.Millisecond
	t.Cleanup(func() { nearbyPatience = patience })

	payload := []byte(strings.Repeat("the model's bytes ", 2000))
	raw := sha256.Sum256(payload)
	sha := hex.EncodeToString(raw[:])
	half := len(payload) / 2
	answer := func(status int, body io.Reader) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(body), ContentLength: -1}
	}

	for _, c := range []struct {
		name string
		open func(ctx context.Context, offset int64) (*http.Response, error)
		// refuses is a source that needs a license accepted.
		refuses  bool
		noSum    bool
		wantGets []string // the Range of each download from the source
		fails    bool
	}{
		{name: "has it", open: func(context.Context, int64) (*http.Response, error) {
			return answer(200, bytes.NewReader(payload)), nil
		}},
		{name: "goes away partway", wantGets: []string{"bytes=" + strconv.Itoa(half) + "-"}, open: func(context.Context, int64) (*http.Response, error) {
			return answer(200, brokenBody{bytes.NewReader(payload[:half]), errors.New("connection reset")}), nil
		}},
		{name: "stalls", wantGets: []string{""}, open: func(ctx context.Context, _ int64) (*http.Response, error) {
			return answer(200, stuckBody{ctx}), nil
		}},
		{name: "sends an altered copy", wantGets: []string{""}, open: func(context.Context, int64) (*http.Response, error) {
			return answer(200, strings.NewReader(strings.Repeat("evil", 9000))), nil
		}},
		{name: "sends part of an altered copy", wantGets: []string{"bytes=400-", ""}, open: func(context.Context, int64) (*http.Response, error) {
			return answer(200, brokenBody{strings.NewReader(strings.Repeat("evil", 100)), errors.New("gone")}), nil
		}},
		{name: "refuses", wantGets: []string{""}, open: func(context.Context, int64) (*http.Response, error) {
			return answer(503, strings.NewReader("busy")), nil
		}},
		{name: "has a gated model", refuses: true, fails: true, wantGets: []string{""}, open: func(context.Context, int64) (*http.Response, error) {
			t.Error("copied a model whose license wasn't accepted")
			return nil, errors.New("no")
		}},
		{name: "no checksum to check against", noSum: true, wantGets: []string{""}, open: func(context.Context, int64) (*http.Response, error) {
			t.Error("copied a file that can't be checked")
			return nil, errors.New("no")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var gets []string
			src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					gets = append(gets, r.Header.Get("Range"))
				}
				if c.refuses {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(payload))
			}))
			defer src.Close()
			dir := t.TempDir()
			db, err := store.Open(filepath.Join(dir, "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			storage := NewStorage(db.SQL, filepath.Join(dir, "models"))
			dl := NewDownloader(storage, events.NewBus(64), db.SQL)
			dl.Nearby = func(_ context.Context, sum string) []NearbyFile {
				if sum != sha {
					t.Errorf("asked for %q", sum)
				}
				return []NearbyFile{{From: "Office PC", Open: c.open}}
			}
			entry := CatalogEntry{ID: "m", SizeBytes: uint64(len(payload)), Source: contracts.ModelSource{URL: src.URL, SHA256: sha}}
			if c.noSum {
				entry.Source.SHA256 = ""
			}
			if err := storage.UpsertCatalogEntry(context.Background(), entry); err != nil {
				t.Fatal(err)
			}
			if err := dl.Download(context.Background(), entry); (err != nil) != c.fails {
				t.Fatalf("download: %v", err)
			}
			if !c.fails {
				if got, _ := os.ReadFile(storage.ModelPath("m")); !bytes.Equal(got, payload) {
					t.Fatalf("installed %d bytes, want %d", len(got), len(payload))
				}
			}
			if strings.Join(gets, "|") != strings.Join(c.wantGets, "|") || len(gets) != len(c.wantGets) {
				t.Fatalf("asked the source for %q, want %q", gets, c.wantGets)
			}
		})
	}
}

// A projector, a draft and a split model's parts are found by their
// checksums, as the model itself is.
func TestFileBySHA256(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	storage := NewStorage(db.SQL, filepath.Join(dir, "models"))
	sum := func(c string) string { return strings.Repeat(c, 64) }
	entry := CatalogEntry{ID: "m", Projector: &ModelFile{SHA256: sum("b")}, Draft: &ModelFile{SHA256: sum("c")},
		Parts: []ModelFile{{URL: "https://huggingface.co/o/r/resolve/main/m-00002-of-00002.gguf", SHA256: sum("d")}}}
	m := NewManager(&Catalog{}, storage, nil, nil)
	m.Catalog().Upsert(entry)
	if err := storage.UpsertCatalogEntry(ctx, entry); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"a": storage.ModelPath("m"), "b": storage.ProjectorPath("m"), "c": storage.DraftPath("m"),
		"d": filepath.Join(storage.SplitDir("m"), "m-00002-of-00002.gguf")}
	for _, p := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, ok := m.FileBySHA256(ctx, sum("b")); ok {
		t.Fatal("found a model that isn't installed")
	}
	if err := storage.MarkInstalled(ctx, "m", files["a"], sum("a"), 1); err != nil {
		t.Fatal(err)
	}
	for c, want := range files {
		if p, id, ok := m.FileBySHA256(ctx, strings.ToUpper(sum(c))); !ok || p != want || id != "m" {
			t.Errorf("%s: %q %q %v, want %q", c, p, id, ok, want)
		}
	}
	for _, s := range []string{"", "a", sum("e"), "../../etc/passwd"} {
		if p, _, ok := m.FileBySHA256(ctx, s); ok {
			t.Errorf("%q found %q", s, p)
		}
	}
}
