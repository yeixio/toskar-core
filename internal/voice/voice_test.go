package voice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func tone(seconds float64) []int16 {
	n := int(seconds * SampleRate)
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(0.3 * 32767 * math.Sin(2*math.Pi*220*float64(i)/SampleRate))
	}
	return out
}

func quiet(seconds float64) []int16 {
	out := make([]int16, int(seconds*SampleRate))
	for i := range out {
		out[i] = int16((i*7919)%41 - 20) // a little room noise
	}
	return out
}

func TestVADFindsATurn(t *testing.T) {
	v := newVAD(*defaultTurnDetection())
	audio := append(append(quiet(1), tone(1)...), quiet(1)...)
	var got []vadEvent
	for i := 0; i < len(audio); i += 2400 {
		got = append(got, turnsOnly(v.feed(audio[i:min(i+2400, len(audio))], i))...)
	}
	if len(got) != 2 || !got[0].started || !got[1].stopped {
		t.Fatalf("events: %+v", got)
	}
	if at := ms(got[0].at); at < 960 || at > 1040 {
		t.Errorf("started at %d ms, want about 1000", at)
	}
	if at := ms(got[1].at); at < 1960 || at > 2060 {
		t.Errorf("stopped at %d ms, want about 2000", at)
	}
}

func TestVADIgnoresAClick(t *testing.T) {
	v := newVAD(*defaultTurnDetection())
	audio := append(append(quiet(0.5), tone(0.03)...), quiet(1)...)
	if got := turnsOnly(v.feed(audio, 0)); len(got) != 0 {
		t.Fatalf("a 30 ms click started a turn: %+v", got)
	}
}

// A conversation's cadence (#795): a cough or a knock doesn't start a turn
// or stop an answer, and the pause someone takes mid-sentence doesn't end
// their turn; the quiet after they finish does.
func TestVADKeepsTheCadence(t *testing.T) {
	v := newVAD(*defaultTurnDetection())
	cough := append(append(quiet(0.5), tone(0.12)...), quiet(1)...)
	if got := turnsOnly(v.feed(cough, 0)); len(got) != 0 {
		t.Fatalf("a 120 ms cough started a turn: %+v", got)
	}
	v = newVAD(*defaultTurnDetection())
	// "So I was thinking... maybe tomorrow", then quiet.
	audio := append(append(append(append(quiet(0.5), tone(0.8)...), quiet(0.7)...), tone(0.6)...), quiet(1.2)...)
	got := turnsOnly(v.feed(audio, 0))
	if len(got) != 2 || !got[0].started || !got[1].stopped {
		t.Fatalf("a pause ended the turn: %+v", got)
	}
	if at := ms(got[1].at); at < 2550 || at > 2700 {
		t.Errorf("stopped at %d ms, want about 2600, after the second part", at)
	}
}

func noise(seconds, amp float64) []int16 {
	out := make([]int16, int(seconds*SampleRate))
	x := uint32(1)
	for i := range out {
		x = x*1664525 + 1013904223
		out[i] = int16(amp * 32767 * (float64(x>>16)/32768 - 1))
	}
	return out
}

// A fan, traffic, or a hiss louder than the floor is learned as the room,
// not heard as a turn that never ends: there from the start, it's never a
// turn; starting later, it ends any turn it began within seconds; and
// speech over it is still heard (#795).
func TestVADLearnsSteadyNoise(t *testing.T) {
	v := newVAD(*defaultTurnDetection())
	hum := noise(4, 0.08)
	audio := append(append([]int16(nil), hum...), mix(tone(1), noise(1, 0.08))...)
	audio = append(audio, noise(1.5, 0.08)...)
	got := turnsOnly(v.feed(audio, 0))
	if len(got) != 2 || !got[0].started || ms(got[0].at) < 3900 || !got[1].stopped {
		t.Fatalf("noise from the start: %+v", got)
	}

	v = newVAD(*defaultTurnDetection())
	audio = append(quiet(1), noise(8, 0.08)...)
	got = turnsOnly(v.feed(audio, 0))
	if len(got) > 2 || (len(got) == 2 && ms(got[1].at-got[0].at) > 5000) {
		t.Fatalf("noise that starts later: %+v", got)
	}
	if len(got) == 1 {
		t.Fatalf("noise that starts later never ended its turn: %+v", got)
	}
	got = turnsOnly(v.feed(append(mix(tone(1), noise(1, 0.08)), noise(1.5, 0.08)...), len(audio)))
	if len(got) != 2 || !got[0].started {
		t.Fatalf("speech over the noise: %+v", got)
	}
}

