package app

import (
	"context"
	"io"
	"log/slog"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/speech"
)

// voiceWorkerScript reads as one sample, 1 for Amy and 2 for anyone else.
const voiceWorkerScript = `import base64, json, sys
for line in sys.stdin:
    req = json.loads(line)
    if req["op"] == "transcribe":
        out = {"text": "", "language": "en"}
    else:
        n = 1 if "amy" in req["voice"] else 2
        out = {"pcm": base64.b64encode(bytes([n, 0])).decode(), "rate": 24000}
    out["id"] = req["id"]
    print(json.dumps(out), flush=True)
`

func doorApp(t *testing.T) *App {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	a.Speech = &speech.Engine{Python: framesEnv{py}, Dir: t.TempDir()}
	a.voiceWorker = &speech.Worker{Engine: a.Speech, Script: []byte(voiceWorkerScript), Plain: true, Choice: a.chosenVoice, Hold: a.doorHold.Load}
	t.Cleanup(a.voiceWorker.Close)
	a.memTotal.Store(64 << 30)
	return a
}

// The greeting is in the voice chosen in Settings now, also after it was
// kept in the one chosen before; and a voice that only stood in for the
// chosen one isn't kept. Mike's cameras greeted in another voice than
// English's.
func TestDoorGreetsInTheChosenVoice(t *testing.T) {
	a := doorApp(t)
	ctx := context.Background()
	greet := func() int16 {
		t.Helper()
		parts, err := a.voiceParts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		pcm, err := a.greetingVoice(parts.Speaker).Speak(ctx, doorGreeting("en"), "", "en")
		if err != nil || len(pcm) == 0 {
			t.Fatal(pcm, err)
		}
		return pcm[0]
	}
	choose := func(voice string) {
		t.Helper()
		if err := a.Settings.Set(ctx, voiceSettingKey("en"), voice); err != nil {
			t.Fatal(err)
		}
	}
	if greet() != 2 {
		t.Fatal("the automatic voice didn't greet")
	}
	choose("en_US-amy-medium")
	if greet() != 1 {
		t.Fatal("the greeting stayed in the voice chosen before")
	}
	kept := func() (n int) {
		a.doorGreetings.Range(func(any, any) bool { n++; return true })
		return n
	}
	before := kept()
	choose("clone:0123456789ab") // cloning isn't installed
	if greet() != 2 || kept() != before {
		t.Fatal("a voice standing in for the chosen one was kept")
	}
}

// While an automation talks with visitors, speech is loaded and held, and
// the greeting read, before anyone comes; it lets go for a picture, and
// once no automation needs it.
func TestReadyDoors(t *testing.T) {
	a := doorApp(t)
	ctx := context.Background()
	a.readyDoors(ctx, map[string]time.Time{})
	if a.doorHold.Load() || a.voiceWorker.Running("", "en") {
		t.Fatal("speech was loaded with no door to answer")
	}
	door, err := a.Automations.Create(ctx, automations.CreateInput{
		ModelID: "model-a", Name: "Front door", Prompt: "Greet the visitor",
		Schedule: automations.Schedule{Kind: automations.KindDaily, TimeZone: "UTC", Hour: 8},
		Say:      &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tried := map[string]time.Time{}
	a.readyDoors(ctx, tried)
	if !a.doorHold.Load() || !a.voiceWorker.Running("", "en") {
		t.Fatal("speech isn't ready for the door")
	}
	n := 0
	a.doorGreetings.Range(func(any, any) bool { n++; return true })
	if n != 1 {
		t.Fatalf("%d greetings were read ahead", n)
	}
	done, err := a.mediaRoom(ctx, 1, "picture")
	if err != nil {
		t.Fatal(err)
	}
	a.readyDoors(ctx, map[string]time.Time{})
	if a.doorHold.Load() || a.voiceWorker.Running("", "en") {
		t.Fatal("speech kept its memory from a picture")
	}
	done()
	a.mediaEnded.Store(0)
	a.readyDoors(ctx, map[string]time.Time{})
	if !a.voiceWorker.Running("", "en") {
		t.Fatal("speech didn't come back after the picture")
	}
	off := false
	if _, err := a.Automations.Update(ctx, door.ID, automations.Patch{Enabled: &off}, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.readyDoors(ctx, tried)
	if a.doorHold.Load() {
		t.Fatal("speech is held for a door that's off")
	}
}

func TestDoorReadyFitsAndQuiet(t *testing.T) {
	const clone = "clone:0123456789ab"
	for _, c := range []struct {
		voice string
		gb    uint64
		want  bool
	}{{"", 4, false}, {"", 8, true}, {clone, 24, false}, {clone, 62, true}, {"", 0, false}} {
		if got := doorReadyFits(c.voice, c.gb<<30); got != c.want {
			t.Errorf("%q on %d GB: %v", c.voice, c.gb, got)
		}
	}
	auto := automations.Automation{Enabled: true, Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Listen: true, QuietFrom: "22:00", QuietTo: "07:00"}}
	noon := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	if !talksNow(auto, noon) || talksNow(auto, noon.Add(11*time.Hour)) {
		t.Error("quiet hours aren't kept")
	}
}

// A visit says where each answer's time went.
func TestDoorVisitTiming(t *testing.T) {
	ctx := context.Background()
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10), visitor: 1}
	var mu sync.Mutex
	var took []doorTiming
	v := &doorVisit{ear: door, talk: door, automation: auto, lang: "en",
		reply: func(context.Context, []doorLine, func(string)) (string, error) {
			time.Sleep(60 * time.Millisecond)
			return "Thanks, I'll tell them. [done]", nil
		},
		timed: func(d doorTiming) { mu.Lock(); took = append(took, d); mu.Unlock() },
		wait:  2 * time.Second, longest: 5 * time.Second, echo: 30 * time.Millisecond}
	v.parts.Transcriber, v.parts.Speaker = &scriptedEars{heard: []string{"A package."}}, &fakeDoorVoice{}
	if _, err := v.run(ctx, "Hello!"); err != nil {
		t.Fatal(err)
	}
	if len(took) != 1 || took[0].Answered < 50*time.Millisecond || took[0].Heard > took[0].Answered {
		t.Fatalf("timed: %+v", took)
	}
}
