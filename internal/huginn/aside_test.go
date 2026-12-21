package huginn

import (
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestWhileAside(t *testing.T) {
	model := func(id, size string, gb uint64, installed bool) contracts.Model {
		return contracts.Model{ID: id, Parameters: size, MemoryNeeded: gb << 30, Installed: installed, Purpose: []string{"general"}}
	}
	known := []contracts.Model{
		model("big", "27B", 18, true), model("medium", "9B", 6, true), model("tiny", "1B", 1, true),
		model("theirs", "14B", 10, false), model("huge", "70B", 42, false),
	}
	for _, c := range []struct {
		name, current string
		elsewhere     []string
		want          string
	}{
		{"no other computer: the largest the processor runs", "big", nil, "medium"},
		{"another computer has the model", "big", []string{"big", "tiny"}, ""},
		{"another computer has a good one", "big", []string{"theirs", "tiny"}, "theirs"},
		{"never a bigger one than asked for", "big", []string{"huge"}, "medium"},
		{"another computer has only a small one", "big", []string{"tiny"}, "medium"},
		{"small enough already", "medium", nil, ""},
	} {
		got, ok := WhileAside(c.current, known, c.elsewhere)
		if got.ID != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", c.name, got.ID, ok, c.want)
		}
	}
	if m, ok := WhileAside("big", known[:1], nil); ok {
		t.Errorf("only the big model is installed, yet %s", m.ID)
	}
}
