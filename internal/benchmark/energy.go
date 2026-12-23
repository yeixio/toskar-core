package benchmark

import (
	"context"
	"time"
)

// meterEvery is how often the cards are asked what they draw.
var meterEvery = 500 * time.Millisecond

// spent is what the graphics cards drew on average during a round, 0 when
// none said, and how long it took.
type spent struct{ watts, seconds float64 }

// energy is what each round of a point took.
type energy []spent

// metered runs work and measures what the graphics cards drew meanwhile. A
// round shorter than a reading apart has none: it would be the draw before.
func (r *Runner) metered(ctx context.Context, work func()) spent {
	start := time.Now()
	if r.CardWatts == nil {
		work()
		return spent{seconds: time.Since(start).Seconds()}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	read := make(chan []float64, 1)
	go func() {
		var watts []float64
		defer func() { read <- watts }()
		tick := time.NewTicker(meterEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				w, ok := r.CardWatts(ctx)
				if ctx.Err() != nil || !ok {
					// A card that doesn't say now won't later either.
					return
				}
				watts = append(watts, w)
			}
		}
	}()
	work()
	s := spent{seconds: time.Since(start).Seconds()}
	cancel()
	if watts := <-read; len(watts) > 0 {
		for _, w := range watts {
			s.watts += w
		}
		s.watts /= float64(len(watts))
	}
	return s
}

// of is the average draw over the rounds, and the energy for each token they
// wrote. Both are 0 unless every round has a reading and every request an
// answer: the rest would seem to cost less, or more, than it did.
func (e energy) of(rounds [][]answer) (watts, joulesPerToken float64) {
	var joules, seconds float64
	tokens := 0
	for i, round := range rounds {
		if e[i].watts <= 0 {
			return 0, 0
		}
		joules += e[i].watts * e[i].seconds
		seconds += e[i].seconds
		for _, a := range round {
			if a.err != nil {
				return 0, 0
			}
			tokens += a.tokens
		}
	}
	if seconds <= 0 || tokens == 0 {
		return 0, 0
	}
	return joules / seconds, joules / float64(tokens)
}
