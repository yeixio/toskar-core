package app

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// visitDoor is a doorbell with someone at it: each time the door has
// spoken, the visitor says the next thing, as audio through its microphone.
type visitDoor struct {
	audio   chan []int16
	spoke   chan struct{}
	visitor int // how many things the visitor says
}

func (d *visitDoor) Listen(context.Context, string, string) (*connectors.Hearing, error) {
	go func() {
		for i := 0; i < d.visitor; i++ {
			if i > 0 {
				<-d.spoke
			}
			time.Sleep(60 * time.Millisecond) // after the door's echo
			d.send(0, 10)                     // quiet
			d.send(6000, 25)                  // half a second of talking
			d.send(0, 60)                     // and quiet again
		}
	}()
	return &connectors.Hearing{Audio: d.audio}, nil
}

// send is n 20 ms chunks of a tone at level.
func (d *visitDoor) send(level int16, n int) {
	for range n {
		chunk := make([]int16, connectors.ReolinkListenRate/50)
		for i := range chunk {
			if i%2 == 0 {
				chunk[i] = level
			} else {
				chunk[i] = -level
			}
		}
		d.audio <- chunk
	}
}

func (d *visitDoor) Talk(_ context.Context, _, _ string, samples []int16, _ int) error {
	d.spoke <- struct{}{}
	return nil
}

type scriptedEars struct {
	heard []string
	n     int
}

func (s *scriptedEars) Transcribe(_ context.Context, wav []byte, _ string) (string, error) {
	samples, _, err := voice.ParseWAV(wav)
	if err != nil || len(samples) < connectors.ReolinkListenRate/4 {
		return "", err
	}
	s.n++
	return s.heard[s.n-1], nil
}

// The door talks with a visitor: it hears each thing they say once they
// stop, answers it through the speaker without the mark that ends the
// visit, and ends when its answer has the mark; with nobody answering, the
// visit is only the greeting (#667).
func TestDoorVisit(t *testing.T) {
	ctx := context.Background()
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10), visitor: 2}
	speaker := &fakeDoorVoice{}
	ears := &scriptedEars{heard: []string{"Hi, I'm Sam from the post office.", "I have a parcel that needs a signature."}}
	var asked [][]doorLine
	// The end mark in any case is never said (Regression: toskar-core#1339).
	answers := []string{"Hello Sam, what can I help with?", "Thanks, I'll let them know. Please leave a card. [Done]"}
	v := &doorVisit{ear: door, talk: door, parts: voice.Parts{Transcriber: ears, Speaker: speaker}, automation: auto, lang: "en",
		reply: func(_ context.Context, lines []doorLine, _ func(string)) (string, error) {
			asked = append(asked, append([]doorLine(nil), lines...))
			return answers[len(asked)-1], nil
		},
		wait: 2 * time.Second, longest: 5 * time.Second, echo: 30 * time.Millisecond}
	lines, err := v.run(ctx, "Hello there, can I help you?")
	if err != nil {
		t.Fatal(err)
	}
	want := "Toskar: Hello there, can I help you?\nVisitor: Hi, I'm Sam from the post office.\nToskar: Hello Sam, what can I help with?\n" +
		"Visitor: I have a parcel that needs a signature.\nToskar: Thanks, I'll let them know. Please leave a card."
	if got := transcript(lines, "en"); got != want {
		t.Fatalf("the visit:\n%s", got)
	}
	if len(asked) != 2 || len(asked[1]) != 4 || !asked[1][3].Visitor {
		t.Fatalf("the model was asked %+v", asked)
	}
	if len(speaker.said) != 3 || strings.Contains(strings.ToLower(strings.Join(speaker.said, " ")), "done") {
		t.Fatalf("said %q", speaker.said)
	}

	// Nobody answers the greeting.
	quiet := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10)}
	quiet.send(0, 10)
	v = &doorVisit{ear: quiet, talk: quiet, parts: voice.Parts{Transcriber: &scriptedEars{}, Speaker: speaker}, automation: auto, lang: "en",
		reply: func(context.Context, []doorLine, func(string)) (string, error) {
			t.Fatal("answered nobody")
			return "", nil
		},
		wait: 100 * time.Millisecond, longest: time.Second, echo: 10 * time.Millisecond}
	lines, err = v.run(ctx, "Hello?")
	if err != nil || len(lines) != 1 {
		t.Fatalf("nobody there: %+v, %v", lines, err)
	}
}

