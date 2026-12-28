package qualityscore

import "testing"

func TestDropped(t *testing.T) {
	row := func(date, hardware string, version, reasoning int) Row {
		return Row{Model: "m-q4", Name: "M", Date: date, Hardware: hardware, MethodVersion: version, Source: "run " + date, Scores: map[string]Passed{
			"quality": {Passed: 64, Of: 64}, "topics": {Passed: 22, Of: 22}, "files": {Passed: 21, Of: 21}, "reasoning": {Passed: reasoning, Of: 40},
		}}
	}
	const card = "AMD RX 7900 XTX, 24 GB"
	published := []Row{
		row("2026-12-14", card, 1, 40),
		row("2026-12-07", card, 1, 10),
		// Another computer, another way of scoring, and no scores say nothing.
		row("2026-12-20", "Apple M1, 8 GB", 1, 0),
		row("2026-12-20", card, 2, 0),
		{Model: "m-q4", Date: "2026-12-20", Hardware: card, MethodVersion: 1},
	}
	want := "M scored 87 on AMD RX 7900 XTX, 24 GB, down from 100 on 2026-12-14 (run 2026-12-14)."
	if got := Dropped(row("2026-12-28", card, 1, 19), published); got != want {
		t.Errorf("a fall of 13: %q", got)
	}
	if got := Dropped(row("2026-12-28", card, 1, 24), published); got != "" {
		t.Errorf("a fall of 10: %q", got)
	}
	if got := Dropped(row("2026-12-28", "NVIDIA GeForce RTX 5090, 32 GB", 1, 0), published); got != "" {
		t.Errorf("the first on its hardware: %q", got)
	}
}
