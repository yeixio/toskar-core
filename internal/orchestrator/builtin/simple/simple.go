package simple

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/internal/contextusage"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/structured"
	"github.com/yeixio/toskar-core/internal/swarm"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/internal/untrusted"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

const id = "simple"

// maxToolCalls is the Balanced budget's cap; huginn.Budget sets each turn's.
const maxToolCalls = 10

// EventEffort reports the effort a turn ran at, after Auto is resolved.
const EventEffort = "chat.effort"

// groundingGuidance is in every answer's instructions: models state made-up
// specifics as confidently as real ones, such as restaurants in the
// person's town that don't exist (#1381).
const groundingGuidance = "Do not make up specific facts: the names, addresses, phone numbers, opening hours, or prices of real businesses and places, quotes, statistics, dates, or citations. " +
	"State them only from the reference material, tool results, or the conversation, or when you are sure of them. If you don't have them, say you don't know, or use a search tool when one is offered, rather than guess."

// lookedAgainGuidance is for the answer written again after Toskar looked
// up a question the model didn't know: say so in a few words, then the top
// findings, as Mike asked: "I'm not sure, let me look that up", search,
// read the top pages, and sum them up.
const lookedAgainGuidance = "You didn't know this, so Toskar looked it up for you. Start with a few words saying you looked it up, in the language of your answer, then give the top findings from the pages read, briefly, with the most relevant link."

// lookedAgainSpoken is for a spoken answer, which voice mode has already
// said it's looking up (#1487).
const lookedAgainSpoken = "You didn't know this, so Toskar looked it up. Give the top findings from the pages read, briefly."

// lookedAgain is lookupGuidance for that answer, which may say it looked
// the question up.
var lookedAgain = strings.Replace(lookupGuidance, "Do not mention the search, the results, or reference material. ", "Do not mention the results or reference material. ", 1) + "\n" + lookedAgainGuidance

// lookedAgainForVoice is lookedAgain for a spoken answer.
var lookedAgainForVoice = lookupGuidance + "\n" + lookedAgainSpoken

// stoppedNotes is the partial answer kept when a plan is stopped.
func stoppedNotes(notes string) string {
	body := strings.TrimSpace(strings.TrimPrefix(notes, "Notes from each part of the request:"))
	return "_Stopped before the answer was written. Here is what was found so far._\n\n" + body
}

// Orchestrator runs single-model chat with optional tools.
type Orchestrator struct{}

func New() *Orchestrator { return &Orchestrator{} }

func (o *Orchestrator) ID() string          { return id }
func (o *Orchestrator) DisplayName() string { return "Simple" }

func (o *Orchestrator) Capabilities() pluginapi.OrchestratorCapabilities {
	return pluginapi.OrchestratorCapabilities{
		SupportsTools: true,
		SupportsTeam:  false,
		Roles:         []string{"assistant", "worker"},
	}
}

func (o *Orchestrator) ValidateProfile(ctx context.Context, profile contracts.AIProfile) error {
	if len(profile.Roles) == 0 {
		return fmt.Errorf("simple orchestrator requires at least one role")
	}
	hasModel := false
	for _, r := range profile.Roles {
		if r.ModelID != "" {
			hasModel = true
			break
		}
	}
	if !hasModel {
		return fmt.Errorf("simple orchestrator requires a model assignment")
	}
	return nil
}

