package notes

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db.SQL)
}

func as(id string) context.Context {
	return auth.AsPerson(context.Background(), auth.Person{ID: id, Role: auth.RoleMember})
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestNotesAreEachPersonsOwn(t *testing.T) {
	s := newStore(t)
	kim, sam := as("kim"), as("sam")
	n := must(s.Create(kim, " Budget\n2027 ", "50% of it_all"))(t)
	if n.Title != "Budget 2027" || n.Status != "" || n.KeyPoints == nil || n.ActionItems == nil {
		t.Fatalf("made %+v", n)
	}
	must(s.Create(kim, "Other", ""))(t)
	for query, want := range map[string]int{"": 2, "BUDGET": 1, "50% it_all": 1, "5_%": 0, "budget other": 0} {
		if got := must(s.List(kim, query))(t); len(got) != want {
			t.Errorf("%q found %d, want %d", query, len(got), want)
		}
	}
	if got := must(s.List(sam, ""))(t); len(got) != 0 {
		t.Fatalf("sam sees %+v", got)
	}
	title := "Mine"
	_, getErr := s.Get(sam, n.ID)
	_, patchErr := s.Update(sam, n.ID, contracts.NotePatch{Title: &title})
	_, deleteErr := s.Delete(sam, n.ID)
	for _, err := range []error{getErr, patchErr, deleteErr, s.Queue(sam, n.ID), s.Record(sam, n.ID, "a")} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("sam got %v", err)
		}
	}
	must(s.Delete(kim, n.ID))(t)
	if _, err := s.Get(kim, n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("still there")
	}
}

const reply = "{\"title\":\"Launch plan\",\"summary\":\"They agreed to launch.\",\"key_points\":[\"- Launch in May\"],\"action_items\":[\"Kim: book the room\"]}"

// A recording is written out in parts and summarized. One that fails
// partway goes on from there when it's tried again.
func TestRecordingGoesOnWhereItStopped(t *testing.T) {
	s := newStore(t)
	kim := as("kim")
	n := must(s.Create(kim, "", "ask about May"))(t)
	if err := s.Record(kim, n.ID, "rec"); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(kim, n.ID, "rec2"); !errors.Is(err, ErrRecorded) {
		t.Fatalf("a second recording: %v", err)
	}
	if err := s.Queue(kim, n.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("queued twice: %v", err)
	}
	if _, err := s.Forget(kim, n.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("recording deleted while it's read: %v", err)
	}
	id, person, ok, err := s.Next(context.Background())
	if err != nil || !ok || id != n.ID || person != "kim" {
		t.Fatalf("next %q %q %v %v", id, person, ok, err)
	}
	var starts []float64
	fail, asked := true, ""
	w := &Worker{Store: s,
		Transcribe: func(_ context.Context, rec, language string, start float64, words bool) (Part, error) {
			starts = append(starts, start)
			if start == 0 {
				return Part{Segments: []Segment{{Start: 1, Text: "Let's launch."}}, Language: "en", Seconds: 900, Next: 600}, nil
			}
			if language != "en" || rec != "rec" {
				t.Errorf("second part of %q in %q", rec, language)
			}
			if fail {
				return Part{}, contracts.NewError("SPEECH_FAILED", map[string]any{"detail": "no"}, errors.New("no"))
			}
			return Part{Segments: []Segment{{Start: 601, Text: "In May."}}, Language: "en", Seconds: 900}, nil
		},
		Model: func(context.Context, string) (Model, error) {
			return Model{Window: 8192, Generate: func(_ context.Context, m []pluginapi.ChatMessage) (string, error) {
				asked = m[1].Content
				return reply, nil
			}}, nil
		}}
	if err := w.Run(kim, n.ID); err == nil {
		t.Fatal("no error")
	}
	n = must(s.Get(kim, n.ID))(t)
	if n.Status != contracts.NoteFailed || n.Error == nil || n.Error.Code != "SPEECH_FAILED" || len(n.Transcript) != 1 {
		t.Fatalf("failed as %+v", n)
	}
	fail = false
	if err := s.Queue(kim, n.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.Run(kim, n.ID); err != nil {
		t.Fatal(err)
	}
	n = must(s.Get(kim, n.ID))(t)
	if len(starts) != 3 || starts[2] != 600 {
		t.Fatalf("parts read from %v", starts)
	}
	if n.Status != "" || n.Error != nil || n.Title != "Launch plan" || len(n.Transcript) != 2 || n.KeyPoints[0] != "Launch in May" || n.Seconds != 900 {
		t.Fatalf("made %+v", n)
	}
	for _, want := range []string{"ask about May", "Let's launch.\nIn May.", "Write in English."} {
		if !strings.Contains(asked, want) {
			t.Errorf("the model wasn't given %q in:\n%s", want, asked)
		}
	}
	// Summarized again: the person's title and ticks stay, and the
	// recording isn't read again.
	title := "My title"
	must(s.Update(kim, n.ID, contracts.NotePatch{Title: &title, ActionItems: &[]contracts.NoteActionItem{{Text: "Kim: book the room", Done: true}}}))(t)
	if err := errors.Join(s.Queue(kim, n.ID), w.Run(kim, n.ID)); err != nil {
		t.Fatal(err)
	}
	n = must(s.Get(kim, n.ID))(t)
	if n.Title != "My title" || !n.ActionItems[0].Done || len(starts) != 3 {
		t.Fatalf("again %+v, parts %v", n, starts)
	}
	if rec, err := s.Forget(kim, n.ID); err != nil || rec != "rec" {
		t.Fatalf("forgot %q, %v", rec, err)
	}
}

func TestSilentAndEmptyNotes(t *testing.T) {
	s := newStore(t)
	kim := as("kim")
	n := must(s.Create(kim, "", " "))(t)
	if err := s.Queue(kim, n.ID); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty: %v", err)
	}
	if err := s.Record(kim, n.ID, "rec"); err != nil {
		t.Fatal(err)
	}
	w := &Worker{Store: s, Transcribe: func(context.Context, string, string, float64, bool) (Part, error) { return Part{Seconds: 5}, nil }}
	if err := w.Run(kim, n.ID); !errors.Is(err, ErrSilent) {
		t.Fatalf("silent: %v", err)
	}
	// A note deleted meanwhile isn't an error, and one interrupted by a
	// stop stays in line.
	m := must(s.Create(kim, "", "text"))(t)
	if err := s.Queue(kim, m.ID); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(kim)
	w.Model = func(context.Context, string) (Model, error) { stop(); return Model{}, context.Canceled }
	if err := w.Run(ctx, m.ID); err == nil {
		t.Fatal("no error")
	}
	if id, _, ok, _ := s.Next(kim); !ok || id != m.ID {
		t.Fatal("not in line any more")
	}
	must(s.Delete(kim, m.ID))(t)
	if err := w.Run(kim, m.ID); err != nil {
		t.Fatal(err)
	}
}

