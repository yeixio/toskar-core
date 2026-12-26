package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

const outOfMemory = "llama-server: failed to allocate buffer: out of memory"

// waitTestApp is an app whose stub model fails with failure the first fails
// times. It returns the models that were asked, in order.
func waitTestApp(t *testing.T, failure string, fails int32) (*App, func() []string) {
	t.Helper()
	return waitTestAppLogging(t, slog.New(slog.NewTextHandler(io.Discard, nil)), failure, fails)
}

func waitTestAppLogging(t *testing.T, logger *slog.Logger, failure string, fails int32) (*App, func() []string) {
	t.Helper()
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	first := modelWaitFirst
	modelWaitFirst = time.Millisecond
	t.Cleanup(func() { modelWaitFirst = first })
	a, err := New(Options{DataDir: t.TempDir(), Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	for _, id := range []string{"chosen-model", "other-model"} {
		e := models.CatalogEntry{ID: id, DisplayName: id, MemoryNeededBytes: 1,
			Capabilities: contracts.ModelCapabilities{ToolCalling: true}, Purpose: []string{"general"}, Tags: []string{"general"}}
		a.Models.Catalog().Upsert(e)
		st := a.Models.Storage()
		if err := errors.Join(st.UpsertCatalogEntry(context.Background(), e), st.EnsureDirs(), os.WriteFile(st.ModelPath(id), []byte("gguf"), 0o644),
			st.MarkInstalled(context.Background(), id, st.ModelPath(id), "", 4)); err != nil {
			t.Fatal(err)
		}
	}
	var tries atomic.Int32
	asked := make(chan string, 1000)
	a.StubError = func(modelID string) string {
		asked <- modelID
		if tries.Add(1) <= fails {
			return failure
		}
		return ""
	}
	a.StubReply = func(modelID string, _ []pluginapi.ChatMessage) string { return "answered by " + modelID }
	return a, func() []string {
		var out []string
		for {
			select {
			case id := <-asked:
				out = append(out, id)
			default:
				return out
			}
		}
	}
}

func readChat(t *testing.T, stream <-chan pluginapi.ChatChunk) (text, failure string) {
	t.Helper()
	for c := range stream {
		text += c.Content
		if c.Error != "" {
			failure = c.Error
		}
	}
	return text, failure
}

// A turn that waits for its model tries that same model until it has the
// memory, and the answer says it waited.
func TestTurnWaitsForItsModel(t *testing.T) {
	a, asked := waitTestApp(t, outOfMemory, 6)
	ctx := context.Background()
	conv, err := a.Conversations.Create(ctx, "Wait", "general-assistant", "chosen-model")
	if err != nil {
		t.Fatal(err)
	}
	id, sub := a.Bus.Subscribe()
	defer a.Bus.Unsubscribe(id)
	var waiting atomic.Int32
	go func() {
		for e := range sub {
			if e.Type == eventModelWait && e.Payload["state"] == "waiting" {
				waiting.Add(1)
			}
		}
	}()
	stream, err := a.RunChat(turnopts.WithWaitForModel(ctx), "general-assistant", conv.ID, "Write a limerick", true, "chosen-model", "")
	if err != nil {
		t.Fatal(err)
	}
	text, failure := readChat(t, stream)
	if failure != "" || !strings.Contains(text, "answered by chosen-model") {
		t.Fatalf("answer %q, error %q", text, failure)
	}
	models := asked()
	if len(models) < 7 || len(slices.Compact(models)) != 1 {
		t.Fatalf("asked %v, want only chosen-model, at least 7 times", models)
	}
	if waiting.Load() == 0 {
		t.Fatal("no event said the turn was waiting")
	}
	msgs, err := a.Conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	waited := 0
	for _, s := range msgs[len(msgs)-1].Meta.Steps {
		if strings.HasPrefix(s.Text, "Waited for ") {
			waited++
		}
	}
	if waited != 1 {
		t.Fatalf("%d steps say it waited, want 1", waited)
	}
}

// Without the choice, another model answers, as before.
func TestTurnDoesNotWaitUnasked(t *testing.T) {
	a, asked := waitTestApp(t, outOfMemory, 1)
	stream, err := a.RunChat(context.Background(), "general-assistant", "", "Write a limerick", true, "chosen-model", "")
	if err != nil {
		t.Fatal(err)
	}
	if text, failure := readChat(t, stream); !strings.HasPrefix(text, "answered by ") || strings.Contains(text, "chosen-model") {
		t.Fatalf("answer %q, error %q", text, failure)
	}
	if got := asked(); len(got) < 2 || got[0] != "chosen-model" {
		t.Fatalf("asked %v", got)
	}
}

// A failure that waiting won't mend is tried a few times, then shown.
func TestTurnGivesUpOnABrokenModel(t *testing.T) {
	a, asked := waitTestApp(t, "llama-server error 500: broken", 1000)
	stream, err := a.RunChat(turnopts.WithWaitForModel(context.Background()), "general-assistant", "", "Write a limerick", true, "chosen-model", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, failure := readChat(t, stream); !strings.Contains(failure, "broken") {
		t.Fatalf("failure %q", failure)
	}
	if n := len(asked()); n != modelWaitOther+1 {
		t.Fatalf("asked %d times, want %d", n, modelWaitOther+1)
	}
}

// Stop ends the wait, and closing the page doesn't.
func TestStopEndsTheWait(t *testing.T) {
	a, _ := waitTestApp(t, outOfMemory, 1<<30)
	modelWaitFirst = 20 * time.Millisecond
	conv, err := a.Conversations.Create(context.Background(), "Wait", "general-assistant", "chosen-model")
	if err != nil {
		t.Fatal(err)
	}
	id, sub := a.Bus.Subscribe()
	defer a.Bus.Unsubscribe(id)
	page, closePage := context.WithCancel(turnopts.WithWaitForModel(context.Background()))
	defer closePage()
	stream, err := a.RunChat(page, "general-assistant", conv.ID, "Write a limerick", true, "chosen-model", "")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		for range stream {
		}
		close(ended)
	}()
	waits := func() {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case e := <-sub:
				if e.Type == eventModelWait && e.Payload["state"] == "waiting" {
					return
				}
			case <-ended:
				t.Fatal("the turn ended by itself")
			case <-timeout:
				t.Fatal("the turn never waited")
			}
		}
	}
	waits()
	closePage()
	waits()
	waits()
	if !a.StopChat(conv.ID) {
		t.Fatal("nothing to stop")
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop didn't end the wait")
	}
}