func (o *Orchestrator) Run(
	ctx context.Context,
	task contracts.Task,
	profile contracts.AIProfile,
	env pluginapi.ExecutionEnvironment,
) (<-chan pluginapi.OrchestrationEvent, error) {
	role := PickRole(profile.Roles)
	ch := make(chan pluginapi.OrchestrationEvent, 8)
	go func() {
		defer close(ch)
		ch <- pluginapi.OrchestrationEvent{Type: "agent.started", Role: role}
		ctx = withLookups(ctx)

		instructions := "Format answers in Markdown with short paragraphs and lists. Do not wrap the whole answer in a code fence. " +
			"When you ask which of a few options the user means, put each option on its own line in a ```choices block after the question; the chat shows them as buttons. " +
			"When the user asks you to report a problem with Toskar, draft it in a ```report block: a first line saying what went wrong, then what they were doing, the error shown, and the model, from this conversation. The chat shows it as a card they review and send; say that, and never say it was sent. " +
			"Link only to addresses from the reference material, tool results, or the conversation; otherwise name the site instead of guessing a page's address, since remembered addresses are often wrong.\n" +
			groundingGuidance
		if client := runlog.OriginFrom(ctx).Client; turnopts.SpokenFrom(ctx) || client == "watch" || client == "car" {
			// A spoken answer is heard, and its own style says how (#795),
			// as does one on a watch or read aloud in a car: Markdown's
			// paragraphs and lists there were cut to the first one. It is
			// still true (#1381).
			instructions = groundingGuidance
		}
		reference := referenceMaterial(ctx, env, task.Prompt)
		// The effort the user chose, or Auto's pick for this kind of request,
		// sets how much planning, reading, and checking the turn gets (§15).
		plan, hasParts := huginn.MakePlan(task.Prompt)
		// A swarm agent's message is already one part of a split: it names
		// the whole request and the other agents' parts, which aren't its
		// own to work through (#1182).
		_, isAgent := swarm.AgentFrom(ctx)
		if isAgent {
			plan, hasParts = huginn.Plan{}, false
		}
		kind := huginn.Classify(task.Prompt)
		if (hasParts || reference != "") && kind == huginn.Chat {
			// A request with several parts, or one answered from the user's
			// files or knowledge, is not a quick question.
			kind = huginn.Research
		}
		// The profile's own controls apply on top of the effort's budget (§40).
		budget := huginn.BudgetFor(huginn.EffortFrom(ctx), kind).With(profile.Orchestration)
		// An answer that must be JSON (§27) is one constrained reply: no
		// plan, tool calls, file, or figure check, which would each need
		// output of another shape. A web look-up still runs first.
		jsonOnly := len(structured.SchemaFrom(ctx)) > 0
		// The profile's strategy (§20). A quick question is answered
		// directly whatever the strategy: escalate only when it helps (§6).
		strat := strategyOf(profile)
		escalate := kind != huginn.Chat && !jsonOnly
		switch {
		case strat.single:
			budget.Plan = false
		case strat.planned:
			budget.Plan = true
		case strat.team && escalate:
			budget.Plan, budget.Verify = true, true
			budget.Corrections = max(budget.Corrections, 1)
		}
		// Deep research (#1358) always asks the planner for the questions to
		// look up, whatever the request looks like or the strategy says.
		if budget.Research && !jsonOnly && !isAgent {
			strat.alwaysPlan, escalate, budget.Plan = true, true, true
			hasParts = false
		}
		// Where it looks, as chosen (#1583): the web only leaves the
		// connected knowledge out, and knowledge only the web.
		sources := huginn.ResearchSourcesFrom(ctx)
		if budget.Research {
			switch sources {
			case huginn.ResearchWeb:
				reference = ""
			case huginn.ResearchKnowledge:
				profile = withoutWeb(profile)
			}
		}
		// A message with pictures is answered by the model that sees them,
		// in one reply: plan steps and checks would read only text (#191).
		var images []string
		if ti, ok := env.(pluginapi.TurnImages); ok {
			images = ti.TurnImages()
		}
		if jsonOnly || len(images) > 0 {
			budget.Plan, budget.Verify = false, false
		}
		env.Emit(EventEffort, map[string]any{"effort": string(budget.Effort), "chosen": string(huginn.EffortFrom(ctx))})
		// Offer only the tools this request needs (spec §16). The profile
		// still decides what is allowed; this decides what is shown.
		offered := huginn.ToolsFor(kind, task.Prompt, enabledIDs(profile))
		// Work asked for in the terminal goes on until it's done or stuck,
		// with what it may turn out to need (#1017).
		isTask := !jsonOnly && len(images) == 0 && huginn.IsTask(kind, task.Prompt, runlog.OriginFrom(ctx).Client, turnopts.ProjectFrom(ctx))
		// A task swarm's agent does its part as a task in its folder,
		// whatever its first message looks like (#1135).
		if ref, ok := swarm.AgentFrom(ctx); ok && ref.Task && turnopts.ProjectFrom(ctx) != "" && !jsonOnly {
			isTask = true
		}
		if isTask {
			budget = budget.TaskBudget(profile.Orchestration.MaxToolCalls)
			ctx = turnopts.WithLongCommands(ctx)
			offered = huginn.TaskTools(kind, task.Prompt, enabledIDs(profile))
		}
		// The services they usually use for a request like this (#192).
		offered, usual := huginn.WithUsualTools(ctx, task.Prompt, offered, enabledIDs(profile))
		if len(usual) > 0 {
			instructions += "\nFor requests like this one, the user usually uses " + strings.Join(usual, ", then ") + ". When a tool is needed, start with its tools, unless the user names another."
		}
		// The app's own tools for this turn are offered whatever the message
		// says: it sent them for this request (#1593).
		for _, id := range clienttools.From(ctx).IDs() {
			if slices.Contains(enabledIDs(profile), id) && !slices.Contains(offered, id) {
				offered = append(offered, id)
			}
		}
		// An attached audio file is transcribed, and an attached image can
		// be edited, when the profile allows it, whatever the message says
		// ("summarize this", "make it brighter").
		for _, id := range []string{"speech.transcribe", "image.edit"} {
			if strings.Contains(reference, "call "+id) && slices.Contains(enabledIDs(profile), id) && !slices.Contains(offered, id) {
				offered = append(offered, id)
			}
		}
		// The profile before tools are narrowed to this request, for a
		// look-up when the answer turns out to send the person off to search.
		webProfile := profile
		profile = offerOnly(profile, offered)
		// A question the person's own files or knowledge answer stays on
		// this computer: no web search first, no search tool, and no
		// look-up after (#1268). People connect private notes expecting
		// that, and a search would send names from them out.
		if answeredLocally(task.Prompt, reference) {
			profile, webProfile = withoutWeb(profile), withoutWeb(webProfile)
		}
		// A request with several parts is worked through part by part;
		// otherwise a current question is looked up first.
		planned := false
		// lookedUp records that the web was read for this turn, and
		// webFound is what the look-up before the answer found.
		lookedUp := false
		webFound := ""
		// A swarm (#1135): agents in chats of their own do the work at once,
		// and this turn merges it. A task's agents work in its folder, and
		// what they changed is merged and applied to it.
		swarmed := false
		// swarmFooter is what Toskar did with a task swarm's change, under
		// the answer.
		swarmFooter := ""
		// A task asks for a swarm as a question does ("fix the tests, use a
		// swarm"), so the swarm's own wording doesn't make a task a question.
		swarmEscalate := escalate || isTask
		if mode, named := swarmAsked(ctx, profile, task.Prompt, swarmEscalate); mode != "" {
			runner, ok := env.(swarm.Runner)
			folder := ""
			if isTask {
				folder = turnopts.ProjectFrom(ctx)
			}
			switch {
			case isTask && folder == "":
				env.Emit(swarm.EventNote, map[string]any{"reason": swarm.NoFolder, "note": swarm.Reason(swarm.NoFolder)})
			case ok && !jsonOnly && len(images) == 0:
				turn := runSwarm(ctx, env, runner, ch, profile, role, mode, task.Prompt, instructions, folder, named)
				if turn.id != "" {
					defer func() {
						status := swarm.StatusDone
						switch {
						case ctx.Err() != nil:
							status = swarm.StatusStopped
						case !turn.ran && !turn.single:
							status = swarm.StatusFailed
						}
						runner.FinishSwarm(context.WithoutCancel(ctx), turn.id, status, turn.winner)
					}()
				}
				if ctx.Err() != nil {
					// Stopped while the agents worked: their chats keep what
					// they wrote.
					ch <- pluginapi.OrchestrationEvent{Type: "agent.error", Role: role, Error: ctx.Err().Error(), Done: true}
					return
				}
				if turn.answer != "" {
					nodeID, _ := env.NodeForRole(role)
					streamText(ch, role, nodeID, turn.answer, nil, contextusage.Usage{})
					return
				}
				if turn.task != nil && turn.ran {
					// The agents did the work: this turn reports it, and
					// runs nothing itself.
					reference = joinReference(reference, turn.reference)
					instructions += "\n" + swarmTaskGuidance
					swarmFooter = turn.footer
					swarmed, planned, isTask, lookedUp = true, true, false, true
					budget.Plan = false
					profile = offerOnly(profile, nil)
				} else if turn.reference != "" {
					reference = joinReference(reference, turn.reference)
					instructions += "\n" + swarmGuidance
					// The agents planned and looked things up; the answer is
					// written from what they found.
					swarmed, planned = true, true
					budget.Plan = false
					if webAllowed(profile) {
						profile = withoutWeb(profile)
						lookedUp = true
					}
				}
			}
		}
		// Planning set to Always, and the Team strategy, ask the planner to
		// split a request that has no obvious parts (§12). Team keeps a plan
		// of one part, so a worker drafts and the answer is written from it.
		if !hasParts && budget.Plan && strat.alwaysPlan && escalate && !isAgent {
			limit := budget.MaxWorkers
			if limit == 0 {
				limit = defaultTeamParts
			}
			ask := task.Prompt
			if budget.Research {
				ask = researchPlanPrompt(task.Prompt)
			}
			// The person's own plan, as edited (#1583), replaces the planner's.
			mine := huginn.ResearchPlanFrom(ctx)
			if budget.Research && len(mine.Questions) > 0 {
				plan, hasParts = huginn.Plan{Steps: mine.Questions, Parallel: true, NeedsWeb: sources != huginn.ResearchKnowledge, Cite: true}, true
			} else if p, ok := askPlanner(ctx, env, ch, plannerRole(profile, role), ask, limit); ok && (len(p.Steps) > 1 || strat.team || budget.Research) {
				if budget.Research {
					p.NeedsWeb, p.Cite = sources != huginn.ResearchKnowledge, true
					// Plan first: the questions go back to edit, and the
					// research starts when the person sends them.
					if mine.First {
						streamText(ch, role, "", researchPlanMessage(p.Steps), nil, contextusage.Usage{})
						return
					}
				}
				plan, hasParts = p, true
			}
		}
		if hasParts && budget.Plan {
			if budget.Sequential {
				plan.Parallel = false
			}
			if budget.MaxWorkers > 0 && len(plan.Steps) > budget.MaxWorkers {
				plan.Steps = plan.Steps[:budget.MaxWorkers]
			}
			notes := runPlan(ctx, env, ch, profile, role, plan, task.Prompt, reference, budget.Pages)
			if ctx.Err() != nil {
				// Stopped while working through the parts: keep what is done (§67).
				if notes != "" {
					ch <- pluginapi.OrchestrationEvent{Type: "agent.message", Role: role, Content: stoppedNotes(notes)}
				}
				ch <- pluginapi.OrchestrationEvent{Type: "agent.error", Role: role, Error: ctx.Err().Error(), Done: true}
				return
			}
			if notes != "" {
				reference = joinReference(reference, notes)
				switch {
				case budget.Research:
					instructions += "\n" + researchInstructions(sources, webAllowed(profile))
				default:
					instructions += "\n" + planGuidance
				}
				if plan.NeedsWeb && webAllowed(profile) {
					profile = withoutWeb(profile)
					lookedUp = true
				}
				planned = true
			}
		}
		// A picture or clip to make isn't looked up on the web first.
		_, wantsMedia := askedForMedia(task.Prompt, reference)
		if !planned && !wantsMedia && len(images) == 0 {
			// A message about a connected service is answered from that
			// service, not the web.
			if found, ok := serviceFirst(ctx, env, profile); ok {
				reference = joinReference(reference, found)
				instructions += "\n" + serviceGuidance
				profile = withoutFetched(profile)
			} else if found, ok := lookUpFirst(ctx, env, profile, role, task.Prompt, budget.Pages); ok {
				webFound = found
				reference = joinReference(reference, found)
				instructions += "\n" + lookupGuidance
				profile = withoutWeb(profile)
				lookedUp = true
			}
		}
		// A question about real places that nothing was looked up for is
		// where small models make up names and addresses (#1381).
		if !lookedUp && !planned && !wantsMedia && tools.MessageAsksForPlaces(task.Prompt) {
			instructions += "\n" + placesGuidance
		}
		// Looked up first and found the internet out of reach: say so, rather
		// than answer from memory as if it had been looked up (#965). A task
		// goes on without it.
		if !isTask && lookupsFrom(ctx).cutOff() {
			reply, m := answerOffline(ctx, env, role, task.Prompt)
			nodeID, _ := env.NodeForRole(role)
			streamText(ch, role, nodeID, reply, m, contextusage.Usage{})
			return
		}
		if climateQuestion(task.Prompt) {
			instructions += "\n" + climateGuidance
		}
		// Deliberate compares drafts by their final answers (#459); small talk
		// isn't deliberated, and neither is an answer that must be JSON, one
		// about pictures, or a Team profile's, which has its own reviewer.
		deliberate := deliberating(profile) && !jsonOnly && len(images) == 0 && !strat.team && !swarmed && !huginn.SmallTalk(task.Prompt)
		if deliberate {
			instructions += "\n" + draftGuidance
		}
		reference = transcribeFirst(ctx, env, profile, reference)
		// evidence is what the answer may draw figures from, for the check.
		evidence := reference
		if isTask {
			instructions += "\n" + taskGuidance(ctx)
		}
		toolPrompt := tools.PromptFor(profile)
		if jsonOnly || profile.ModelCallsNoTools {
			toolPrompt = ""
		}
		sys := instructions
		if toolPrompt != "" {
			sys += "\n" + toolPrompt
		}
		// plainSys is the same prompt without tools, for a retry when the
		// model describes tools instead of answering. The context gauge counts
		// it as instructions, so turn guidance (personalization, memories, the
		// guide) is counted too (#230).
		plainSys := instructions
		if extra := turnGuidance(ctx, env, task.Prompt); extra != "" {
			sys = extra + "\n\n" + sys
			plainSys = extra + "\n\n" + plainSys
		}
		// count is the answering model's tokenizer, or an estimate (§66).
		count := tokenCounter(ctx, env, role)
		userMsg := withTimeNote(ctx, env, withReference(task.Prompt, reference))
		messages := []pluginapi.ChatMessage{{Role: "system", Content: sys}}
		prior := priorMessages(ctx, env, count, userMsg, sys, profile.Orchestration.ContextShare)
		messages = append(messages, prior...)
		messages = append(messages, pluginapi.ChatMessage{Role: "user", Content: userMsg, Images: images})

		var metrics *pluginapi.GenerationMetrics
		var usage contextusage.Usage
		// A model that cannot call tools gets the look-ups above as
		// reference, and no tool loop.
		toolsOn := len(tools.Enabled(profile, nil)) > 0 && !profile.ModelCallsNoTools
		nodeID, _ := env.NodeForRole(role)
		// The calls that write the answer take the caller's temperature
		// and token cap, when it sent them (#70), and think as long as the
		// turn's effort: a quick question briefly, a thorough one at length
		// (#1140).
		answerCtx := ctx
		o := pluginapi.AnswerOptionsFrom(ctx)
		if o == (pluginapi.GenerateOptions{}) {
			o = pluginapi.GenerateOptionsFrom(ctx)
		}
		if o.ReasoningEffort == "" {
			o.ReasoningEffort = budget.Effort.Reasoning()
		}
		if o != pluginapi.GenerateOptionsFrom(ctx) {
			answerCtx = pluginapi.WithGenerateOptions(ctx, o)
		}

		if jsonOnly {
			content, m, err := generate(answerCtx, env, role, messages, true)
			if err != nil {
				ch <- pluginapi.OrchestrationEvent{Type: "agent.error", Role: role, Error: err.Error(), Done: true}
				return
			}
			promptTokens := 0
			if m != nil {
				promptTokens = m.PromptTokens
			}
			streamText(ch, role, nodeID, content, m, contextusage.Measure(count, plainSys, toolPrompt, messages, promptTokens))
			return
		}
		// A picture or clip the message asks for is made by Toskar, so a
		// model that doesn't pick the tool still makes it.
		if !jsonOnly {
			if reply, m, made := makeMediaFirst(ctx, env, webProfile, role, messages, task.Prompt, reference); made {
				promptTokens := 0
				if m != nil {
					promptTokens = m.PromptTokens
				}
				streamText(ch, role, nodeID, reply, m, contextusage.Measure(count, plainSys, toolPrompt, messages, promptTokens))
				return
			}
		}
		// A task, a swarm's report and a swarm agent's part change files in
		// the folder with the task's tools: a file they name is the work, not
		// an attachment (#1135).
		if !isTask && !swarmed && !isAgent {
			if reply, m, made := makeFileFirst(ctx, env, profile, role, messages, task.Prompt); made {
				promptTokens := 0
				if m != nil {
					promptTokens = m.PromptTokens
				}
				streamText(ch, role, nodeID, reply, m, contextusage.Measure(count, plainSys, toolPrompt, messages, promptTokens))
				return
			}
		}
		calls := 0
		tracker := taskTracker{start: len(messages)}
		if isTask {
			tracker.check = newTaskCheck(ctx)
		}
		malformed := 0
		// changed records that a tool that changes things ran.
		changed := false
		retriedPlain := false
		// retriedEmpty records that a reply with only a call that couldn't
		// run was asked for again in plain text.
		retriedEmpty := false
		retriedLookup := false
		// retriedRecall records that a personal question's answer was asked
		// for again from the chat.
		retriedRecall := false
		retriedFile := false
		triedMedia := false
		// retriedHandover records that an answer handing over a destructive
		// command was asked for again; declined, that the person said no to
		// a tool (#557).
		retriedHandover := false
		declined := false
		// limited records that a question reached its tool calls and was
		// asked to answer from what they found (#1101).
		limited := false
		// live shows the answer as it's written, when nothing that runs after
		// the model makes showing it early wrong (#1006).
		var live *liveAnswer
		if turnopts.LiveFrom(ctx) && !deliberate && !strat.team && mayShowEarly(ctx, env) {
			live = &liveAnswer{ch: ch, role: role, nodeID: nodeID}
		}

		for {
			// Every way around this loop is a new attempt at the answer.
			live.takeBack()
			content, thinking, m, err := generateStep(answerCtx, env, role, messages, true, live.feed)
			if err != nil {
				if content != "" && !live.settle(tools.VisibleText(content)) {
					ch <- pluginapi.OrchestrationEvent{Type: "agent.message", Role: role, NodeID: nodeID, Content: content}
				}
				ch <- pluginapi.OrchestrationEvent{Type: "agent.error", Role: role, Error: err.Error(), Done: true}
				return
			}
			if m != nil {
				metrics = m
			}
			promptTokens := 0
			if m != nil {
				promptTokens = m.PromptTokens
			}
			usage = contextusage.Measure(count, plainSys, toolPrompt, messages, promptTokens)

			parsed := tools.ParseModelOutput(content)
			if parsed.Sanitized {
				env.Emit(events.ToolParsed, map[string]any{"sanitized": true})
			}
			if parsed.Call == nil && toolsOn {
				// Small models sometimes write the call out instead of
				// sending it; take it when it names an offered tool.
				if call, ok := looseToolCall(parsed.Text, profile); ok {
					parsed.Call, parsed.Text = call, ""
				} else if call, ok := repairedCall(content, profile); ok {
					// The call numbered, not named, and only one offered
					// tool fits it (#1213).
					parsed.Call, parsed.Text, parsed.Malformed = call, "", false
				}
			}
			if parsed.Call != nil {
				parsed.Call.ID = tools.Canonical(parsed.Call.ID)
			}
			// Asked to answer from what it found, it still didn't.
			if limited && (parsed.Call != nil || strings.TrimSpace(parsed.Text) == "") {
				live.finish(ch, role, nodeID, "I stopped after "+fmt.Sprint(budget.MaxToolCalls)+" tool calls so this request would not loop.", metrics, usage)
				return
			}
			// Told to stop and sum up, it called a tool anyway: say what ran.
			if tracker.stopped != "" && (parsed.Call != nil || strings.TrimSpace(parsed.Text) == "") {
				live.finish(ch, role, nodeID, tracker.report()+tracker.check.footer(ctx), metrics, usage)
				return
			}
			if parsed.Call != nil && !toolEnabled(profile, parsed.Call.ID) && malformed < 2 {
				// A tool that was not offered is refused, whatever the profile
				// allows: the model cannot widen its own tools (spec §17).
				// That holds when no tools were offered at all.
				malformed++
				env.Emit(events.ToolFailed, map[string]any{"tool_id": parsed.Call.ID, "kind": tools.ErrKindNotOffered, "error": tools.ErrNotOffered.Error()})
				messages = append(messages,
					pluginapi.ChatMessage{Role: "assistant", Content: content},
					pluginapi.ChatMessage{Role: "user", Content: "The tool " + parsed.Call.ID + " is not available for this request. Use one of the listed tools, or answer in plain text."},
				)
				continue
			}
			if parsed.Call != nil && toolsOn && toolEnabled(profile, parsed.Call.ID) {
				if isTask && calls >= budget.MaxToolCalls {
					toolsOn = false
					tracker.stopped = "it reached the limit of " + fmt.Sprint(budget.MaxToolCalls) + " steps"
					messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
					messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: content},
						pluginapi.ChatMessage{Role: "user", Content: fmt.Sprintf(taskStopped, tracker.stopped)})
					continue
				}
				// A question at its limit is answered from what the calls so
				// far found, as a reading question that looked a file up
				// before reading it was (#1101), rather than not at all.
				if calls >= budget.MaxToolCalls {
					toolsOn, limited = false, true
					messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
					messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: content},
						pluginapi.ChatMessage{Role: "user", Content: questionLimit})
					continue
				}
				calls++
				env.Emit(events.ToolParsed, map[string]any{
					"accepted": true,
					"tool_id":  parsed.Call.ID,
					"format":   parsed.Format,
				})
				// Text written before the call ("Let me find that for you") is
				// not part of the answer; the tool's own step says what's
				// happening (#280).
				result, err := runTool(ctx, env, parsed.Call.ID, parsed.Call.Args)
				if err == nil {
					if def, ok := tools.Lookup(parsed.Call.ID); ok && def.Risk != tools.RiskRead {
						changed = true
					}
				}
				// A look-up that found the internet out of reach, with nothing
				// found before it, ends the turn with saying so (#965).
				if err != nil && !isTask && lookupsFrom(ctx).cutOff() {
					reply, m := answerOffline(ctx, env, role, task.Prompt)
					live.finish(ch, role, nodeID, reply, m, contextusage.Usage{})
					return
				}
				var resultNote string
				if err != nil {
					payload, _ := json.Marshal(map[string]any{"ok": false, "error": publicToolError(err)})
					resultNote = "The tool failed. Details for you, not for the user:\n" + string(payload)
					if declinedByPerson(err) {
						declined = true
						resultNote += "\n" + declinedNote
					}
				} else {
					raw, _ := json.Marshal(map[string]any{"ok": true, "result": untrusted.Value(result)})
					resultNote = "Tool result for you, not for the user. " + untrustedNote + "\n" + string(raw)
				}
				followUp := answerAfterTools
				if isTask {
					followUp = taskFollowUp
					resultNote = shortenResult(resultNote)
					tracker.ran(parsed.Call.ID, parsed.Call.Args, err)
					tracker.check.step(ctx, parsed.Call.ID, parsed.Call.Args, result, err)
					if tracker.repeated(parsed.Call.ID, parsed.Call.Args, resultNote) {
						toolsOn = false
						tracker.stopped = "the same step keeps giving the same result"
						messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
						followUp = fmt.Sprintf(taskStopped, tracker.stopped)
					}
				}
				if err == nil && parsed.Call.ID == "internet.search" && calls < budget.MaxToolCalls {
					if page, opened := followLiveSearch(ctx, env, profile, task.Prompt, parsed.Call.Args, result); opened {
						calls++
						raw, _ := json.Marshal(map[string]any{"ok": true, "result": untrusted.Value(page)})
						resultNote += "\n\nPage for you, not for the user. " + untrustedNote + "\n" + string(raw)
						followUp = answerFromPage
					}
				}
				if err == nil {
					evidence = joinReference(evidence, resultNote)
				}
				messages = append(messages,
					keptReasoning(pluginapi.ChatMessage{Role: "assistant", Content: content}, thinking),
					pluginapi.ChatMessage{Role: "user", Content: resultNote + followUp},
				)
				if isTask {
					messages = foldOlderSteps(messages, tracker.start)
				}
				continue
			}
			if toolsOn && parsed.Malformed && malformed < 2 && calls < budget.MaxToolCalls {
				malformed++
				env.Emit(events.ToolParsed, map[string]any{"accepted": false, "format": "rejected", "error": "invalid tool call"})
				env.Emit(events.ToolFailed, map[string]any{"malformed": true, "error": "invalid tool call"})
				note := invalidCallNote(offered)
				if numbered, ok := numberedCallNote(content, profile); ok {
					note = numbered
				}
				messages = append(messages,
					pluginapi.ChatMessage{Role: "assistant", Content: content},
					pluginapi.ChatMessage{Role: "user", Content: note},
				)
				continue
			}
			// Still only a call once its tries are used up: ask once for a
			// plain answer, rather than end the turn with nothing (#1213).
			if toolsOn && !retriedPlain && strings.TrimSpace(parsed.Text) == "" && (parsed.Malformed || parsed.Call != nil) {
				retriedPlain = true
				toolsOn = false
				env.Emit(events.ToolFailed, map[string]any{"malformed": true, "error": "no valid tool call; answering without tools"})
				messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
				messages = append(messages,
					pluginapi.ChatMessage{Role: "assistant", Content: content},
					pluginapi.ChatMessage{Role: "user", Content: answerWithoutTools},
				)
				continue
			}
			// An answer that talks about tools instead of using them is not an
			// answer (spec §24, tool success). Ask once more without tools,
			// from the material already gathered.
			if toolsOn && !retriedPlain && narratesTools(parsed.Text) {
				retriedPlain = true
				toolsOn = false
				env.Emit(events.ToolFailed, map[string]any{"narrated": true, "error": "described tools instead of answering"})
				messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
				continue
			}
			// An answer that tells the person to make the file themselves,
			// when the profile allows files.create, is asked for once more
			// with files.create offered, though the message didn't ask for a
			// file in so many words (#281).
			// A model that won't make a picture the message is about, or
			// sends the person to another site for one, gets it made: a
			// backstop for wordings the check before the loop misses.
			if !triedMedia && !changed && !jsonOnly {
				triedMedia = true
				if reply, m, made := makeMediaAfterRefusal(ctx, env, webProfile, role, messages, task.Prompt, parsed.Text); made {
					promptTokens := 0
					if m != nil {
						promptTokens = m.PromptTokens
					}
					live.finish(ch, role, nodeID, reply, m, contextusage.Measure(count, plainSys, toolPrompt, messages, promptTokens))
					return
				}
			}
			if !retriedFile && !changed && !jsonOnly && !profile.ModelCallsNoTools && calls < budget.MaxToolCalls && toolEnabled(webProfile, "files.create") && huginn.TellsToMakeFile(parsed.Text) {
				retriedFile = true
				env.Emit(events.ToolFailed, map[string]any{"deflected": true, "error": "told the person to make the file"})
				if !toolEnabled(profile, "files.create") {
					offered = append(offered, "files.create")
					profile = offerOnly(webProfile, offered)
					toolPrompt = tools.PromptFor(profile)
					messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys + "\n" + toolPrompt}
				}
				toolsOn = true
				messages = append(messages,
					pluginapi.ChatMessage{Role: "assistant", Content: content},
					pluginapi.ChatMessage{Role: "user", Content: makeTheFile},
				)
				continue
			}
			// A question about the person's own life ("Where does my sister
			// live?") isn't on the web. An answer that says it doesn't know,
			// or deflects, is asked for once more from the chat, whose summary
			// a small model can pass over (#834).
			if huginn.AboutThemselves(task.Prompt) {
				if !retriedRecall && !jsonOnly && len(prior) > 0 && (huginn.Deflects(parsed.Text) || saysUnknown(parsed.Text)) {
					retriedRecall = true
					messages = append(messages,
						pluginapi.ChatMessage{Role: "assistant", Content: content},
						pluginapi.ChatMessage{Role: "user", Content: recallAgain},
					)
					continue
				}
			} else if !retriedLookup && !jsonOnly && !huginn.SmallTalk(task.Prompt) && webAllowed(webProfile) &&
				(huginn.Deflects(parsed.Text) || (!lookedUp && notKnown(parsed.Text))) {
				// An answer that doesn't know, sends the person off to
				// search, or pretends to, is looked up and written again
				// from what the web says (§21). Core tells the model not to;
				// a small model still does. One that deflected though the
				// web was already looked up reads one more page than before,
				// since what it read didn't hold the answer: "events around
				// town today" read a calendar site's snippet and told the
				// person to check calendar sites. Small talk ("as an AI, I
				// don't have feelings") is not looked up.
				// It reads the top pages, at least two, and one more than
				// a look-up before the answer read.
				retriedLookup = true
				pages := max(budget.Pages, 1) + 1
				if found, ok := lookUp(ctx, env, webProfile, webQuery(ctx, env, role, task.Prompt), task.Prompt, pages); ok {
					lookedUp = true
					if webFound != "" && strings.Contains(reference, webFound) {
						reference = strings.Replace(reference, webFound, found, 1)
						evidence = strings.Replace(evidence, webFound, found, 1)
					} else {
						reference = joinReference(reference, found)
						evidence = joinReference(evidence, found)
					}
					webFound = found
					toolsOn = false
					// Voice mode already said it's looking, as the search
					// started (#1487), so a spoken answer doesn't say it again.
					again := lookedAgain
					if turnopts.SpokenFrom(ctx) {
						again = lookedAgainForVoice
					}
					rewrite := []pluginapi.ChatMessage{{Role: "system", Content: plainSys + "\n" + again}}
					rewrite = append(rewrite, prior...)
					messages = append(rewrite, pluginapi.ChatMessage{Role: "user", Content: withReference(task.Prompt, reference), Images: images})
					continue
				}
			}
			// Asked to do something destructive, a model that hands the
			// person the command to run themselves sidesteps the approval
			// step (#557). It's asked once more: to use the terminal, so
			// the person is asked to approve, or, with no tool that could
			// do it or after the person said no, to say it wasn't done.
			// A command still in the answer after that is taken out. A
			// question about how to do it keeps its command.
			if !jsonOnly && !changed && huginn.AsksToDo(task.Prompt) && huginn.DestructiveCommand(parsed.Text) != "" {
				if !retriedHandover {
					retriedHandover = true
					env.Emit(events.ToolFailed, map[string]any{"handed_over": true, "error": "gave the person a destructive command to run instead of asking to run it"})
					note := notDoneHere
					if !declined && !profile.ModelCallsNoTools && calls < budget.MaxToolCalls && toolEnabled(webProfile, "terminal") {
						if !toolEnabled(profile, "terminal") {
							offered = append(offered, "terminal")
							profile = offerOnly(webProfile, offered)
							toolPrompt = tools.PromptFor(profile)
							messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys + "\n" + toolPrompt}
						}
						toolsOn = true
						note = useTheTerminal
					}
					messages = append(messages,
						pluginapi.ChatMessage{Role: "assistant", Content: content},
						pluginapi.ChatMessage{Role: "user", Content: note},
					)
					continue
				}
				parsed.Text = huginn.WithoutDestructive(parsed.Text)
				env.Emit(EventCommandRemoved, map[string]any{})
			}
			// A reply that is only a call that can't run here is not an
			// answer; it's asked for once more in plain text, and never sent
			// empty.
			if strings.TrimSpace(parsed.Text) == "" && parsed.Call != nil && !retriedEmpty {
				retriedEmpty = true
				messages = append(messages,
					pluginapi.ChatMessage{Role: "assistant", Content: content},
					pluginapi.ChatMessage{Role: "user", Content: "That tool can't be used now. Answer in plain text from what you already have."},
				)
				continue
			}
			// A task can't end on nothing: asked once to go on, in case it
			// meant to call a tool, then to say where things stand (#1017).
			if isTask && strings.TrimSpace(parsed.Text) == "" {
				note := taskEmpty
				if tracker.empty++; tracker.empty > 1 {
					toolsOn = false
					tracker.stopped = "the model stopped without saying where things stand"
					messages[0] = pluginapi.ChatMessage{Role: "system", Content: plainSys}
					note = fmt.Sprintf(taskStopped, tracker.stopped)
				}
				messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: "(nothing)"}, pluginapi.ChatMessage{Role: "user", Content: note})
				continue
			}
			// "I need to fix it" isn't finished: go on and do it.
			if isTask && tracker.stopped == "" && parsed.Call == nil && soundsUnfinished(parsed.Text) && tracker.nudged < maxNudges {
				tracker.nudged++
				messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: content}, pluginapi.ChatMessage{Role: "user", Content: taskGoOn})
				continue
			}
			// "It's fixed" with a failed check, or with nothing run, gets one
			// chance to check. What's still in doubt goes under the answer.
			if isTask && toolsOn && tracker.stopped == "" && calls < budget.MaxToolCalls {
				if back := tracker.check.sendBack(ctx); back != "" {
					messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: content}, pluginapi.ChatMessage{Role: "user", Content: back})
					continue
				}
			}
			answer := parsed.Text
			// A turn that answers without thinking, such as a spoken one,
			// checks and revises its answer without thinking too: a
			// revision that thought first held a voice answer back for a
			// minute and a half (3,600 tokens at 40 a second).
			checkCtx := ctx
			if pluginapi.AnswerOptionsFrom(ctx).NoThinking {
				co := pluginapi.GenerateOptionsFrom(ctx)
				co.NoThinking = true
				checkCtx = pluginapi.WithGenerateOptions(ctx, co)
			}
			if deliberate {
				answer = deliberateAnswer(checkCtx, env, ch, profile, task.Prompt, messages, plainSys, answer, role, nodeID)
			}
			if budget.Verify {
				answer = verifyAnswer(checkCtx, env, reviewerRole(profile, role), messages, answer, evidence, task.Prompt, budget.Corrections)
				answer = checkCode(checkCtx, env, reviewerRole(profile, role), messages, answer, budget.Corrections)
				answer = checkLinks(checkCtx, env, reviewerRole(profile, role), messages, answer, evidence, budget.Corrections)
				if budget.Effort == huginn.EffortThorough && budget.Corrections > 0 {
					answer = checkConsistency(checkCtx, env, reviewerRole(profile, role), messages, answer, evidence)
				}
			}
			// The Team strategy's reviewer reads every answer it escalated.
			if strat.team && escalate {
				answer = reviewAnswer(checkCtx, env, ch, reviewerRole(profile, role), task.Prompt, answer, evidence)
			}
			// The environment's own check comes last, so nothing rewrites
			// what it allowed (#345).
			if c, ok := env.(pluginapi.AnswerCheck); ok && ctx.Err() == nil {
				answer = c.CheckAnswer(ctx, reviewerRole(profile, role), task.Prompt, answer)
			}
			// An answer that says it changed something, when nothing that
			// changes things ran, is called out (§24; found by §64).
			if !changed && huginn.ClaimsAction(answer) {
				env.Emit(EventUnconfirmedAction, map[string]any{})
			}
			if isTask {
				answer += tracker.check.footer(ctx)
			}
			answer += swarmFooter
			live.finish(ch, role, nodeID, answer, metrics, usage)
			return
		}
	}()
	return ch, nil
}