func toneAt(seconds, amp float64) []int16 {
	n := int(seconds * SampleRate)
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(amp * 32767 * math.Sin(2*math.Pi*220*float64(i)/SampleRate))
	}
	return out
}

// A long sentence from a webcam's microphone across the room (#795): the
// words aren't much louder than the room, and the last one is softer still.
// The turn lasts until that last word is said, not until the floor, rising
// with the speech, outgrew the words.
func TestVADHearsAFarMicrophoneToTheEnd(t *testing.T) {
	room := func(s float64) []int16 { return noise(s, 0.03) }
	audio := room(1)
	for range 6 {
		audio = append(audio, mix(toneAt(0.9, 0.12), room(0.9))...)
		audio = append(audio, room(0.15)...)
	}
	soft := len(audio)
	audio = append(audio, mix(toneAt(0.6, 0.07), room(0.6))...)
	end := len(audio)
	audio = append(audio, room(1.5)...)
	v := newVAD(*defaultTurnDetection())
	got := turnsOnly(v.feed(audio, 0))
	if len(got) != 2 || !got[0].started || !got[1].stopped {
		t.Fatalf("the sentence was heard as %+v", got)
	}
	if got[1].at < end-frameSamples {
		t.Errorf("the turn ended at %d ms, before the soft last word (%d to %d ms)", ms(got[1].at), ms(soft), ms(end))
	}
}

func mix(a, b []int16) []int16 {
	out := make([]int16, len(a))
	for i := range a {
		out[i] = int16(max(-32768, min(32767, int(a[i])+int(b[i]))))
	}
	return out
}

func TestWAVRoundTripAndResample(t *testing.T) {
	in := tone(0.1)
	out, rate, err := ParseWAV(WAV(in, SampleRate))
	if err != nil || rate != SampleRate || len(out) != len(in) || out[100] != in[100] {
		t.Fatalf("round trip: %v %d %d", err, rate, len(out))
	}
	piper := Resample(in, SampleRate, 22050)
	if back := Resample(piper, 22050, SampleRate); math.Abs(float64(len(back)-len(in))) > 2 {
		t.Fatalf("resampled %d to %d and back to %d", len(in), len(piper), len(back))
	}
}

func TestSplitterSpeaksSentenceBySentence(t *testing.T) {
	var p splitter
	var got []string
	for _, d := range []string{"Sure", "! It's 3.5 km", " away. Dr. Smith of the U.S. ", "office is in", " **Juneau**"} {
		got = append(got, p.add(d)...)
	}
	got = append(got, p.flush())
	want := []string{"Sure!", "It's 3.5 km away.", "Dr. Smith of the U.S. office is in **Juneau**"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
	if s := spokenText("- See **[the guide](https://toskar.ai/guide)** at https://x.y `now`"); s != "See the guide at now" {
		t.Fatalf("spoken: %q", s)
	}
}

// fakes

type fakeSTT struct {
	text string
	got  []byte
}

func (f *fakeSTT) Transcribe(_ context.Context, wav []byte, _ string) (string, error) {
	f.got = wav
	return f.text, nil
}

type fakeLLM struct {
	deltas []string
	// hold blocks after the first delta until the answer is cancelled.
	hold  bool
	asked chan string
}

func (f *fakeLLM) Respond(ctx context.Context, text string, delta func(string)) error {
	if f.asked != nil {
		f.asked <- text
	}
	for i, d := range f.deltas {
		delta(d)
		if f.hold && i == 0 {
			<-ctx.Done()
			return ctx.Err()
		}
	}
	return nil
}

type fakeTTS struct{ said, langs []string }

func (f *fakeTTS) Speak(_ context.Context, text, _, lang string) ([]int16, error) {
	f.said = append(f.said, text)
	f.langs = append(f.langs, lang)
	return tone(0.25), nil
}

type recorder struct {
	mu     sync.Mutex
	events []map[string]any
	seen   chan string
}

func newRecorder() *recorder { return &recorder{seen: make(chan string, 1000)} }

func (r *recorder) send(e map[string]any) error {
	// Through JSON, as a client gets them.
	b, _ := json.Marshal(e)
	var back map[string]any
	_ = json.Unmarshal(b, &back)
	r.mu.Lock()
	r.events = append(r.events, back)
	r.mu.Unlock()
	r.seen <- back["type"].(string)
	return nil
}

func (r *recorder) waitFor(t *testing.T, kind string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case got := <-r.seen:
			if got == kind {
				return
			}
		case <-deadline:
			t.Fatalf("no %s; got %v", kind, r.types())
		}
	}
}

