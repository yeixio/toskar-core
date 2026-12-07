package voice

import (
	"math"
	"testing"
)

// A person's own thinking sound is made short, soft, and without the
// silence around it (#1484): too long or too loud is fixed, not refused.
func TestOwnThinkingSound(t *testing.T) {
	rate := 44100
	// Half a second of silence, three seconds of a loud tone, then silence.
	var in []int16
	in = append(in, make([]int16, rate/2)...)
	for i := 0; i < 3*rate; i++ {
		in = append(in, int16(30000*math.Sin(2*math.Pi*440*float64(i)/float64(rate))))
	}
	in = append(in, make([]int16, rate/2)...)
	out, err := OwnThinkingSound(in, rate)
	if err != nil {
		t.Fatal(err)
	}
	if got, limit := len(out), int(OwnThinkingMax*SampleRate); got != limit {
		t.Fatalf("%d samples, want %d (capped, silence trimmed)", got, limit)
	}
	peak := 0
	for _, s := range out {
		peak = max(peak, abs(int(s)))
	}
	if want := int(math.Round(thinkingPeak * 32767)); peak > want+1 || peak < want*9/10 {
		t.Fatalf("peak %d, want about %d", peak, want)
	}
	if out[0] != 0 || abs(int(out[len(out)-1])) > 1 {
		t.Fatalf("it should fade in and out: %d … %d", out[0], out[len(out)-1])
	}
	if _, err := OwnThinkingSound(make([]int16, rate), rate); err == nil {
		t.Fatal("a silent recording was taken")
	}
}