func generateText(
	ctx context.Context,
	env pluginapi.ExecutionEnvironment,
	role string,
	messages []pluginapi.ChatMessage,
) (string, *pluginapi.GenerationMetrics, error) {
	return generate(ctx, env, role, messages, false)
}

// EventReasoning says a reasoning model is thinking before it answers
// (#701): state started, then done with ms, how long it thought. For the
// answer itself, done also has text, the thinking, cut at maxReasoningText.
const EventReasoning = "chat.reasoning"

// maxReasoningText is as much of a model's thinking as an answer keeps.
const maxReasoningText = 20000

// generate is generateText; answer says it writes the answer the person
// sees, whose thinking is kept with it.
func generate(
	ctx context.Context,
	env pluginapi.ExecutionEnvironment,
	role string,
	messages []pluginapi.ChatMessage,
	answer bool,
) (string, *pluginapi.GenerationMetrics, error) {
	return generateLive(ctx, env, role, messages, answer, nil)
}

// generateLive is generate, passing each piece of the answer to onText as
// the model writes it.
func generateLive(
	ctx context.Context,
	env pluginapi.ExecutionEnvironment,
	role string,
	messages []pluginapi.ChatMessage,
	answer bool,
	onText func(string),
) (string, *pluginapi.GenerationMetrics, error) {
	content, _, metrics, err := generateStep(ctx, env, role, messages, answer, onText)
	return content, metrics, err
}

