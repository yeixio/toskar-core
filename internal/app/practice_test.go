package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestPracticeRulesReachTheModel(t *testing.T) {
	for practice, want := range map[string]string{
		contracts.PracticeMedical: "a clinician decides",
		contracts.PracticeLegal:   "Never make up or complete a case",
	} {
		env := &chatExecEnv{profile: profiles.Profile{Practice: practice}}
		got := env.TurnInstructions(context.Background(), "What does the contract say?")
		if !strings.Contains(got, want) || !strings.Contains(got, "name the document it comes from") {
			t.Errorf("%s: %s", practice, got)
		}
	}
	plain := &chatExecEnv{}
	if got := plain.TurnInstructions(context.Background(), "hi"); strings.Contains(got, "name the document") {
		t.Errorf("an ordinary profile got the rules: %s", got)
	}
}

func TestStandingNoteIsUnderEveryAnswer(t *testing.T) {
	const medical = "Not a substitute for clinical judgment."
	plain := &turnTrace{lang: "en", runID: "r"}
	if got := plain.meta().Notice; got != "" {
		t.Errorf("an ordinary answer: %q", got)
	}
	tr := &turnTrace{lang: "en", practice: contracts.PracticeMedical}
	if got := tr.meta(); got == nil || got.Notice != medical {
		t.Fatalf("answer without sources: %+v", got)
	}
	tr.notMatched()
	if got := tr.meta().Notice; got != medical+" Nothing in this profile's Knowledge matched this message, so the answer isn't from it." {
		t.Errorf("nothing matched: %q", got)
	}
	tr.addSource(contracts.Citation{Kind: "web", Title: "x"})
	if got := tr.meta().Notice; got != medical {
		t.Errorf("with a source: %q", got)
	}
	tr.verified(1, 0, []string{"40 mg"})
	if got := tr.meta().Notice; !strings.HasPrefix(got, medical+" ") || !strings.Contains(got, "40 mg") {
		t.Errorf("with a finding: %q", got)
	}
	if !isStandingNote("en", medical) || isStandingNote("en", medical+" More.") || isStandingNote("en", "") {
		t.Error("which notices are only the standing note")
	}
}

func TestPracticeIsSavedAndChecked(t *testing.T) {
	a := newStubApp(t)
	ctx := context.Background()
	p := profiles.Profile{Name: "Contracts", OrchestratorID: "simple", Purpose: "custom", Practice: " Legal "}
	made, err := a.Profiles.Create(ctx, p)
	if err != nil || made.Practice != contracts.PracticeLegal {
		t.Fatalf("%+v %v", made, err)
	}
	made.Practice = "tax"
	if a.Profiles.Update(ctx, made) == nil {
		t.Error("an unknown practice was saved")
	}
	made.Practice = ""
	if err := a.Profiles.Update(ctx, made); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Profiles.Get(ctx, made.ID); got.Practice != "" {
		t.Errorf("practice stayed %q", got.Practice)
	}
}
