package pyenv

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The rig's RX 7900 XTX is found from the kernel driver, past its CPU node,
// and a GPU environment built before it was found is built again (#1319).
func TestAMDGPUArchFromTheKernel(t *testing.T) {
	for want, nodes := range map[string][]string{
		"gfx1100": {"gfx_target_version 0\n", "cpu_cores_count 0\ngfx_target_version 110000\n"},
		"gfx90a":  {"gfx_target_version 90010\n"},
		"gfx942":  {"gfx_target_version 90402\n"},
		"gfx1030": {"gfx_target_version 100300\n"},
		"":        {"gfx_target_version 0\n"},
	} {
		root := t.TempDir()
		for i, props := range nodes {
			dir := filepath.Join(root, string(rune('0'+i)))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "properties"), []byte(props), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := readAMDGPUArch(root); got != want {
			t.Errorf("%q: got %q, want %q", nodes, got, want)
		}
	}
	if got := readAMDGPUArch(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Errorf("no driver: %q", got)
	}

	amdArchOnce.Do(func() {})
	old := amdArch
	t.Cleanup(func() { amdArch = old })
	t.Setenv("UV_AMD_GPU_ARCHITECTURE", "")
	amdArch = "gfx1100"
	gpu := Spec{Name: "speech-voxcpm", Requirements: []string{"voxcpm==2.0.3"}, InstallArgs: []string{"--torch-backend=auto"}}
	if !strings.Contains(requirementsKey(gpu), "amd gfx1100") {
		t.Fatalf("key without the GPU: %q", requirementsKey(gpu))
	}
	if plain := (Spec{Name: "speech", Requirements: []string{"x==1"}}); strings.Contains(requirementsKey(plain), "amd") {
		t.Fatal("an environment without PyTorch's build choice depends on the GPU")
	}
	t.Setenv("UV_AMD_GPU_ARCHITECTURE", "gfx1030")
	if strings.Contains(requirementsKey(gpu), "amd") {
		t.Fatal("the user's own UV_AMD_GPU_ARCHITECTURE was overridden")
	}
}

// On an AMD GPU, PyTorch runs without MIOpen's per-shape search, which made
// each new sentence length of a cloned voice wait about 12 s (#1319).
func TestROCmEnv(t *testing.T) {
	t.Setenv("MIOPEN_FIND_MODE", "")
	if got := rocmEnv(""); got != nil {
		t.Fatalf("no AMD GPU: got %v", got)
	}
	if got := rocmEnv("gfx1100"); !slices.Equal(got, []string{"MIOPEN_FIND_MODE=FAST"}) {
		t.Fatalf("gfx1100: got %v", got)
	}
	t.Setenv("MIOPEN_FIND_MODE", "NORMAL")
	if got := rocmEnv("gfx1100"); got != nil {
		t.Fatalf("the user's own MIOPEN_FIND_MODE was overridden: %v", got)
	}
}
