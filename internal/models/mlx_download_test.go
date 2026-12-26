package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/internal/mlxmodel/mlxtest"
	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const mlxLink = "https://huggingface.co/mlx-community/Qwen3-8B-4bit"

// mlxHub serves the files of an MLX model as its repository would.
type mlxHub struct {
	dir   string
	repo  hfclient.MLXRepo
	mu    sync.Mutex
	asked []string
	// broken is a file that can't be downloaded.
	broken string
}

func newMLXHub(t *testing.T) *mlxHub {
	h := &mlxHub{dir: filepath.Join(t.TempDir(), "Qwen3-8B-4bit")}
	mlxtest.Model(t, h.dir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		h.mu.Lock()
		h.asked = append(h.asked, name)
		broken := h.broken == name
		h.mu.Unlock()
		if broken {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		http.ServeFile(w, r, filepath.Join(h.dir, name))
	}))
	t.Cleanup(srv.Close)
	d, err := mlxmodel.Inspect(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	h.repo = hfclient.MLXRepo{Name: "Qwen3-8B-4bit", Details: d}
	entries, _ := os.ReadDir(h.dir)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(h.dir, e.Name()))
		f := hfclient.File{Path: e.Name(), URL: srv.URL + "/" + e.Name(), Size: uint64(len(b))}
		if strings.HasSuffix(e.Name(), ".safetensors") {
			sum := sha256.Sum256(b)
			f.SHA256 = hex.EncodeToString(sum[:])
		}
		h.repo.Files = append(h.repo.Files, f)
	}
	return h
}

func (h *mlxHub) took() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := slices.Clone(h.asked)
	h.asked = nil
	sort.Strings(out)
	return out
}

func mlxManager(t *testing.T, h *mlxHub) (*Manager, *Storage) {
	t.Helper()
	m, storage, dir := importManager(t)
	m.Home = filepath.Join(dir, "home")
	isolateAppDirs(t, m.Home)
	m.MLXUnavailable = func() string { return "" }
	m.ResolveMLX = func(context.Context, string) (hfclient.MLXRepo, error) { return h.repo, nil }
	return m, storage
}

// An MLX model downloads from its repository's page into a folder of its
// own, and goes away with it (#1709).
func TestInstallMLXFromLink(t *testing.T) {
	h := newMLXHub(t)
	m, storage := mlxManager(t, h)
	ctx := context.Background()

	p, err := m.PreviewURL(ctx, mlxLink)
	if err != nil {
		t.Fatal(err)
	}
	var total uint64
	for _, f := range h.repo.Files {
		total += f.Size
	}
	if p.Format != "mlx" || p.ModelID != "qwen3-8b-4bit-mlx" || p.SizeBytes != total || p.Installed || len(p.Elsewhere) != 0 {
		t.Fatalf("preview %+v", p)
	}
	id, err := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: mlxLink}, true)
	if err != nil {
		t.Fatal(err)
	}
	ok, at, _ := storage.IsInstalled(ctx, id)
	if !ok || id != p.ModelID || at != storage.MLXDir(id) {
		t.Fatalf("installed %v as %s at %s", ok, id, at)
	}
	if _, err := mlxmodel.Inspect(at); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(storage.MLXTempDir(id)); !os.IsNotExist(err) {
		t.Fatal("the download's own folder is still there")
	}
	e, _ := m.catalog.Get(id)
	if e.Source.URL != mlxLink || e.Source.Format != "mlx" || !slices.Equal(e.Runtime, []string{"mlx"}) || e.Context != 40960 ||
		e.Parameters != "8B" || e.Variant != "4bit" || !e.Capabilities.ToolCalling || !e.Capabilities.Thinks || e.SizeBytes != total {
		t.Fatalf("entry %+v", e)
	}
	// Another joined computer can copy a file of it.
	if at, of, ok := m.FileBySHA256(ctx, h.repo.Files[slices.IndexFunc(h.repo.Files, func(f hfclient.File) bool { return f.SHA256 != "" })].SHA256); !ok || of != id || filepath.Dir(at) != storage.MLXDir(id) {
		t.Fatalf("by checksum: %s %s %v", at, of, ok)
	}
	if p, _ := m.PreviewURL(ctx, mlxLink); !p.Installed || p.InstalledAs != id {
		t.Fatalf("preview once it's here: %+v", p)
	}
	h.took()
	if _, err := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: mlxLink}, true); err != nil || len(h.took()) != 0 {
		t.Fatalf("installing it again: %v", err)
	}
	if err := m.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(at); !os.IsNotExist(err) {
		t.Fatal("deleting the model left its folder")
	}
}

