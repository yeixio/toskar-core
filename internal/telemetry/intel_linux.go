//go:build linux

package telemetry

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Intel's cards on Linux (#1705). Its two drivers, xe and the older i915,
// say how long a card has slept to everyone, how much memory it has to
// anyone who may use it, and how much of that is in use only to a program
// with the CAP_PERFMON capability. Without that, what other programs hold is
// known for those of the same user as Toskar.

// intelGPU is an Intel card with memory of its own.
type intelGPU struct {
	slot  string
	total uint64
	// used is the memory in use, when usedKnown.
	used      uint64
	usedKnown bool
	// asleep is the file with the milliseconds the card has slept.
	asleep string
}

// intelCard is the Intel card with the most memory. A processor's own
// graphics have none and are left out. regions asks the driver.
func intelCard(sys string, regions func(sys, card string) (total, used uint64, usedKnown bool)) (intelGPU, bool) {
	cards, _ := filepath.Glob(filepath.Join(sys, "class", "drm", "card*"))
	var best intelGPU
	for _, dir := range cards {
		card := filepath.Base(dir)
		if !drmCardRe.MatchString(card) {
			continue
		}
		vendor, err := os.ReadFile(filepath.Join(dir, "device", "vendor"))
		if err != nil || strings.TrimSpace(string(vendor)) != "0x8086" {
			continue
		}
		target, err := filepath.EvalSymlinks(filepath.Join(dir, "device"))
		if err != nil {
			continue
		}
		g := intelGPU{slot: filepath.Base(target)}
		for _, f := range []string{
			filepath.Join(dir, "device", "tile0", "gt0", "gtidle", "idle_residency_ms"),
			filepath.Join(dir, "gt", "gt0", "rc6_residency_ms"),
		} {
			if _, ok := readNumber(f); ok {
				g.asleep = f
				break
			}
		}
		if g.asleep == "" {
			continue
		}
		if g.total, g.used, g.usedKnown = regions(sys, card); g.total > best.total {
			best = g
		}
	}
	return best, best.total > 0
}

// sleepInterval is how long the card's sleep is measured for.
const sleepInterval = 500 * time.Millisecond

// intelOthers is what programs other than pids do with the card: how much
// of the time it was awake, and what they hold of its memory.
func intelOthers(ctx context.Context, card intelGPU, proc string, pids []int) (Others, bool) {
	before, ok := readNumber(card.asleep)
	if !ok {
		return Others{}, false
	}
	start := time.Now()
	select {
	case <-ctx.Done():
		return Others{}, false
	case <-time.After(sleepInterval):
	}
	after, ok := readNumber(card.asleep)
	if !ok {
		return Others{}, false
	}
	o := Others{BusyPercent: awake(before, after, time.Since(start))}
	ours := map[int]bool{}
	held := uint64(0)
	for _, pid := range pids {
		ours[pid] = true
		n, readable := fdinfoVRAM(proc, pid, card.slot)
		if !readable {
			return Others{}, false
		}
		held += n
	}
	if card.usedKnown {
		o.MemoryBytes = card.used - min(held, card.used)
		return o, true
	}
	_, names := linuxProcesses(proc)
	for pid := range names {
		if !ours[pid] {
			n, _ := fdinfoVRAM(proc, pid, card.slot)
			o.MemoryBytes += n
		}
	}
	return o, true
}

// awake is the percent of elapsed a card wasn't asleep, from its counts of
// milliseconds slept. The count can start again from 0.
func awake(before, after uint64, elapsed time.Duration) float64 {
	if after < before || elapsed <= 0 {
		return 0
	}
	slept := float64(after-before) / float64(elapsed.Milliseconds())
	return 100 * (1 - min(slept, 1))
}

// The drivers' question for a card's memory regions, from the kernel's
// include/uapi/drm/xe_drm.h and i915_drm.h.
const (
	ioctlXeDeviceQuery = 0xc0286440
	ioctlI915Query     = 0xc0106479

	xeQueryMemRegions      = 1
	i915QueryMemoryRegions = 4
	// Both list regions of 88 bytes that begin with a class, which is 1 for
	// a card's own memory, after a header that begins with their number.
	regionBytes      = 88
	regionClassVRAM  = 1
	xeRegionHeader   = 8
	i915RegionHeader = 16
)

