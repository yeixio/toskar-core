package speech

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// A held worker stays loaded past IdleAfter, and one that was only loaded
// ahead, which nobody used, stops as soon as something else needs its
// memory; one in use doesn't.
func TestWorkerHeldReady(t *testing.T) {
	w := testWorker(t)
	w.IdleAfter = 200 * time.Millisecond
	var held atomic.Bool
	held.Store(true)
	w.Hold = held.Load
	if w.Running("", "en") {
		t.Fatal("running before anything was asked")
	}
	if _, err := w.Transcribe(context.Background(), []byte{0, 0}, "fast", ""); err != nil {
		t.Fatal(err)
	}
	p := w.current()
	select {
	case <-p.exited:
		t.Fatal("a held worker stopped when idle")
	case <-time.After(time.Second):
	}
	if !w.Running("", "en") || w.Running("clone:0123456789ab", "en") {
		t.Fatal("Running doesn't say which processes are up")
	}
	held.Store(false)
	select {
	case <-p.exited:
	case <-time.After(3 * time.Second):
		t.Fatal("still running once let go")
	}
}

func TestStopIdleSparesWhatsUsed(t *testing.T) {
	w := testWorker(t)
	w.IdleAfter = time.Hour
	w.Hold = func() bool { return true }
	ready := Readying(context.Background())
	if _, _, err := w.Speak(ready, "Hello.", "", "en"); err != nil {
		t.Fatal(err)
	}
	w.StopIdle()
	if w.current() != nil {
		t.Fatal("a voice loaded ahead kept its memory")
	}
	for _, ctx := range []context.Context{ready, context.Background(), ready} {
		if _, _, err := w.Speak(ctx, "Hello.", "", "en"); err != nil {
			t.Fatal(err)
		}
	}
	w.StopIdle()
	if w.current() == nil {
		t.Fatal("a voice just used was stopped")
	}
}

// Wanted is the voice Speak starts from, and NoteGaveWay hears when another
// read instead.
func TestWantedAndGaveWay(t *testing.T) {
	w := testWorker(t)
	chosen := "en_US-amy-medium"
	w.Choice = func(string) string { return chosen }
	ctx := context.Background()
	if v, _ := w.Wanted(ctx, "Hello.", "", "en-US"); v != chosen {
		t.Fatalf("the chosen voice: %q", v)
	}
	// Names alone don't say their language, and still get the chosen voice.
	if v, _ := w.Wanted(ctx, "Stars Sam Rockwell, Scarlett Johansson, Tom Waits.", "", ""); v != chosen {
		t.Fatalf("a sentence of names: %q", v)
	}
	if v, _ := w.Wanted(ctx, "Hello.", "af_heart", "en"); v != "af_heart" {
		t.Fatalf("a voice asked for: %q", v)
	}
	speak := func() bool {
		var gave atomic.Bool
		if _, _, err := w.Speak(NoteGaveWay(ctx, &gave), "Hello.", "", "en"); err != nil {
			t.Fatal(err)
		}
		return gave.Load()
	}
	if speak() {
		t.Fatal("the chosen voice read, and it says another did")
	}
	// Cloning isn't installed here, so the automatic voice reads.
	chosen = "clone:0123456789ab"
	if !speak() {
		t.Fatal("another voice read, and it doesn't say so")
	}
}
