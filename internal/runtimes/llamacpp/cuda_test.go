package llamacpp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func TestParseNvidiaSMI(t *testing.T) {
	got := parseNvidiaSMI("580.95.05, 8.6, 16384\n580.95.05, 12.0, 24576\n")
	if want := (nvidiaCards{Driver: 580, Compute: 86, MemoryBytes: 40960 << 20}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := parseNvidiaSMI("NVIDIA-SMI has failed\n[N/A], [N/A], [N/A]\n"); got != (nvidiaCards{}) {
		t.Errorf("no cards: %+v", got)
	}
}

func TestPickCUDA(t *testing.T) {
	rel := release(b11429Assets...)
	rel.Tag = "b11429"
	for _, tc := range []struct {
		name, goos  string
		cards       nvidiaCards
		build, pack string
	}{
		{"RTX 30 on Windows", "windows", nvidiaCards{Driver: 591, Compute: 86}, "llama-b11429-bin-win-cuda-12.4-x64.zip", "cudart-llama-bin-win-cuda-12.4-x64.zip"},
		{"RTX 30 on Linux", "linux", nvidiaCards{Driver: 550, Compute: 86}, "llama-b11429-bin-ubuntu-cuda-12.8-x64.tar.gz", "cudart-llama-b11429-bin-ubuntu-cuda-12.8-x64.tar.gz"},
		{"RTX 50 on Windows", "windows", nvidiaCards{Driver: 591, Compute: 120}, "llama-b11429-bin-win-cuda-13.4-x64.zip", "cudart-llama-bin-win-cuda-13.4-x64.zip"},
		{"RTX 50 on Linux", "linux", nvidiaCards{Driver: 575, Compute: 120}, "llama-b11429-bin-ubuntu-cuda-12.8-x64.tar.gz", "cudart-llama-b11429-bin-ubuntu-cuda-12.8-x64.tar.gz"},
		{"RTX 50, older driver, Windows", "windows", nvidiaCards{Driver: 572, Compute: 120}, "", ""},
		{"old driver", "linux", nvidiaCards{Driver: 470, Compute: 86}, "", ""},
		{"no card", "linux", nvidiaCards{}, "", ""},
		{"a Mac", "darwin", nvidiaCards{Driver: 591, Compute: 86}, "", ""},
	} {
		build, pack, ok := pickCUDA(rel, tc.goos, tc.cards)
		if build.Name != tc.build || pack.Name != tc.pack || ok != (tc.build != "") {
			t.Errorf("%s: %q, %q, %v", tc.name, build.Name, pack.Name, ok)
		}
	}
	// Without NVIDIA's libraries, the build can't run.
	if _, _, ok := pickCUDA(release("llama-b1-bin-ubuntu-cuda-12.8-x64.tar.gz"), "linux", nvidiaCards{Driver: 580, Compute: 86}); ok {
		t.Error("a build without its cudart pack was picked")
	}
}

// sized writes a file that reads as n bytes long and takes no disk space.
func sized(t *testing.T, path string, n int64) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(n); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestModelBytesCountsEveryFile(t *testing.T) {
	dir := t.TempDir()
	first := sized(t, filepath.Join(dir, "m-00001-of-00003.gguf"), 10)
	sized(t, filepath.Join(dir, "m-00002-of-00003.gguf"), 20)
	sized(t, filepath.Join(dir, "m-00003-of-00003.gguf"), 30)
	proj := sized(t, filepath.Join(dir, "mmproj.gguf"), 5)
	if n := modelBytes(pluginapi.ModelStartConfig{ModelPath: first, Projector: proj}); n != 65 {
		t.Errorf("%d bytes, want 65", n)
	}
}

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	return b.Bytes()
}

