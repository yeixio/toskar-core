package notes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// words is a phrase whose words each take half a second.
func words(start float64, text string) Segment {
	s := Segment{Start: start, Text: text}
	for _, w := range strings.Fields(text) {
		s.Words = append(s.Words, Segment{Start: start, End: start + 0.5, Text: " " + w})
		start += 0.5
	}
	s.End = start
	return s
}

func TestSpeakSplitsAPhraseWhereSomebodyElseGoesOn(t *testing.T) {
	turns := []Turn{{0, 2, 1}, {2, 4.1, 2}, {6, 9, 1}}
	read := func(segments ...Segment) string {
		var out []string
		for _, p := range Group(Speak(segments, turns)) {
			out = append(out, defaultLabel(p.Speaker)[8:]+" "+p.Text)
		}
		return strings.Join(out, "|")
	}
	for name, c := range map[string]struct {
		said []Segment
		want string
	}{
		"split":            {[]Segment{words(0, "Shall we go now? No, we can't yet.")}, "1 Shall we go now?|2 No, we can't yet."},
		"a word over":      {[]Segment{words(0, "Shall we go over there? No, we can't.")}, "1 Shall we go over there?|2 No, we can't."},
		"without words":    {[]Segment{{Start: 0, End: 2, Text: "One."}, {Start: 2, End: 4, Text: "Two."}}, "1 One.|2 Two."},
		"between turns":    {[]Segment{{Start: 5.5, End: 5.9, Text: "Near."}}, "1 Near."},
		"same one goes on": {[]Segment{{Start: 2, End: 3, Text: "A."}, {Start: 3, End: 4, Text: "B."}}, "2 A. B."},
	} {
		if got := read(c.said...); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// A short answer is somebody's own.
	turns = []Turn{{0, 2, 1}, {2, 2.5, 2}, {2.5, 9, 1}}
	if got := read(words(0, "Is that all right? Yes. Then we'll do that.")); got != "1 Is that all right?|2 Yes.|1 Then we'll do that." {
		t.Errorf("short answer: %q", got)
	}
	// One voice has no name.
	turns = []Turn{{0, 9, 1}}
	if got := Speak([]Segment{words(0, "Just me.")}, turns); got[0].Speaker != 0 {
		t.Errorf("alone: %+v", got)
	}
}

// A name given later changes the speaker wherever the model wrote of them,
// and no other word.
func TestNamingASpeaker(t *testing.T) {
	for _, c := range []struct {
		had, now   []string
		text, want string
	}{
		{[]string{"", ""}, []string{"Anna", ""}, "Speaker 1 calls Speaker 2, not Speaker 10. Speaker 1's plan.", "Anna calls Speaker 2, not Speaker 10. Anna's plan."},
		{[]string{"", ""}, []string{"A", ""}, "A plan by Speaker 1.", "A plan by A."},
		{[]string{"Anna", "Bo"}, []string{"Bo", "Anna"}, "Anna asks Bo and Annabel.", "Bo asks Anna and Annabel."},
		{[]string{"Anna"}, []string{""}, "Anna goes", "Speaker 1 goes"},
		{[]string{"Anna", "Anna Lee"}, []string{"Bo", "Cy"}, "Anna Lee and Anna", "Cy and Bo"},
		{[]string{"안나"}, []string{"보"}, "안나가 간다", "보가 간다"},
	} {
		if got := withNames(withMarks(c.text, c.had, defaultLabel), c.now, defaultLabel); got != c.want {
			t.Errorf("%v to %v: %q, want %q", c.had, c.now, got, c.want)
		}
	}
}

// Who speaks is looked for once, the transcript and the summary say it, and
// a name the person gives changes in all of it.
func TestSpeakersFromRecordingToNames(t *testing.T) {
	s := newStore(t)
	kim := as("kim")
	record := func() string {
		t.Helper()
		n := must(s.Create(kim, "", ""))(t)
		if err := s.Record(kim, n.ID, "rec"); err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	id := record()
	looked, asked, fail := 0, "", true
	w := &Worker{Store: s,
		Speakers: func(context.Context, string) ([]Turn, error) {
			looked++
			return []Turn{{0, 2, 1}, {2, 9, 2}}, nil
		},
		Transcribe: func(_ context.Context, _, _ string, _ float64, withWords bool) (Part, error) {
			if fail {
				return Part{}, errors.New("no")
			}
			if !withWords {
				return Part{Segments: []Segment{{Start: 0, Text: "All of it."}}, Language: "en"}, nil
			}
			return Part{Segments: []Segment{words(0, "Who books the room? I will do that.")}, Language: "en"}, nil
		},
		Model: func(context.Context, string) (Model, error) {
			return Model{Window: 8192, Generate: func(_ context.Context, m []pluginapi.ChatMessage) (string, error) {
				asked = m[1].Content
				return `{"title":"Room","summary":"Speaker 1 asks.","key_points":["Speaker 2 helps"],"action_items":["Speaker 2: book the room"]}`, nil
			}}, nil
		}}
	if err := w.Run(kim, id); err == nil {
		t.Fatal("no error")
	}
	fail = false
	if err := errors.Join(s.Queue(kim, id), w.Run(kim, id)); err != nil {
		t.Fatal(err)
	}
	n := must(s.Get(kim, id))(t)
	if looked != 1 || len(n.Speakers) != 2 || len(n.Transcript) != 2 || n.Transcript[0].Speaker != 1 || n.Transcript[1].Speaker != 2 {
		t.Fatalf("looked %d times, made %+v", looked, n)
	}
	if !strings.Contains(asked, "Speaker 1: Who books the room?\nSpeaker 2: I will do that.") || !strings.Contains(asked, "begins with who says it") {
		t.Errorf("the model read:\n%s", asked)
	}
	ticked := []contracts.NoteActionItem{{Text: "Speaker 2: book the room", Done: true}}
	n = must(s.Update(kim, id, contracts.NotePatch{Speakers: &[]string{"", " Bo\nLee ", "too many"}, ActionItems: &ticked}))(t)
	if len(n.Speakers) != 2 || n.Speakers[1] != "Bo Lee" || n.Summary != "Speaker 1 asks." || n.KeyPoints[0] != "Bo Lee helps" || n.ActionItems[0] != (contracts.NoteActionItem{Text: "Bo Lee: book the room", Done: true}) {
		t.Fatalf("named %+v", n)
	}
	if found := must(s.List(kim, "bo lee"))(t); len(found) != 1 {
		t.Error("not found by a speaker's name")
	}
	if _, err := s.Update(kim, id, contracts.NotePatch{Speakers: &[]string{strings.Repeat("a", MaxNameRunes+1)}}); !errors.Is(err, ErrTooLong) {
		t.Errorf("a long name: %v", err)
	}
	if text, _ := ForChat(n, func(k string) string { return k }, defaultLabel); !strings.Contains(text, "Speaker 1: Who books the room?\n\nBo Lee: I will do that.") {
		t.Errorf("a chat reads %q", text)
	}

	// Without it, the note is written out as before.
	w.Speakers = func(context.Context, string) ([]Turn, error) { return nil, errors.New("not here") }
	id = record()
	if err := w.Run(kim, id); err != nil {
		t.Fatal(err)
	}
	if n = must(s.Get(kim, id))(t); n.Speakers != nil && len(n.Speakers) != 0 || n.Transcript[0].Speaker != 0 || strings.Contains(asked, "who says it") {
		raw, _ := json.Marshal(n)
		t.Fatalf("without speakers: %s", raw)
	}
}