func (r *recorder) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for _, e := range r.events {
		out = append(out, e["type"].(string))
	}
	return out
}

func (r *recorder) last(kind string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.events) - 1; i >= 0; i-- {
		if r.events[i]["type"] == kind {
			return r.events[i]
		}
	}
	return nil
}

func speak(s *Session, audio []int16) {
	for i := 0; i < len(audio); i += 2400 {
		chunk := EncodePCM16(audio[i:min(i+2400, len(audio))])
		b, _ := json.Marshal(map[string]string{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(chunk)})
		s.Handle(b)
	}
}

func TestSessionAnswersOutLoud(t *testing.T) {
	stt := &fakeSTT{text: " What's the weather? "}
	llm := &fakeLLM{deltas: []string{"It's sunny", " in Juneau. Want", " the week?"}, asked: make(chan string, 1)}
	tts := &fakeTTS{}
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: stt, Responder: llm, Speaker: tts}, rec.send)
	defer s.Close()
	rec.waitFor(t, "session.created")

	speak(s, append(append(quiet(0.5), tone(1)...), quiet(1.2)...))
	rec.waitFor(t, "response.done")

	if got := <-llm.asked; got != "What's the weather?" {
		t.Fatalf("asked %q", got)
	}
	// The turn's audio: the speech, with up to 300 ms before it and 500 ms
	// after, where a last word that trailed off would be.
	samples, _, _ := ParseWAV(stt.got)
	if d := ms(len(samples)); d < 1500 || d > 1900 {
		t.Errorf("transcribed %d ms of audio, want the 1 s turn and its padding", d)
	}
	if strings.Join(tts.said, "|") != "It's sunny in Juneau.|Want the week?" {
		t.Errorf("spoke %q", tts.said)
	}
	order := strings.Join(rec.types(), ",")
	for _, want := range []string{"input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped", "input_audio_buffer.committed", "conversation.item.input_audio_transcription.completed", "response.created", "response.audio_transcript.delta", "response.audio.delta", "response.audio.done", "response.done"} {
		i := strings.Index(order, want)
		if i < 0 {
			t.Fatalf("no %s in %s", want, order)
		}
		order = order[i+len(want):]
	}
	done := rec.last("response.done")["response"].(map[string]any)
	if done["status"] != "completed" {
		t.Fatalf("response.done: %v", done)
	}
	latency := done["metadata"].(map[string]any)["toskar_latency"].(map[string]any)
	for _, k := range []string{"stt_ms", "llm_first_token_ms", "first_audio_ms", "end_to_end_ms"} {
		if _, ok := latency[k]; !ok {
			t.Errorf("latency has no %s: %v", k, latency)
		}
	}
	// 0.25 s per sentence in 100 ms pieces: 3 + 3.
	n := 0
	for _, k := range rec.types() {
		if k == "response.audio.delta" {
			n++
		}
	}
	if n != 6 {
		t.Errorf("%d audio deltas, want 6", n)
	}
}