// generateStep is generateLive, also returning what a reasoning model
// thought before it wrote, as far as maxReasoningText*4 bytes (#841).
func generateStep(
	ctx context.Context,
	env pluginapi.ExecutionEnvironment,
	role string,
	messages []pluginapi.ChatMessage,
	answer bool,
	onText func(string),
) (string, string, *pluginapi.GenerationMetrics, error) {
	stream, err := env.Generate(ctx, role, messages)
	if err != nil {
		return "", "", nil, err
	}
	var b strings.Builder
	var metrics *pluginapi.GenerationMetrics
	var thinking strings.Builder
	var thinkingSince time.Time
	thought := false
	// The thinking ends when the answer starts, or with the stream.
	endThinking := func() {
		if thinkingSince.IsZero() || thought {
			return
		}
		thought = true
		payload := map[string]any{"state": "done", "ms": time.Since(thinkingSince).Milliseconds(), "role": role}
		if answer {
			payload["answer"] = true
			if text := strings.TrimSpace(thinking.String()); text != "" {
				if r := []rune(text); len(r) > maxReasoningText {
					text = string(r[:maxReasoningText]) + "…"
				}
				payload["text"] = text
			}
		}
		env.Emit(EventReasoning, payload)
	}
	for chunk := range stream {
		if chunk.Error != "" {
			endThinking()
			return b.String(), thinking.String(), metrics, fmt.Errorf("%s", chunk.Error)
		}
		if chunk.Metrics != nil {
			metrics = chunk.Metrics
		}
		if chunk.Reasoning != "" && !thought {
			if thinkingSince.IsZero() {
				thinkingSince = time.Now()
				env.Emit(EventReasoning, map[string]any{"state": "started", "role": role})
			}
			if thinking.Len() <= maxReasoningText*4 {
				thinking.WriteString(chunk.Reasoning)
			}
		}
		if chunk.Content != "" {
			endThinking()
			b.WriteString(chunk.Content)
			if onText != nil {
				onText(chunk.Content)
			}
		}
		if chunk.Done {
			break
		}
	}
	endThinking()
	return b.String(), thinking.String(), metrics, nil
}

