package benchmark

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// paired is a computer that takes that long for each of 40 tokens, and
// fails at its request number failAt.
func paired(id string, pace time.Duration, failAt int32) Computer {
	var asked atomic.Int32
	return Computer{ID: id, Name: "The " + id, Chat: func(_ context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		if asked.Add(1) == failAt {
			return nil, errors.New(id + " is offline")
		}
		if req.ModelEndpoint != "" || len(req.Messages) != 1 {
			return nil, errors.New("not a question for a paired computer")
		}
		ch := make(chan pluginapi.ChatChunk)
		go func() {
			defer close(ch)
			for range 40 {
				time.Sleep(pace)
				ch <- pluginapi.ChatChunk{Content: "x"}
			}
		}()
		return ch, nil
	}}
}

func togetherJob(t *testing.T, r *Runner, others ...Computer) []contracts.BenchmarkTogether {
	t.Helper()
	r.Computers = func(context.Context, string) []Computer {
		return append([]Computer{{ID: "here", Name: "Here"}}, others...)
	}
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 2, Together: true})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Fatalf("status %s (%s), %d samples, progress %+v", got.Status, got.Error, len(got.Samples), got.Progress)
	}
	return got.Together
}

func TestComputersAloneAndTogether(t *testing.T) {
	f := &fakeModel{}
	got := togetherJob(t, f.runner(), paired("rig", time.Millisecond, 0), paired("laptop", 5*time.Millisecond, 0))
	if len(got) != 4 || len(f.starts) != 1 || f.stops != 1 {
		t.Fatalf("%d results, starts %v, stops %d", len(got), f.starts, f.stops)
	}
	for i, id := range []string{"here", "rig", "laptop"} {
		if g := got[i]; g.Reason != "" || len(g.Computers) != 1 || g.Computers[0].NodeID != id || g.Computers[0].Answers != 4 || g.Answers != 4 || g.TokPerSec <= 0 || g.Seconds <= 0 || g.Fingerprint == "" {
			t.Errorf("%s alone: %+v", id, g)
		}
	}
	all := got[3]
	if all.Answers != 12 || len(all.Computers) != 3 {
		t.Fatalf("together: %+v", all)
	}
	// Each takes the next question when it's done, so the slow one answers
	// the fewest, and all together beat any alone.
	if slow := all.Computers[2]; slow.Answers >= all.Computers[1].Answers || slow.Answers < 1 {
		t.Errorf("shares %+v", all.Computers)
	}
	if all.TokPerSec <= got[0].TokPerSec || all.TokPerSec <= got[1].TokPerSec {
		t.Errorf("together %.0f tokens/s, alone %.0f and %.0f", all.TokPerSec, got[0].TokPerSec, got[1].TokPerSec)
	}
}

func TestComputersThatCannotAnswer(t *testing.T) {
	if got := togetherJob(t, (&fakeModel{}).runner()); len(got) != 1 || got[0].Reason != contracts.BenchmarkPointNoOthers || len(got[0].Computers) != 0 {
		t.Errorf("no others: %+v", got)
	}
	// One that's off is said, and the others are measured without it.
	got := togetherJob(t, (&fakeModel{}).runner(), paired("off", 0, 1), paired("rig", time.Millisecond, 0))
	if len(got) != 4 || got[1].Reason != contracts.BenchmarkPointFailed || got[1].Error != "off is offline" || got[1].Computers[0].NodeID != "off" || len(got[3].Computers) != 2 {
		t.Errorf("one off: %+v", got)
	}
	// With only this one left there is nothing to do together.
	if got := togetherJob(t, (&fakeModel{}).runner(), paired("off", 0, 1)); len(got) != 2 || got[0].Reason != "" || got[1].Reason != contracts.BenchmarkPointFailed {
		t.Errorf("only this one: %+v", got)
	}
	// One that goes away halfway leaves no speed for all together, and says
	// which it was.
	got = togetherJob(t, (&fakeModel{}).runner(), paired("rig", time.Millisecond, 7))
	if len(got) != 3 || got[2].Reason != contracts.BenchmarkPointFailed || got[2].Error != "rig is offline" || len(got[2].Computers) != 2 || got[2].TokPerSec != 0 {
		t.Errorf("gone halfway: %+v", got)
	}
	if got := togetherJob(t, (&fakeModel{tooMany: 1}).runner(), paired("rig", 0, 0)); len(got) != 1 || got[0].Reason != contracts.BenchmarkPointLoad {
		t.Errorf("didn't start: %+v", got)
	}
}