// A download that stopped goes on without the weights it has, and without
// files the repository dropped since.
func TestMLXDownloadGoesOn(t *testing.T) {
	h := newMLXHub(t)
	m, storage := mlxManager(t, h)
	ctx := context.Background()
	h.broken = "model-00002-of-00002.safetensors"
	id, err := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: mlxLink}, true)
	if err == nil {
		t.Fatal("installed without all its weights")
	}
	if ok, _, _ := storage.IsInstalled(ctx, id); ok {
		t.Fatal("marked installed")
	}
	if _, err := os.Stat(storage.MLXDir(id)); !os.IsNotExist(err) {
		t.Fatal("half a model is in the models folder")
	}
	mlxtest.Write(t, storage.MLXTempDir(id), map[string]string{"model-old.safetensors": "old"})
	h.took()
	h.broken = ""
	if err := m.Install(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if took := h.took(); slices.Contains(took, "model-00001-of-00002.safetensors") || !slices.Contains(took, "model-00002-of-00002.safetensors") {
		t.Fatalf("downloaded %v", took)
	}
	if _, err := os.Stat(filepath.Join(storage.MLXDir(id), "model-old.safetensors")); !os.IsNotExist(err) {
		t.Fatal("a file the repository doesn't have is in the model")
	}
}

// What can't work is refused before anything downloads, and says why.
func TestMLXLinkRefused(t *testing.T) {
	h := newMLXHub(t)
	m, storage := mlxManager(t, h)
	ctx := context.Background()
	try := func(link string) string {
		t.Helper()
		_, err := m.PreviewURL(ctx, link)
		_, err2 := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: link}, true)
		if codeOf(err) != codeOf(err2) {
			t.Fatalf("preview says %v, install %v", err, err2)
		}
		return codeOf(err2)
	}
	if c := try("https://huggingface.co/datasets/org/x"); c != "MODEL_LINK_UNSUPPORTED" {
		t.Fatalf("a dataset: %s", c)
	}
	m.MLXUnavailable = nil
	if c := try(mlxLink); c != MLXNeedsMac {
		t.Fatalf("not on a Mac: %s", c)
	}
	m.MLXUnavailable = func() string { return "" }
	h.repo.Details.Architecture = "gpt_oss"
	if c := try(mlxLink); c != MLXArchitecture {
		t.Fatalf("gpt-oss: %s", c)
	}
	for want, err := range map[string]error{"MLX_NOT_IN_REPO": hfclient.ErrNotMLX, "MODEL_REPO_UNREADABLE": errors.New("status 401"), "MODEL_FILE_INVALID": mlxmodel.ErrOwnCode} {
		m.ResolveMLX = func(context.Context, string) (hfclient.MLXRepo, error) { return hfclient.MLXRepo{}, err }
		if c := try(mlxLink); c != want {
			t.Fatalf("%v: %s", err, c)
		}
	}
	if len(h.took()) != 0 {
		t.Fatal("something was downloaded")
	}

	// A folder the person put there stays as it is.
	h.repo.Details.Architecture = "qwen3"
	m.ResolveMLX = func(context.Context, string) (hfclient.MLXRepo, error) { return h.repo, nil }
	mlxtest.Write(t, storage.MLXDir("qwen3-8b-4bit-mlx"), map[string]string{"notes.txt": "mine"})
	if _, err := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: mlxLink}, true); err == nil {
		t.Fatal("replaced a folder that was there")
	}
	if b, _ := os.ReadFile(filepath.Join(storage.MLXDir("qwen3-8b-4bit-mlx"), "notes.txt")); string(b) != "mine" {
		t.Fatal("changed a folder that was there")
	}
	// Another ID is another folder, and never one outside the models folder.
	id, err := m.InstallFromURL(ctx, contracts.InstallFromURLRequest{SourceURL: mlxLink, ID: "../../Other"}, true)
	if err != nil || id != "other" {
		t.Fatalf("installed as %q: %v", id, err)
	}
}

// The same model in LM Studio is offered where it is.
func TestMLXLinkElsewhere(t *testing.T) {
	h := newMLXHub(t)
	m, _ := mlxManager(t, h)
	lm := filepath.Join(m.Home, ".lmstudio", "models", "mlx-community", "Qwen3-8B-4bit")
	mlxtest.Model(t, lm)
	p, err := m.PreviewURL(context.Background(), mlxLink)
	if err != nil || len(p.Elsewhere) != 1 || p.Elsewhere[0].Path != lm {
		t.Fatalf("preview %+v, %v", p, err)
	}
}
