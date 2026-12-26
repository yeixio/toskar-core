package llamacpp

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// mb is n MiB in bytes, as the parser counts each buffer.
func mb(n float64) uint64 { return uint64(n * (1 << 20)) }

func TestParseAcceleration(t *testing.T) {
	for _, c := range []struct {
		file string
		want *pluginapi.Acceleration
	}{
		{"vulkan-amd.log", &pluginapi.Acceleration{
			Backend: "vulkan", Devices: []string{"AMD Radeon RX 7900 XTX (RADV NAVI31)"},
			LayersOffloaded: 29, LayersTotal: 29,
			GPUMemoryBytes: mb(4168.09) + mb(448) + mb(304), SystemMemoryBytes: mb(292.36) + mb(0.58) + mb(23.01),
		}},
		{"cuda.log", &pluginapi.Acceleration{
			Backend: "cuda", Devices: []string{"NVIDIA GeForce RTX 4090"},
			LayersOffloaded: 49, LayersTotal: 49,
			GPUMemoryBytes: mb(8148.38) + mb(1536) + mb(696), SystemMemoryBytes: mb(417.66),
		}},
		{"rocm.log", &pluginapi.Acceleration{
			Backend: "rocm", Devices: []string{"AMD Radeon RX 7900 XTX"},
			LayersOffloaded: 29, LayersTotal: 29, GPUMemoryBytes: mb(4168.09),
		}},
		{"metal.log", &pluginapi.Acceleration{
			Backend: "metal", Devices: []string{"Apple M2 Pro"},
			LayersOffloaded: 29, LayersTotal: 29, GPUMemoryBytes: mb(4460.45) + mb(448), SystemMemoryBytes: mb(292.36),
		}},
		{"partial.log", &pluginapi.Acceleration{
			Backend: "vulkan", Devices: []string{"AMD Radeon RX 6600 (RADV NAVI23)"},
			LayersOffloaded: 40, LayersTotal: 65, GPUMemoryBytes: mb(7101.25), SystemMemoryBytes: mb(11305.80),
		}},
		// llama.cpp b11433 (October 2026) on an Apple M5 Pro, at trace
		// verbosity: timestamps, and "(unknown id)" after the device.
		{"metal-b11433.log", &pluginapi.Acceleration{
			Backend: "metal", Devices: []string{"Apple M5 Pro"},
			LayersOffloaded: 17, LayersTotal: 17, GPUMemoryBytes: mb(762.81) + mb(4096) + mb(413.45),
			SystemMemoryBytes: mb(205.49) + mb(1.96) + mb(144.02),
		}},
		// b11149 on an Apple M5 Pro: Qwen 2.5 32B split by --fit (#955),
		// then its draft. The layers are the chat model's, the first
		// loaded; the memory is both.
		{"metal-split-draft.log", &pluginapi.Acceleration{
			Backend: "metal", Devices: []string{"Apple M5 Pro"},
			LayersOffloaded: 50, LayersTotal: 65,
			GPUMemoryBytes: mb(14222.98) + mb(1568) + mb(190.01) + mb(762.81) + mb(256) + mb(64.01),
			// The repacked copy of the layers on the processor isn't counted twice.
			SystemMemoryBytes: mb(4548.34) + mb(2.32) + mb(480) + mb(210.01) + mb(205.49) + mb(1.96) + mb(16.01),
		}},
		// A Vulkan build on Windows names the device's PCI address after
		// its name (#955); the shape of the 32B's start on an RTX 3080 Ti
		// Laptop GPU, 16 GB.
		{"vulkan-nvidia-pci.log", &pluginapi.Acceleration{
			Backend: "vulkan", Devices: []string{"NVIDIA GeForce RTX 3080 Ti Laptop GPU"},
			LayersOffloaded: 42, LayersTotal: 65, GPUMemoryBytes: mb(12000), SystemMemoryBytes: mb(6000),
		}},
		{"cpu.log", &pluginapi.Acceleration{Backend: "cpu", SystemMemoryBytes: mb(4460.45) + mb(448)}},
		{"vulkan-no-offload.log", &pluginapi.Acceleration{Backend: "cpu", LayersTotal: 29, SystemMemoryBytes: mb(4460.45)}},
		{"before-load.log", nil},
	} {
		raw, err := os.ReadFile(filepath.Join("testdata", "offload", c.file))
		if err != nil {
			t.Fatal(err)
		}
		if got := parseAcceleration(string(raw)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got  %+v\n want %+v", c.file, got, c.want)
		}
	}
}

func TestReadAcceleration(t *testing.T) {
	if readAcceleration(filepath.Join(t.TempDir(), "missing.log")) != nil {
		t.Error("a missing log has no acceleration")
	}
	if got := readAcceleration(filepath.Join("testdata", "offload", "metal.log")); got == nil || got.Backend != "metal" {
		t.Errorf("metal log: %+v", got)
	}
}
