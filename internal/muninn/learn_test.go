package muninn

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLearnKeepsOnlyWhatThePersonSaid(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	said := []string{"I lead the Berlin sales team, and our fiscal year starts in April."}
	got, err := s.Learn(ctx, "", "c1", said, ParseProposals("Sure:\n```json\n"+`[
		{"action":"add","content":"The user leads the Berlin sales team.","category":"identity","because":"I lead the Berlin sales team"},
		{"action":"add","content":"The user's manager is called Petra.","because":"I lead the Berlin sales team"},
		{"action":"add","content":"The user's fiscal year starts in April.","because":"the assistant said so"}
	]`+"\n```"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Status != StatusKept || got[1].Status != StatusRejected || got[2].Status != StatusRejected {
		t.Fatalf("a planted fact and unbacked evidence are rejected: %+v", got)
	}
	all, _ := s.List(ctx)
	if len(all) != 1 || all[0].SourceType != SourceLearned {
		t.Fatalf("one learned memory: %+v", all)
	}
	if again, _ := s.Learn(ctx, "", "c1", said, []Proposal{{Action: "add", Content: "The user leads the Berlin sales team.", Because: "I lead the Berlin sales team"}}); again[0].Status != StatusRejected {
		t.Fatalf("a repeat isn't kept twice: %+v", again)
	}
	log, _ := s.Changes(ctx, 0, true)
	if len(log) != 4 {
		t.Fatalf("every proposal is logged: %d", len(log))
	}
}

func TestLearnRetiresWhatWentStaleAndUndoes(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	first, _ := s.Learn(ctx, "", "c1", []string{"We use Jira for tickets at work."}, []Proposal{{Action: "add", Content: "The user's team uses Jira for tickets.", Because: "We use Jira for tickets"}})
	if first[0].Status != StatusKept {
		t.Fatalf("%+v", first)
	}
	// A newer fact close to the old one replaces it.
	later, _ := s.Learn(ctx, "", "c2", []string{"We switched from Jira to Linear for tickets."}, []Proposal{{Action: "add", Content: "The user's team uses Linear for tickets.", Because: "We switched from Jira to Linear"}})
	if later[0].Status != StatusKept || later[0].Action != ActionEdit || later[0].Before == "" {
		t.Fatalf("the stale memory is edited, not duplicated: %+v", later)
	}
	all, _ := s.List(ctx)
	if len(all) != 1 || all[0].Content != "The user's team uses Linear for tickets." {
		t.Fatalf("%+v", all)
	}
	retire, _ := s.Learn(ctx, "", "c3", []string{"I don't do tickets anymore, forget the Linear thing."}, []Proposal{{Action: "retire", ID: all[0].ID, Because: "forget the Linear thing"}})
	if retire[0].Status != StatusKept {
		t.Fatalf("%+v", retire)
	}
	if all, _ := s.List(ctx); len(all) != 0 {
		t.Fatalf("retired: %+v", all)
	}
	if err := s.Undo(ctx, retire[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Undo(ctx, retire[0].ID); err == nil {
		t.Fatal("a change is undone once")
	}
	if all, _ := s.List(ctx); len(all) != 1 || all[0].Content != "The user's team uses Linear for tickets." {
		t.Fatalf("back: %+v", all)
	}
	// Back to before anything was learned.
	n, err := s.RestoreTo(ctx, first[0].CreatedAt.Add(-time.Second))
	if err != nil || n != 2 {
		t.Fatalf("restored %d %v", n, err)
	}
	if all, _ := s.List(ctx); len(all) != 0 {
		t.Fatalf("nothing learned remains: %+v", all)
	}
}

func TestLearnNeverChangesWhatThePersonSaved(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mine, _, _ := s.Add(ctx, "I work on the platform team.", "", SourceExplicit, "")
	said := []string{"I moved to the data team last week."}
	for _, p := range []Proposal{
		{Action: "edit", ID: mine.ID, Content: "The user works on the data team.", Because: "I moved to the data team"},
		{Action: "retire", ID: mine.ID, Because: "I moved to the data team"},
		{Action: "add", Content: "I work on the data team.", Because: "I moved to the data team"},
	} {
		got, _ := s.Learn(ctx, "", "c1", said, []Proposal{p})
		// It's only suggested (#1589).
		if got[0].Status != StatusSuggested || got[0].MemoryID != mine.ID || got[0].Before != mine.Content {
			t.Errorf("%s of an explicit memory: %+v", p.Action, got[0])
		}
	}
	if m, _ := s.Get(ctx, mine.ID); m.Content != "I work on the platform team." {
		t.Fatalf("explicit memory changed: %+v", m)
	}
	changes, _ := s.Changes(ctx, 10, false)
	var edit, retire Change
	for _, c := range changes {
		switch c.Action + ":" + c.After {
		case "edit:The user works on the data team.":
			edit = c
		case "retire:":
			retire = c
		}
	}
	if err := s.Dismiss(ctx, retire.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Dismiss(ctx, retire.ID); !errors.Is(err, ErrNotSuggested) {
		t.Errorf("dismissed twice: %v", err)
	}
	if _, err := s.Accept(ctx, edit.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Get(ctx, mine.ID); m.Content != "The user works on the data team." || m.SourceType != SourceExplicit {
		t.Fatalf("accepted edit: %+v", m)
	}
	if err := s.Undo(ctx, edit.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Get(ctx, mine.ID); m.Content != "I work on the platform team." {
		t.Fatalf("undone: %+v", m)
	}
	if got, _ := s.Learn(ctx, "", "c1", []string{"my api key is sk-abcdefghijk"}, []Proposal{{Action: "add", Content: "The user's api key is sk-abcdefghijk", Because: "my api key is sk-abcdefghijk"}}); got[0].Status != StatusRejected {
		t.Fatal("a secret is never learned")
	}
}

func TestMayTeach(t *testing.T) {
	for msg, want := range map[string]bool{"I lead the Berlin sales team": true, "What's the capital of France?": false, "Wir nutzen Linear seit Mai": true, "ok": false} {
		if MayTeach(msg) != want {
			t.Errorf("%q: %v", msg, !want)
		}
	}
}

func TestRecallCheckKeepsWhatPastQuestionsNeed(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	said := []string{"My team ships the billing service and the invoices app."}
	first, _ := s.Learn(ctx, "", "c1", said, []Proposal{{Action: "add", Content: "The user's team ships the billing service and the invoices app.", Because: "My team ships the billing service and the invoices app"}})
	if first[0].Status != StatusKept {
		t.Fatalf("kept: %+v", first)
	}
	past := []string{"Why did the invoices app fail last night?", "Draft release notes for billing"}
	// An edit that drops the invoices app would answer the first question worse.
	narrower, _ := s.LearnChecked(ctx, "", "c2", []string{"My team ships the billing service."}, past,
		[]Proposal{{Action: "edit", ID: first[0].MemoryID, Content: "The user's team ships the billing service.", Because: "My team ships the billing service"}})
	if narrower[0].Status != StatusRejected || narrower[0].Reason != "past questions would be answered worse" {
		t.Fatalf("an edit that forgets what past questions needed is left out: %+v", narrower)
	}
	// Saying what changed lets it go.
	moved, _ := s.LearnChecked(ctx, "", "c3", []string{"The invoices app moved to another team; my team ships the billing service."}, past,
		[]Proposal{{Action: "edit", ID: first[0].MemoryID, Content: "The user's team ships the billing service.", Because: "The invoices app moved to another team"}})
	if moved[0].Status != StatusKept {
		t.Fatalf("a change the person named is kept: %+v", moved)
	}
	// A new memory that answers no past question does no harm.
	added, _ := s.LearnChecked(ctx, "", "c4", []string{"I prefer short answers with bullet points."}, past,
		[]Proposal{{Action: "add", Content: "The user prefers short answers with bullet points.", Because: "I prefer short answers with bullet points"}})
	if added[0].Status != StatusKept {
		t.Fatalf("an unrelated add is kept: %+v", added)
	}
}

func TestRecallScoreCountsWhatTheTopMemoriesHold(t *testing.T) {
	q := []map[string]bool{stems("billing invoices outage")}
	one := []Memory{{Content: "billing"}, {Content: "invoices"}}
	if got := recallScore(q, one, nil); got < 0.66 || got > 0.67 {
		t.Fatalf("two of three words: %v", got)
	}
	if got := recallScore(q, one, stems("outage")); got != 1 {
		t.Fatalf("skipped words don't count: %v", got)
	}
}

func TestSuggestChangesNothing(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, _, err := s.Add(ctx, "The user's dog is called Max.", "", SourceManual, ""); err != nil {
		t.Fatal(err)
	}
	said := []string{"I lead the Berlin sales team, and my dog Max hates the vacuum."}
	got := s.Suggest(ctx, said, []Proposal{
		{Action: "add", Content: "The user leads the Berlin sales team.", Because: "I lead the Berlin sales team"},
		{Action: "add", Content: "The user's dog is called Max.", Because: "my dog Max"},
		{Action: "add", Content: "The user's manager is Petra.", Because: "I lead the Berlin sales team"},
		{Action: "retire", ID: "x", Because: "I lead the Berlin sales team"},
	})
	if len(got) != 1 || got[0].After != "The user leads the Berlin sales team." {
		t.Fatalf("only the new fact from their own words: %+v", got)
	}
	if all, _ := s.List(ctx); len(all) != 1 {
		t.Fatalf("nothing saved: %+v", all)
	}
	if log, _ := s.Changes(ctx, 0, true); len(log) != 0 {
		t.Fatalf("nothing logged: %+v", log)
	}
}
