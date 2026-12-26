package voice

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func shapesOf(in []mouthAt) string {
	var out []string
	for _, m := range in {
		out = append(out, m.shape)
	}
	return strings.Join(out, " ")
}

func timed(s ...any) []Sound {
	var out []Sound
	for i := 0; i < len(s); i += 2 {
		out = append(out, Sound{s[i].(string), s[i+1].(float64)})
	}
	return out
}

// A voice that times its sounds puts each shape where its sound is (#1551).
func TestMouthFollowsTheVoicesTiming(t *testing.T) {
	// "moose, bee": a stress mark goes with the vowel after it, a length
	// mark with the one before, and the comma's pause shuts the mouth.
	sounds := timed("m", 0.1, "ˈ", 0.05, "u", 0.1, "ː", 0.1, "s", 0.1, ",", 0.1, " ", 0.1, "b", 0.1, "i", 0.25)
	got := mouthShapes("moose, bee", sounds, tone(1))
	want := []mouthAt{{0, MouthClosed}, {2400, MouthRound}, {8400, MouthTeeth}, {10800, MouthClosed}, {18000, MouthWide}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A k is made inside the mouth, so the lips are already on the vowel, and a
// sound too short to see is left out.
func TestMouthLooksAheadAndDoesNotFlicker(t *testing.T) {
	got := mouthShapes("", timed("k", 0.1, "u", 0.2, "t", 0.02, "a", 0.2), tone(0.52))
	if want := []mouthAt{{0, MouthRound}, {7680, MouthOpen}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Sounds without times are spread over the talking, not over the pauses.
func TestMouthSpreadsUntimedSoundsOverTheTalking(t *testing.T) {
	pcm := append(append(append(make([]int16, SampleRate/2), tone(0.5)...), make([]int16, SampleRate/2)...), tone(0.5)...)
	for name, got := range map[string][]mouthAt{
		"sounds":  mouthShapes("aa oo", timed("a", 0.0, "a", 0.0, " ", 0.0, "u", 0.0, "u", 0.0), pcm),
		"letters": mouthShapes("aa oo", nil, pcm),
	} {
		if shapesOf(got) != "closed open closed round" {
			t.Errorf("%s: %v", name, got)
			continue
		}
		for i, at := range []int{0, 12000, 24000, 36000} {
			if d := got[i].at - at; d < -480 || d > 480 {
				t.Errorf("%s: shape %d at %d, want about %d", name, i, got[i].at, at)
			}
		}
	}
}

// Times that don't add up to the audio aren't trusted.
func TestMouthDropsTimesThatDoNotFit(t *testing.T) {
	got := mouthShapes("", timed("a", 5.0, "u", 5.0), tone(1))
	if shapesOf(got) != "open round" || got[1].at < 9600 || got[1].at > 14400 {
		t.Errorf("got %v", got)
	}
}

func TestMouthGuessesFromAnyScript(t *testing.T) {
	for text, want := range map[string]string{
		"Élan!": "wide teeth open teeth",
		"мама":  "closed open closed open",
		"まい":    "closed wide",
	} {
		if got := shapesOf(mouthShapes(text, nil, tone(1))); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
	if got := mouthShapes("你好，世界", nil, tone(1)); len(got) < 2 {
		t.Errorf("Chinese keeps the mouth still: %v", got)
	}
	if got := mouthShapes("", nil, quiet(1)); shapesOf(got) != "closed" {
		t.Errorf("silence: %v", got)
	}
}

func TestMouthInAPieceStartsWithTheShapeItIsIn(t *testing.T) {
	shapes := []mouthAt{{0, MouthClosed}, {1200, MouthOpen}, {3600, MouthRound}}
	got := mouthIn(shapes, 2400, 4800)
	want := []map[string]any{{"at_ms": 0, "shape": MouthOpen}, {"at_ms": 50, "shape": MouthRound}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

type soundTTS struct{ fakeTTS }

func (f *soundTTS) SpeakSounds(ctx context.Context, text, voice, lang string) ([]int16, []Sound, error) {
	pcm, err := f.Speak(ctx, text, voice, lang)
	return pcm, timed("m", 0.05, "u", 0.2), err
}

// Only a client that asks gets the mouth, since it isn't OpenAI's.
func TestSessionSendsTheMouthWhenAsked(t *testing.T) {
	for _, asked := range []bool{false, true} {
		rec := newRecorder()
		s := NewSession(Parts{Transcriber: &fakeSTT{text: "Hi"}, Responder: &fakeLLM{deltas: []string{"Moo."}}, Speaker: &soundTTS{}}, rec.send)
		if asked {
			s.Handle([]byte(`{"type":"session.update","session":{"mouth_shapes":true}}`))
		}
		speak(s, append(append(quiet(0.3), tone(0.6)...), quiet(1.1)...))
		rec.waitFor(t, "response.done")
		s.Close()
		mouth, has := rec.last("response.audio.delta")["mouth"].([]any)
		if has != asked {
			t.Fatalf("asked %v, mouth %v", asked, mouth)
		}
		if asked && (len(mouth) != 1 || mouth[0].(map[string]any)["shape"] != MouthRound) {
			t.Errorf("the last piece's mouth: %v", mouth)
		}
	}
}