// The visitor is answered by the run's model, with the visit so far as the
// chat and how to talk at the door in its instructions; the visit is summed
// up for the people who live there from what was said (#667).
func TestDoorAnswer(t *testing.T) {
	a, used, sent := pictureApp(t, true)
	ctx := context.Background()
	auto := automations.Automation{ProfileID: "general-assistant"}
	lines := []doorLine{{Text: "Hello, can I help?"}, {Visitor: true, Text: "I'm Sam, with a parcel."}}
	if _, err := a.doorAnswer(ctx, auto, "text-model", doorTalkStyle, lines); err != nil {
		t.Fatal(err)
	}
	if len(*used) != 1 || (*used)[0] != "text-model" {
		t.Fatalf("answered with %v", *used)
	}
	msgs := (*sent)[0]
	var system, convo []string
	for _, m := range msgs {
		if m.Role == "system" {
			system = append(system, m.Content)
		} else {
			convo = append(convo, m.Role+": "+noTimeNote(m.Content))
		}
	}
	if !strings.Contains(strings.Join(system, "\n"), "Never say whether anyone is home") {
		t.Fatalf("instructions: %q", system)
	}
	if strings.Join(convo, "\n") != "assistant: Hello, can I help?\nuser: I'm Sam, with a parcel." {
		t.Fatalf("the visit as the chat: %q", convo)
	}

	if _, err := a.doorAnswer(ctx, auto, "text-model", doorSummaryStyle, nil, transcript(lines, "en")); err != nil {
		t.Fatal(err)
	}
	last := (*sent)[1]
	if u := last[len(last)-1]; u.Role != "user" || !strings.Contains(u.Content, "Visitor: I'm Sam, with a parcel.") {
		t.Fatalf("summed up from %+v", u)
	}
}

// Someone talking at a Reolink doorbell, as loud as Mike was at his (#667):
// about 0.02 of full scale over a background near 0.0008. The door hears
// them start and stop; at the old threshold it heard nothing.
func TestDoorHearsAQuietMicrophone(t *testing.T) {
	sine := func(seconds, amp float64) []int16 {
		out := make([]int16, int(seconds*voice.SampleRate))
		for i := range out {
			out[i] = int16(amp * 32767 * math.Sin(2*math.Pi*180*float64(i)/voice.SampleRate))
		}
		return out
	}
	room := func(seconds float64) []int16 { return sine(seconds, 0.001) }
	audio := append(append(append(room(1), sine(1.5, 0.03)...), room(0.3)...), sine(1, 0.025)...)
	audio = append(audio, room(1.2)...)
	turns := doorTurns()
	var started, stopped bool
	for i := 0; i < len(audio); i += 320 {
		s, e := turns.Feed(audio[i:min(i+320, len(audio))])
		started, stopped = started || s, stopped || e
	}
	if !started || !stopped {
		t.Fatalf("speech at -34 dBFS: started %v, stopped %v", started, stopped)
	}
	// The quiet alone isn't a visitor.
	turns = doorTurns()
	if s, _ := turns.Feed(room(3)); s {
		t.Fatal("the background started a turn")
	}
}

// The summary of Mike's first visit came back as a list with bold, and a
// note about the automation's settings; the notification gets plain
// sentences (#667).
func TestDoorSummaryIsPlain(t *testing.T) {
	got := plainSummary("Based on the conversation:\n\n*   **Who came**: A courier with a package from Mike.\n*   **What they wanted**: To leave it.\n\n(Note: The specific Toskar automation settings were not detailed.)")
	want := "Based on the conversation: Who came: A courier with a package from Mike. What they wanted: To leave it."
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := plainSummary("A courier left a package from Mike at the door."); got != "A courier left a package from Mike at the door." {
		t.Fatalf("a plain summary changed: %q", got)
	}
}

