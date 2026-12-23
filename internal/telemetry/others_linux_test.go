//go:build linux

package telemetry

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAMDOthers(t *testing.T) {
	sys, proc := t.TempDir(), t.TempDir()
	writeTree(t, sys, map[string]string{
		"devices/0000:03:00.0/mem_info_vram_total":        "25753026560\n",
		"devices/0000:03:00.0/mem_info_vram_used":         "21474836480\n",
		"devices/0000:03:00.0/gpu_busy_percent":           "64\n",
		"devices/0000:0c:00.0/mem_info_vram_total":        "536870912\n",
		"devices/0000:0c:00.0/mem_info_vram_used":         "1\n",
		"devices/0000:0c:00.0/gpu_busy_percent":           "0\n",
		"class/kfd/kfd/topology/nodes/0/properties":       "location_id 0\ndomain 0\n",
		"class/kfd/kfd/topology/nodes/0/gpu_id":           "0\n",
		"class/kfd/kfd/topology/nodes/1/properties":       "cpu_cores_count 0\nlocation_id 768\ndomain 0\n",
		"class/kfd/kfd/topology/nodes/1/gpu_id":           "51234\n",
		"class/kfd/kfd/proc/8/vram_51234":                 "4294967296\n",
		"class/drm/card1-DP-1/device/mem_info_vram_total": "99999999999999\n",
	})
	for card, slot := range map[string]string{"card0": "0000:0c:00.0", "card1": "0000:03:00.0"} {
		if err := os.MkdirAll(filepath.Join(sys, "class", "drm", card), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(sys, "devices", slot), filepath.Join(sys, "class", "drm", card, "device")); err != nil {
			t.Fatal(err)
		}
	}
	model := "pos:\t0\ndrm-driver:\tamdgpu\ndrm-pdev:\t0000:03:00.0\ndrm-client-id:\t41\ndrm-memory-vram:\t8388608 KiB\n"
	writeTree(t, proc, map[string]string{
		"7/stat":     "7 (llama-server) S 5 7 7 0\n",
		"7/fdinfo/0": "pos:\t0\nflags:\t02\n",
		"7/fdinfo/5": model,
		// The same opening again, and the small card.
		"7/fdinfo/6": model,
		"7/fdinfo/7": "drm-pdev:\t0000:0c:00.0\ndrm-client-id:\t42\ndrm-memory-vram:\t1024 KiB\n",
		"8/stat":     "8 (python3 (voice)) S 5 8 8 0\n",
		"8/fdinfo/0": "pos:\t0\n",
	})
	// 20 GiB in use, 8 by the model and 4 by the voice through ROCm.
	dev, total := amdCard(sys)
	if total != 25753026560 {
		t.Errorf("card with %d bytes", total)
	}
	got, ok := amdOthers(dev, sys, proc, []int{7, 8})
	if !ok || got.MemoryBytes != 8<<30 || got.BusyPercent != 64 {
		t.Errorf("others = %+v, %v; want 8 GiB and 64%%", got, ok)
	}
	parents, names := linuxProcesses(proc)
	if parents[7] != 5 || names[7] != "llama-server" || names[8] != "python3 (voice)" {
		t.Errorf("processes = %v, %v", parents, names)
	}
	if _, ok := amdOthers("", sys, proc, nil); ok {
		t.Error("no card read as known")
	}
}
