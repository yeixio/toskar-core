package pyenv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// kfdNodes is where Linux's AMD GPU driver lists each GPU's properties.
var kfdNodes = "/sys/class/kfd/kfd/topology/nodes"

var (
	amdArchOnce sync.Once
	amdArch     string
)

// amdGPUArch is the first AMD GPU's architecture, such as gfx1100 for a
// Radeon RX 7900 XTX, read from the kernel driver, or "" without one.
func amdGPUArch() string {
	amdArchOnce.Do(func() {
		if runtime.GOOS != "linux" {
			return
		}
		if _, err := os.Stat("/proc/driver/nvidia/version"); err == nil {
			// uv finds an NVIDIA GPU itself; an AMD answer would win over it.
			return
		}
		amdArch = readAMDGPUArch(kfdNodes)
	})
	return amdArch
}

// readAMDGPUArch reads gfx_target_version (major*10000 + minor*100 +
// stepping, the stepping written in hex: 90010 is gfx90a) from the first
// GPU node under root.
func readAMDGPUArch(root string) string {
	nodes, _ := filepath.Glob(filepath.Join(root, "*", "properties"))
	slices.Sort(nodes)
	for _, p := range nodes {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 || f[0] != "gfx_target_version" {
				continue
			}
			v, err := strconv.Atoi(f[1])
			if err != nil || v == 0 {
				continue // a CPU node
			}
			return fmt.Sprintf("gfx%d%d%x", v/10000, v/100%100, v%100)
		}
	}
	return ""
}

// torchAMD is the AMD GPU architecture uv is told about when spec asks
// for the PyTorch build that fits the computer. uv finds an AMD GPU only
// through ROCm's rocm_agent_enumerator, which PyTorch's own ROCm build
// doesn't need and Toskar's service often can't find, so it installed the
// CPU build and a cloned voice took 30 s a sentence on the rig (#1319).
func torchAMD(spec Spec) string {
	if !slices.Contains(spec.InstallArgs, "--torch-backend=auto") || os.Getenv("UV_AMD_GPU_ARCHITECTURE") != "" {
		return ""
	}
	return amdGPUArch()
}

// rocmEnv is what PyTorch's ROCm build is run with on an AMD GPU. By
// default AMD's MIOpen times every way of running each new convolution
// shape before its first use, about 12 s on a Radeon RX 7900 XTX. A cloned
// voice's audio decoder sees a new shape with every sentence length, so it
// read 3 to 7 times slower than it speaks; with FAST, MIOpen picks from its
// own tables and the same voice read at 0.7 (#1319). The user's own
// MIOPEN_FIND_MODE is kept.
func rocmEnv(arch string) []string {
	if arch == "" || os.Getenv("MIOPEN_FIND_MODE") != "" {
		return nil
	}
	return []string{"MIOPEN_FIND_MODE=FAST"}
}
