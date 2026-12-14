package mcp

import (
	"context"
	"testing"
)

// Only a source an Admin shares is offered to the paired computers, and
// only its tools run for them (#1593). The choice is kept.
func TestSharedSources(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	spec := fakeStdioSpec("Notes", nil)
	if _, err := h.m.Add(ctx, AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	if got := h.m.Shared(); len(got) != 0 {
		t.Fatalf("shared before asked: %+v", got)
	}
	if _, err := h.m.CallShared(ctx, "notes.get_weather", nil); err == nil {
		t.Fatal("an unshared source ran a tool for another computer")
	}
	on := true
	v, err := h.m.Update(ctx, "notes", Update{SharePaired: &on})
	if err != nil || !v.SharePaired {
		t.Fatalf("%+v %v", v.SharePaired, err)
	}
	h.reg.mu.Lock()
	h.reg.disabled["notes.create_note"] = true
	h.reg.mu.Unlock()
	got := h.m.Shared()
	if len(got) != 1 || got[0].ID != "notes" || len(got[0].Tools) == 0 {
		t.Fatalf("shared %+v", got)
	}
	for _, d := range got[0].Tools {
		if d.ID == "notes.create_note" {
			t.Fatal("a tool turned off here is shared")
		}
	}
	res, err := h.m.CallShared(ctx, "notes.get_weather", map[string]any{"city": "Juneau"})
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	if _, err := h.m.CallShared(ctx, "notes.create_note", nil); err == nil {
		t.Fatal("a tool turned off here ran for another computer")
	}
	// Kept across a restart.
	again := NewManager(h.db.SQL, h.sec, h.reg, "test", nil)
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if len(again.Shared()) != 1 {
		t.Fatal("sharing not kept")
	}
	again.closeAll()
}
