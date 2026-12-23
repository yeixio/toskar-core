package benchmark

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// splitModel has 48 layers, of which fits go on the card.
type splitModel struct {
	mu     sync.Mutex
	c      chatty
	fits   int
	failAt int // a start with this many layers fails
	asked  []int
	stops  int
}

func (s *splitModel) runner() *Runner {
	r := NewRunner()
	r.ModelPath = func(context.Context, string) (string, error) { return "/m.gguf", nil }
	r.StartSplit = func(_ context.Context, id, _ string, window, layers int) (pluginapi.RunningModel, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked = append(s.asked, layers)
		if s.failAt != 0 && layers == s.failAt {
			return pluginapi.RunningModel{}, errors.New("not enough memory")
		}
		on := layers
		switch layers {
		case 0:
			on = s.fits
		case pluginapi.NoGPULayers:
			on = 0
		}
		return pluginapi.RunningModel{ID: "i", ModelID: id, Context: window, Slots: 1,
			Acceleration: &pluginapi.Acceleration{Backend: "vulkan", LayersOffloaded: on, LayersTotal: 48, GPUMemoryBytes: uint64(on) << 20}}, nil
	}
	r.StopModel = func(context.Context, string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stops++
		return nil
	}
	r.Fingerprint = func(_ context.Context, id string, m pluginapi.RunningModel) contracts.BenchmarkFingerprint {
		return contracts.BenchmarkFingerprint{ModelID: id, LayersOffloaded: m.Acceleration.LayersOffloaded}
	}
	r.Chat = s.c.chat
	return r
}

func offloadJob(t *testing.T, r *Runner) *contracts.BenchmarkJob {
	t.Helper()
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Runs: 2, Offload: true})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps {
		t.Fatalf("status %s (%s), %d samples, progress %+v", got.Status, got.Error, len(got.Samples), got.Progress)
	}
	return got
}

func TestOffloadMovesTheModelOffTheCard(t *testing.T) {
	s := &splitModel{fits: 40, failAt: 20}
	got := offloadJob(t, s.runner())
	if !slices.Equal(s.asked, []int{0, 30, 20, 10, pluginapi.NoGPULayers}) || s.stops != 4 || len(s.c.asked) != 4*3 {
		t.Fatalf("starts %v, stops %d, %d requests", s.asked, s.stops, len(s.c.asked))
	}
	if len(got.Offloads) != 5 || len(got.Fingerprints) != 4 {
		t.Fatalf("%d results, %d setups", len(got.Offloads), len(got.Fingerprints))
	}
	for i, o := range got.Offloads {
		if o.Layers != []int{40, 30, 20, 10, 0}[i] || o.LayersTotal != 48 {
			t.Errorf("result %d has %d of %d layers on the card", i, o.Layers, o.LayersTotal)
		}
		if i == 2 {
			if o.Reason != contracts.BenchmarkPointLoad || o.Error != "not enough memory" {
				t.Errorf("no room: %+v", o)
			}
			continue
		}
		if o.Reason != "" || o.TokPerSec <= 0 || o.PromptTokPerSec <= 0 || o.WaitMs <= 0 || o.Fingerprint == "" || o.GPUMemoryBytes != uint64(o.Layers)<<20 {
			t.Errorf("result %d is %+v", i, o)
		}
	}
}

func TestOffloadLayers(t *testing.T) {
	for most, want := range map[int][]int{40: {40, 30, 20, 10, 0}, 3: {3, 2, 1, 0}, 1: {1, 0}} {
		if got := offloadLayers(most); !slices.Equal(got, want) {
			t.Errorf("%d layers: %v, want %v", most, got, want)
		}
	}
	// A small model has fewer ways, and the progress still ends full.
	if got := offloadJob(t, (&splitModel{fits: 1}).runner()); len(got.Offloads) != 2 {
		t.Errorf("%+v", got.Offloads)
	}
}

func TestOffloadNeedsACard(t *testing.T) {
	s := &splitModel{}
	if got := offloadJob(t, s.runner()); len(got.Offloads) != 1 || got.Offloads[0].Reason != contracts.BenchmarkPointNoCard || s.stops != 1 || len(s.c.asked) != 0 {
		t.Errorf("%+v, stops %d", got.Offloads, s.stops)
	}
	r := (&splitModel{fits: 40}).runner()
	r.ModelWindow = func(context.Context, string) int { return 512 }
	if got := offloadJob(t, r); len(got.Offloads) != 1 || got.Offloads[0].Reason != contracts.BenchmarkPointWindow {
		t.Errorf("%+v", got.Offloads)
	}
	if _, err := NewRunner().Start(context.Background(), contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Offload: true}); err == nil {
		t.Error("a runner that can't was started")
	}
}

// A chat of the person's goes first, and the interrupted split is measured
// again, not the ones before it.
func TestOffloadStartsASplitAgainAfterAChat(t *testing.T) {
	s := &splitModel{fits: 40}
	r := s.runner()
	var mu sync.Mutex
	var chat chan struct{}
	turns, asked := 0, 0
	r.Admit = func(context.Context, func(string)) (Turn, error) {
		mu.Lock()
		defer mu.Unlock()
		turns++
		chat = make(chan struct{})
		return Turn{Overtaken: chat}, nil
	}
	r.Chat = func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		mu.Lock()
		asked++
		interrupt := asked == 6 // the second split's last run
		if interrupt {
			close(chat)
		}
		mu.Unlock()
		if interrupt {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return s.c.chat(ctx, req)
	}
	got := offloadJob(t, r)
	if turns != 2 || !slices.Equal(s.asked, []int{0, 30, 30, 20, 10, pluginapi.NoGPULayers}) || s.stops != 5 || len(got.Offloads) != 5 {
		t.Fatalf("%d turns on the computer, starts %v, stops %d, %+v", turns, s.asked, s.stops, got.Offloads)
	}
}