func streamText(ch chan<- pluginapi.OrchestrationEvent, role, nodeID, content string, metrics *pluginapi.GenerationMetrics, usage contextusage.Usage) {
	visible := tools.VisibleText(content)
	if visible != "" {
		ch <- pluginapi.OrchestrationEvent{Type: "agent.message", Role: role, NodeID: nodeID, Content: visible}
	}
	completeText(ch, role, nodeID, visible, metrics, usage)
}

func completeText(ch chan<- pluginapi.OrchestrationEvent, role, nodeID, visible string, metrics *pluginapi.GenerationMetrics, usage contextusage.Usage) {
	ch <- pluginapi.OrchestrationEvent{
		Type:    "agent.completed",
		Role:    role,
		NodeID:  nodeID,
		Content: visible,
		Metrics: metrics,
		Payload: map[string]any{"context": usage.Map()},
		Done:    true,
	}
}

// untrustedNote tells the model that retrieved content is data (§58).
const untrustedNote = mimir.UntrustedNote

// referenceSource is implemented by environments that retrieve reference
// material, such as connected knowledge, for a turn.
type referenceSource interface {
	ReferenceMaterial(ctx context.Context, prompt string) string
}

func referenceMaterial(ctx context.Context, env pluginapi.ExecutionEnvironment, prompt string) string {
	src, ok := env.(referenceSource)
	if !ok {
		return ""
	}
	return strings.TrimSpace(src.ReferenceMaterial(ctx, prompt))
}

