package benchmark

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestEnergyPerToken(t *testing.T) {
	now := time.Now()
	round := []answer{wrote(now, 0, time.Millisecond, 100), wrote(now, 0, time.Millisecond, 100)}
	rounds := [][]answer{round, round}
	// 300 W for 2 s and 100 W for 2 s are 800 J, for 400 tokens.
	watts, joules := energy{{300, 2}, {100, 2}}.of(rounds)
	near(t, "watts", watts, 200)
	near(t, "joules", joules, 2)
	if w, j := (energy{{300, 2}, {0, 2}}).of(rounds); w != 0 || j != 0 {
		t.Errorf("a round without a reading: %v W, %v J", w, j)
	}
	rounds[1] = []answer{round[0], {err: errors.New("out of memory")}}
	if w, j := (energy{{300, 2}, {100, 2}}).of(rounds); w != 0 || j != 0 {
		t.Errorf("a failed request: %v W, %v J", w, j)
	}
}

func TestSweepMetersTheCards(t *testing.T) {
	saved := meterEvery
	meterEvery = time.Millisecond
	t.Cleanup(func() { meterEvery = saved })
	sweep := func(watts func(context.Context) (float64, bool)) contracts.BenchmarkPoint {
		r := (&fakeModel{}).runner()
		r.CardWatts = watts
		got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 1,
			Sweep: &contracts.BenchmarkSweep{Concurrency: []int{1}, PromptTokens: []int{512}}})
		if len(got.Points) != 1 || got.Points[0].Reason != "" {
			t.Fatalf("points %+v", got.Points)
		}
		return got.Points[0]
	}
	if p := sweep(func(context.Context) (float64, bool) { return 250, true }); math.Abs(p.CardWatts-250) > 1e-6 || p.CardJoulesPerToken <= 0 {
		t.Errorf("%+v", p)
	}
	asked := 0
	if p := sweep(func(context.Context) (float64, bool) { asked++; return 0, false }); p.CardWatts != 0 || p.CardJoulesPerToken != 0 || asked > 1 {
		t.Errorf("a card that doesn't say was asked %d times: %+v", asked, p)
	}
	if p := sweep(nil); p.CardWatts != 0 {
		t.Errorf("%+v", p)
	}
}