// The door's voice, and its listening for a conversation, are readied while
// the run writes its greeting (#667).
func TestWarmDoorVoice(t *testing.T) {
	speaker := &fakeDoorVoice{}
	ears := &countingEars{}
	warmDoorVoice(context.Background(), voice.Parts{Speaker: speaker, Transcriber: ears}, &automations.Say{Voice: "kitten:en:eleanor", Listen: true}, "en")
	if len(speaker.said) != 1 || ears.n != 1 {
		t.Fatalf("spoke %v, heard %d times", speaker.said, ears.n)
	}
	warmDoorVoice(context.Background(), voice.Parts{Speaker: speaker, Transcriber: ears}, &automations.Say{}, "en")
	if len(speaker.said) != 2 || ears.n != 1 {
		t.Fatalf("a greeting without listening readied the listening: %d", ears.n)
	}
}

type countingEars struct{ n int }

func (c *countingEars) Transcribe(context.Context, []byte, string) (string, error) {
	c.n++
	return "", nil
}

// After the door says goodbye it still listens for a while: a visitor who
// has one more thing to say is answered, and the visit ends once they've
// been quiet that long (#667).
func TestDoorVisitGraceAfterGoodbye(t *testing.T) {
	ctx := context.Background()
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10), visitor: 2}
	ears := &scriptedEars{heard: []string{"I'm dropping off a package.", "Oh, and it needs to go in the fridge."}}
	answers := []string{"Thanks, please leave it at the door. [done]", "Got it, I'll pass that on. [done]"}
	n := 0
	v := &doorVisit{ear: door, talk: door, parts: voice.Parts{Transcriber: ears, Speaker: &fakeDoorVoice{}}, automation: auto, lang: "en",
		reply: func(context.Context, []doorLine, func(string)) (string, error) { n++; return answers[n-1], nil },
		wait:  2 * time.Second, longest: 5 * time.Second, echo: 30 * time.Millisecond, grace: 500 * time.Millisecond}
	start := time.Now()
	lines, err := v.run(ctx, "Hello, can I help you?")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(lines) != 5 || lines[3].Text != "Oh, and it needs to go in the fridge." {
		t.Fatalf("the visit:\n%s", transcript(lines, "en"))
	}
	// It waited the grace after the last goodbye, not the 2 s for a reply.
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("the visit took %v", d)
	}
}

// The door's greeting is in the automation's language, or English, and the
// voice reads it once: from the second visit on it's ready at once (#667).
func TestDoorGreeting(t *testing.T) {
	if got := doorGreeting("es-MX"); got != doorGreetings["es"] {
		t.Errorf("Spanish: %q", got)
	}
	if got := doorGreeting("sw"); got != doorGreetings["en"] {
		t.Errorf("a language without one: %q", got)
	}
	speaker := &fakeDoorVoice{}
	var kept sync.Map
	r := rememberedVoice{Speaker: speaker, kept: &kept}
	for range 2 {
		if pcm, err := r.Speak(context.Background(), doorGreetings["en"], "kitten:en:eleanor", "en"); err != nil || len(pcm) == 0 {
			t.Fatal(pcm, err)
		}
	}
	if len(speaker.said) != 1 {
		t.Fatalf("the voice read the greeting %d times", len(speaker.said))
	}
	if _, _ = r.Speak(context.Background(), doorGreetings["en"], "af_heart", "en"); len(speaker.said) != 2 {
		t.Fatal("another voice's greeting wasn't read")
	}
}

// chimeCounter passes the door's words on and counts the thinking chimes
// played before each, in order.
type chimeCounter struct {
	door  doorTalker
	mu    sync.Mutex
	order []string
}

func (c *chimeCounter) Talk(ctx context.Context, service, device string, samples []int16, rate int) error {
	c.mu.Lock()
	if len(samples) == len(voice.ThinkingSound(rate)) {
		c.order = append(c.order, "chime")
		c.mu.Unlock()
		time.Sleep(20 * time.Millisecond) // a chime takes a moment to play
		return nil
	}
	c.order = append(c.order, "words")
	c.mu.Unlock()
	return c.door.Talk(ctx, service, device, samples, rate)
}