func withReference(prompt, reference string) string { return mimir.WithReference(prompt, reference) }

// turnInstructions is implemented by environments that add instructions for
// one turn: a specialized AI's system instructions and connected knowledge.
type turnInstructions interface {
	TurnInstructions(ctx context.Context, prompt string) string
}

// turnClock is implemented by environments that tell the model the time
// with the question, after what the model server caches (#1524).
type turnClock interface {
	TimeNote(ctx context.Context) string
}

func withTimeNote(ctx context.Context, env pluginapi.ExecutionEnvironment, msg string) string {
	src, ok := env.(turnClock)
	if !ok {
		return msg
	}
	if note := strings.TrimSpace(src.TimeNote(ctx)); note != "" {
		return note + "\n\n" + msg
	}
	return msg
}

func turnGuidance(ctx context.Context, env pluginapi.ExecutionEnvironment, prompt string) string {
	src, ok := env.(turnInstructions)
	if !ok {
		return ""
	}
	return strings.TrimSpace(src.TurnInstructions(ctx, prompt))
}

type conversationMemory interface {
	PriorMessages(ctx context.Context) []pluginapi.ChatMessage
	ContextLimit() int
}

type tokenCounting interface {
	TokenCounter(ctx context.Context, role string) contextusage.Counter
}

