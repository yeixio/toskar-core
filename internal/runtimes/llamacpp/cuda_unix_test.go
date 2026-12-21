//go:build unix

package llamacpp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A CUDA build that can't load a model hands it to the main install, in the
// same start, and isn't tried for it again (#1200).
func TestCUDAFallsBackToVulkan(t *testing.T) {
	if bundledLlamaServer() != "" {
		t.Skip("a bundled llama-server takes precedence on this machine")
	}
	r := testRuntime(t, "linux", "amd64", true)
	t.Setenv(fakeLlamaEnv, filepath.Join(t.TempDir(), "children"))
	if err := os.MkdirAll(r.installDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Args[0], r.binaryPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.installDir(), "libggml-vulkan.so"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tries := filepath.Join(t.TempDir(), "tries")
	cuda := filepath.Join(r.cudaDir(), "b13056")
	if err := os.MkdirAll(cuda, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$1\" = --help ] && exit 0\necho x >> '" + tries + "'\necho no CUDA device\nexit 1\n"
	if err := os.WriteFile(filepath.Join(cuda, "llama-server"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.nvidia = func(context.Context) nvidiaCards { return nvidiaCards{Driver: 580, Compute: 86, MemoryBytes: 1 << 30} }
	cfg := pluginapi.ModelStartConfig{ModelID: "big", ModelPath: sized(t, filepath.Join(t.TempDir(), "big.gguf"), 4<<30)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for i := range 2 {
		m, err := r.StartModel(ctx, cfg)
		if err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		if err := r.StopModel(ctx, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(tries); string(b) != "x\n" {
		t.Errorf("CUDA was tried %d times, want once", len(b)/2)
	}
}
