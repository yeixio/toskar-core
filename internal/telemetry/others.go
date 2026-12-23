package telemetry

import (
	"regexp"
	"strconv"
	"strings"
)

// Others is what programs other than Toskar hold and use of this computer's
// graphics card (#1363): the card with the most memory, when it has several.
type Others struct {
	MemoryBytes uint64
	// BusyPercent is how busy the card is.
	BusyPercent float64
	// Apart is set when BusyPercent leaves out Toskar's own work. Otherwise
	// it says something about other programs only while Toskar leaves the
	// card alone.
	Apart bool
}

// serverName is the program that runs Toskar's models. One Toskar didn't
// start is another Toskar's, or another AI program's: two of them giving
// way to each other would leave the card to neither.
const serverName = "llama-server"

// family is roots and every process they started, from each process's
// parent.
func family(parents map[int]int, roots []int) map[int]bool {
	own := map[int]bool{}
	for _, r := range roots {
		own[r] = true
	}
	for pid := range parents {
		var path []int
		// The bound ends a loop, which a reused process ID can make.
		for p, n := pid, 0; p > 0 && n < 64; p, n = parents[p], n+1 {
			if own[p] {
				for _, q := range path {
					own[q] = true
				}
				break
			}
			path = append(path, p)
		}
	}
	return own
}

var (
	// "\GPU Process Memory(pid_1234_luid_0x0_0xD1E4_phys_0)\Dedicated Usage"
	processMemoryRe = regexp.MustCompile(`\\GPU Process Memory\(pid_(\d+)_luid_(0x[0-9a-fA-F]+_0x[0-9a-fA-F]+)_[^)]*\)\\Dedicated Usage$`)
	// "\GPU Engine(pid_1234_luid_0x0_0xD1E4_phys_0_eng_0_engtype_3D)\Utilization Percentage"
	processEngineRe = regexp.MustCompile(`\\GPU Engine\(pid_(\d+)_luid_(0x[0-9a-fA-F]+_0x[0-9a-fA-F]+)_phys_\d+_eng_(\d+)_engtype_(?:3D|VideoEncode)\)\\Utilization Percentage$`)
)

// windowsOthers reads Windows' per-process GPU counters: on the adapter
// where programs that aren't Toskar's hold the most memory, how much they
// hold, and how busy they keep its busiest engine, as Task Manager counts
// it.
func windowsOthers(values map[string]float64, own map[int]bool) (Others, bool) {
	memory := map[string]float64{}
	engines := map[string]map[string]float64{}
	seen := false
	for counter, v := range values {
		if m := processMemoryRe.FindStringSubmatch(counter); m != nil {
			seen = true
			if pid, err := strconv.Atoi(m[1]); err == nil && !own[pid] {
				memory[m[2]] += v
			}
			continue
		}
		if m := processEngineRe.FindStringSubmatch(counter); m != nil {
			if pid, err := strconv.Atoi(m[1]); err == nil && !own[pid] {
				if engines[m[2]] == nil {
					engines[m[2]] = map[string]float64{}
				}
				engines[m[2]][m[3]] += v
			}
		}
	}
	if !seen {
		return Others{}, false
	}
	most := ""
	for luid, v := range memory {
		if most == "" || v > memory[most] || (v == memory[most] && luid < most) {
			most = luid
		}
	}
	busy := 0.0
	for _, v := range engines[most] {
		busy = max(busy, v)
	}
	return Others{MemoryBytes: uint64(memory[most]), BusyPercent: min(busy, 100), Apart: true}, true
}

// nvidiaCard is one line of `nvidia-smi --query-gpu=uuid,utilization.gpu,
// memory.used,memory.total,index`.
type nvidiaCard struct {
	uuid, index string
	busy        float64
	used, total uint64
}

func parseNvidiaCards(text string) []nvidiaCard {
	var out []nvidiaCard
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 5 {
			continue
		}
		busy, err1 := strconv.ParseFloat(strings.TrimSpace(f[1]), 64)
		used, err2 := strconv.ParseUint(strings.TrimSpace(f[2]), 10, 64)
		total, err3 := strconv.ParseUint(strings.TrimSpace(f[3]), 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		out = append(out, nvidiaCard{uuid: strings.TrimSpace(f[0]), index: strings.TrimSpace(f[4]), busy: busy, used: used << 20, total: total << 20})
	}
	return out
}

// nvidiaOthers is the NVIDIA card with the most memory less what ours hold
// there. apps is `nvidia-smi --query-compute-apps=gpu_uuid,pid,
// used_memory`, which lists model servers but not games. It's false when
// what one of ours holds isn't known. pmon is `nvidia-smi pmon -c 1 -s u`,
// how busy each program keeps each card, or "" where it can't be read.
func nvidiaOthers(cards []nvidiaCard, apps, pmon string, ours func(pid int) bool) (Others, bool) {
	if len(cards) == 0 {
		return Others{}, false
	}
	card := cards[0]
	for _, c := range cards[1:] {
		if c.total > card.total {
			card = c
		}
	}
	held := uint64(0)
	for _, line := range strings.Split(apps, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 3 || strings.TrimSpace(f[0]) != card.uuid {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(f[1]))
		if err != nil || !ours(pid) {
			continue
		}
		mib, err := strconv.ParseUint(strings.TrimSpace(f[2]), 10, 64)
		if err != nil {
			return Others{}, false
		}
		held += mib << 20
	}
	o := Others{MemoryBytes: card.used - min(held, card.used), BusyPercent: card.busy}
	if busy, ok := pmonOthers(pmon, card.index, ours); ok {
		o.BusyPercent, o.Apart = busy, true
	}
	return o, true
}

// pmonOthers adds up how busy programs that aren't ours keep the card with
// index, from nvidia-smi's pmon table. Its first line names the columns:
//
//	# gpu         pid   type     sm    mem    enc    dec    command
//	# Idx           #    C/G      %      %      %      %    name
//	    0       4242      G     71     12      -      -    game.x86_64
func pmonOthers(text, index string, ours func(pid int) bool) (float64, bool) {
	gpu, pid, sm := -1, -1, -1
	busy, seen := 0.0, false
	for _, line := range strings.Split(text, "\n") {
		if head, ok := strings.CutPrefix(line, "#"); ok {
			if sm < 0 {
				for i, name := range strings.Fields(head) {
					switch name {
					case "gpu":
						gpu = i
					case "pid":
						pid = i
					case "sm":
						sm = i
					}
				}
			}
			continue
		}
		f := strings.Fields(line)
		if gpu < 0 || pid < 0 || sm < 0 || len(f) <= max(gpu, pid, sm) || f[gpu] != index {
			continue
		}
		// A card nobody uses has one line of dashes.
		seen = true
		n, err := strconv.Atoi(f[pid])
		if err != nil || ours(n) {
			continue
		}
		if v, err := strconv.ParseFloat(f[sm], 64); err == nil {
			busy += v
		}
	}
	return min(busy, 100), seen
}