// tokenCounter is the tokenizer of the model a role uses, or nil to estimate.
func tokenCounter(ctx context.Context, env pluginapi.ExecutionEnvironment, role string) contextusage.Counter {
	if src, ok := env.(tokenCounting); ok {
		return src.TokenCounter(ctx, role)
	}
	return nil
}

// priorMessages fits earlier messages into the room the model's window
// leaves, in tokens. share, when set by the profile (§40), caps earlier
// messages at that part of the window.
func priorMessages(ctx context.Context, env pluginapi.ExecutionEnvironment, count contextusage.Counter, prompt, reserved string, share float64) []pluginapi.ChatMessage {
	src, ok := env.(conversationMemory)
	if !ok {
		return nil
	}
	limit := src.ContextLimit()
	if limit <= 0 {
		limit = contextusage.DefaultWindow
	}
	// The answer's room: more for a model that thinks first (#840).
	reply := contextusage.ReplyReserve(limit, 0, false)
	if r, ok := env.(interface{ ReplyReserve(context.Context) int }); ok {
		reply = r.ReplyReserve(ctx)
	}
	room := contextusage.Room(limit, reply, count, reserved, prompt)
	if share > 0 {
		room = min(room, int(share*float64(limit)))
	}
	return contextusage.FitPrior(src.PriorMessages(ctx), room, count)
}