// While the visitor waits for a slow answer, a soft chime plays, and stops
// before the answer is said; a quick answer has none, and neither does an
// automation with it off or in quiet hours (#1334).
func TestDoorVisitThinkingSound(t *testing.T) {
	visit := func(say automations.Say, think time.Duration, slow time.Duration) []string {
		t.Helper()
		say.Connector, say.Device, say.Listen = automations.SayReolink, "camera", true
		auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"}, Say: &say}
		door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10), visitor: 1}
		talk := &chimeCounter{door: door}
		v := &doorVisit{ear: door, talk: talk, parts: voice.Parts{Transcriber: &scriptedEars{heard: []string{"Hi, a parcel for you."}}, Speaker: &fakeDoorVoice{}},
			automation: auto, lang: "en",
			reply: func(ctx context.Context, _ []doorLine, _ func(string)) (string, error) {
				time.Sleep(slow)
				return "Thanks, please leave it at the door. [Done]", nil
			},
			now:  func() time.Time { return time.Date(2026, 11, 25, 14, 0, 0, 0, time.UTC) },
			wait: 2 * time.Second, longest: 5 * time.Second, echo: 30 * time.Millisecond,
			thinkAfter: think, thinkEvery: 50 * time.Millisecond}
		if _, err := v.run(context.Background(), "Hello there, can I help you?"); err != nil {
			t.Fatal(err)
		}
		return talk.order
	}
	got := visit(automations.Say{}, 40*time.Millisecond, 250*time.Millisecond)
	if len(got) < 3 || got[0] != "chime" || got[len(got)-1] != "words" || strings.Count(strings.Join(got, ","), "words") != 1 {
		t.Fatalf("a slow answer played %v", got)
	}
	for _, c := range []struct {
		name  string
		say   automations.Say
		think time.Duration
		slow  time.Duration
	}{
		{"quick answer", automations.Say{}, 200 * time.Millisecond, 0},
		{"turned off", automations.Say{NoThinkingSound: true}, 40 * time.Millisecond, 250 * time.Millisecond},
		{"quiet hours", automations.Say{QuietFrom: "13:00", QuietTo: "15:00"}, 40 * time.Millisecond, 250 * time.Millisecond},
	} {
		got := visit(c.say, c.think, c.slow)
		if strings.Contains(strings.Join(got, ","), "chime") {
			t.Errorf("%s played %v", c.name, got)
		}
	}
}

// hearingEars hears each thing in a language, sure or not, and keeps the
// language it was asked to listen in.
type hearingEars struct {
	heard []voice.Heard
	n     int
	asked []string
}

func (h *hearingEars) Transcribe(ctx context.Context, wav []byte, language string) (string, error) {
	got, err := h.Hear(ctx, wav, language)
	return got.Text, err
}

func (h *hearingEars) Hear(_ context.Context, wav []byte, language string) (voice.Heard, error) {
	samples, _, err := voice.ParseWAV(wav)
	if err != nil || len(samples) < connectors.ReolinkListenRate/4 {
		return voice.Heard{}, err
	}
	h.asked = append(h.asked, language)
	if language == "" {
		h.n++
	}
	return h.heard[h.n-1], nil
}

// A visitor who speaks Spanish is answered in Spanish, and heard in it when
// Whisper is unsure of a short reply; the household is told in its own
// language which one the visitor spoke (#1322).
func TestDoorVisitFollowsTheVisitorsLanguage(t *testing.T) {
	ctx := context.Background()
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10), visitor: 2}
	speaker := &fakeDoorVoice{}
	ears := &hearingEars{heard: []voice.Heard{
		{Text: "Hola, traigo un paquete para la familia.", Language: "es", Confidence: 0.95},
		{Text: "Sí.", Language: "pt", Confidence: 0.3},
	}}
	var replied []string
	answers := []string{"Hola, ¿necesita una firma?", "Gracias, se lo diré. [Done]"}
	v := &doorVisit{ear: door, talk: door, parts: voice.Parts{Transcriber: ears, Speaker: speaker}, automation: auto, lang: "en",
		reply: func(ctx context.Context, _ []doorLine, _ func(string)) (string, error) {
			replied = append(replied, voice.HeardLanguage(ctx))
			return answers[len(replied)-1], nil
		},
		wait: 2 * time.Second, longest: 5 * time.Second, echo: 30 * time.Millisecond}
	if _, err := v.run(ctx, "Hello there, can I help you?"); err != nil {
		t.Fatal(err)
	}
	// Detected the first time; the unsure "Sí." is heard again in Spanish.
	if strings.Join(ears.asked, ",") != ",,es" {
		t.Fatalf("listened in %q", ears.asked)
	}
	if strings.Join(replied, ",") != "es,es" {
		t.Fatalf("answered in %q", replied)
	}
	if got := summaryLanguage(v.lang, v.spoken); !strings.Contains(got, "in English") || !strings.Contains(got, "The visitor spoke Spanish") {
		t.Fatalf("summary language: %q", got)
	}
	if got := summaryLanguage("de-DE", "de"); strings.Contains(got, "visitor spoke") || !strings.Contains(got, "German") {
		t.Fatalf("same language: %q", got)
	}
}

