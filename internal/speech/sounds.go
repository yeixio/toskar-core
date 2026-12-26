package speech

import "context"

// Sound is one sound a voice made: a phonetic symbol, and how many seconds
// it lasts, 0 when the voice doesn't say.
type Sound struct {
	Symbol  string
	Seconds float64
}

type soundsKey struct{}

// NoteSounds has Speak set made to the sounds the voice made, for a voice
// avatar's mouth (#1551). It stays empty for a voice that doesn't say, such
// as a cloned one.
func NoteSounds(ctx context.Context, made *[]Sound) context.Context {
	return context.WithValue(ctx, soundsKey{}, made)
}
