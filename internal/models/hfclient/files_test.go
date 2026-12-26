package hfclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestParseResolveURL(t *testing.T) {
	repo, rev, file, ok := ParseResolveURL("https://huggingface.co/org/Some-GGUF/resolve/main/sub/model-Q4_K_M.gguf")
	if !ok || repo != "org/Some-GGUF" || rev != "main" || file != "sub/model-Q4_K_M.gguf" {
		t.Fatalf("got %q %q %q %v", repo, rev, file, ok)
	}
	for _, bad := range []string{
		"http://huggingface.co/org/r/resolve/main/m.gguf",
		"https://example.com/org/r/resolve/main/m.gguf",
		"https://huggingface.co/org/r/blob/main/m.gguf",
		"https://huggingface.co/org/r/resolve/main/",
		"https://huggingface.co.evil.test/org/r/resolve/main/m.gguf",
	} {
		if _, _, _, ok := ParseResolveURL(bad); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

// A vision model's projector comes from its own repository: the one in the
// same folder, full precision first (#191).
func TestResolveFindsTheProjector(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.String()
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"type": "directory", "path": "GGUF"},
			{"type": "file", "path": "README.md", "size": 10},
			{"type": "file", "path": "mmproj-other-f16.gguf", "size": 5, "lfs": map[string]any{"oid": "root"}},
			{"type": "file", "path": "GGUF/model-Q4_K_M.gguf", "size": 2000, "lfs": map[string]any{"oid": "abc"}},
			{"type": "file", "path": "GGUF/mmproj-model-Q8_0.gguf", "size": 600, "lfs": map[string]any{"oid": "q8"}},
			{"type": "file", "path": "GGUF/mmproj-model-f16.gguf", "size": 900, "lfs": map[string]any{"oid": "f16"}},
		})
	}))
	defer srv.Close()
	c := New()
	c.BaseURL, c.HTTP = srv.URL, srv.Client()

	repo, err := c.Resolve(context.Background(), "https://huggingface.co/org/VL-GGUF/resolve/main/GGUF/model-Q4_K_M.gguf")
	if err != nil {
		t.Fatal(err)
	}
	if asked != "/models/org/VL-GGUF/tree/main?recursive=true" {
		t.Fatalf("asked %s", asked)
	}
	if repo.Model.SHA256 != "abc" || repo.Model.Size != 2000 {
		t.Fatalf("model = %+v", repo.Model)
	}
	p := repo.Projector
	if p == nil || p.Path != "GGUF/mmproj-model-f16.gguf" || p.SHA256 != "f16" || p.Size != 900 ||
		p.URL != "https://huggingface.co/org/VL-GGUF/resolve/main/GGUF/mmproj-model-f16.gguf" {
		t.Fatalf("projector = %+v", p)
	}

	if _, err := c.Resolve(context.Background(), "https://huggingface.co/org/VL-GGUF/resolve/main/missing.gguf"); err == nil {
		t.Fatal("a file the repository doesn't have was resolved")
	}
}

func TestTextModelHasNoProjector(t *testing.T) {
	if _, ok := pickProjector([]File{{Path: "model-Q4_K_M.gguf"}, {Path: "README.md"}}, "model-Q4_K_M.gguf"); ok {
		t.Fatal("found a projector in a text model's repository")
	}
}

func TestPickProjectorPrefersF16OverBF16(t *testing.T) {
	files := []File{{Path: "mmproj-BF16.gguf"}, {Path: "mmproj-F32.gguf"}, {Path: "mmproj-F16.gguf"}, {Path: "m.gguf"}}
	if p, ok := pickProjector(files, "m.gguf"); !ok || p.Path != "mmproj-F16.gguf" {
		t.Fatalf("picked %+v", p)
	}
	if p, _ := pickProjector(files[:2], "m.gguf"); p.Path != "mmproj-BF16.gguf" {
		t.Fatalf("without f16 picked %+v", p)
	}
}

