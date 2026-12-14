package simple

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Deep research (#1358) plans questions even for a request with no
// obvious parts, under the Single strategy too.
func TestResearchAlwaysPlansQuestions(t *testing.T) {
	env := &teamEnv{plan: `{"parts": ["What is the history of cold brew?", "How is cold brew made?"], "parallel": true}`}
	ctx := huginn.WithEffort(context.Background(), huginn.EffortResearch)
	events, err := New().Run(ctx, contracts.Task{Prompt: "cold brew"}, contracts.AIProfile{
		Name: "Research", OrchestratorID: "simple",
		Roles:         []contracts.ModelRole{{Role: profiles.RolePrimary, ModelID: "m"}},
		Orchestration: contracts.OrchestrationPolicy{Strategy: profiles.StrategySingle},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	if got := strings.Join(env.calls, ","); got != "assistant,assistant,assistant,assistant" {
		t.Fatalf("calls = %s, want the planner, two questions, and the report", got)
	}
	if first := env.prompts[profiles.RolePrimary][0]; !strings.Contains(first, "questions a researcher would answer") {
		t.Fatalf("planner was asked %q", first)
	}
}

func TestResearchBudget(t *testing.T) {
	b := huginn.BudgetFor(huginn.EffortResearch, huginn.Chat).With(contracts.OrchestrationPolicy{})
	if !b.Research || !b.Plan || b.Pages < 3 || b.MaxWorkers != 6 {
		t.Fatalf("research budget %+v", b)
	}
	if huginn.ParseEffort("Research") != huginn.EffortResearch || huginn.EffortResearch.Reasoning() != "high" {
		t.Fatal("research effort not parsed")
	}
}

// Where research looks is the person's choice (#1583): knowledge only says
// so, and the web only leaves the connected knowledge out.
func TestResearchSources(t *testing.T) {
	if huginn.ParseResearchSources("web") != huginn.ResearchWeb || huginn.ParseResearchSources("knowledge") != huginn.ResearchKnowledge || huginn.ParseResearchSources("both") != huginn.ResearchBoth {
		t.Fatal("research sources not parsed")
	}
	if got := researchInstructions(huginn.ResearchKnowledge, true); !strings.Contains(got, "only their own files and knowledge") {
		t.Errorf("knowledge only: %q", got)
	}
	if got := researchInstructions(huginn.ResearchBoth, false); !strings.Contains(got, "Web search is off") {
		t.Errorf("no web on the profile: %q", got)
	}
	if got := researchInstructions(huginn.ResearchWeb, true); got != researchGuidance {
		t.Errorf("web: %q", got)
	}

}

// The plan can be edited before research starts (#1583): asking for the plan
// first answers with the planner's questions only, and a plan sent back is
// researched as it is, without the planner.
func TestResearchPlanFirst(t *testing.T) {
	profile := contracts.AIProfile{
		Name: "Research", OrchestratorID: "simple",
		Roles:         []contracts.ModelRole{{Role: profiles.RolePrimary, ModelID: "m"}},
		Orchestration: contracts.OrchestrationPolicy{Strategy: profiles.StrategySingle},
	}
	run := func(plan huginn.ResearchPlan) (*teamEnv, string) {
		env := &teamEnv{plan: `{"parts": ["What is the history of cold brew?", "How is cold brew made?"], "parallel": true}`}
		ctx := huginn.WithResearchPlan(huginn.WithEffort(context.Background(), huginn.EffortResearch), plan)
		events, err := New().Run(ctx, contracts.Task{Prompt: "cold brew"}, profile, env)
		if err != nil {
			t.Fatal(err)
		}
		var answer string
		for e := range events {
			if e.Type == "agent.completed" {
				answer = e.Content
			}
		}
		return env, answer
	}

	env, answer := run(huginn.ParseResearchPlan(true, nil))
	if got := strings.Join(env.calls, ","); got != "assistant" {
		t.Fatalf("plan first: calls = %s, want the planner only", got)
	}
	if want := "```research-plan\nWhat is the history of cold brew?\nHow is cold brew made?\n```"; answer != want {
		t.Fatalf("plan first answered %q", answer)
	}

	env, _ = run(huginn.ParseResearchPlan(true, []string{"  Where did cold brew start? ", "", "Is cold brew less acidic?"}))
	if got := strings.Join(env.calls, ","); got != "assistant,assistant,assistant" {
		t.Fatalf("own plan: calls = %s, want two questions and the report", got)
	}
	if first := env.prompts[profiles.RolePrimary][0]; strings.Contains(first, "questions a researcher would answer") || !strings.Contains(first, "Where did cold brew start?") {
		t.Fatalf("own plan: first call was %q", first)
	}
}

func TestParseResearchPlan(t *testing.T) {
	long := strings.Repeat("a", 400)
	qs := []string{long}
	for range 10 {
		qs = append(qs, "q")
	}
	p := huginn.ParseResearchPlan(true, qs)
	if p.First || len(p.Questions) != 8 || len([]rune(p.Questions[0])) != 300 {
		t.Fatalf("parsed %+v", p)
	}
}
