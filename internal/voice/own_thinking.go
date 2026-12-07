package voice

import "errors"

// OwnThinkingMax is how long a person's own thinking sound may be (#1484):
// a moment, like the bubbles, not a jingle.
const OwnThinkingMax = 1.5

// OwnThinkingSound makes a person's recording into a thinking sound
// (#1484): at SampleRate, without the silence around it, at most
// OwnThinkingMax seconds, faded in and out so it doesn't click, and as
// loud as the built-in bubbles, well below speech. Too long or too loud is
// fixed, not refused; nothing to hear is an error.
func OwnThinkingSound(samples []int16, rate int) ([]int16, error) {
	if rate <= 0 || len(samples) == 0 {
		return nil, errors.New("the recording is empty")
	}
	x := Resample(samples, rate, SampleRate)
	peak := 0
	for _, s := range x {
		peak = max(peak, abs(int(s)))
	}
	if peak < 64 {
		return nil, errors.New("the recording is silent")
	}
	// Silence is anything under 3% of its loudest.
	quiet := peak * 3 / 100
	start, end := 0, len(x)
	for start < end && abs(int(x[start])) <= quiet {
		start++
	}
	for end > start && abs(int(x[end-1])) <= quiet {
		end--
	}
	x = x[start:end]
	if limit := int(OwnThinkingMax * SampleRate); len(x) > limit {
		x = x[:limit]
	}
	in, out := SampleRate*5/1000, SampleRate*30/1000
	target := thinkingPeak * 32767
	out16 := make([]int16, len(x))
	for i, s := range x {
		gain := target / float64(peak)
		if i < in {
			gain *= float64(i) / float64(in)
		}
		if left := len(x) - 1 - i; left < out {
			gain *= float64(left) / float64(out)
		}
		out16[i] = int16(float64(s) * gain)
	}
	return out16, nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