// judgeSays answers the turn judge's questions in order.
type judgeSays struct {
	mu      sync.Mutex
	answers []float64
	asked   int
}

func (j *judgeSays) TurnFinished(context.Context, []int16) (float64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := 1.0
	if j.asked < len(j.answers) {
		p = j.answers[j.asked]
	}
	j.asked++
	return p, nil
}

// A pause at the door that Smart Turn says sounds unfinished keeps
// listening, so "I have a package for... the Johnsons" is one turn; one
// that sounds finished ends the turn at once (#1403).
func TestDoorWaitsOutAnUnfinishedPause(t *testing.T) {
	hearIt := func(judge voice.TurnJudge) (heardSeconds float64, asked int) {
		d := &visitDoor{audio: make(chan []int16, 512)}
		go func() {
			for _, part := range []struct {
				level int16
				n     int
			}{{0, 10}, {6000, 25}, {0, 50}, {6000, 25}, {0, 60}} {
				for range part.n {
					d.send(part.level, 1)
					time.Sleep(2 * time.Millisecond)
				}
			}
		}()
		h, _ := d.Listen(context.Background(), "", "")
		h.Audio = d.audio
		v := &doorVisit{parts: voice.Parts{Judge: judge}, wait: 10 * time.Second, longest: 30 * time.Second}
		heard, err := v.hear(context.Background(), h, v.wait)
		if err != nil {
			t.Fatal(err)
		}
		if j, ok := judge.(*judgeSays); ok {
			asked = j.asked
		}
		return float64(len(heard)) / connectors.ReolinkListenRate, asked
	}
	// Unfinished, then finished: both halves are one turn.
	got, asked := hearIt(&judgeSays{answers: []float64{0.1, 0.9}})
	if got < 2.2 || asked != 2 {
		t.Fatalf("heard %.2f s with %d judgments, want both halves", got, asked)
	}
	// Finished: the turn ends at the first pause.
	got, asked = hearIt(&judgeSays{answers: []float64{0.9}})
	if got > 2.0 || asked != 1 {
		t.Fatalf("heard %.2f s with %d judgments, want the first half", got, asked)
	}
}

// lateDoor is a visitor who stands at the door a while before they answer.
type lateDoor struct{ visitDoor }

func (d *lateDoor) Listen(context.Context, string, string) (*connectors.Hearing, error) {
	go func() {
		d.send(0, 10)                      // the street
		time.Sleep(500 * time.Millisecond) // standing there, past the wait
		d.send(0, 10)
		d.send(6000, 25) // then talking
		d.send(0, 60)
	}()
	return &connectors.Hearing{Audio: d.audio}, nil
}

