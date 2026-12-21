package telemetry

import "testing"

func TestFamily(t *testing.T) {
	// 10 started 11, which started 12; 20 is another program; 30 and 31
	// name each other, as reused process IDs can.
	own := family(map[int]int{1: 0, 10: 1, 11: 10, 12: 11, 20: 1, 30: 31, 31: 30}, []int{10})
	for pid, want := range map[int]bool{1: false, 10: true, 11: true, 12: true, 20: false, 30: false, 31: false} {
		if own[pid] != want {
			t.Errorf("own[%d] = %v, want %v", pid, own[pid], want)
		}
	}
}

func TestWindowsOthers(t *testing.T) {
	const big, small = "luid_0x00000000_0x0000D1E4", "luid_0x00000000_0x0000AAAA"
	values := map[string]float64{
		`\\PC\GPU Process Memory(pid_100_` + big + `_phys_0)\Dedicated Usage`:                          6 << 30,
		`\\PC\GPU Process Memory(pid_200_` + big + `_phys_0)\Dedicated Usage`:                          1 << 30,
		`\\PC\GPU Process Memory(pid_7_` + big + `_phys_0)\Dedicated Usage`:                            10 << 30,
		`\\PC\GPU Process Memory(pid_200_` + small + `_phys_0)\Dedicated Usage`:                        1 << 20,
		`\\PC\GPU Engine(pid_100_` + big + `_phys_0_eng_0_engtype_3D)\Utilization Percentage`:          70,
		`\\PC\GPU Engine(pid_200_` + big + `_phys_0_eng_0_engtype_3D)\Utilization Percentage`:          5,
		`\\PC\GPU Engine(pid_200_` + big + `_phys_0_eng_4_engtype_VideoEncode)\Utilization Percentage`: 20,
		`\\PC\GPU Engine(pid_7_` + big + `_phys_0_eng_0_engtype_3D)\Utilization Percentage`:            90,
		`\\PC\GPU Engine(pid_200_` + small + `_phys_0_eng_0_engtype_3D)\Utilization Percentage`:        99,
	}
	got, ok := windowsOthers(values, map[int]bool{7: true})
	if !ok || got.MemoryBytes != 7<<30 || got.BusyPercent != 75 {
		t.Errorf("others = %+v, %v; want 7 GiB and 75%%", got, ok)
	}
	// Only Toskar on the card: nothing by others, and that is known.
	got, ok = windowsOthers(map[string]float64{`\\PC\GPU Process Memory(pid_7_` + big + `_phys_0)\Dedicated Usage`: 1}, map[int]bool{7: true})
	if !ok || got != (Others{}) {
		t.Errorf("only Toskar = %+v, %v", got, ok)
	}
	// No counters, such as on a Windows in another language.
	if _, ok := windowsOthers(nil, nil); ok {
		t.Error("no counters read as known")
	}
}

func TestNvidiaOthers(t *testing.T) {
	cards := parseNvidiaCards("GPU-a, 12, 500, 8192\nGPU-b, 88, 12000, 24576\nGPU-c, [N/A], 1, 2\n")
	if len(cards) != 2 {
		t.Fatalf("cards = %+v", cards)
	}
	ours := func(pid int) bool { return pid == 7 }
	got, ok := nvidiaOthers(cards, "GPU-b, 7, 8000\nGPU-a, 7, 400\nGPU-b, 9, 1000\n", ours)
	if !ok || got.MemoryBytes != 4000<<20 || got.BusyPercent != 88 {
		t.Errorf("others = %+v, %v; want 4000 MiB and 88%%", got, ok)
	}
	if _, ok := nvidiaOthers(cards, "GPU-b, 7, [N/A]\n", ours); ok {
		t.Error("Toskar's own memory isn't known, yet others' was")
	}
	if _, ok := nvidiaOthers(nil, "", ours); ok {
		t.Error("no card read as known")
	}
}