// The model file is the model, not a draft head, a split part, or an extra
// in a subfolder.
func TestPickGGUFSkipsExtras(t *testing.T) {
	name, _, _ := pickGGUF([]hfFile{
		{RFilename: "MTP/mtp-gemma-4-31B-it-Q4_0.gguf"},
		{RFilename: "MTP/mtp-gemma-4-31B-it-Q8_0.gguf"},
		{RFilename: "mtp-gemma-4-31B-it.gguf"},
		{RFilename: "big-Q4_K_M-00001-of-00002.gguf"},
		{RFilename: "gemma-4-31B-it-qat-UD-Q4_K_XL.gguf"},
		{RFilename: "mmproj-F16.gguf"},
	})
	if name != "gemma-4-31B-it-qat-UD-Q4_K_XL.gguf" {
		t.Fatalf("picked %s", name)
	}
	if name, _, _ := pickGGUF([]hfFile{{RFilename: "GGUF/m-Q4_K_M.gguf"}, {RFilename: "m-Q8_0.gguf"}}); name != "m-Q8_0.gguf" {
		t.Fatalf("subfolder: picked %s", name)
	}
}

// A model only in parts is offered by its first part, sized as all of them
// (#1529); one with a part missing isn't offered.
func TestPickGGUFOffersSplitModels(t *testing.T) {
	name, size, _ := pickGGUF([]hfFile{
		{RFilename: "Qwen4-Q4_K_M-00001-of-00002.gguf", Size: 30},
		{RFilename: "Qwen4-Q4_K_M-00002-of-00002.gguf", Size: 12},
		{RFilename: "mmproj-F16.gguf", Size: 1},
	})
	if name != "Qwen4-Q4_K_M-00001-of-00002.gguf" || size != 42 {
		t.Fatalf("picked %s (%d bytes)", name, size)
	}
	if name, _, _ := pickGGUF([]hfFile{{RFilename: "m-Q4_K_M-00001-of-00003.gguf"}, {RFilename: "m-Q4_K_M-00002-of-00003.gguf"}}); name != "" {
		t.Fatalf("a part is missing, but picked %s", name)
	}
}

// The daily store lists the image encoder of each model that sees pictures
// and fits a phone, once each (toskar-apps#578).
func TestProjectorsForPhones(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		if strings.Contains(r.URL.Path, "Broken") {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		files := []map[string]any{{"type": "file", "path": "m-Q4_K_M.gguf", "size": 2000}}
		if !strings.Contains(r.URL.Path, "Blind") {
			files = append(files, map[string]any{"type": "file", "path": "mmproj-m-f16.gguf", "size": 900})
		}
		_ = json.NewEncoder(w).Encode(files)
	}))
	defer srv.Close()
	c := New()
	c.BaseURL, c.HTTP = srv.URL, srv.Client()
	model := func(name string, size uint64, tags ...string) contracts.StoreModel {
		m := contracts.StoreModel{}
		m.ID, m.Tags, m.SizeBytes = name, tags, size
		m.SourceURL = "https://huggingface.co/org/" + name + "/resolve/main/m-Q4_K_M.gguf"
		return m
	}
	got := c.ProjectorsFor(context.Background(), []contracts.StoreModel{
		model("Sees", 2000, "vision"), model("Sees", 2000, "vision"), model("Blind", 2000, "vision"), model("Broken", 2000, "vision"),
		model("Text", 2000, "general"), model("Huge", 9000, "vision"), model("Unsized", 0, "vision"),
	}, 5000)
	want := StoreProjector{URL: "https://huggingface.co/org/Sees/resolve/main/mmproj-m-f16.gguf", SizeBytes: 900}
	if len(got) != 1 || got["Sees"] != want {
		t.Fatalf("got %+v", got)
	}
	if len(asked) != 3 || asked["/models/org/Sees/tree/main"] != 1 {
		t.Fatalf("asked %v", asked)
	}
}
