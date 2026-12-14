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
