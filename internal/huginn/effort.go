package huginn

import (
	"context"
	"strings"

	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Effort is how much work a request should get (spec §15). Auto lets Huginn
// decide from the kind of request.
type Effort string

const (
	EffortAuto     Effort = "auto"
	EffortFast     Effort = "fast"
	EffortBalanced Effort = "balanced"
	EffortThorough Effort = "thorough"
	// EffortResearch is deep research (#1358): the request is split into
	// questions, each looked up on the web and in knowledge, reading
	// several pages, and the answer is a report with numbered sources.
	EffortResearch Effort = "research"
)

// Reasoning is how long a model that sets its own thinking's length should
// think for this effort: gpt-oss's low, medium, or high (#1140). Auto, not
// yet resolved to a level, leaves the model's own.
func (e Effort) Reasoning() string {
	switch e {
	case EffortFast:
		return "low"
	case EffortBalanced:
		return "medium"
	case EffortThorough, EffortResearch:
		return "high"
	}
	return ""
}

// ParseEffort reads an effort from a request, defaulting to Auto.
func ParseEffort(s string) Effort {
	switch Effort(strings.ToLower(strings.TrimSpace(s))) {
	case EffortFast:
		return EffortFast
	case EffortBalanced:
		return EffortBalanced
	case EffortThorough:
		return EffortThorough
	case EffortResearch:
		return EffortResearch
	default:
		return EffortAuto
	}
}

// Describe is the effort's label in the App language app, as the effort
// control shows it.
func (e Effort) Describe(app string) string {
	return locale.T(app, "chat:effort."+string(ParseEffort(string(e)))+".label", nil)
}

// Budget is what a turn may spend. Efforts map to budgets, never to call
// counts the user sees.
type Budget struct {
	// Effort is the level the budget is for, after Auto is resolved.
	Effort Effort
	// Plan lets a request with several parts be worked through in parts.
	Plan bool
	// Pages is how many web pages a look-up reads after searching; 0 uses
	// the search results alone.
	Pages int
	// Corrections is how many times an answer whose figures do not check
	// out is sent back to the model.
	Corrections int
	// MaxToolCalls caps the tool calls in one turn.
	MaxToolCalls int
	// Verify checks an answer's figures before it is shown.
	Verify bool
	// MaxWorkers caps a plan's parts; 0 leaves the plan as made.
	MaxWorkers int
	// Sequential works through a plan's parts one at a time, even ones
	// that could be looked up side by side.
	Sequential bool
	// Research always splits the request into questions and writes the
	// answer as a cited report (#1358).
	Research bool
}

// With applies a profile's orchestration controls (§40) on top of the
// budget its effort gives. Empty controls change nothing.
func (b Budget) With(o contracts.OrchestrationPolicy) Budget {
	switch o.Planning {
	case "on":
		b.Plan = true
	case "off":
		b.Plan = false
	}
	switch o.Verification {
	case "off":
		b.Verify, b.Corrections = false, 0
	case "check":
		b.Corrections = 0
	case "correct":
		b.Corrections = 1
	case "thorough":
		b.Corrections = 2
	}
	if o.MaxToolCalls > 0 {
		b.MaxToolCalls = o.MaxToolCalls
	}
	if o.MaxWorkers > 0 || !b.Research {
		b.MaxWorkers = o.MaxWorkers
	}
	b.Sequential = o.Parallel == "off"
	return b
}

var budgets = map[Effort]Budget{
	EffortFast:     {Effort: EffortFast, Plan: false, Pages: 0, Corrections: 0, MaxToolCalls: 3, Verify: true},
	EffortBalanced: {Effort: EffortBalanced, Plan: true, Pages: 1, Corrections: 1, MaxToolCalls: 10, Verify: true},
	EffortThorough: {Effort: EffortThorough, Plan: true, Pages: 2, Corrections: 2, MaxToolCalls: 16, Verify: true},
	EffortResearch: {Effort: EffortResearch, Plan: true, Pages: 3, Corrections: 1, MaxToolCalls: 40, Verify: true, MaxWorkers: researchQuestions, Research: true},
}

// researchQuestions is how many questions deep research splits a request
// into.
const researchQuestions = 6

// BudgetFor resolves an effort for a kind of request. Auto keeps a quick
// question fast, gives a request that needs a detailed answer the thorough
// budget, and balances everything else.
func BudgetFor(e Effort, k Kind) Budget {
	if e == EffortAuto || e == "" {
		switch k {
		case Chat:
			e = EffortFast
		case Research:
			e = EffortThorough
		default:
			e = EffortBalanced
		}
	}
	if b, ok := budgets[e]; ok {
		return b
	}
	return budgets[EffortBalanced]
}

type effortKey struct{}

// WithEffort carries the effort the user chose for a message.
func WithEffort(ctx context.Context, e Effort) context.Context {
	return context.WithValue(ctx, effortKey{}, e)
}

// EffortFrom returns the effort chosen for a message, or Auto.
func EffortFrom(ctx context.Context) Effort {
	if e, ok := ctx.Value(effortKey{}).(Effort); ok {
		return e
	}
	return EffortAuto
}

// ResearchSources is where deep research looks (#1583): the web, the
// connected knowledge, or both ("").
type ResearchSources string

const (
	ResearchBoth      ResearchSources = ""
	ResearchWeb       ResearchSources = "web"
	ResearchKnowledge ResearchSources = "knowledge"
)

// ParseResearchSources reads a request's research_sources; anything else
// is both.
func ParseResearchSources(s string) ResearchSources {
	switch ResearchSources(s) {
	case ResearchWeb, ResearchKnowledge:
		return ResearchSources(s)
	}
	return ResearchBoth
}

type researchSourcesKey struct{}

// WithResearchSources carries where the message's research looks.
func WithResearchSources(ctx context.Context, s ResearchSources) context.Context {
	return context.WithValue(ctx, researchSourcesKey{}, s)
}

// ResearchSourcesFrom is where the message's research looks: both unless
// it was chosen.
func ResearchSourcesFrom(ctx context.Context) ResearchSources {
	s, _ := ctx.Value(researchSourcesKey{}).(ResearchSources)
	return s
}

// ResearchPlan is the person's say over deep research's questions (#1583):
// First asks only for the plan, to edit before it starts; Questions is the
// plan as edited, used instead of asking the planner.
type ResearchPlan struct {
	First     bool
	Questions []string
}

// maxPlanQuestions and maxPlanQuestion cap a plan sent with a request.
const (
	maxPlanQuestions = 8
	maxPlanQuestion  = 300
)

// ParseResearchPlan reads a request's research_plan_first and
// research_plan, keeping at most eight non-empty questions, each cut to 300
// characters.
func ParseResearchPlan(first bool, questions []string) ResearchPlan {
	p := ResearchPlan{First: first}
	for _, q := range questions {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		if r := []rune(q); len(r) > maxPlanQuestion {
			q = string(r[:maxPlanQuestion])
		}
		p.Questions = append(p.Questions, q)
		if len(p.Questions) == maxPlanQuestions {
			break
		}
	}
	if len(p.Questions) > 0 {
		p.First = false
	}
	return p
}

type researchPlanKey struct{}

// WithResearchPlan carries the person's research plan.
func WithResearchPlan(ctx context.Context, p ResearchPlan) context.Context {
	return context.WithValue(ctx, researchPlanKey{}, p)
}

// ResearchPlanFrom is the person's research plan, empty when none was sent.
func ResearchPlanFrom(ctx context.Context) ResearchPlan {
	p, _ := ctx.Value(researchPlanKey{}).(ResearchPlan)
	return p
}
