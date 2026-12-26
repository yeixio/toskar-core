package scheduler

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSpeedsOutlastARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speeds.json")
	before := &Speeds{}
	if err := before.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("nothing measured, but wrote a file: %v", err)
	}
	for i := range 20 {
		speed := 50.0
		if i >= 12 {
			speed = 90
		}
		before.Observe("here", "m1", Sample{PromptTokens: 500, CompletionTokens: 100, PrefillPerSec: 1000, DecodePerSec: speed, Benchmark: true})
	}
	if got := before.ExpectedOutput("m1"); got != defaultOutput {
		t.Errorf("a benchmark's answers moved the expected length to %d", got)
	}
	if err := before.Save(path); err != nil {
		t.Fatal(err)
	}

	after := &Speeds{}
	if err := after.Load(path); err != nil {
		t.Fatal(err)
	}
	// Only the latest are kept.
	if prefill, decode, ok := after.Rate("here", "m1"); !ok || prefill != 1000 || decode != 90 {
		t.Fatalf("after a restart: %v %v %v", prefill, decode, ok)
	}
	// New answers soon outweigh them.
	for range keptSpeeds + 1 {
		after.Observe("here", "m1", Sample{PromptTokens: 500, CompletionTokens: 100, PrefillPerSec: 400, DecodePerSec: 30})
	}
	if _, decode, _ := after.Rate("here", "m1"); decode != 30 {
		t.Errorf("still predicts %v from before the restart", decode)
	}

	after.Forget()
	if err := after.Save(path); err != nil {
		t.Fatal(err)
	}
	empty := &Speeds{}
	if err := empty.Load(path); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := empty.Rate("here", "m1"); ok {
		t.Error("a forgotten speed came back")
	}
}

func TestOldOrBrokenSpeedsAreLeftOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speeds.json")
	s := &Speeds{}
	if err := s.Load(path); err != nil {
		t.Fatalf("no file yet: %v", err)
	}
	old := keptRate{Node: "here", Model: "m1", Prefill: []float64{1}, Decode: []float64{1}, At: time.Now().Add(-keptFor - time.Hour)}
	if err := writeKept(path, []keptRate{old}); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(path); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.Rate("here", "m1"); ok {
		t.Error("a speed from over a month ago is still used")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Load(path) == nil {
		t.Error("a broken file gave no error")
	}
	s.Observe("here", "m1", Sample{PromptTokens: 500, CompletionTokens: 100, PrefillPerSec: 400, DecodePerSec: 30})
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := (&Speeds{}).Load(path); err != nil {
		t.Errorf("a broken file wasn't replaced: %v", err)
	}
}
