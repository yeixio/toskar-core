//go:build linux

package telemetry

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ReadOthers reads what programs other than the processes own, and those
// they started, do with this computer's graphics card. It's false where
// that can't be told.
//
// A game run by another person on this computer can't be looked into, so
// it's what the card's driver says is in use less what Toskar's own
// processes hold.
func ReadOthers(ctx context.Context, own []int) (Others, bool) {
	parents, names := linuxProcesses("/proc")
	mine := family(parents, own)
	ours := func(pid int) bool { return mine[pid] || names[pid] == serverName }
	if exe, err := exec.LookPath("nvidia-smi"); err == nil {
		cards, err := run(ctx, exe, "--query-gpu=uuid,utilization.gpu,memory.used,memory.total,index", "--format=csv,noheader,nounits")
		if err == nil {
			apps, err := run(ctx, exe, "--query-compute-apps=gpu_uuid,pid,used_memory", "--format=csv,noheader,nounits")
			if err != nil {
				return Others{}, false
			}
			// The driver doesn't tell programs apart on every card.
			pmon, _ := run(ctx, exe, "pmon", "-c", "1", "-s", "u")
			return nvidiaOthers(parseNvidiaCards(cards), apps, pmon, ours)
		}
	}
	var pids []int
	for pid := range names {
		if ours(pid) {
			pids = append(pids, pid)
		}
	}
	amd, amdMemory := amdCard("/sys")
	// An AMD processor's own graphics can sit beside an Intel card.
	if card, ok := intelCard("/sys", regionsOf); ok && card.total > amdMemory {
		return intelOthers(ctx, card, "/proc", pids)
	}
	return amdOthers(amd, "/sys", "/proc", pids)
}

// linuxProcesses are each process's parent and name.
func linuxProcesses(proc string) (parents map[int]int, names map[int]string) {
	parents, names = map[int]int{}, map[int]string{}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return parents, names
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(proc, e.Name(), "stat"))
		if err != nil {
			continue
		}
		// "1234 (a name) S 1 ...": the name may hold spaces and brackets.
		text := string(raw)
		open, end := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')')
		if open < 0 || end < open {
			continue
		}
		f := strings.Fields(text[end+1:])
		if len(f) < 2 {
			continue
		}
		parent, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		parents[pid], names[pid] = parent, text[open+1:end]
	}
	return parents, names
}

// readNumber is the number a file holds.
func readNumber(path string) (uint64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	return n, err == nil
}

// amdCard is the AMD card with the most memory, and how much it has, or "".
func amdCard(sys string) (dev string, total uint64) {
	devices, _ := filepath.Glob(filepath.Join(sys, "class", "drm", "card*", "device"))
	for _, d := range devices {
		if !drmCardRe.MatchString(filepath.Base(filepath.Dir(d))) {
			continue
		}
		if n, ok := readNumber(filepath.Join(d, "mem_info_vram_total")); ok && n > total {
			dev, total = d, n
		}
	}
	return dev, total
}

// amdOthers is what the AMD card dev has in use less what pids hold there.
// It's false when a model server's share can't be read, as another
// person's can't.
func amdOthers(dev, sys, proc string, pids []int) (Others, bool) {
	if dev == "" {
		return Others{}, false
	}
	used, ok1 := readNumber(filepath.Join(dev, "mem_info_vram_used"))
	busy, ok2 := readNumber(filepath.Join(dev, "gpu_busy_percent"))
	target, err := filepath.EvalSymlinks(dev)
	if !ok1 || !ok2 || err != nil {
		return Others{}, false
	}
	slot := filepath.Base(target)
	kfd := kfdID(sys, slot)
	held := uint64(0)
	for _, pid := range pids {
		drawn, readable := fdinfoVRAM(proc, pid, slot)
		computed, listed := uint64(0), false
		if kfd != "" {
			computed, listed = readNumber(filepath.Join(sys, "class", "kfd", "kfd", "proc", strconv.Itoa(pid), "vram_"+kfd))
		}
		if !readable && !listed {
			return Others{}, false
		}
		// Newer kernels count ROCm's memory in both places.
		held += max(drawn, computed)
	}
	return Others{MemoryBytes: used - min(held, used), BusyPercent: float64(busy)}, true
}

// kfdID is the ID ROCm's driver gives the card in PCI slot
// ("0000:03:00.0"), or "".
func kfdID(sys, slot string) string {
	nodes, _ := filepath.Glob(filepath.Join(sys, "class", "kfd", "kfd", "topology", "nodes", "*"))
	for _, n := range nodes {
		raw, err := os.ReadFile(filepath.Join(n, "properties"))
		if err != nil {
			continue
		}
		var location, domain uint64
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 {
				continue
			}
			switch f[0] {
			case "location_id":
				location, _ = strconv.ParseUint(f[1], 10, 64)
			case "domain":
				domain, _ = strconv.ParseUint(f[1], 10, 64)
			}
		}
		if location == 0 || fmt.Sprintf("%04x:%02x:%02x.%x", domain, location>>8, location>>3&0x1f, location&7) != slot {
			continue
		}
		if id, err := os.ReadFile(filepath.Join(n, "gpu_id")); err == nil {
			return strings.TrimSpace(string(id))
		}
	}
	return ""
}

// cardMemoryRe is what a process holds of a card's own memory: "vram" by
// AMD's driver, "vram0" by Intel's xe, and "local0" by its i915.
var cardMemoryRe = regexp.MustCompile(`^drm-(?:memory|resident)-((?:vram|local)\d*)$`)

// fdinfoVRAM is the memory process pid holds on the card in slot, from what
// the kernel says of its open graphics files; false when they can't be
// read.
func fdinfoVRAM(proc string, pid int, slot string) (uint64, bool) {
	dir := filepath.Join(proc, strconv.Itoa(pid), "fdinfo")
	files, err := os.ReadDir(dir)
	if err != nil {
		// One that has ended holds nothing.
		return 0, os.IsNotExist(err)
	}
	total := uint64(0)
	seen := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil || !strings.Contains(string(raw), "drm-client-id") {
			continue
		}
		var device, client string
		// A region is named twice where a driver gives its old name too.
		regions := map[string]uint64{}
		for _, line := range strings.Split(string(raw), "\n") {
			name, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			switch name {
			case "drm-pdev":
				device = value
			case "drm-client-id":
				client = value
			default:
				if m := cardMemoryRe.FindStringSubmatch(name); m != nil {
					regions[m[1]] = max(regions[m[1]], drmBytes(value))
				}
			}
		}
		// One opening of the card can have several file descriptors.
		if device != slot || seen[client] {
			continue
		}
		seen[client] = true
		for _, n := range regions {
			total += n
		}
	}
	return total, true
}

// drmBytes reads "123 KiB", "4 MiB", or a number of bytes.
func drmBytes(value string) uint64 {
	f := strings.Fields(value)
	if len(f) == 0 {
		return 0
	}
	n, err := strconv.ParseUint(f[0], 10, 64)
	if err != nil {
		return 0
	}
	if len(f) > 1 {
		switch f[1] {
		case "KiB":
			return n << 10
		case "MiB":
			return n << 20
		}
	}
	return n
}
