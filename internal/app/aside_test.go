package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/benchmark"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/internal/telemetry"
	"github.com/yeixio/toskar-core/internal/training"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

var (
	game    = telemetry.Others{MemoryBytes: 6 << 30, BusyPercent: 80}
	desktop = telemetry.Others{MemoryBytes: 1 << 30, BusyPercent: 40}
	paused  = telemetry.Others{MemoryBytes: 6 << 30, BusyPercent: 1}
)

// Toskar steps aside once a program has worked the card for a while, and
// comes back a while after it's gone, or has left the card alone for longer
// (#1363).
func TestAsideState(t *testing.T) {
	const tick = 10 * time.Second
	var s asideState
	// observes reads o until the state changes, at most for a while.
	observes := func(o telemetry.Others, d time.Duration) (after time.Duration, changed bool) {
		for after = tick; after <= d; after += tick {
			if s.observe(o, tick) {
				return after, true
			}
		}
		return 0, false
	}
	if _, changed := observes(desktop, time.Hour); changed {
		t.Fatal("stepped aside for a desktop and its browser")
	}
	if _, changed := observes(paused, time.Hour); changed {
		t.Fatal("stepped aside for a program that only holds memory")
	}
	// A moment of work isn't a game.
	s.observe(game, tick)
	s.observe(desktop, tick)
	if s.observe(game, tick) || s.active() {
		t.Fatal("stepped aside for two moments apart")
	}
	if after, changed := observes(game, time.Minute); !changed || after != asideAfter-tick || !s.active() {
		t.Fatalf("a game: aside %v after %v", changed, after)
	}
	if _, changed := observes(game, 5*time.Hour); changed {
		t.Fatal("came back during a game")
	}
	// Between two games.
	if _, changed := observes(desktop, asideGone-tick); changed {
		t.Fatal("came back between two games")
	}
	s.observe(game, tick)
	if after, changed := observes(desktop, time.Hour); !changed || after != asideGone || s.active() {
		t.Fatalf("after the game: back %v after %v", changed, after)
	}
	// A game left paused keeps its memory.
	observes(game, time.Minute)
	if after, changed := observes(paused, time.Hour); !changed || after != asideQuiet {
		t.Fatalf("paused: back %v after %v", changed, after)
	}
}

// stoppingRuntime drops the models it's told to stop.
type stoppingRuntime struct {
	pluginapi.Runtime
	mu      sync.Mutex
	running []pluginapi.RunningModel
}

func (r *stoppingRuntime) ID() string { return "llamacpp" }

func (r *stoppingRuntime) ListRunning(context.Context) ([]pluginapi.RunningModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.running), nil
}

func (r *stoppingRuntime) StopModel(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running = slices.DeleteFunc(r.running, func(m pluginapi.RunningModel) bool { return m.ID == id })
	return nil
}

func (r *stoppingRuntime) models() []string {
	list, _ := r.ListRunning(context.Background())
	var out []string
	for _, m := range list {
		out = append(out, m.ModelID)
	}
	return out
}