type xeDeviceQuery struct {
	extensions  uint64
	query, size uint32
	data        uint64
	reserved    [2]uint64
}

type i915QueryItem struct {
	id      uint64
	length  int32
	flags   uint32
	dataPtr uint64
}

type i915Query struct {
	numItems, flags uint32
	itemsPtr        uint64
}

// regionsOf asks the driver of card, such as "card1", for its memory.
func regionsOf(sys, card string) (total, used uint64, usedKnown bool) {
	// The render node of the same card, which people in the render group may
	// open.
	nodes, _ := filepath.Glob(filepath.Join(sys, "class", "drm", card, "device", "drm", "renderD*"))
	if len(nodes) == 0 {
		return 0, 0, false
	}
	f, err := os.OpenFile(filepath.Join("/dev/dri", filepath.Base(nodes[0])), os.O_RDWR, 0)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	driver, err := filepath.EvalSymlinks(filepath.Join(sys, "class", "drm", card, "device", "driver"))
	if err != nil {
		return 0, 0, false
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	switch filepath.Base(driver) {
	case "xe":
		q := &xeDeviceQuery{query: xeQueryMemRegions}
		pin.Pin(q)
		if !ioctl(f, ioctlXeDeviceQuery, unsafe.Pointer(q)) || q.size == 0 {
			return 0, 0, false
		}
		data := make([]byte, q.size)
		pin.Pin(&data[0])
		q.data = uint64(uintptr(unsafe.Pointer(&data[0])))
		if !ioctl(f, ioctlXeDeviceQuery, unsafe.Pointer(q)) {
			return 0, 0, false
		}
		return xeRegions(data)
	case "i915":
		item := &i915QueryItem{id: i915QueryMemoryRegions}
		pin.Pin(item)
		q := &i915Query{numItems: 1, itemsPtr: uint64(uintptr(unsafe.Pointer(item)))}
		pin.Pin(q)
		if !ioctl(f, ioctlI915Query, unsafe.Pointer(q)) || item.length <= 0 {
			return 0, 0, false
		}
		data := make([]byte, item.length)
		pin.Pin(&data[0])
		item.dataPtr = uint64(uintptr(unsafe.Pointer(&data[0])))
		if !ioctl(f, ioctlI915Query, unsafe.Pointer(q)) || item.length <= 0 {
			return 0, 0, false
		}
		return i915Regions(data)
	}
	return 0, 0, false
}

func ioctl(f *os.File, request uintptr, arg unsafe.Pointer) bool {
	for {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), request, uintptr(arg))
		if errno != unix.EINTR && errno != unix.EAGAIN {
			return errno == 0
		}
	}
}

// memoryRegions are the regions in a driver's answer that are the card's
// own memory.
func memoryRegions(data []byte, header int) [][]byte {
	if len(data) < header {
		return nil
	}
	var out [][]byte
	n := int(binary.NativeEndian.Uint32(data))
	for i, at := 0, header; i < n && at+regionBytes <= len(data); i, at = i+1, at+regionBytes {
		if r := data[at : at+regionBytes]; binary.NativeEndian.Uint16(r) == regionClassVRAM {
			out = append(out, r)
		}
	}
	return out
}

// xeRegions reads struct drm_xe_query_mem_regions. used is 0 for a program
// without CAP_PERFMON.
func xeRegions(data []byte) (total, used uint64, usedKnown bool) {
	for _, r := range memoryRegions(data, xeRegionHeader) {
		total += binary.NativeEndian.Uint64(r[8:])
		used += binary.NativeEndian.Uint64(r[16:])
	}
	return total, used, used > 0
}

// i915Regions reads struct drm_i915_query_memory_regions. All of the memory
// is unallocated for a program without CAP_PERFMON.
func i915Regions(data []byte) (total, used uint64, usedKnown bool) {
	for _, r := range memoryRegions(data, i915RegionHeader) {
		probed, free := binary.NativeEndian.Uint64(r[8:]), binary.NativeEndian.Uint64(r[16:])
		total += probed
		used += probed - min(free, probed)
	}
	return total, used, used > 0
}