// A transcript longer than the model reads at once is read in parts that
// fit, all of it, and then made into one.
func TestLongNoteIsReadInParts(t *testing.T) {
	var n contracts.Note
	n.Text = "my own words"
	for i := range 400 {
		n.Transcript = append(n.Transcript, contracts.NoteParagraph{Text: strings.Repeat("word ", 60) + "mark" + string(rune('A'+i%26))})
	}
	calls, read, last := 0, 0, ""
	d, err := Summarize(context.Background(), Model{Window: 8192, Generate: func(_ context.Context, m []pluginapi.ChatMessage) (string, error) {
		calls++
		last = m[1].Content
		if len(last)/4 > 8192-ReplyTokens {
			t.Errorf("call %d is %d characters", calls, len(last))
		}
		if !strings.Contains(last, "my own words") {
			t.Error("the person's words were left out")
		}
		read += strings.Count(last, "mark")
		if calls == 1 {
			// Read again when it can't be used.
			return "Sure!", nil
		}
		return "```json\n" + reply + "\n```", nil
	}}, n, defaultLabel)
	if err != nil || d.Title != "Launch plan" || d.ActionItems[0].Text != "Kim: book the room" {
		t.Fatalf("%+v %v", d, err)
	}
	if calls < 5 || read < 400 || !strings.Contains(last, "Notes on each part") {
		t.Fatalf("%d calls read %d paragraphs, last:\n%s", calls, read, last)
	}
	_, err = Summarize(context.Background(), Model{Window: 8192, Generate: func(context.Context, []pluginapi.ChatMessage) (string, error) { return "no", nil }}, contracts.Note{Text: "x"}, defaultLabel)
	if code, _ := contracts.ErrorCode(err); code != "NOTE_NO_SUMMARY" {
		t.Fatalf("unreadable: %v", err)
	}
}

func TestSplitCutsALineThatIsTooLong(t *testing.T) {
	line := strings.Repeat("語", 5000)
	parts := split([]string{line}, 1000)
	if len(parts) < 5 || strings.ReplaceAll(strings.Join(parts, ""), "\n", "") != line {
		t.Fatalf("%d parts", len(parts))
	}
}

func TestGroup(t *testing.T) {
	got := Group([]Segment{{Start: 0, End: 2, Text: " Hello."}, {Start: 2, End: 4, Text: "How are you?"}, {Start: 10, End: 12, Text: "After a pause."}, {Start: 12, End: 13, Text: " "}})
	if len(got) != 2 || got[0].Text != "Hello. How are you?" || got[1].Start != 10 {
		t.Fatalf("%+v", got)
	}
	if got := Group([]Segment{{Start: 0, End: 2, Text: "こんにちは。"}, {Start: 2, End: 4, Text: "元気？"}}); got[0].Text != "こんにちは。元気？" {
		t.Fatalf("%+v", got)
	}
	var long []Segment
	for i := range 40 {
		long = append(long, Segment{Start: float64(i), End: float64(i + 1), Text: "This is a sentence of some length."})
	}
	if got := Group(long); len(got) < 3 {
		t.Fatalf("%d paragraphs", len(got))
	}
}

func TestForChat(t *testing.T) {
	label := func(key string) string { return key }
	n := contracts.Note{Title: "T", Summary: "S", ActionItems: []contracts.NoteActionItem{{Text: "do", Done: true}}, Transcript: []contracts.NoteParagraph{{Text: "said"}}}
	if m, file := ForChat(n, label, defaultLabel); m != "# T\n\n**summary**\n\nS\n\n**actionItems**\n\n- [x] do\n\n**transcript**\n\nsaid" || file != "" {
		t.Fatalf("%q %q", m, file)
	}
	n.Transcript[0].Text = strings.Repeat("a", 7000)
	if m, file := ForChat(n, label, defaultLabel); strings.Contains(m, "transcript") || len(file) != 7000 {
		t.Fatalf("%q, a file of %d", m, len(file))
	}
	if m, _ := ForChat(contracts.Note{Title: "T"}, label, defaultLabel); m != "" {
		t.Fatalf("empty: %q", m)
	}
}
