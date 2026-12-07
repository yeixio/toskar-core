package app

import (
	"context"
	"math"
	"testing"

	"github.com/yeixio/toskar-core/internal/voice"
)

// A person's own thinking sound is kept, shown in their settings, played
// at the door for their automations, and removed on request (#1484).
func TestOwnThinkingSoundKept(t *testing.T) {
	a := newFillerApp(t)
	ctx := context.Background()
	if _, ok := a.OwnThinkingSound(ctx); ok {
		t.Fatal("a sound before any was added")
	}
	tone := make([]int16, 16000)
	for i := range tone {
		tone[i] = int16(20000 * math.Sin(float64(i)/5))
	}
	if err := a.SetOwnThinkingSound(ctx, voice.WAV(tone, 16000)); err != nil {
		t.Fatal(err)
	}
	if err := a.SetOwnThinkingSound(ctx, []byte("not audio")); err == nil {
		t.Fatal("a file that isn't a WAV was taken")
	}
	b, ok := a.OwnThinkingSound(ctx)
	if !ok {
		t.Fatal("the sound wasn't kept")
	}
	samples, rate, err := voice.ParseWAV(b)
	if err != nil || rate != voice.SampleRate || len(samples) < voice.SampleRate-2 || len(samples) > voice.SampleRate {
		t.Fatalf("kept %d samples at %d: %v", len(samples), rate, err)
	}
	if view, err := a.settingsView(ctx); err != nil || !view.OwnThinkingSound {
		t.Fatalf("settings: %v %v", view.OwnThinkingSound, err)
	}
	if door := a.thinkingChime("", 16000); len(door) < 15990 || len(door) > 16000 {
		t.Fatalf("the door plays %d samples, want the owner's own at 16 kHz", len(door))
	}
	if err := a.ForgetOwnThinkingSound(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.OwnThinkingSound(ctx); ok {
		t.Fatal("still kept after removing it")
	}
	if door := a.thinkingChime("", 16000); len(door) != len(voice.ThinkingSound(16000)) {
		t.Fatal("the door should play the bubbles again")
	}
}