// An answer is read in one language's voice: a short first sentence such
// as "Claro." doesn't pass for another language and change the voice (#795).
func TestSessionReadsAnAnswerInOneLanguage(t *testing.T) {
	llm := &fakeLLM{deltas: []string{"Claro. ", "Hoy hace sol en Madrid y unos veinte grados por la tarde. ", "¿Algo más?"}}
	tts := &fakeTTS{}
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "¿Qué tiempo hace hoy en Madrid, por favor?"}, Responder: llm, Speaker: tts}, rec.send)
	defer s.Close()
	speak(s, append(append(quiet(0.3), tone(0.6)...), quiet(1.1)...))
	rec.waitFor(t, "response.done")
	if strings.Join(tts.langs, ",") != "es,es,es" {
		t.Fatalf("read %q in %q", tts.said, tts.langs)
	}
}

// langLLM is a chat that says which language it answers in.
type langLLM struct {
	fakeLLM
	lang string
}

func (l *langLLM) AnswerLanguage(context.Context, string) string { return l.lang }

// An answer is read in the language the chat answers in, even when its
// first sentence passes for another one: "No tengo acceso a internet" has
// words Portuguese uses too, and once read in the Portuguese voice.
func TestSessionReadsAnAnswerInTheChatsLanguage(t *testing.T) {
	llm := &langLLM{fakeLLM: fakeLLM{deltas: []string{"No tengo acceso a internet ahora mismo. ", "Claro. ", "¿Algo más?"}}, lang: "es"}
	tts := &fakeTTS{}
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "Hola"}, Responder: llm, Speaker: tts}, rec.send)
	defer s.Close()
	speak(s, append(append(quiet(0.3), tone(0.6)...), quiet(1.1)...))
	rec.waitFor(t, "response.done")
	if strings.Join(tts.langs, ",") != "es,es,es" {
		t.Fatalf("read %q in %q", tts.said, tts.langs)
	}
}

func TestSessionStopsWhenInterrupted(t *testing.T) {
	llm := &fakeLLM{deltas: []string{"Let me tell you a long story. ", "Once upon a time."}, hold: true}
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "tell me a story"}, Responder: llm, Speaker: &fakeTTS{}}, rec.send)
	defer s.Close()
	speak(s, append(append(quiet(0.3), tone(0.6)...), quiet(1.1)...))
	rec.waitFor(t, "response.audio.delta")
	// The person talks over it.
	speak(s, tone(0.3))
	rec.waitFor(t, "response.done")
	done := rec.last("response.done")["response"].(map[string]any)
	if done["status"] != "cancelled" {
		t.Fatalf("response.done: %v", done)
	}
	if strings.Contains(rec.last("response.audio_transcript.done")["transcript"].(string), "Once upon") {
		t.Fatal("kept talking after the interruption")
	}
}

func TestSessionManualTurns(t *testing.T) {
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "hi"}, Responder: &fakeLLM{deltas: []string{"Hello!"}}, Speaker: &fakeTTS{}}, rec.send)
	defer s.Close()
	s.Handle([]byte(`{"type":"session.update","session":{"turn_detection":null,"modalities":["text"]}}`))
	rec.waitFor(t, "session.updated")
	if td := rec.last("session.updated")["session"].(map[string]any)["turn_detection"]; td != nil {
		t.Fatalf("turn detection still on: %v", td)
	}
	speak(s, tone(0.5))
	s.Handle([]byte(`{"type":"input_audio_buffer.commit"}`))
	rec.waitFor(t, "conversation.item.input_audio_transcription.completed")
	s.Handle([]byte(`{"type":"response.create"}`))
	rec.waitFor(t, "response.done")
	for _, k := range rec.types() {
		if k == "response.audio.delta" || k == "input_audio_buffer.speech_started" {
			t.Fatalf("%s with detection off and text only: %v", k, rec.types())
		}
	}
	if got := rec.last("response.audio_transcript.done")["transcript"]; got != "Hello!" {
		t.Fatalf("transcript %v", got)
	}
	s.Handle([]byte(`{"type":"session.update","session":{"input_audio_format":"g711_ulaw"}}`))
	rec.waitFor(t, "error")
}

// judgeSays answers each paused turn in order: how finished it sounds.
type judgeSays struct {
	mu      sync.Mutex
	answers []float64
	heard   []int
}

func (j *judgeSays) TurnFinished(_ context.Context, samples []int16) (float64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.heard = append(j.heard, len(samples))
	if len(j.answers) == 0 {
		return 1, nil
	}
	p := j.answers[0]
	j.answers = j.answers[1:]
	return p, nil
}