// Stepping aside unloads the models on the card, other than one kept
// running, and coming back unloads those started on the processor.
func TestStepAsideUnloads(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	rt := &stoppingRuntime{running: []pluginapi.RunningModel{
		{ID: "1", ModelID: "text-model", Status: "running"},
		{ID: "2", ModelID: "see-model", Status: "running"},
	}}
	reg := runtimes.NewRegistry()
	reg.Register(rt)
	a.Runtimes = runtimes.NewManager(reg, nil, nil, nil)
	if _, err := a.setAlwaysRunning(ctx, "see-model", true); err != nil {
		t.Fatal(err)
	}
	using := game
	a.othersReader = func(context.Context) (telemetry.Others, bool) { return using, true }

	// A model still writing leaves the card's work unclear.
	done := a.loadingModel("text-model")
	a.checkOthers(ctx, time.Minute)
	if a.steppingAside() || len(rt.models()) != 2 {
		t.Fatalf("stepped aside while Toskar used the card: %v", rt.models())
	}
	done()
	// A model a request was just handed stays for it.
	runtimeLastUsed.Store("text-model", time.Now())
	a.checkOthers(ctx, asideAfter)
	if !a.steppingAside() || len(rt.models()) != 2 {
		t.Fatalf("aside %v, loaded %v; want both still loaded", a.steppingAside(), rt.models())
	}
	runtimeLastUsed.Delete("text-model")

	a.checkOthers(ctx, asideAfter)
	if !a.steppingAside() || !slices.Equal(rt.models(), []string{"see-model"}) {
		t.Fatalf("aside %v, loaded %v; want only the model kept running", a.steppingAside(), rt.models())
	}
	if !a.Nodes.AsideNodes()[a.Config.Get().NodeID] {
		t.Fatal("placement doesn't know this computer stepped aside")
	}
	list, err := a.Nodes.List(ctx)
	if err != nil || !list[0].SteppingAside {
		t.Fatalf("Computers doesn't show it: %+v, %v", list, err)
	}
	if got, err := a.warmChat(ctx, contracts.ModelWarmRequest{ModelID: "text-model"}); err != nil || got.Status != "busy" {
		t.Fatalf("warmed up a model during a game: %+v, %v", got, err)
	}

	rt.running = append(rt.running, pluginapi.RunningModel{ID: "3", ModelID: "text-model", Status: "running", OnProcessor: true})
	a.checkOthers(ctx, asideCheckBusy)
	if len(rt.models()) != 2 {
		t.Fatalf("a model on the processor was unloaded during the game: %v", rt.models())
	}
	using = desktop
	a.checkOthers(ctx, asideGone)
	a.wg.Wait()
	if a.steppingAside() || !slices.Equal(rt.models(), []string{"see-model"}) {
		t.Fatalf("after the game: aside %v, loaded %v", a.steppingAside(), rt.models())
	}

	// Off in Settings, it comes back at once and stays.
	using = game
	a.checkOthers(ctx, asideAfter)
	if !a.steppingAside() {
		t.Fatal("the second game didn't count")
	}
	if err := a.applySettingsPatch(ctx, map[string]any{settingStepAside: false}); err != nil {
		t.Fatal(err)
	}
	a.checkOthers(ctx, asideAfter)
	a.checkOthers(ctx, asideAfter)
	a.wg.Wait()
	if a.steppingAside() {
		t.Fatal("stepped aside with the setting off")
	}
}

// A benchmark keeps the model it measures: its own work isn't another
// program's, and unloading the model failed what was being measured (#1337).
func TestStepAsideWaitsForABenchmark(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	rt := &stoppingRuntime{running: []pluginapi.RunningModel{{ID: "1", ModelID: "text-model", Status: "running"}}}
	reg := runtimes.NewRegistry()
	reg.Register(rt)
	a.Runtimes = runtimes.NewManager(reg, nil, nil, nil)
	a.othersReader = func(context.Context) (telemetry.Others, bool) { return game, true }

	measuring, finish := make(chan struct{}), make(chan struct{})
	a.Benchmarks = benchmark.NewRunner()
	a.Benchmarks.ModelPath = func(context.Context, string) (string, error) {
		close(measuring)
		<-finish
		return "", errors.New("the test is over")
	}
	job, err := a.Benchmarks.Start(ctx, contracts.BenchmarkRequest{ModelIDs: []string{"text-model"}})
	if err != nil {
		t.Fatal(err)
	}
	<-measuring
	a.checkOthers(ctx, asideAfter)
	if a.steppingAside() || len(rt.models()) != 1 || !a.keepLoaded("text-model") {
		t.Fatalf("during a benchmark: aside %v, loaded %v", a.steppingAside(), rt.models())
	}
	close(finish)
	for a.Benchmarks.Measuring("text-model") {
		time.Sleep(time.Millisecond)
	}
	if got, err := a.Benchmarks.Get(job.ID); err != nil || got.Status != contracts.BenchmarkFailed {
		t.Fatalf("the benchmark: %+v, %v", got, err)
	}
	runtimeLastUsed.Delete("text-model")
	a.checkOthers(ctx, asideAfter)
	if !a.steppingAside() || len(rt.models()) != 0 {
		t.Fatalf("after it: aside %v, loaded %v", a.steppingAside(), rt.models())
	}
}

// A game that starts during training is noticed when the graphics driver
// tells programs apart, and training may go on after it (#1705).
func TestStepAsideDuringTraining(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	reg := runtimes.NewRegistry()
	reg.Register(&stoppingRuntime{})
	a.Runtimes = runtimes.NewManager(reg, nil, nil, nil)
	a.Share = share.New(0)
	a.Training = training.NewService(training.Deps{})
	w, err := a.Share.Enter(ctx, share.Training, "Tire shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Done()
	using := game
	a.othersReader = func(context.Context) (telemetry.Others, bool) { return using, true }
	a.checkOthers(ctx, asideAfter)
	if a.steppingAside() {
		t.Fatal("training's own work counted as a game")
	}
	using.Apart = true
	a.checkOthers(ctx, asideAfter)
	if !a.steppingAside() {
		t.Fatal("a game during training wasn't noticed")
	}
	using = telemetry.Others{MemoryBytes: 1 << 30, Apart: true}
	a.checkOthers(ctx, asideGone)
	if a.steppingAside() {
		t.Fatal("didn't come back for training to go on")
	}
}
