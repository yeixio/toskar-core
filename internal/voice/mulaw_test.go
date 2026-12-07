package voice

import (
	"encoding/binary"
	"testing"
)

// The watch's small speech is µ-law at 16 kHz, a third of WAV's size, and
// decodes back close to the samples (#1509).
func TestMuLawWAV(t *testing.T) {
	samples := make([]int16, SampleRate) // one second
	for i := range samples {
		samples[i] = int16((i%200 - 100) * 300)
	}
	b := MuLawWAV(samples, SampleRate)
	if string(b[0:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || binary.LittleEndian.Uint16(b[20:]) != 7 {
		t.Fatalf("header % x", b[:24])
	}
	if got := binary.LittleEndian.Uint32(b[24:]); got != SmallRate {
		t.Fatalf("rate %d", got)
	}
	if int(binary.LittleEndian.Uint32(b[4:]))+8 != len(b) {
		t.Fatalf("RIFF size %d for %d bytes", binary.LittleEndian.Uint32(b[4:]), len(b))
	}
	if big := len(WAV(samples, SampleRate)); len(b)*3 > big+200 {
		t.Fatalf("%d bytes isn't a third of %d", len(b), big)
	}
	for _, s := range []int16{0, 1000, -1000, 32000, -32000} {
		back := muLawDecode(muLaw(s))
		d, near := int(back)-int(s), abs(int(s))/16+40
		if d > near || d < -near {
			t.Fatalf("%d came back %d", s, back)
		}
	}
}

func muLawDecode(u byte) int16 {
	u = ^u
	sign, exp, mant := u&0x80, int(u>>4)&7, int(u&0x0f)
	v := ((mant << 3) + 0x84) << exp
	v -= 0x84
	if sign != 0 {
		return int16(-v)
	}
	return int16(v)
}