// A pause that doesn't sound finished keeps the turn open, so the words
// after it are the same turn; one that does ends it at once (#1403).
func TestSessionWaitsOutAnUnfinishedPause(t *testing.T) {
	stt := &fakeSTT{text: "I'd like to book a table for"}
	llm := &fakeLLM{deltas: []string{"Sure."}, asked: make(chan string, 2)}
	judge := &judgeSays{answers: []float64{0.1, 0.9}}
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: stt, Responder: llm, Speaker: &fakeTTS{}, Judge: judge}, rec.send)
	defer s.Close()
	rec.waitFor(t, "session.created")

	speak(s, append(append(append(append(quiet(0.5), tone(1)...), quiet(1.2)...), tone(0.6)...), quiet(1.2)...))
	rec.waitFor(t, "response.done")

	committed := 0
	for _, kind := range rec.types() {
		if kind == "input_audio_buffer.committed" {
			committed++
		}
	}
	if committed != 1 {
		t.Fatalf("%d turns, want one: %v", committed, rec.types())
	}
	samples, _, _ := ParseWAV(stt.got)
	if d := ms(len(samples)); d < 2500 {
		t.Errorf("transcribed %d ms of audio, want both parts of the turn", d)
	}
	judge.mu.Lock()
	defer judge.mu.Unlock()
	if len(judge.heard) != 2 || judge.heard[1] <= judge.heard[0] {
		t.Errorf("judged %v, want the first part, then all of it", judge.heard)
	}
}

// When the judge can't answer, the pause alone ends the turn, as before.
func TestSessionEndsATurnWithoutAJudgment(t *testing.T) {
	rec := newRecorder()
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "Hi"}, Responder: &fakeLLM{deltas: []string{"Hello."}}, Speaker: &fakeTTS{},
		Judge: failingJudge{}}, rec.send)
	defer s.Close()
	rec.waitFor(t, "session.created")
	speak(s, append(append(quiet(0.5), tone(1)...), quiet(1.2)...))
	rec.waitFor(t, "response.done")
}

type failingJudge struct{}

func (failingJudge) TurnFinished(context.Context, []int16) (float64, error) {
	return 0, context.DeadlineExceeded
}

// turnsOnly leaves out the early pauses a judge is asked at (#1460).
func turnsOnly(events []vadEvent) []vadEvent {
	var out []vadEvent
	for _, e := range events {
		if !e.paused {
			e.pause = 0
			out = append(out, e)
		}
	}
	return out
}

// has reports an event of kind so far.
func (r *recorder) has(kind string) bool {
	for _, k := range r.types() {
		if k == kind {
			return true
		}
	}
	return false
}

// A turn that sounds finished is judged while its pause goes on, so it
// ends when the pause does, with no wait for the judge after it; not
// before, since a pause after "call the dentist?" can still go on (#1460).
func TestSessionEndsAFinishedTurnWithThePause(t *testing.T) {
	rec := newRecorder()
	judge := &judgeSays{answers: []float64{0.9}}
	s := NewSession(Parts{Transcriber: &fakeSTT{text: "What time is it?"}, Responder: &fakeLLM{deltas: []string{"Noon."}}, Speaker: &fakeTTS{}, Judge: judge}, rec.send)
	defer s.Close()
	rec.waitFor(t, "session.created")
	speak(s, append(quiet(0.5), tone(1)...))
	fed := 0.0
	for fed < 2 && !rec.has("input_audio_buffer.speech_stopped") {
		speak(s, quiet(0.1))
		fed += 0.1
		time.Sleep(40 * time.Millisecond)
	}
	if fed < 0.85 || fed > 1.15 {
		t.Fatalf("the turn ended after %.1f s of quiet, want with the 0.9 s pause", fed)
	}
	judge.mu.Lock()
	asked := len(judge.heard)
	judge.mu.Unlock()
	if asked != 1 {
		t.Fatalf("judged %d times, want once, during the pause", asked)
	}
	rec.waitFor(t, "response.done")
	speak(s, quiet(1.5))
	committed := 0
	for _, k := range rec.types() {
		if k == "input_audio_buffer.committed" {
			committed++
		}
	}
	if committed != 1 {
		t.Fatalf("%d turns, want one: %v", committed, rec.types())
	}
	if end := rec.last("input_audio_buffer.speech_stopped")["audio_end_ms"].(float64); end < 1400 || end > 1600 {
		t.Errorf("audio_end_ms %v, want where the words stopped, 1500", end)
	}
}