// A model bigger than the NVIDIA card starts on Vulkan the first time,
// while the CUDA build downloads, and on CUDA from then on (#1200).
func TestCUDAForModelsBiggerThanTheCard(t *testing.T) {
	if serverName() != "llama-server" {
		t.Skip("the test archive holds a Linux build")
	}
	const build = "ubuntu-cuda-12.8-x64.tar.gz"
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		downloads++
		if strings.Contains(req.URL.Path, "cudart") {
			_, _ = w.Write(tarOf(t, map[string]string{"libcudart.so.12": "cudart"}))
			return
		}
		_, _ = w.Write(tarOf(t, map[string]string{"llama/llama-server": "server", "llama/libggml-cuda.so": "ggml"}))
	}))
	defer srv.Close()

	r := testRuntime(t, "linux", "amd64", true)
	installFake(t, r, "libggml-vulkan.so")
	setMain := func(tag string) {
		if err := os.WriteFile(filepath.Join(r.installDir(), versionFile), []byte(tag+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setMain("b13056")
	r.nvidia = func(context.Context) nvidiaCards { return nvidiaCards{Driver: 580, Compute: 86, MemoryBytes: 16 << 30} }
	r.releaseTag = func(_ context.Context, tag string) (ghRelease, error) {
		rel := ghRelease{Tag: tag}
		for _, n := range []string{"llama-" + tag + "-bin-" + build, "cudart-llama-" + tag + "-bin-" + build} {
			rel.Assets = append(rel.Assets, ghAsset{Name: n, BrowserDownloadURL: srv.URL + "/" + n})
		}
		return rel, nil
	}
	dir := t.TempDir()
	big := pluginapi.ModelStartConfig{ModelPath: sized(t, filepath.Join(dir, "big.gguf"), 21<<30)}
	small := pluginapi.ModelStartConfig{ModelPath: sized(t, filepath.Join(dir, "small.gguf"), 8<<30)}
	ctx := context.Background()

	// Not allowed: nothing is downloaded.
	if p, _ := r.cudaFor(ctx, big); p != "" || r.cuda.busy {
		t.Fatalf("not allowed: %q, downloading %v", p, r.cuda.busy)
	}
	installed := make(chan string, 1)
	r.CUDAAllowed = func(context.Context) bool { return true }
	r.CUDAInstalled = func(_ context.Context, tag string) { installed <- tag }
	waitInstalled := func(want string) {
		t.Helper()
		select {
		case tag := <-installed:
			if tag != want {
				t.Fatalf("installed %s, want %s", tag, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the CUDA build wasn't installed")
		}
	}

	if p, _ := r.cudaFor(ctx, small); p != "" || r.cuda.busy {
		t.Fatalf("a model that fits: %q", p)
	}
	if p, _ := r.cudaFor(ctx, big); p != "" {
		t.Fatalf("first start: %q, want Vulkan while CUDA downloads", p)
	}
	waitInstalled("b13056")
	p, tag := r.cudaFor(ctx, big)
	if p != filepath.Join(r.cudaDir(), "b13056", "llama-server") || tag != "b13056" {
		t.Fatalf("next start: %q %q", p, tag)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "libcudart.so.12")); err != nil {
		t.Fatalf("NVIDIA's libraries aren't beside it: %v", err)
	}
	if p, _ := r.cudaFor(ctx, small); p != "" {
		t.Fatalf("a model that fits went to CUDA: %q", p)
	}
	if det, _ := r.Detect(ctx); !strings.Contains(strings.Join(det.Backends, " "), "cuda") {
		t.Fatalf("backends %v", det.Backends)
	}

	// A weekly llama.cpp update doesn't download it again.
	setMain("b13100")
	if p, _ := r.cudaFor(ctx, big); p == "" || downloads != 2 {
		t.Fatalf("after an update: %q, %d downloads", p, downloads)
	}

	// A model CUDA couldn't load goes to Vulkan; one newer than the build
	// brings a newer build, and is tried on it.
	r.noteCUDAFailed("b13056", big.ModelPath, true)
	r.cuda.tried = time.Time{}
	if p, _ := r.cudaFor(ctx, big); p != "" {
		t.Fatalf("after CUDA failed: %q", p)
	}
	waitInstalled("b13100")
	if _, tag := r.cudaFor(ctx, big); tag != "b13100" {
		t.Fatalf("after the newer build: %q", tag)
	}
	if _, err := os.Stat(filepath.Join(r.cudaDir(), "b13056")); !os.IsNotExist(err) {
		t.Fatalf("the old build is still here: %v", err)
	}
}

func TestCUDAOnlyBesideVulkan(t *testing.T) {
	r := testRuntime(t, "linux", "amd64", true)
	r.nvidia = func(context.Context) nvidiaCards { return nvidiaCards{Driver: 580, Compute: 86, MemoryBytes: 1 << 30} }
	big := pluginapi.ModelStartConfig{ModelPath: sized(t, filepath.Join(t.TempDir(), "big.gguf"), 4<<30)}
	installFake(t, r)
	if r.wantsCUDA(context.Background(), big) {
		t.Error("a CPU build, or one placed by hand, is left as it is")
	}
	installFake(t, r, "libggml-vulkan.so")
	if !r.wantsCUDA(context.Background(), big) {
		t.Error("a model bigger than the card wants CUDA beside Vulkan")
	}
	big.Mode = pluginapi.ModeEmbedding
	if r.wantsCUDA(context.Background(), big) {
		t.Error("an embedding model stays on Vulkan")
	}
}

// An update takes the Vulkan library away while it swaps the main install
// in; a model started just then still gets its CUDA build.
func TestCUDAWaitsForAnUpdate(t *testing.T) {
	r := testRuntime(t, "linux", "amd64", true)
	installFake(t, r)
	r.nvidia = func(context.Context) nvidiaCards { return nvidiaCards{Driver: 580, Compute: 86, MemoryBytes: 1 << 30} }
	big := pluginapi.ModelStartConfig{ModelPath: sized(t, filepath.Join(t.TempDir(), "big.gguf"), 4<<30)}
	cuda := filepath.Join(r.cudaDir(), "b13056")
	if err := os.MkdirAll(cuda, 0o755); err != nil {
		t.Fatal(err)
	}
	sized(t, filepath.Join(cuda, serverName()), 1)

	r.installMu.Lock()
	got := make(chan string, 1)
	go func() { _, tag := r.cudaFor(context.Background(), big); got <- tag }()
	select {
	case tag := <-got:
		t.Fatalf("chose %q in the middle of the update", tag)
	case <-time.After(50 * time.Millisecond):
	}
	installFake(t, r, "libggml-vulkan.so")
	r.installMu.Unlock()
	if tag := <-got; tag != "b13056" {
		t.Fatalf("after the update: %q", tag)
	}
}

// nvidia-smi can fail while the driver is busy, so no cards isn't kept.
func TestNvidiaCardsReadAgain(t *testing.T) {
	r := testRuntime(t, "linux", "amd64", true)
	reads := 0
	r.nvidia = func(context.Context) nvidiaCards {
		if reads++; reads == 1 {
			return nvidiaCards{}
		}
		return nvidiaCards{MemoryBytes: 16 << 30}
	}
	for i, want := range []uint64{0, 16 << 30, 16 << 30} {
		if got := r.nvidiaCards(context.Background()).MemoryBytes; got != want {
			t.Errorf("read %d: %d, want %d", i+1, got, want)
		}
	}
	if reads != 2 {
		t.Errorf("%d reads, want 2", reads)
	}
}
