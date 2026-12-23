//go:build windows

package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows' performance counters, read through pdh.dll by their English
// names, which PdhAddEnglishCounter takes whatever the system's language
// is. The typeperf command takes only the translated names (#1705).
var (
	pdh                  = windows.NewLazySystemDLL("pdh.dll")
	pdhOpenQuery         = pdh.NewProc("PdhOpenQueryW")
	pdhAddEnglishCounter = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollectQueryData  = pdh.NewProc("PdhCollectQueryData")
	pdhFormattedArray    = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pdhCloseQuery        = pdh.NewProc("PdhCloseQuery")
)

const (
	pdhFmtDouble   = 0x00000200
	pdhFmtNoCap100 = 0x00008000
	pdhMoreData    = 0x800007D2
	// The readings a counter's status calls valid.
	pdhValidData = 0
	pdhNewData   = 1

	// counterInterval is how long the counters that are rates, such as how
	// busy a processor is, are measured for.
	counterInterval = time.Second
)

// pdhItem is PDH_FMT_COUNTERVALUE_ITEM_W holding a double.
type pdhItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

// readCounters reads the counters at paths, each `\Object(instance)\Counter`
// in English, where the instance may be `*`. A counter this computer
// doesn't have is left out.
func readCounters(ctx context.Context, paths ...string) (map[string]float64, error) {
	if err := pdh.Load(); err != nil {
		return nil, err
	}
	var query uintptr
	if r, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&query))); r != 0 {
		return nil, fmt.Errorf("open the performance counters: 0x%x", r)
	}
	defer pdhCloseQuery.Call(query)
	counters := map[string]uintptr{}
	for _, path := range paths {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return nil, err
		}
		var counter uintptr
		if r, _, _ := pdhAddEnglishCounter.Call(query, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&counter))); r == 0 {
			counters[path] = counter
		}
	}
	if len(counters) == 0 {
		return nil, errors.New("this Windows has none of the performance counters")
	}
	for i := range 2 {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(counterInterval):
			}
		}
		if r, _, _ := pdhCollectQueryData.Call(query); r != 0 {
			return nil, fmt.Errorf("read the performance counters: 0x%x", r)
		}
	}
	out := map[string]float64{}
	for path, counter := range counters {
		for name, v := range counterNames(path, counterValues(counter)) {
			out[name] = v
		}
	}
	return out, nil
}

// counterValues are a counter's readings by instance.
func counterValues(counter uintptr) map[string]float64 {
	const format = pdhFmtDouble | pdhFmtNoCap100
	var size, count uint32
	if r, _, _ := pdhFormattedArray.Call(counter, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0); r != pdhMoreData || size == 0 {
		return nil
	}
	// Items first, then the names they point to; items, so it's aligned.
	buf := make([]pdhItem, int(size)/int(unsafe.Sizeof(pdhItem{}))+1)
	if r, _, _ := pdhFormattedArray.Call(counter, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return nil
	}
	out := map[string]float64{}
	for _, item := range buf[:min(int(count), len(buf))] {
		if item.status == pdhValidData || item.status == pdhNewData {
			out[windows.UTF16PtrToString(item.name)] = item.value
		}
	}
	return out
}