// The door keeps listening while the camera still sees someone, however
// long they take to answer; once it doesn't, a silent visit ends as before
// (Mike, 2026-12-13: it greeted him and stopped listening).
func TestDoorVisitListensWhileSomeoneIsThere(t *testing.T) {
	poll := doorSeenPoll
	doorSeenPoll = 20 * time.Millisecond
	t.Cleanup(func() { doorSeenPoll = poll })
	ctx := context.Background()
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	visit := func(present func(context.Context) (bool, error)) []doorLine {
		t.Helper()
		door := &lateDoor{visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10)}}
		v := &doorVisit{ear: door, talk: door, parts: voice.Parts{Transcriber: &scriptedEars{heard: []string{"Hi, it's Mike."}}, Speaker: &fakeDoorVoice{}},
			automation: auto, lang: "en",
			reply: func(context.Context, []doorLine, func(string)) (string, error) {
				return "Thanks, I'll pass that on. [done]", nil
			},
			wait: 100 * time.Millisecond, longest: time.Second, echo: 10 * time.Millisecond,
			present: present, linger: 60 * time.Millisecond}
		lines, err := v.run(ctx, "Hello?")
		if err != nil {
			t.Fatal(err)
		}
		return lines
	}
	there := func(context.Context) (bool, error) { return true, nil }
	if lines := visit(there); len(lines) != 3 || lines[1].Text != "Hi, it's Mike." {
		t.Fatalf("someone there: %+v", lines)
	}
	// The camera can't tell, or doesn't see anyone: the wait is as before.
	if lines := visit(nil); len(lines) != 1 {
		t.Fatalf("can't tell: %+v", lines)
	}
	gone := func(context.Context) (bool, error) { return false, nil }
	if lines := visit(gone); len(lines) != 1 {
		t.Fatalf("nobody seen: %+v", lines)
	}
}

// A camera that sends no sound at all, as one with its audio off does, isn't
// a visitor who didn't answer: the visit ends after its wait, even while
// someone stands there, and the owner is told what to turn on.
func TestDoorVisitWithoutSound(t *testing.T) {
	// Regression: toskar-core#1501
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"},
		Say: &automations.Say{Connector: automations.SayReolink, Device: "camera", Listen: true}}
	door := &visitDoor{audio: make(chan []int16, 1000), spoke: make(chan struct{}, 10)}
	v := &doorVisit{ear: door, talk: door, parts: voice.Parts{Transcriber: &scriptedEars{}, Speaker: &fakeDoorVoice{}}, automation: auto, lang: "en",
		reply: func(context.Context, []doorLine, func(string)) (string, error) {
			t.Fatal("answered nobody")
			return "", nil
		},
		wait: 50 * time.Millisecond, longest: 5 * time.Second, echo: 10 * time.Millisecond,
		present: func(context.Context) (bool, error) { return true, nil }}
	start := time.Now()
	lines, err := v.run(context.Background(), "Hello?")
	if !errors.Is(err, errNoSound) || len(lines) != 1 {
		t.Fatalf("no sound: %+v, %v", lines, err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("listened to nothing for %s", took)
	}
	// Its preview ended without any sound.
	closed := &visitDoor{audio: make(chan []int16), spoke: make(chan struct{}, 10)}
	close(closed.audio)
	v = &doorVisit{ear: closed, talk: closed, parts: v.parts, automation: auto, lang: "en", wait: time.Second, longest: time.Second}
	if _, err := v.run(context.Background(), "Hello?"); !errors.Is(err, errNoSound) {
		t.Fatalf("a preview without sound: %v", err)
	}
	if got := noSound("en", "Driveway 360"); !strings.Contains(got, "the Driveway 360 camera sends no sound") || !strings.Contains(got, "Reolink app") {
		t.Fatalf("told %q", got)
	}
	if got := noSound("en", ""); !strings.Contains(got, "the camera sends no sound") {
		t.Fatalf("told %q", got)
	}
}

// The summary calls the camera by its own name, a threat's mark becomes
// "Urgent" in the owner's language, and what the picture showed is said to be
// what the camera saw, after what was heard.
func TestDoorSummarySaysOnlyWhatWasHeard(t *testing.T) {
	// Regression: toskar-core#1502
	if got := summaryPlace("Driveway 360"); !strings.Contains(got, `"Driveway 360"`) {
		t.Fatalf("the camera's name: %q", got)
	}
	for _, style := range []string{doorTalkStyle, doorSummaryStyle, summaryPlace("")} {
		if strings.Contains(style, "front door") {
			t.Errorf("every camera is a front door in %q", style)
		}
	}
	note, urgent := splitUrgent("de", plainSummary("**[Urgent]** The visitor said \"I'm a burglar\"."))
	if !urgent || note != `Dringend: The visitor said "I'm a burglar".` {
		t.Fatalf("a threat: %v %q", urgent, note)
	}
	if note, urgent := splitUrgent("en", "Sam left a parcel."); urgent || note != "Sam left a parcel." {
		t.Fatalf("a parcel: %v %q", urgent, note)
	}
	if got := withOwnerNote("en", "Someone petting a cat.", "Sam came by."); got != "Sam came by.\n\nWhat the camera saw: Someone petting a cat." {
		t.Fatalf("the picture's note: %q", got)
	}
}

