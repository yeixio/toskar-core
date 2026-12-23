//go:build windows

package telemetry

import (
	"context"
	"strings"
	"testing"
)

// On a real Windows: the binding to pdh.dll reads a counter every Windows
// has, by its English name, and leaves out one there isn't.
func TestWindowsCounters(t *testing.T) {
	const processor = `\Processor(_Total)\% Processor Time`
	got, err := readCounters(context.Background(), processor, `\Processor(*)\% Idle Time`, `\No Such Object(*)\Nothing`)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got[processor]; !ok || v < 0 || v > 100 {
		t.Errorf("processor time = %v, %v", v, ok)
	}
	idle := 0
	for name := range got {
		if strings.HasSuffix(name, `\% Idle Time`) {
			idle++
		}
		if strings.Contains(name, "No Such Object") {
			t.Errorf("read %s", name)
		}
	}
	// Each processor, and their total.
	if idle < 2 {
		t.Errorf("%d idle times in %v", idle, got)
	}
}

func TestReadOnWindows(t *testing.T) {
	s := NewReader().Read(context.Background())
	if s.CPUPercent == nil || s.MemoryTotalBytes == nil {
		t.Errorf("reading = %+v", s)
	}
	// A runner has no graphics card; this only must not fail.
	others, ok := ReadOthers(context.Background(), nil)
	t.Logf("others = %+v, %v", others, ok)
}
