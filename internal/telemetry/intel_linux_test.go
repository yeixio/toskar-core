//go:build linux

package telemetry

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIntelOthers(t *testing.T) {
	sys, proc := t.TempDir(), t.TempDir()
	writeTree(t, sys, map[string]string{
		// The processor's graphics, an Arc card on xe, and one on i915.
		"devices/0000:00:02.0/vendor":                             "0x8086\n",
		"devices/0000:03:00.0/vendor":                             "0x8086\n",
		"devices/0000:03:00.0/tile0/gt0/gtidle/idle_residency_ms": "5000\n",
		"devices/0000:04:00.0/vendor":                             "0x8086\n",
		"devices/0000:05:00.0/vendor":                             "0x1002\n",
		"class/drm/card0/gt/gt0/rc6_residency_ms":                 "100\n",
		"class/drm/card2/gt/gt0/rc6_residency_ms":                 "100\n",
		"class/drm/card1-DP-1/device/vendor":                      "0x8086\n",
	})
	for card, slot := range map[string]string{"card0": "0000:00:02.0", "card1": "0000:03:00.0", "card2": "0000:04:00.0", "card3": "0000:05:00.0"} {
		if err := os.MkdirAll(filepath.Join(sys, "class", "drm", card), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(sys, "devices", slot), filepath.Join(sys, "class", "drm", card, "device")); err != nil {
			t.Fatal(err)
		}
	}
	memory := map[string]uint64{"card1": 16 << 30, "card2": 8 << 30}
	card, ok := intelCard(sys, func(_, card string) (uint64, uint64, bool) { return memory[card], 0, false })
	if !ok || card.slot != "0000:03:00.0" || card.total != 16<<30 {
		t.Fatalf("card = %+v, %v", card, ok)
	}
	if _, ok := intelCard(sys, func(string, string) (uint64, uint64, bool) { return 0, 0, false }); ok {
		t.Error("graphics without memory read as a card")
	}

	opening := func(client, slot, memory string) string {
		return "drm-pdev:\t" + slot + "\ndrm-client-id:\t" + client + "\n" + memory
	}
	writeTree(t, proc, map[string]string{
		"7/stat":     "7 (llama-server) S 5 7 7 0\n",
		"7/fdinfo/5": opening("1", "0000:03:00.0", "drm-total-vram0:\t9 GiB\ndrm-resident-vram0:\t4194304 KiB\n"),
		"9/stat":     "9 (game) S 1 9 9 0\n",
		"9/fdinfo/3": opening("2", "0000:03:00.0", "drm-resident-system:\t9999999 KiB\ndrm-resident-vram0:\t3072 MiB\n"),
		"9/fdinfo/4": opening("3", "0000:03:00.0", "drm-resident-local0:\t1024 MiB\n"),
		"9/fdinfo/5": opening("4", "0000:04:00.0", "drm-resident-vram0:\t1024 MiB\n"),
	})
	// The kernel tells only what this user's programs hold. The card's sleep
	// doesn't move, so it's awake all the time.
	got, ok := intelOthers(context.Background(), card, proc, []int{7})
	if !ok || got.MemoryBytes != 4<<30 || got.BusyPercent != 100 || got.Apart {
		t.Errorf("others = %+v, %v; want 4 GiB and 100%%", got, ok)
	}
	// It tells all that's in use: 10 GiB, 4 of them the model's.
	card.used, card.usedKnown = 10<<30, true
	if got, ok = intelOthers(context.Background(), card, proc, []int{7}); !ok || got.MemoryBytes != 6<<30 {
		t.Errorf("with CAP_PERFMON = %+v, %v; want 6 GiB", got, ok)
	}
}

func TestAwake(t *testing.T) {
	for _, c := range []struct {
		before, after uint64
		want          float64
	}{{1000, 1500, 0}, {1000, 1000, 100}, {1000, 1125, 75}, {1000, 1600, 0}, {1000, 5, 0}} {
		if got := awake(c.before, c.after, 500*time.Millisecond); got != c.want {
			t.Errorf("awake(%d, %d) = %v, want %v", c.before, c.after, got, c.want)
		}
	}
}

func TestIntelRegions(t *testing.T) {
	answer := func(header int, regions ...[3]uint64) []byte {
		out := make([]byte, header+len(regions)*regionBytes)
		binary.NativeEndian.PutUint32(out, uint32(len(regions)))
		for i, r := range regions {
			at := out[header+i*regionBytes:]
			binary.NativeEndian.PutUint16(at, uint16(r[0]))
			binary.NativeEndian.PutUint64(at[8:], r[1])
			binary.NativeEndian.PutUint64(at[16:], r[2])
		}
		return out
	}
	type result struct {
		total, used uint64
		known       bool
	}
	read := func(total, used uint64, known bool) result { return result{total, used, known} }
	for name, c := range map[string]struct{ got, want result }{
		"xe":                   {read(xeRegions(answer(8, [3]uint64{0, 64, 9}, [3]uint64{1, 16, 5}))), result{16, 5, true}},
		"xe, not allowed":      {read(xeRegions(answer(8, [3]uint64{0, 64, 9}, [3]uint64{1, 16, 0}))), result{16, 0, false}},
		"xe, no card":          {read(xeRegions(answer(8, [3]uint64{0, 64, 9}))), result{}},
		"i915":                 {read(i915Regions(answer(16, [3]uint64{0, 64, 64}, [3]uint64{1, 16, 5}))), result{16, 11, true}},
		"i915, not allowed":    {read(i915Regions(answer(16, [3]uint64{1, 16, 16}))), result{16, 0, false}},
		"a short answer":       {read(xeRegions(answer(8, [3]uint64{1, 16, 5})[:40])), result{}},
		"nothing in an answer": {read(i915Regions(nil)), result{}},
	} {
		if c.got != c.want {
			t.Errorf("%s = %+v, want %+v", name, c.got, c.want)
		}
	}
}