// orderedDoor notes what the door read, said, and finished writing, in order.
type orderedDoor struct {
	mu    sync.Mutex
	order []string
	first chan struct{}
}

func (d *orderedDoor) add(s string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.order = append(d.order, s)
}

func (d *orderedDoor) Speak(_ context.Context, text, _, _ string) ([]int16, error) {
	d.add("read " + text)
	return make([]int16, voice.SampleRate), nil
}

func (d *orderedDoor) Talk(context.Context, string, string, []int16, int) error {
	d.add("said")
	if d.first != nil {
		close(d.first)
		d.first = nil
	}
	return nil
}

// The first sentence is said while the rest is still being written, the mark
// that ends the visit is never said, and an answer that comes whole is said
// the same way.
func TestDoorSaysTheFirstSentenceEarly(t *testing.T) {
	auto := automations.Automation{Schedule: automations.Schedule{TimeZone: "UTC"}, Say: &automations.Say{Connector: automations.SayReolink, Device: "camera"}}
	const whole = "Thanks, I'll let them know. Please leave it at the door. [Done]"
	for _, live := range []bool{true, false} {
		d := &orderedDoor{first: make(chan struct{})}
		first := d.first
		v := &doorVisit{talk: d, parts: voice.Parts{Speaker: d}, automation: auto, lang: "en",
			reply: func(_ context.Context, _ []doorLine, written func(string)) (string, error) {
				if live {
					written("Thanks, I'll let them")
					written("Thanks, I'll let them know. Please")
					select {
					case <-first:
					case <-time.After(5 * time.Second):
						t.Error("the first sentence waited for the rest")
					}
					d.add("written")
					written(whole)
				}
				return whole, nil
			}}
		var took doorTiming
		said, done, err := v.answer(context.Background(), nil, &took)
		if err != nil || !done || said != "Thanks, I'll let them know. Please leave it at the door." {
			t.Fatalf("live %v: said %q, done %v, %v", live, said, done, err)
		}
		if got := strings.Join(d.order, "|"); live && got != "read Thanks, I'll let them know.|said|written|read Please leave it at the door.|said" {
			t.Fatalf("in order: %s", got)
		}
	}

	// A camera that can't be spoken through stops the answer being written.
	v := &doorVisit{talk: &fakeDoor{err: errors.New("no speaker")}, parts: voice.Parts{Speaker: &fakeDoorVoice{}}, automation: auto, lang: "en",
		reply: func(ctx context.Context, _ []doorLine, written func(string)) (string, error) {
			written(whole)
			<-ctx.Done()
			return "", ctx.Err()
		}}
	if _, _, err := v.answer(context.Background(), nil, &doorTiming{}); err == nil || err.Error() != "no speaker" {
		t.Fatalf("got %v", err)
	}
}

// Answering a visitor takes one call to the model, however they put it: no
// plan of steps, and with a profile that enforces its topic, one check of the
// answer and none of what they said.
func TestDoorAnswersInOneGo(t *testing.T) {
	a, _, sent := pictureApp(t, true)
	ctx := context.Background()
	lines := []doorLine{{Text: "Hello, can I help?"}, {Visitor: true, Text: "First I need a signature for this parcel, then compare the address on the label and the one on the house, and then tell me where to leave it."}}
	if _, err := a.doorAnswer(ctx, automations.Automation{ProfileID: "general-assistant"}, "text-model", doorTalkStyle, lines); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 {
		t.Fatalf("asked the model %d times", len(*sent))
	}
	p, err := a.Profiles.Get(ctx, "general-assistant")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Name, p.Audience = "", "Front door", "public"
	p.Topics = &contracts.TopicPolicy{StaysOn: "visitors at the front door", Strictness: contracts.TopicsEnforce}
	p, err = a.Profiles.Create(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	*sent = nil
	if _, err := a.doorAnswer(ctx, automations.Automation{ProfileID: p.ID}, "text-model", doorTalkStyle, lines); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 2 {
		t.Fatalf("with an enforced topic, asked the model %d times", len(*sent))
	}
}