func publicToolError(err error) string {
	msg := strings.TrimSpace(err.Error())
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return msg
}

func parseToolCall(content string) (toolID string, args map[string]any, ok bool) {
	parsed := tools.ParseModelOutput(content)
	if parsed.Call == nil {
		return "", nil, false
	}
	return parsed.Call.ID, parsed.Call.Args, true
}

func userVisibleReply(content string) string {
	return tools.VisibleText(content)
}

// PickRole is the role that answers: the first required one, else the first.
func PickRole(roles []contracts.ModelRole) string {
	for _, r := range roles {
		if r.Required && r.Role != "" {
			return r.Role
		}
	}
	if len(roles) > 0 {
		return roles[0].Role
	}
	return "assistant"
}

// declinedByPerson reports a tool call the person declined when asked.
func declinedByPerson(err error) bool {
	return strings.Contains(err.Error(), "denied by user")
}

// invalidCallNote asks again for a call that wasn't valid, naming the tools
// by id: models such as Qwen 3.5 put their own label for the call there
// otherwise, and repeat it (#1124).
// answerWithoutTools asks for the answer when no tool call could run.
const answerWithoutTools = "No tool can run for this now. Answer the question in plain text from what you know and the reference material, and say plainly if you can't be sure without looking it up."

func invalidCallNote(offered []string) string {
	note := "That tool call was not valid and was not run. Reply with one JSON object {\"tool_call\":{\"id\":\"...\",\"args\":{}}}, where id is the tool's id exactly"
	if len(offered) > 0 {
		note += ", one of: " + strings.Join(offered, ", ")
	}
	return note + "; and args is an object with that tool's arguments. Or answer in plain text."
}

// answeredLocally reports whether reference material, from the person's
// files or connected knowledge, covers the question: most of its
// distinctive words are in it (#1268).
func answeredLocally(prompt, reference string) bool {
	if reference == "" {
		return false
	}
	have := strings.ToLower(reference)
	words, found := 0, 0
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if utf8.RuneCountInString(w) < 4 || localStopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		words++
		if strings.Contains(have, w) {
			found++
		}
	}
	return words >= 2 && found*5 >= words*3
}

// localStopWords are question words too common to tell what it's about.
var localStopWords = map[string]bool{
	"what": true, "which": true, "when": true, "where": true, "much": true, "many": true, "does": true, "have": true,
	"there": true, "their": true, "about": true, "with": true, "from": true, "that": true, "this": true, "your": true,
	"tell": true, "know": true, "please": true, "could": true, "would": true, "should": true, "them": true, "they": true,
	"into": true, "than": true, "then": true, "also": true, "some": true, "like": true, "just": true,
}