func TestModelPatience(t *testing.T) {
	first := modelWaitFirst
	modelWaitFirst = 5 * time.Second
	defer func() { modelWaitFirst = first }()
	start := time.Now()
	var p modelPatience
	var pauses []time.Duration
	for range 6 {
		d, ok := p.next(outOfMemory, true, start)
		if !ok {
			t.Fatal("gave up on memory")
		}
		pauses = append(pauses, d)
	}
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute, time.Minute}
	if !slices.Equal(pauses, want) {
		t.Fatalf("pauses %v, want %v", pauses, want)
	}
	if _, ok := p.next(outOfMemory, true, start.Add(modelWaitMost)); ok {
		t.Fatal("waits past the limit")
	}
	// A model too big for the computer never fits.
	big := modelPatience{tries: modelWaitOther}
	if _, ok := big.next(outOfMemory, false, start); ok {
		t.Fatal("keeps trying a model that can't fit")
	}
	var missing modelPatience
	if _, ok := missing.next(`model "x" not installed`, true, start); ok {
		t.Fatal("tries a model that isn't installed again")
	}
}

func TestGPUInTheWay(t *testing.T) {
	const gb = uint64(1 << 30)
	busy := gpuModel{ModelID: "busy", GPU: 15 * gb, Stays: true}
	idle := gpuModel{ModelID: "idle", GPU: 15 * gb}
	pinned := gpuModel{ModelID: "pinned", GPU: 15 * gb, Stays: true, Pinned: true}
	for _, c := range []struct {
		name    string
		running []gpuModel
		need    uint64
		want    string
	}{
		{"a busy model holds the card", []gpuModel{busy}, 20 * gb, "busy"},
		{"room beside it", []gpuModel{busy}, 6 * gb, ""},
		{"an idle model is unloaded, not waited for", []gpuModel{idle}, 20 * gb, ""},
		{"a model kept running never leaves", []gpuModel{pinned}, 20 * gb, ""},
		{"bigger than the card waits for all of it", []gpuModel{busy}, 40 * gb, "busy"},
		{"unknown size", []gpuModel{busy}, 0, ""},
	} {
		if got := gpuIDs(gpuInTheWay(c.running, c.need, 24*gb)); got != c.want {
			t.Errorf("%s: waits for %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWaitForRoom(t *testing.T) {
	var told []string
	tell := func(state, _ string, behind []string) { told = append(told, state+":"+strings.Join(behind, ",")) }
	looks := [][]string{{"a", "b"}, {"a", "b"}, {"b"}, nil}
	next := func() []string { l := looks[0]; looks = looks[1:]; return l }
	if err := waitForRoom(context.Background(), "m", tell, time.Millisecond, time.Minute, next); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(told, " "); got != "waiting:a,b waiting:b done:" {
		t.Fatalf("told %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitForRoom(ctx, "m", tell, time.Minute, time.Minute, func() []string { return []string{"a"} }); err == nil {
		t.Fatal("a stopped turn kept waiting")
	}
}

func TestWaitsForModel(t *testing.T) {
	ctx := context.Background()
	var plain, waits profiles.Profile
	waits.Orchestration.Fallback = profiles.FallbackWait
	if waitsForModel(ctx, plain, "m") || !waitsForModel(ctx, waits, "auto") {
		t.Fatal("the profile's choice isn't followed")
	}
	asked := turnopts.WithWaitForModel(ctx)
	if !waitsForModel(asked, plain, "m") || waitsForModel(asked, plain, "auto") || waitsForModel(asked, plain, "") {
		t.Fatal("a request waits only for a model it names")
	}
}