// slowJudge answers finished, but only once let go.
type slowJudge struct {
	gate  chan struct{}
	calls chan struct{}
}

func (j slowJudge) TurnFinished(ctx context.Context, _ []int16) (float64, error) {
	j.calls <- struct{}{}
	select {
	case <-j.gate:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	return 0.9, nil
}

// A finished verdict that comes after the words went on doesn't end the
// turn: the pause it was about is over (#1460).
func TestSessionKeepsATurnThatWentOnWhileJudged(t *testing.T) {
	stt := &fakeSTT{text: "I'd like a table for two"}
	rec := newRecorder()
	judge := slowJudge{gate: make(chan struct{}), calls: make(chan struct{}, 8)}
	s := NewSession(Parts{Transcriber: stt, Responder: &fakeLLM{deltas: []string{"Sure."}}, Speaker: &fakeTTS{}, Judge: judge}, rec.send)
	defer s.Close()
	rec.waitFor(t, "session.created")
	speak(s, append(append(quiet(0.5), tone(1)...), quiet(0.4)...))
	<-judge.calls
	speak(s, tone(0.8))
	close(judge.gate)
	time.Sleep(50 * time.Millisecond)
	if rec.has("input_audio_buffer.speech_stopped") {
		t.Fatalf("a late verdict ended a turn that went on: %v", rec.types())
	}
	speak(s, quiet(1.2))
	rec.waitFor(t, "response.done")
	samples, _, _ := ParseWAV(stt.got)
	if d := ms(len(samples)); d < 2000 {
		t.Errorf("transcribed %d ms, want both parts of the turn", d)
	}
}

// Outdoors, gusts louder than the noise learned so far kept a visitor's turn
// going long after they had finished. A turn that follows the voice ends
// anyway, and still doesn't end at a softer word.
func TestTurnsFollowVoice(t *testing.T) {
	sine := func(seconds, amp float64) []int16 {
		out := make([]int16, int(seconds*SampleRate))
		for i := range out {
			out[i] = int16(amp * 32767 * math.Sin(2*math.Pi*180*float64(i)/SampleRate))
		}
		return out
	}
	cfg := TurnDetection{Type: "server_vad", Threshold: 0.2, SilenceDurationMs: 800}
	// Two seconds of speech with a soft word in it, then gusts.
	audio := append(append(append(sine(0.5, 0.001), sine(1.2, 0.09)...), sine(0.3, 0.04)...), sine(0.5, 0.09)...)
	words := len(audio)
	for range 40 {
		audio = append(append(audio, sine(0.4, 0.004)...), sine(0.2, 0.014)...)
	}
	stopped := func(turns *Turns) float64 {
		for i := 0; i < len(audio); i += 480 {
			if _, stop := turns.Feed(audio[i:min(i+480, len(audio))]); stop {
				return float64(i-words) / SampleRate
			}
		}
		return math.Inf(1)
	}
	if before := stopped(NewTurns(cfg)); before < 5 {
		t.Fatalf("the gusts don't hold a turn: it ended after %.1f s", before)
	}
	if after := stopped(NewTurns(cfg).FollowVoice()); after < 0.7 || after > 1.5 {
		t.Fatalf("the turn ended %.1f s after the words", after)
	}
}

func TestFirstSentence(t *testing.T) {
	for text, want := range map[string]string{
		"Thanks for coming by today":                 "",
		"Thanks for coming by today.":                "", // may go on, as in 3.5
		"Thanks for coming by today. What":           "Thanks for coming by today.",
		"Hi Sam! Nice":                               "",
		"Hi Sam! What brings you by today? I'll let": "Hi Sam! What brings you by today?",
	} {
		got, ok := FirstSentence(text)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v", text, got, ok)
		}
	}
}
