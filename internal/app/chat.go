package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/contextusage"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/guide"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/models"
	modelhealth "github.com/yeixio/toskar-core/internal/models/health"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/orchestrator/builtin/simple"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/runtimes/external"
	"github.com/yeixio/toskar-core/internal/runtimes/llamacpp"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/internal/structured"
	"github.com/yeixio/toskar-core/internal/swarm"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// RunChat executes a chat turn with streaming support.
// modelID, when set, overrides the profile's role model bindings for this turn.
// execution is automatic | local (empty keeps the profile node policy).
func (a *App) RunChat(ctx context.Context, profileID, conversationID, message string, stream bool, modelID, execution string) (<-chan pluginapi.ChatChunk, error) {
	turnStart := time.Now()
	// The chat's project, when it's in one (#1136).
	var project *contracts.Project
	if fixed := turnopts.From(ctx); fixed == nil || !fixed.FixedProfile {
		conv, inChat := contracts.Conversation{}, false
		if conversationID != "" {
			if c, err := a.Conversations.Get(ctx, conversationID); err == nil {
				conv, inChat = c, true
			}
		}
		if conversationID == "" || inChat {
			project = a.chatProject(ctx, &conv)
		}
		// The request's profile and model, else the chat's, else the
		// project's; the person's default comes below.
		if profileID == "" {
			profileID = conv.ProfileID
		}
		if modelID == "" {
			modelID = conv.ModelID
		}
		if project != nil {
			if profileID == "" {
				profileID = project.ProfileID
			}
			if modelID == "" {
				modelID = project.ModelID
			}
		}
		if inChat || project != nil {
			ctx = a.chatFolder(ctx, conv, project)
		}
	}
	// What the project's chats learn is the project's, unless its memory
	// is off. Its files are searched in its chats alone: a profile or a
	// request naming another project's files finds nothing there.
	memoryProject := ""
	if project != nil {
		ctx = mimir.WithProject(ctx, project.ID)
		if !project.MemoryOff {
			memoryProject = project.ID
		}
	}
	// Where a task could run, changes ask however the message is worded, and
	// commands show their output (#1017).
	if huginn.WorksOnComputer(runlog.OriginFrom(ctx).Client, turnopts.ProjectFrom(ctx)) {
		ctx = turnopts.WithLongCommands(ctx)
	}
	// A retry asks its answer's question again (#447).
	branch := turnopts.BranchFrom(ctx)
	if conversationID == "" {
		branch = turnopts.Branch{}
	}
	var retried contracts.Message
	if branch.RetryOf != "" {
		replaced, err := a.Conversations.Message(ctx, conversationID, branch.RetryOf)
		if err != nil || replaced.Role != "assistant" {
			return nil, contracts.Errorf("MESSAGE_NOT_FOUND", nil, "there's no answer %q to retry in this chat", branch.RetryOf)
		}
		if retried, err = a.Conversations.Message(ctx, conversationID, replaced.ParentID); err != nil || retried.Role != "user" {
			return nil, contracts.Errorf("MESSAGE_NOT_FOUND", nil, "the answer %q has no question to ask again", branch.RetryOf)
		}
		message = retried.Content
	}
	// What a retry or an edit replaces may have acted: a file made, a
	// command run. That stays done, and the new answer says so.
	replacedActed := false
	if branch.RetryOf != "" {
		replaced, _ := a.Conversations.Message(ctx, conversationID, branch.RetryOf)
		replacedActed = acted(replaced.Meta)
	}
	if branch.EditOf != "" {
		if edited, err := a.Conversations.Message(ctx, conversationID, branch.EditOf); err != nil || edited.Role != "user" {
			return nil, contracts.Errorf("MESSAGE_NOT_FOUND", nil, "there's no message %q to edit in this chat", branch.EditOf)
		}
		if shown, err := a.Conversations.ListMessages(ctx, conversationID); err == nil {
			for i, m := range shown {
				if m.ID == branch.EditOf && i+1 < len(shown) && shown[i+1].Role == "assistant" {
					replacedActed = acted(shown[i+1].Meta)
				}
			}
		}
	}
	if branch.ParentID != "" {
		if _, err := a.Conversations.Message(ctx, conversationID, branch.ParentID); err != nil {
			return nil, contracts.Errorf("MESSAGE_NOT_FOUND", nil, "there's no message %q to answer from in this chat", branch.ParentID)
		}
	}
	// Memory requests are answered by Yggdrasil, not the model.
	opts := turnopts.From(ctx)
	// What the person may use (#589): without choosing models, Auto.
	caps := a.personCapabilities(ctx)
	if !caps.Allows(auth.CapChooseModel) && modelID != "" {
		modelID = huginn.AutoModelID
	}
	if profileID == "" {
		profileID = a.defaultProfileID(ctx)
	}
	// A person pinned to profiles chats with one of them (#345); a portal's
	// profile is the portal's.
	if opts == nil || opts.Portal == "" {
		pinned, isPinned, err := a.pinnedProfile(ctx, profileID)
		if err != nil {
			return nil, err
		}
		if isPinned && pinned != profileID {
			profileID, modelID = pinned, ""
		}
	}
	// A profile with topic controls answers only by its own rules, so none
	// of Toskar's own replies below, about itself, its memory, or what to
	// install, are given in its place (#345).
	// So does one that talks with strangers, who must not change the
	// owner's memories or hear about their computers (#667).
	topical := false
	if p, err := a.Profiles.Get(ctx, profileID); err == nil && (p.Topics != nil || publicAudience(p)) {
		topical = true
	}
	// A short question about what Yggdrasil can do is answered from its
	// inventory, not by a model that may claim what it cannot do (§37).
	// "What's in this picture?" with a picture attached is for a model that
	// can see, when one is installed.
	picturesAsked := false
	if a.attachesPictures(ctx) {
		_, picturesAsked = a.seeingModel(ctx)
	}
	// A person's own private notes (#453) come before anything else reads the
	// message, and an edited request is still one.
	if !topical && opts == nil && branch.RetryOf == "" {
		if ch, ok := a.handlePrivateCommand(ctx, conversationID, message, len(artifacts.AttachmentsFrom(ctx)) > 0); ok {
			return ch, nil
		}
	}
	// Toskar's own replies go at the end of the chat, so a retry or an edit
	// always gets a model's answer at its point (#447).
	if len(structured.SchemaFrom(ctx)) == 0 && !picturesAsked && !topical && !branch.Any() {
		if ch, ok := a.answerCapabilityQuestion(ctx, conversationID, message); ok {
			return ch, nil
		}
		// "How do I install MCP?" is answered from what Yggdrasil offers.
		if ch, ok := a.answerHowTo(ctx, conversationID, message); ok {
			return ch, nil
		}
	}
	// An API caller changes memories only when it opted into memory (§62).
	if (opts != nil && !opts.Memory) || topical || branch.Any() {
		// Fall through: "Remember …" is an ordinary message for this caller.
	} else if ch, ok := a.handleMemoryCommand(ctx, conversationID, message, memoryProject); ok {
		return ch, nil
	} else if ch, ok := a.handleListCommand(ctx, conversationID, message, len(artifacts.AttachmentsFrom(ctx)) > 0); ok {
		return ch, nil
	}
	profile, err := a.Profiles.Get(ctx, profileID)
	if err != nil {
		// Fall back to a chat-ready default when the stored id is missing.
		if modelID == "" {
			return nil, err
		}
		profile = profiles.Profile{
			ID:             "chat",
			Name:           "Chat",
			Purpose:        "general",
			OrchestratorID: "simple",
			NodePolicy:     contracts.NodePolicy{Mode: "automatic"},
		}
	}
	// Asking for a picture or a clip that's turned off for the person gets
	// a plain answer saying who can turn it on, not a setup offer (#589).
	if c, off := mediaTurnedOff(caps, message, len(artifacts.AttachmentsFrom(ctx)) > 0); off {
		reply := locale.T(a.appLanguage(ctx), "chat:notices.capabilityOff."+string(c), map[string]any{"admin": a.ownerName(ctx)})
		return a.replyDirectly(ctx, conversationID, message, reply, nil), nil
	}
	// A request for something that is not installed but can be, such as an
	// image before image generation is set up, is offered the setup (§29).
	if !topical && !branch.Any() {
		if ch, ok := a.offerSetup(ctx, profile, conversationID, message); ok {
			return ch, nil
		}
	}
	// A profile's own effort applies when the chat leaves effort on Auto (§40).
	if pe := profile.Orchestration.Effort; pe != "" && huginn.EffortFrom(ctx) == huginn.EffortAuto {
		ctx = huginn.WithEffort(ctx, huginn.ParseEffort(pe))
	}
	// An API request chooses its connected knowledge (§62).
	if opts != nil {
		if !opts.Knowledge {
			profile.KnowledgeSources = nil
		}
		profile.KnowledgeSources = append(append([]string(nil), profile.KnowledgeSources...), opts.KnowledgeSources...)
	}
	// A project's files and linked knowledge are searched as well as the
	// profile's, as reference material (#1136).
	if project != nil && a.Projects != nil && (opts == nil || opts.Knowledge) {
		profile.KnowledgeSources = append(append([]string(nil), profile.KnowledgeSources...), a.Projects.KnowledgeIDs(ctx, *project)...)
	}
	attached, err := a.resolveAttachments(ctx, conversationID, artifacts.AttachmentsFrom(ctx))
	if err != nil {
		return nil, err
	}
	for _, f := range attached {
		if c := attachmentCapability(f); !caps.Allows(c) {
			return nil, a.capabilityOff(ctx, c)
		}
	}
	// Auto: Huginn picks the installed model that suits this message. A
	// question about files or connected knowledge counts as one that needs a
	// careful answer.
	// Steps and notices are written in the App language.
	appLang := a.appLanguage(ctx)
	routeReason, routeNotice := "", ""
	// What the request was, for offering a better-fitting model (#707).
	offerKind, offerLang, offerWeak := huginn.Classify(message), "", false
	auto := modelID == huginn.AutoModelID
	// The person would rather wait for this model than have another answer.
	waits := waitsForModel(ctx, profile, modelID)
	if auto {
		// A specialized AI trained for exactly this answers first (§61).
		if id, reason, ok := a.chooseSpecialist(ctx, message); ok {
			modelID, routeReason, auto = id, reason.Render(appLang), false
		} else if id, reason, ok := a.profileRoleModel(ctx, appLang, profile, message, a.turnHasData(ctx, conversationID, profile)); ok {
			// The profile's own coding or fast model (§20).
			modelID, routeReason = id, reason
		} else {
			lang := a.replyLanguage(ctx, conversationID, message, "").Tag
			choice, err := a.chooseAuto(ctx, message, a.turnHasData(ctx, conversationID, profile), lang)
			if err != nil {
				return nil, err
			}
			modelID, routeReason = choice.Model.ID, choice.Reason(appLang)
			offerKind, offerLang, offerWeak = choice.Kind, lang, choice.LanguageWeak
			if choice.LanguageWeak {
				// Nothing installed writes the language well (§16): the
				// answer is still in it, with a word that it may read less well.
				routeNotice = a.languageWeakNotice(ctx, choice.Model, lang)
			}
		}
	} else if !waits && fromDevice(runlog.OriginFrom(ctx)) {
		// Another device's own model never pushes the main model out of
		// memory: the main model answers instead (#1490).
		if id, reason, ok := a.mainInsteadOf(ctx, appLang, modelID); ok {
			modelID, routeReason = id, reason
		}
	}
	if auto {
		// While a game has the graphics card, a model another computer has,
		// or a small one, answers sooner than the main model on the
		// processor (#1363).
		if id, reason, ok := a.asideInstead(ctx, appLang, modelID, profile, execution); ok {
			modelID, routeReason = id, reason
		}
	}
	// OpenAI /v1 and Chat both may hit presets with empty role model_ids.
	// Chat usually supplies a UI pick; when none is given, fill from an installed model.
	if modelID == "" && profileNeedsModelFill(profile) {
		mid, pickErr := a.defaultInstalledModelID(ctx)
		if pickErr != nil {
			return nil, fmt.Errorf(
				"profile %q needs model assignments (or pass a model id); %w",
				profileID, pickErr,
			)
		}
		modelID = mid
	}
	if err := a.refuseSupporting(ctx, modelID); err != nil {
		return nil, err
	}
	special, err := a.resolveSpecialized(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if special != nil {
		modelID = special.baseModelID
	}
	if modelID != "" {
		profile = withChatModel(profile, modelID)
	}
	profile = applyExecutionPolicy(profile, execution)
	// Connected services' tools, at their default policies unless the
	// profile sets its own (§32).
	profile = tools.WithConnected(profile)
	// Company-wide tools an Admin gave only some people (#1593).
	profile = a.withToolAccess(ctx, profile)
	// Whether the profile keeps work here, before a request narrows its
	// tools: an API caller that turns tools off hasn't asked for that.
	offline := profileOffline(profile)
	if opts != nil {
		// An API key or request can narrow the tools, never widen them (§62).
		profile = narrowTools(profile, opts)
	}
	// The app's own tools for this turn, which it runs itself (#1593).
	for _, id := range clienttools.From(ctx).IDs() {
		profile.Tools = append(profile.Tools, contracts.ToolPolicy{ToolID: id, Policy: tools.PolicyAllow})
	}
	profile = withCapabilities(profile, caps)
	profile = a.withComputerToolRules(ctx, profile)
	if special != nil {
		// A specialized AI answers in the style it was trained on, without the
		// tool protocol, on the computer that holds its adapter.
		profile = withoutTools(profile)
		execution = "local"
	}
	if execution == "automatic" && !waits && a.Models != nil && routeReason == "" && special == nil {
		installed, listErr := a.Models.List(ctx)
		if listErr == nil {
			if next, _ := routeToolCapableModel(execution, message, modelID, installed); next != "" && next != modelID {
				modelID = next
				profile = withChatModel(profile, modelID)
				profile = applyExecutionPolicy(profile, execution)
				routeReason = locale.T(appLang, "chat:steps.currentInfo", map[string]any{"model": a.modelName(modelID)})
			}
		}
	}
	// Pictures and videos go to a model that can see them (#191), on this
	// computer, which has its projector. A video's frames are read when the
	// answer starts.
	var shown []artifacts.Artifact
	if pictures := a.turnPictures(ctx, conversationID, attached); len(pictures) > 0 && special == nil {
		switch m, ok := a.seeingModel(ctx); {
		case a.seesImages(modelID):
		case ok:
			modelID = m.ID
			profile = withChatModel(profile, modelID)
			routeReason = locale.T(appLang, "chat:steps.seesPictures", map[string]any{"model": a.modelName(modelID)})
		default:
			// One that sees can be installed: offer it, then answer (#529).
			if !topical && !branch.Any() {
				if ch, ok := a.offerVision(ctx, conversationID, message, appLang, attached, pictures); ok {
					return ch, nil
				}
			}
			if routeNotice == "" {
				routeNotice = locale.T(appLang, "chat:notices.noVision", nil)
			}
		}
		if a.seesImages(modelID) {
			profile = applyExecutionPolicy(profile, "local")
			shown = pictures
		}
	}
	if routeReason != "" {
		routedID, routedName := modelID, a.modelName(modelID)
		if special != nil {
			routedID, routedName = special.id, special.name
		}
		routed := map[string]any{
			"conversation_id": conversationID,
			"model_id":        routedID,
			"model_name":      routedName,
			"reason":          routeReason,
		}
		a.publish(ctx, events.New(events.ChatModelRouted, routed))
		if opts != nil && opts.Progress != nil {
			opts.Progress(events.ChatModelRouted, routed)
		}
	}
	profile = a.withModelTools(ctx, profile, modelID)
	orch, err := a.OrchRegistry.Get(profile.OrchestratorID)
	if err != nil {
		return nil, err
	}
	if err := orch.ValidateProfile(ctx, profile); err != nil {
		return nil, err
	}

	// The person's message, at its point in the chat (#447): the end, after
	// the message it answers from, or beside the one it edits. A retry asks
	// the saved question again. turnMessageID is the question the answer
	// goes under.
	turnMessageID := ""
	if conversationID != "" {
		if save, _ := a.Settings.GetBool(ctx, "save_chat_history", true); save {
			var meta *contracts.MessageMeta
			if len(attached) > 0 {
				meta = &contracts.MessageMeta{Files: fileRefs(attached)}
			}
			var saved contracts.Message
			var err error
			switch {
			case branch.RetryOf != "":
				saved = retried
			case branch.EditOf != "":
				edited, _ := a.Conversations.Message(ctx, conversationID, branch.EditOf)
				saved, err = a.Conversations.AddReply(ctx, conversationID, edited.ParentID, "user", message, meta)
			case branch.ParentID != "":
				saved, err = a.Conversations.AddReply(ctx, conversationID, branch.ParentID, "user", message, meta)
			default:
				saved, err = a.Conversations.AddMessageWithMeta(ctx, conversationID, "user", message, meta)
			}
			if err == nil {
				turnMessageID = saved.ID
			}
		}
	}

	task, err := a.Tasks.Create(ctx, profileID, conversationID, message)
	if err != nil {
		return nil, err
	}

	convTitle := ""
	if conversationID != "" {
		if conv, err := a.Conversations.Get(ctx, conversationID); err == nil {
			convTitle = conv.Title
		}
	}

	// Deep research keeps going when the page that asked closes (#1583):
	// only Stop ends it, and the person is told when the report is ready. So
	// does a turn that waits for its model.
	asked, background := ctx, keepsGoing(ctx, conversationID, waits)
	if background {
		ctx = context.WithoutCancel(ctx)
	}

	ch := make(chan pluginapi.ChatChunk, 32)
	go func() {
		defer close(ch)
		// Stop (from this client, another one, or the API) cancels ctx, and
		// with it every model call, tool, plan step, and paired computer.
		ctx, _, endRun := a.startRun(ctx, conversationID)
		defer endRun()
		// A profile's time limit stops a turn that runs too long (§40).
		if secs := profile.Orchestration.TimeoutSeconds; secs > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(secs)*time.Second)
			defer cancel()
		}
		// What leaves this computer is recorded against this turn (§63).
		source := egress.SourceChat
		switch {
		case opts != nil && opts.Portal != "":
			source = egress.SourcePortal
		case opts != nil:
			source = egress.SourceAPI
		}
		ctx = egress.WithRun(ctx, egress.Run{Source: source, ConversationID: conversationID, TaskID: task.ID})
		// Trace the run (§35): every layer adds what it used and how long it
		// took, and the run is saved however the turn ends.
		run := runlog.New(task.ID, conversationID, profile.ID, source)
		ctx = runlog.With(ctx, run)
		run.SetOrigin(runlog.OriginFrom(ctx))
		run.SetLanguage(appLang)
		if key := strategyNote(profile); key != "" {
			run.Note(key, nil)
		}
		if special != nil {
			run.Note("specialist", map[string]any{"name": special.name})
		}
		if routeReason != "" {
			run.Strategy(routeReason)
		}
		runStatus, runErr := runlog.StatusFailed, error(nil)
		a.Tasks.SetChatStatus(ctx, task.ID, contracts.TaskRunning, contracts.Failure{})
		defer func() {
			status := runStatus
			if ctx.Err() != nil && status != runlog.StatusCompleted {
				status = runlog.StatusStopped
			}
			if err := a.saveRun(context.WithoutCancel(ctx), run.Finish(status, runErr)); err != nil && a.Logger != nil {
				a.Logger.WarnContext(ctx, "save run", "run_id", task.ID, "error", err)
			}
			// The turn's task ends with it, however it ends.
			switch status {
			case runlog.StatusCompleted:
				a.Tasks.SetChatStatus(context.WithoutCancel(ctx), task.ID, contracts.TaskCompleted, contracts.Failure{})
			case runlog.StatusStopped:
				a.Tasks.SetChatStatus(context.WithoutCancel(ctx), task.ID, contracts.TaskCancelled, contracts.Failure{})
			default:
				failed := runErr
				if failed == nil {
					failed = errors.New("The reply failed.") //nolint:staticcheck // ST1005: sentence shown in the UI
				}
				a.Tasks.SetChatStatus(context.WithoutCancel(ctx), task.ID, contracts.TaskFailed, contracts.FailureOf(failed, "CHAT_FAILED"))
				if a.Logger != nil {
					a.Logger.WarnContext(ctx, "chat failed", "task_id", task.ID, "conversation_id", conversationID, "error", failed)
				}
			}
		}()
		// Chat comes first: automations, benchmarks, and training wait
		// for it (§60). Chat itself never waits.
		class := share.Interactive
		if opts != nil && opts.Portal != "" {
			// A portal's visitor waits for the people who run Toskar (#205).
			class = share.Portal
		}
		work, err := a.enterWork(ctx, class, "chat", nil)
		if err != nil {
			// The visitor left while waiting.
			runErr = err
			return
		}
		defer work.Done()
		env := &chatExecEnv{
			app:            a,
			ctx:            ctx,
			profile:        profile,
			offline:        &offline,
			modelOverride:  modelID,
			conversationID: conversationID,
			taskID:         task.ID,
			turnPrompt:     message,
			trace:          &turnTrace{runID: task.ID, notice: routeNotice, lang: appLang},
			turnMessageID:  turnMessageID,
			startedAt:      turnStart,
			attachments:    attached,
			pictures:       shown,
		}
		if project != nil {
			env.projectInstructions = project.Instructions
			if project.Access != "" {
				// Someone else wrote these, so what the turn does after
				// reading them is asked about, as after reading a page
				// (#1364).
				env.sharedProject = true
				env.trace.untrusted = true
			}
		}
		if routeReason != "" {
			env.trace.routed(routeReason)
		}
		if replacedActed {
			env.trace.notice = env.trace.noticeText("actionsStay", nil)
		}
		env.opts = opts
		if opts != nil && opts.Language != "" {
			// A portal answers in its own language (#205).
			env.responseLanguage = opts.Language
		}
		// Nothing about the owner reaches a profile that talks with
		// strangers: not their computers, guide, or memories (#667).
		public := publicAudience(profile)
		env.trace.practice = profile.Practice
		if facts := a.capabilityFacts(ctx, message); facts != "" && !public {
			env.capabilities = facts
			env.trace.sharing(locale.T(appLang, "chat:steps.capabilities", nil))
		}
		// A question about Yggdrasil itself is answered from its own guide.
		if ps := guide.About(message); len(ps) > 0 && !public {
			env.guide = guide.Block(ps)
			var sections []string
			for _, p := range ps {
				if !slices.Contains(sections, p.Section) {
					sections = append(sections, p.Section)
				}
			}
			env.trace.sharing(locale.T(appLang, "chat:steps.guide", map[string]any{"sections": listIn(appLang, sections)}))
		}
		if a.memoryOn(ctx, conversationID) && (opts == nil || opts.Memory) && profile.Orchestration.Memory != "off" && !public {
			if mems, err := a.Muninn.Relevant(ctx, message, memoryProject); err == nil {
				env.memories = mems
				env.trace.memories(mems)
				for _, m := range mems {
					if m.LocalOnly {
						env.markLocalOnly()
					}
				}
			}
		}
		// The services the person usually uses for this (#192).
		var services []string
		if opts == nil && !public && profile.Orchestration.Memory != "off" && mayReadOwnData(ctx) && a.memoryOn(ctx, conversationID) && a.LearningOn(ctx) {
			services = a.servicesOffered(profile)
			if usual, err := a.Muninn.UsualServices(ctx, message, services); err == nil && len(usual) > 0 {
				var ids []string
				for _, u := range usual {
					ids = append(ids, u.Service)
					run.Note("usualService", map[string]any{"service": a.serviceName(ctx, u.Service), "word": u.Word})
				}
				ctx = huginn.WithUsual(ctx, ids)
			}
		}
		if special != nil {
			env.adapter = special.adapter
			env.instructions = special.instructions
			env.knowledge = special.knowledge
		}
		var full string
		var metrics *pluginapi.GenerationMetrics
		var roleSteps []contracts.GenerationRoleStep
		var contextUsage map[string]any
		// A profile that enforces its topic checks the message first, and
		// an off-topic one gets the set reply without the full answer (#345).
		held := false
		if reply, ok := env.holdOffTopic(ctx, message); ok {
			held, full = true, reply
			ch <- pluginapi.ChatChunk{Content: reply}
			a.publish(ctx, events.New(events.ChatToken, map[string]any{
				"conversation_id": conversationID,
				"content":         reply,
			}))
			ch <- pluginapi.ChatChunk{Done: true}
		}
		// Quiet retries when the model fails before showing or changing
		// anything (spec §14, §26): first the same model on another
		// computer, then another model, up to the profile's retry count.
		// A turn that waits for its model tries that one again instead.
		var patience modelPatience
		if waits {
			ctx = withRoomWaiter(ctx, env.noteModelWait)
		}
		maxRetries := profile.Orchestration.Retries
		if maxRetries == 0 {
			maxRetries = 1
		}
		// A model that ends its turn without a word is asked once more
		// before the turn fails: it's rare, and a second try usually
		// answers (#1001).
		askedAgain := false
		for attempt := 0; !held; attempt++ {
			eventsCh, err := orch.Run(ctx, task, profile, env)
			if err != nil {
				runErr = codedError(err)
				code, params := contracts.ErrorCode(runErr)
				ch <- pluginapi.ChatChunk{Error: a.explainFailure(appLang, err.Error()), Code: code, Details: params, Done: true}
				return
			}
			retry := false
			for evt := range eventsCh {
				if evt.Error != "" {
					if ctx.Err() != nil {
						// Stopped: keep what was already written (§67).
						a.keepStopped(ctx, env, conversationID, full)
						ch <- pluginapi.ChatChunk{Done: true}
						go func(rest <-chan pluginapi.OrchestrationEvent) {
							for range rest {
							}
						}(eventsCh)
						return
					}
					if attempt < maxRetries && special == nil && profile.Orchestration.Fallback != "off" && recoverable(ctx, evt.Error, full, env) {
						failedID := firstNonEmpty(env.modelID(), modelID)
						failedNode, _ := env.roleNode(profiles.RolePrimary)
						if failedNode == "" {
							failedNode = a.Config.Get().NodeID
						}
						exclude := append(env.excludedNodes(), failedNode)
						if alt, ok := a.alternateNode(ctx, profile, profiles.RolePrimary, failedID, exclude); ok && !env.keepsLocal() {
							step := locale.T(appLang, "chat:steps.fallbackNode", map[string]any{"model": a.modelName(failedID), "failed": a.nodeDisplayName(failedNode), "computer": a.nodeDisplayName(alt)})
							run.Retried()
							run.Note("otherComputer", map[string]any{"computer": a.nodeDisplayName(alt), "model": a.modelName(failedID), "failed": a.nodeDisplayName(failedNode)})
							a.Logger.WarnContext(ctx, "chat model failed; retrying on another computer", "model", failedID, "failed_node", failedNode, "next_node", alt, "error", evt.Error)
							env.trace.recovered(step, "")
							env.retryElsewhere(failedNode)
							metrics, roleSteps, contextUsage = nil, nil, nil
							retry = true
							go func(rest <-chan pluginapi.OrchestrationEvent) {
								for range rest {
								}
							}(eventsCh)
							break
						}
						if waits {
							// Tried again below.
						} else if exactModel(ctx) {
							a.Logger.WarnContext(ctx, "named model failed; not trying another, since the request named it", "model", failedID, "error", evt.Error)
						} else if next, step, notice, ok := a.fallback(ctx, env.trace.lang, failedID, evt.Error, profile.Orchestration.FallbackModels); ok {
							run.Retried()
							run.Note("otherModel", map[string]any{"model": a.modelName(failedID)})
							a.Logger.WarnContext(ctx, "chat model failed; retrying on another model", "failed", failedID, "next", next.ID, "error", evt.Error)
							a.noteModelFailed(failedID)
							env.trace.recovered(step, notice)
							profile = a.withModelTools(ctx, applyExecutionPolicy(withChatModel(profile, next.ID), execution), next.ID)
							env.switchModel(profile, next.ID)
							a.publish(ctx, events.New(events.ChatModelRouted, map[string]any{
								"conversation_id": conversationID,
								"model_id":        next.ID,
								"model_name":      huginn.Name(next),
								"reason":          step,
								"fallback":        true,
							}))
							metrics, roleSteps, contextUsage = nil, nil, nil
							retry = true
							go func(rest <-chan pluginapi.OrchestrationEvent) {
								for range rest {
								}
							}(eventsCh)
							break
						}
					}
					if waits && recoverable(ctx, evt.Error, full, env) {
						failedID := firstNonEmpty(env.modelID(), modelID)
						if pause, ok := patience.next(evt.Error, a.fitsAlone(ctx, failedID), time.Now()); ok {
							run.Retried()
							a.Logger.WarnContext(ctx, "chat model failed; waiting to try it again", "model", failedID, "in", pause, "error", evt.Error)
							go func(rest <-chan pluginapi.OrchestrationEvent) {
								for range rest {
								}
							}(eventsCh)
							if modelhealth.OutOfMemory(evt.Error) && env.ranLocally() {
								a.unloadIdleFor(ctx, failedID)
							}
							env.noteModelWait("waiting", failedID, nil)
							if !pauseFor(ctx, pause) {
								a.keepStopped(ctx, env, conversationID, full)
								ch <- pluginapi.ChatChunk{Done: true}
								return
							}
							env.noteModelWait("done", failedID, nil)
							env.tryAgain()
							metrics, roleSteps, contextUsage = nil, nil, nil
							retry = true
							break
						}
					}
					if _, healthFailure := modelhealth.Parse(evt.Error); healthFailure && full != "" {
						if conversationID != "" {
							if saveChat, _ := a.Settings.GetBool(ctx, "save_chat_history", true); saveChat {
								_, _ = env.saveAnswer(ctx, conversationID, full, nil)
							}
						}
					}
					runErr = codedChatError(evt.Error)
					ch <- pluginapi.ChatChunk{Error: a.explainFailure(appLang, evt.Error), Done: true}
					return
				}
				if evt.Type == "agent.completed" && evt.Role != "" {
					// Each role that finished: the planner, each worker, the
					// reviewer, and the model that wrote the answer.
					step := roleStepFromEvent(a, profile, evt)
					if step.NodeID == "" {
						if id, ok := env.roleNode(evt.Role); ok {
							step.NodeID = id
							step.NodeName = a.nodeDisplayName(id)
						}
					}
					if step.ModelID == "" {
						if mid, ok := env.roleModel(evt.Role); ok {
							step.ModelID = mid
						}
					}
					replaced := false
					for i := range roleSteps {
						if roleSteps[i].Role == step.Role {
							roleSteps[i] = step
							replaced = true
							break
						}
					}
					if !replaced {
						roleSteps = append(roleSteps, step)
					}
				}
				if evt.Metrics != nil {
					metrics = evt.Metrics
				}
				if copied := copyContextUsage(evt.Payload); copied != nil {
					contextUsage = copied
				}
				// The answer as it's written, and what takes its place (#1006).
				// The orchestrator has already taken out what isn't for show.
				if evt.Type == "agent.delta" || evt.Type == "agent.replace" {
					if full == "" && env.trace != nil && evt.Content != "" {
						if thinking := env.trace.thinking(); thinking != "" {
							ch <- pluginapi.ChatChunk{Reasoning: thinking}
						}
					}
					replace := evt.Type == "agent.replace"
					if replace {
						full = ""
					}
					full += evt.Content
					ch <- pluginapi.ChatChunk{Content: evt.Content, Replace: replace}
					a.publish(ctx, events.New(events.ChatToken, map[string]any{
						"conversation_id": conversationID,
						"content":         evt.Content,
						"replace":         replace,
					}))
					continue
				}
				if evt.Content != "" && evt.Type != "agent.completed" {
					visible := tools.VisibleText(evt.Content)
					if visible == "" {
						continue
					}
					// The model's thinking goes first, for API callers who
					// ask for it (#701); the chat and apps read it from the
					// saved answer instead.
					if full == "" && env.trace != nil {
						if thinking := env.trace.thinking(); thinking != "" {
							ch <- pluginapi.ChatChunk{Reasoning: thinking}
						}
					}
					full += visible
					ch <- pluginapi.ChatChunk{Content: visible}
					a.publish(ctx, events.New(events.ChatToken, map[string]any{
						"conversation_id": conversationID,
						"content":         visible,
					}))
				}
				if evt.Done && full == "" && !held && ctx.Err() == nil {
					// The model wrote nothing (#553): a file a tool made is still the
					// answer, with a line saying so; with nothing at all, the turn
					// failed, rather than ending as if it answered.
					if m := env.trace.meta(); m != nil && len(m.Files) > 0 {
						full = locale.T(appLang, "chat:answer.madeOnly", nil)
						ch <- pluginapi.ChatChunk{Content: full}
						a.publish(ctx, events.New(events.ChatToken, map[string]any{"conversation_id": conversationID, "content": full}))
					} else if !askedAgain && recoverable(ctx, "", full, env) {
						askedAgain = true
						run.Retried()
						a.Logger.WarnContext(ctx, "chat model wrote nothing; asking again", "model", env.modelID())
						metrics, roleSteps, contextUsage = nil, nil, nil
						retry = true
						go func(rest <-chan pluginapi.OrchestrationEvent) {
							for range rest {
							}
						}(eventsCh)
						break
					} else {
						runErr = contracts.NewError("EMPTY_ANSWER", map[string]any{"model_id": env.modelID()}, errors.New("the model didn't write an answer"))
						ch <- pluginapi.ChatChunk{Error: locale.T(appLang, "errors:EMPTY_ANSWER", map[string]any{"model_id": env.modelID()}), Code: "EMPTY_ANSWER", Details: map[string]any{"model_id": env.modelID()}, Done: true}
						return
					}
				}
				if evt.Done {
					ch <- pluginapi.ChatChunk{Done: true, Metrics: metrics}
				}
			}
			if !retry {
				break
			}
		}
		if full != "" && !held {
			env.trace.noticeIfNone(a.smallModelNotice(ctx, env.trace.lang, env.trace.dataKind(), env.modelID(), routeReason != ""))
		}
		if ctx.Err() != nil {
			// Stopped after the model finished speaking but before the turn
			// was saved: keep it as a stopped answer (§67).
			a.keepStopped(ctx, env, conversationID, full)
			return
		}
		if contextUsage != nil {
			contextUsage["limit"] = env.ContextLimit()
			// What the window reserves in memory, when the model ran here.
			if _, memory, ok := a.localContext(ctx, env.modelID()); ok && memory > 0 {
				contextUsage["memory_bytes"] = memory
			}
			env.mu.Lock()
			if env.summarized > 0 {
				contextUsage["summarized_messages"] = env.summarized
			}
			env.mu.Unlock()
		}
		// The answer keeps its context reading, so the gauge shows it when the
		// chat is opened again.
		answerMeta := withContextUsage(env.trace.meta(), contextUsage)
		// A model that would have answered this better, to install (#707).
		if full != "" && !held && (answerMeta == nil || answerMeta.Setup == nil) && ctx.Err() == nil {
			env.mu.Lock()
			longChat := env.summarized > 0
			env.mu.Unlock()
			if offer := a.modelOffer(ctx, conversationID, appLang, offerSignals{
				message: message, kind: offerKind, effort: huginn.EffortFrom(ctx), lang: offerLang, weakLang: offerWeak,
				dataKind: env.trace.dataKind(), longChat: longChat, answered: env.modelID(),
			}); offer != nil {
				if answerMeta == nil {
					answerMeta = &contracts.MessageMeta{Contract: contracts.ContractVersion}
				}
				answerMeta.Setup = offer
			}
		}
		// And where it ran, when every step ran here (#317).
		if env.ranLocally() {
			answerMeta = withDevice(answerMeta, a.localAcceleration(ctx, env.modelID()))
		}
		// And which model answered on which computer (toskar-apps#447).
		if full != "" {
			answerMeta = a.withAnsweredBy(answerMeta, env)
		}
		if conversationID != "" && full != "" {
			saveChat, _ := a.Settings.GetBool(ctx, "save_chat_history", true)
			msgID := ""
			if saveChat {
				msg, _ := env.saveAnswer(ctx, conversationID, full, answerMeta)
				msgID = msg.ID
			}
			if background && asked.Err() != nil && ctx.Err() == nil {
				if researchInBackground(ctx, conversationID) {
					a.researchReadyNotice(ctx, conversationID, convTitle)
				} else if env.waitedForModel() {
					a.answerReadyNotice(ctx, conversationID, convTitle)
				}
			}
			// Asking each linked site waits on none of them (#209).
			if msgID != "" && a.mayCheckLinks(ctx, profile, env.keepsLocal()) {
				go a.checkAnswerLinks(context.WithoutCancel(ctx), appLang, conversationID, msgID, full)
			}
			a.recordGeneration(ctx, profile, conversationID, convTitle, msgID, env.modelID(), metrics, roleSteps)
		} else if metrics != nil || len(roleSteps) > 0 {
			a.recordGeneration(ctx, profile, conversationID, convTitle, "", env.modelID(), metrics, roleSteps)
		}
		runStatus = runlog.StatusCompleted
		if len(services) > 0 && !held {
			if err := a.Muninn.LearnServices(ctx, message, servicesUsed(run.ToolsUsed()), services); err != nil && a.Logger != nil {
				a.Logger.WarnContext(ctx, "learn which services are used", "error", err)
			}
		}
		if metrics != nil {
			run.Context(metrics.PromptTokens, env.ContextLimit())
		}
		payload := map[string]any{"conversation_id": conversationID}
		if ms, ok := env.pipelineMS(); ok {
			run.Pipeline(time.Duration(ms) * time.Millisecond)
			payload["pipeline_ms"] = ms
			a.Logger.Debug("chat pipeline overhead", "conversation_id", conversationID, "ms", ms)
		}
		if answerMeta != nil {
			payload["meta"] = answerMeta
			if opts != nil && opts.Meta != nil {
				opts.Meta(answerMeta)
			}
		}
		if metrics != nil {
			payload["metrics"] = metrics
			payload["model_id"] = env.modelID()
		}
		if contextUsage != nil {
			payload["context"] = contextUsage
		}
		// Summarize with the model that answered, only when it ran here, so a
		// turn placed on a paired computer never loads a model on this one.
		if conversationID != "" && full != "" && env.ranLocally() {
			a.summarizeLater(ctx, conversationID, env.modelID(), env.ContextLimit())
			a.learnLater(ctx, conversationID, env.modelID(), memoryProject, message)
		}
		if len(roleSteps) > 0 {
			payload["role_steps"] = roleSteps
			payload["cross_machine"] = distinctNodeCount(roleSteps) > 1
		}
		a.publish(ctx, events.New(events.ChatComplete, payload))
	}()
	return ch, nil
}

func roleStepFromEvent(a *App, profile profiles.Profile, evt pluginapi.OrchestrationEvent) contracts.GenerationRoleStep {
	modelID := evt.ModelID
	if modelID == "" {
		for _, r := range profile.Roles {
			if r.Role == evt.Role && r.ModelID != "" {
				modelID = r.ModelID
				break
			}
		}
	}
	step := contracts.GenerationRoleStep{
		Role:     evt.Role,
		NodeID:   evt.NodeID,
		NodeName: a.nodeDisplayName(evt.NodeID),
		ModelID:  modelID,
	}
	if evt.Metrics != nil {
		step.PromptTokens = evt.Metrics.PromptTokens
		step.CompletionTokens = evt.Metrics.CompletionTokens
		step.TotalTokens = evt.Metrics.TotalTokens
		step.TTFTMs = evt.Metrics.TTFTMs
		step.PromptMs = evt.Metrics.PromptMs
		step.EvalMs = evt.Metrics.EvalMs
		step.TotalMs = evt.Metrics.TotalMs
		step.PromptTokPerSec = evt.Metrics.PromptTokPerSec
		step.EvalTokPerSec = evt.Metrics.EvalTokPerSec
	}
	return step
}

// withContextUsage adds a turn's context reading to the answer's metadata,
// making metadata for an answer that has nothing else to keep.
func withContextUsage(meta *contracts.MessageMeta, usage map[string]any) *contracts.MessageMeta {
	if usage == nil {
		return meta
	}
	b, err := json.Marshal(usage)
	if err != nil {
		return meta
	}
	var cu contracts.ContextUsage
	if json.Unmarshal(b, &cu) != nil || (cu.PromptTokens <= 0 && cu.Instructions+cu.Tools+cu.Conversation+cu.ToolResults <= 0) {
		return meta
	}
	if meta == nil {
		meta = &contracts.MessageMeta{Contract: contracts.ContractVersion}
	}
	meta.Context = &cu
	return meta
}

// withDevice adds the backend and device that ran an answer to its
// metadata, making metadata for an answer that has nothing else to keep.
func withDevice(meta *contracts.MessageMeta, acc *pluginapi.Acceleration) *contracts.MessageMeta {
	backend, device := accelerationLabel(acc)
	if backend == "" {
		return meta
	}
	if meta == nil {
		meta = &contracts.MessageMeta{Contract: contracts.ContractVersion}
	}
	meta.Backend, meta.Device = backend, device
	return meta
}

// withAnsweredBy names the model that wrote an answer and the computer it
// ran on, so a client can show "Llama 3.2 1B on Studio" under it
// (toskar-apps#447). The computer is left out when the turn's steps ran on
// more than one computer.
func (a *App) withAnsweredBy(meta *contracts.MessageMeta, env *chatExecEnv) *contracts.MessageMeta {
	modelID := env.modelID()
	if modelID == "" {
		return meta
	}
	if meta == nil {
		meta = &contracts.MessageMeta{Contract: contracts.ContractVersion}
	}
	meta.Model = a.modelName(modelID)
	if node, ok := env.answerNode(); ok {
		meta.Computer = a.nodeDisplayName(node)
	}
	return meta
}

func copyContextUsage(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	raw, ok := payload["context"].(map[string]any)
	if !ok || raw == nil {
		return nil
	}
	out := make(map[string]any, len(raw))
	for key, value := range raw {
		out[key] = value
	}
	return out
}

func distinctNodeCount(steps []contracts.GenerationRoleStep) int {
	seen := map[string]struct{}{}
	for _, s := range steps {
		if s.NodeID != "" {
			seen[s.NodeID] = struct{}{}
		}
	}
	return len(seen)
}

func (a *App) recordGeneration(
	ctx context.Context,
	profile profiles.Profile,
	conversationID, conversationTitle, messageID, modelID string,
	metrics *pluginapi.GenerationMetrics,
	roleSteps []contracts.GenerationRoleStep,
) {
	if a.Metrics == nil {
		return
	}
	if metrics == nil && len(roleSteps) == 0 {
		return
	}
	run := contracts.GenerationRun{
		ConversationID:    conversationID,
		ConversationTitle: conversationTitle,
		MessageID:         messageID,
		ProfileID:         profile.ID,
		ProfileName:       profile.Name,
		ModelID:           modelID,
		RuntimeID:         a.runtimeOf(modelID),
		RoleSteps:         roleSteps,
		CreatedAt:         time.Now().UTC(),
	}
	if metrics != nil {
		run.PromptTokens = metrics.PromptTokens
		run.CompletionTokens = metrics.CompletionTokens
		run.TotalTokens = metrics.TotalTokens
		run.TTFTMs = metrics.TTFTMs
		run.PromptMs = metrics.PromptMs
		run.EvalMs = metrics.EvalMs
		run.TotalMs = metrics.TotalMs
		run.PromptTokPerSec = metrics.PromptTokPerSec
		run.EvalTokPerSec = metrics.EvalTokPerSec
		run.DraftTokens = metrics.DraftTokens
		run.DraftAccepted = metrics.DraftAccepted
	}
	// Tag the reply with the device that produced it, when every step ran
	// on this computer.
	local := a.Config.Get().NodeID
	here := true
	for _, s := range roleSteps {
		if s.NodeID != "" && s.NodeID != local {
			here = false
		}
	}
	if here {
		run.Backend, run.Device = accelerationLabel(a.localAcceleration(ctx, modelID))
	}
	if _, err := a.Metrics.Insert(ctx, run); err != nil {
		a.Logger.WarnContext(ctx, "record generation metrics", "error", err)
	}
}

// HandleHTTPChat serves POST /api/v1/chat with optional SSE streaming.
func (a *App) HandleHTTPChat(w http.ResponseWriter, r *http.Request, conversationID, profileID, modelID, message string, stream bool, execution string) error {
	ch, err := a.RunChat(r.Context(), profileID, conversationID, message, stream, modelID, execution)
	if err != nil {
		if code, _ := contracts.ErrorCode(err); code == "" {
			if code, params := chatErrorCode(err.Error()); code != "" {
				return contracts.NewError(code, params, err)
			}
		}
		return err
	}
	if !stream {
		var content string
		var metrics *pluginapi.GenerationMetrics
		for chunk := range ch {
			if chunk.Error != "" {
				if chunk.Code != "" {
					return contracts.NewError(chunk.Code, chunk.Details, errString(chunk.Error))
				}
				return codedChatError(chunk.Error)
			}
			content += chunk.Content
			if chunk.Metrics != nil {
				metrics = chunk.Metrics
			}
		}
		w.Header().Set("Content-Type", "application/json")
		out := contracts.ChatAnswer{Content: content}
		if metrics != nil {
			m := contracts.GenerationMetrics(*metrics)
			out.Metrics = &m
		}
		return json.NewEncoder(w).Encode(out)
	}
	var calls <-chan contracts.ClientToolCall
	if t := clienttools.From(r.Context()); t != nil {
		calls = t.Calls()
	}
	return writeChatStreamCalls(w, ch, calls)
}

// writeChatStream sends a chat's chunks as server-sent events: token, done,
// and for a failure error_code then error. done waits for the channel to
// close, which is after the answer is saved, so a client that reads the
// chat on done finds it there (#707: an offer for a better model is worked
// out after the model finishes, before the answer is saved).
func writeChatStream(w http.ResponseWriter, ch <-chan pluginapi.ChatChunk) error {
	return writeChatStreamCalls(w, ch, nil)
}

// writeChatStreamCalls is writeChatStream that also sends a tool_call event
// for each call of the app's own tools (#1593); the turn waits for its
// result.
func writeChatStreamCalls(w http.ResponseWriter, ch <-chan pluginapi.ChatChunk, calls <-chan contracts.ClientToolCall) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return fmt.Errorf("streaming unsupported")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	var done contracts.ChatDone
stream:
	for {
		var chunk pluginapi.ChatChunk
		select {
		case call := <-calls:
			data, _ := json.Marshal(call)
			fmt.Fprintf(w, "event: tool_call\ndata: %s\n\n", data)
			flusher.Flush()
			continue
		case c, open := <-ch:
			if !open {
				break stream
			}
			chunk = c
		}
		if chunk.Error != "" {
			// error_code comes first, so a client that knows it shows the
			// error in the App language; older clients ignore it and show
			// the text in error. Every error has a code (#588): its own,
			// one recognized from its text, or CHAT_FAILED.
			code, params := chunk.Code, chunk.Details
			if code == "" {
				code, params = chatErrorCode(chunk.Error)
			}
			if code == "" {
				code, params = "CHAT_FAILED", nil
			}
			data, _ := json.Marshal(contracts.ErrorBody{Code: code, Message: chunk.Error, Details: params})
			fmt.Fprintf(w, "event: error_code\ndata: %s\n\n", data)
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", chunk.Error)
			flusher.Flush()
			return nil
		}
		if chunk.Replace {
			data, _ := json.Marshal(contracts.ChatToken{Content: chunk.Content})
			fmt.Fprintf(w, "event: replace\ndata: %s\n\n", data)
			flusher.Flush()
		} else if chunk.Content != "" {
			data, _ := json.Marshal(contracts.ChatToken{Content: chunk.Content})
			fmt.Fprintf(w, "event: token\ndata: %s\n\n", data)
			flusher.Flush()
		}
		if chunk.Done && chunk.Metrics != nil {
			m := contracts.GenerationMetrics(*chunk.Metrics)
			done.Metrics = &m
		}
	}
	// Every stream ends with done or error (#588), so a client can tell a
	// reply that was cut off from one that finished, as when a stopped run
	// closes without a last chunk.
	data, _ := json.Marshal(done)
	fmt.Fprintf(w, "event: done\ndata: %s\n\n", data)
	flusher.Flush()
	return nil
}

// deleteProfile removes a profile, and when it started new chats, they go
// back to General Assistant rather than a profile that's gone.
func (a *App) deleteProfile(ctx context.Context, id string) error {
	if err := a.Profiles.Delete(ctx, id); err != nil {
		return err
	}
	if def, _ := a.Settings.GetString(ctx, "default_profile_id", ""); def == id {
		_ = a.Settings.Set(ctx, "default_profile_id", "")
	}
	return nil
}

// defaultProfileID is the profile a chat gets when none is named: the one
// chosen for new chats, or else General Assistant.
func (a *App) defaultProfileID(ctx context.Context) string {
	items, err := a.Profiles.List(ctx)
	if err != nil || len(items) == 0 {
		return ""
	}
	byID := make(map[string]profiles.Profile, len(items))
	for _, p := range items {
		byID[p.ID] = p
	}
	// The profile chosen for new chats, when it's still there.
	if a.Settings != nil {
		if id, _ := a.Settings.GetString(ctx, "default_profile_id", ""); id != "" {
			if _, ok := byID[id]; ok {
				return id
			}
		}
	}
	preferred := []string{profiles.PresetGeneral, profiles.PresetProgramming, profiles.PresetResearch}
	for _, id := range preferred {
		if p, ok := byID[id]; ok && len(p.Roles) > 0 {
			return p.ID
		}
	}
	for _, p := range items {
		if len(p.Roles) > 0 {
			return p.ID
		}
	}
	return items[0].ID
}

func (a *App) nodeDisplayName(nodeID string) string {
	cfg := a.Config.Get()
	if nodeID == "" || nodeID == cfg.NodeID {
		return cfg.NodeName
	}
	if a.Nodes == nil {
		return nodeID
	}
	list, err := a.Nodes.List(context.Background())
	if err != nil {
		return nodeID
	}
	for _, n := range list {
		if n.ID == nodeID {
			return n.Name
		}
	}
	return nodeID
}

// profileNeedsModelFill reports whether empty role model_ids would fail orchestrator validation.
func profileNeedsModelFill(p profiles.Profile) bool {
	for _, r := range p.Roles {
		if r.ModelID != "" {
			return false
		}
	}
	return true
}

// defaultInstalledModelID picks a concrete model for empty profile roles.
// Prefers the most recently used installed model; skips stub unless it is the only option.
func (a *App) defaultInstalledModelID(ctx context.Context) (string, error) {
	if a.Models == nil {
		return "", fmt.Errorf("no models manager")
	}
	list, err := a.Models.List(ctx)
	if err != nil {
		return "", err
	}
	var (
		best     string
		bestUsed time.Time
		stub     string
	)
	for _, m := range list {
		if m.Status != "installed" || huginn.Supporting(m) {
			continue
		}
		if m.ID == models.StubModelID {
			stub = m.ID
			continue
		}
		if m.LastUsedAt != nil && (best == "" || m.LastUsedAt.After(bestUsed)) {
			best = m.ID
			bestUsed = *m.LastUsedAt
			continue
		}
		if best == "" {
			best = m.ID
		}
	}
	if best != "" {
		return best, nil
	}
	if stub != "" {
		return stub, nil
	}
	return "", contracts.Errorf("NO_MODEL_INSTALLED", nil, "no installed models")
}

// withChatModel applies the chat's model to a profile for this turn: it
// writes the answer. The profile's other roles (planner, workers, reviewer,
// and the fast and coding models) keep their own models and computers; a
// role without a model uses the chat's.
func withChatModel(p profiles.Profile, modelID string) profiles.Profile {
	out := profiles.Normalize(p)
	if out.NodePolicy.Mode == "" {
		out.NodePolicy.Mode = "automatic"
	}
	out.OrchestratorID = "simple"
	roles := []contracts.ModelRole{{Role: profiles.RolePrimary, ModelID: modelID}}
	for _, r := range out.Roles {
		if r.Role == profiles.RolePrimary || (r.ModelID == "" && r.NodeID == "") {
			continue
		}
		roles = append(roles, r)
	}
	out.Roles = roles
	return out
}

// strategyNote is the chat:run.notes key describing a profile's strategy
// for run details (§35), or "".
func strategyNote(p profiles.Profile) string {
	switch p.Orchestration.Strategy {
	case profiles.StrategyTeam:
		return "team"
	case profiles.StrategySingle:
		return "single"
	}
	return ""
}

// applyExecutionPolicy maps Chat UI execution preference onto node_policy.
func withoutTools(p profiles.Profile) profiles.Profile {
	if len(p.Tools) == 0 {
		return p
	}
	toolsCopy := make([]contracts.ToolPolicy, len(p.Tools))
	for i, tool := range p.Tools {
		tool.Policy = tools.PolicyDeny
		toolsCopy[i] = tool
	}
	p.Tools = toolsCopy
	return p
}

func applyExecutionPolicy(p profiles.Profile, execution string) profiles.Profile {
	switch execution {
	case "local":
		p.NodePolicy.Mode = "prefer_local"
	case "automatic":
		p.NodePolicy.Mode = "automatic"
	}
	return p
}

type chatExecEnv struct {
	// trainingNoted is set once the turn's steps say this computer is
	// training.
	trainingNoted bool
	// asideNoted is set once they say a game or another program has a
	// computer's graphics card (#1363).
	asideNoted bool
	app        *App
	ctx        context.Context
	profile    profiles.Profile
	// offline is whether the profile keeps work on this computer, as set
	// before a request narrowed its tools; nil reads it from profile.
	offline        *bool
	modelOverride  string
	conversationID string
	taskID         string
	turnPrompt     string
	// adapter, instructions, and knowledge come from a specialized AI, on top
	// of the profile.
	adapter      string
	instructions string
	knowledge    []string
	// projectInstructions are the person's own for the chat's project
	// (#1136).
	projectInstructions string
	// sharedProject says someone else made the project and shared it, so
	// its instructions aren't the person's own (#1364).
	sharedProject bool
	// trace records sources and steps for the answer.
	trace *turnTrace
	// memories are the persistent memories relevant to this turn.
	memories []muninn.Memory
	// opts are an API request's choices for this turn, or nil (§62).
	opts *turnopts.Options
	// guide is excerpts from the user guide for a question about Yggdrasil.
	guide string
	// capabilities are inventory facts for a question about what
	// Yggdrasil can do (§37).
	capabilities string
	// excluded are computers the turn no longer uses, because the model
	// failed there (§20, Execution).
	excluded []string
	// waited is set once the turn had to wait for its model.
	waited bool
	// localOnly is set once the turn uses a memory or knowledge source
	// marked this computer only, so it is never sent elsewhere (§63).
	localOnly   bool
	keptLocally bool
	// responseLanguage is an automation's response language (§22), or ""
	// for the assistant language setting.
	responseLanguage string
	// attachments are the files attached to this message.
	attachments []artifacts.Artifact
	// pictures are the pictures and videos shown to the model with this
	// message, when it can see them (#191). look reads them once into images,
	// data URLs, and watched, what each video's frames are.
	pictures []artifacts.Artifact
	lookOnce sync.Once
	images   []string
	watched  map[string]string
	// summarized counts saved messages replaced by a summary this turn.
	summarized int
	// startedAt and firstGenerate measure the pipeline's overhead before
	// the first model call (AI experience spec §65).
	startedAt     time.Time
	firstGenerate time.Time

	mu sync.Mutex
	// turnMessageID is the saved question this turn answers (#447): the
	// answer goes under it, and the model is sent the chat up to it.
	turnMessageID string
	// checkModelNoted is set once the run trace says which model checked
	// the topic (#457).
	checkModelNoted bool
	lastModel       string
	roleNodes       map[string]string
	roleModels      map[string]string
	usedNodes       []string
	// agentModels are a swarm's agents' models, by role, such as a race's
	// (#1135); swarm is the turn's swarm while its agents run.
	agentModels map[string]string
	swarm       *swarmState
}

func (e *chatExecEnv) modelID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastModel
}

func (e *chatExecEnv) ContextLimit() int {
	catalog := 0
	id := e.modelOverride
	if id == "" {
		id = e.modelID()
	}
	// A model running here reports its real window; the catalog is a guess
	// that can differ from what llama-server was started with (#230).
	if e.app != nil && e.ctx != nil {
		if window, _, ok := e.app.localContext(e.ctx, id); ok {
			return window
		}
	}
	if id != "" && e.app != nil && e.app.Models != nil {
		if entry, ok := e.app.Models.Catalog().Get(id); ok {
			catalog = entry.Context
		}
	}
	return llamacpp.ContextWindow(catalog)
}

// ReplyReserve is the room this turn leaves for its answer (#840): what the
// request asked for with max_tokens, or more for a model that thinks first,
// unless thinking is off for the turn.
func (e *chatExecEnv) ReplyReserve(ctx context.Context) int {
	opts := pluginapi.AnswerOptionsFrom(ctx)
	id := e.modelOverride
	if id == "" {
		id = e.modelID()
	}
	thinking := false
	if id != "" && e.app != nil && e.app.Models != nil && !e.app.thinkingOff(id, opts) {
		thinking = e.app.Models.Thinks(ctx, id)
	}
	return contextusage.ReplyReserve(e.ContextLimit(), opts.MaxTokens, thinking)
}

// TokenCounter counts with the tokenizer of the model a role uses, while it
// runs on this computer, and estimates otherwise (§66).
func (e *chatExecEnv) TokenCounter(ctx context.Context, role string) contextusage.Counter {
	if e.app == nil {
		return nil
	}
	return e.app.tokenCounter(ctx, e.modelForRole(role))
}

func (e *chatExecEnv) PriorMessages(ctx context.Context) []pluginapi.ChatMessage {
	if e.conversationID == "" && e.opts != nil {
		// An API caller sends the whole conversation each time (§62).
		return e.opts.History
	}
	if e.conversationID == "" || e.app == nil || e.app.Conversations == nil {
		return nil
	}
	// The chat up to this turn's question, whichever versions are shown
	// elsewhere (#447).
	var stored []contracts.Message
	var err error
	if e.turnMessageID != "" {
		stored, err = e.app.Conversations.PathTo(ctx, e.conversationID, e.turnMessageID)
	} else {
		stored, err = e.app.Conversations.ListMessages(ctx, e.conversationID)
	}
	if err != nil {
		return nil
	}
	all := contextusage.WithoutCurrentTurn(stored, e.turnPrompt)
	// Older messages may be replaced by Muninn's summary; all of them stay
	// saved. A chat kept verbatim never is (#342).
	if e.app.Muninn == nil || e.app.compactOff(ctx, e.conversationID) {
		return all
	}
	prior := e.withSummary(ctx, all, stored)
	// When this turn wouldn't fit, compact first rather than leave the
	// oldest messages out with nothing covering them (#342).
	if e.overflows(ctx, prior) && e.compactNow(ctx, stored) {
		prior = e.withSummary(ctx, all, stored)
	}
	return prior
}

// withSummary puts the chat's summary in place of the messages it covers.
func (e *chatExecEnv) withSummary(ctx context.Context, prior []pluginapi.ChatMessage, stored []contracts.Message) []pluginapi.ChatMessage {
	sum, ok, err := e.app.Muninn.GetSummary(ctx, e.conversationID)
	if err != nil || !ok {
		return prior
	}
	out, n := muninn.WithSummary(prior, stored, &sum)
	e.mu.Lock()
	e.summarized = n
	e.mu.Unlock()
	return out
}

// overflowShare is how much of the room the model's window leaves the
// earlier messages may fill before the turn compacts first; the rest is
// for instructions and tools, not known here.
const overflowShare = 0.8

// overflows reports earlier messages too long for this turn's model.
func (e *chatExecEnv) overflows(ctx context.Context, prior []pluginapi.ChatMessage) bool {
	limit := e.ContextLimit()
	if limit <= 0 {
		return false
	}
	count := e.TokenCounter(ctx, "chat")
	used := 0
	for _, m := range prior {
		n, _ := count.Count(m.Content)
		used += n
	}
	return used > int(overflowShare*float64(contextusage.Room(limit, e.ReplyReserve(ctx), count, e.turnPrompt)))
}

// compactNow summarizes the chat before this turn's answer, saying so in
// its progress, and reports whether it did.
func (e *chatExecEnv) compactNow(ctx context.Context, stored []contracts.Message) bool {
	modelID := e.modelID()
	if e.app.summarizer == nil || e.app.stubInference || !usableForCompact(modelID) {
		return false
	}
	e.app.publish(ctx, events.New("chat.compacting", map[string]any{"conversation_id": e.conversationID}))
	e.progress("compacting", map[string]any{"conversation_id": e.conversationID})
	ran, err := e.app.summarizer.RunWith(ctx, e.app.compactJob(ctx, modelID, true), e.conversationID, stored, e.ContextLimit())
	if err != nil {
		e.app.Logger.WarnContext(ctx, "compact before the answer", "conversation_id", e.conversationID, "error", err)
		return false
	}
	if ran {
		e.app.publish(ctx, events.New("chat.summarized", map[string]any{"conversation_id": e.conversationID}))
	}
	return ran
}

// pipelineMS is the time from receiving the message to the first model call.
func (e *chatExecEnv) pipelineMS() (int64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.startedAt.IsZero() || e.firstGenerate.IsZero() {
		return 0, false
	}
	return e.firstGenerate.Sub(e.startedAt).Milliseconds(), true
}

// ranLocally reports whether every role in this turn ran on this computer.
func (e *chatExecEnv) ranLocally() bool {
	local := ""
	if e.app != nil && e.app.Config != nil {
		local = e.app.Config.Get().NodeID
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range e.roleNodes {
		if id != "" && id != local {
			return false
		}
	}
	return true
}

// answerNode is the one computer every step of this turn ran on, "" for
// this one; false when steps ran on more than one.
func (e *chatExecEnv) answerNode() (string, bool) {
	local := ""
	if e.app != nil && e.app.Config != nil {
		local = e.app.Config.Get().NodeID
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	nodes := map[string]bool{}
	for _, id := range e.roleNodes {
		if id == local {
			id = ""
		}
		nodes[id] = true
	}
	if len(nodes) > 1 {
		return "", false
	}
	for id := range nodes {
		return id, true
	}
	return "", true
}

func (e *chatExecEnv) roleNode(role string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id, ok := e.roleNodes[role]
	return id, ok
}

func (e *chatExecEnv) roleModel(role string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id, ok := e.roleModels[role]
	return id, ok
}

func (e *chatExecEnv) Generate(ctx context.Context, role string, messages []pluginapi.ChatMessage) (<-chan pluginapi.ChatChunk, error) {
	modelID := e.modelForRole(role)
	e.mu.Lock()
	e.lastModel = modelID
	if e.firstGenerate.IsZero() {
		e.firstGenerate = time.Now()
	}
	e.mu.Unlock()
	nodeID, err := e.NodeForRole(role)
	if err != nil {
		return nil, err
	}
	nodeID = e.keepLocalIfNeeded(role, nodeID)
	// Pictures go only to a model that can see them here; a fallback that
	// reads text only gets the text.
	if local := nodeID == "" || nodeID == e.app.Config.Get().NodeID; !local || !e.app.seesImages(modelID) {
		messages = withoutImages(messages)
	}
	e.app.Bus.Publish(events.New(events.ModelLoadStarted, e.app.loadStartedPayload(ctx, e.conversationID, modelID, nodeID, role)).During(ctx))
	if fromDevice(runlog.OriginFrom(ctx)) && (nodeID == "" || nodeID == e.app.Config.Get().NodeID) {
		e.app.noteDeviceUse(modelID)
	}
	started := time.Now()
	ranOn := nodeID
	if ranOn == "" {
		ranOn = e.app.Config.Get().NodeID
	}
	if p := e.app.previousTurn(e.conversationID); p != nil && p.NodeID == ranOn && p.ModelID == modelID {
		ctx = withFollowUp(ctx)
	}
	ch, err := e.app.generateOnNode(ctx, nodeID, modelID, role, e.adapter, messages)
	if err != nil {
		return nil, err
	}
	ch = e.app.rememberTurnPlace(ch, e.conversationID, ranOn, modelID)
	e.app.Bus.Publish(events.New(events.ModelLoadCompleted, map[string]any{
		"model_id": modelID, "node_id": nodeID, "role": role,
		"node_name": e.app.nodeDisplayName(nodeID),
	}).During(ctx))
	// Where the model ran, for the run trace, when it ran here.
	var acc *pluginapi.Acceleration
	if nodeID == "" || nodeID == e.app.Config.Get().NodeID {
		acc = e.app.localAcceleration(ctx, modelID)
	}
	return traceGeneration(runlog.From(ctx), ch, modelID, role, e.app.nodeDisplayName(nodeID), started, acc), nil
}

func (e *chatExecEnv) ExecuteTool(ctx context.Context, toolID string, args map[string]any) (map[string]any, error) {
	// A clip asked for longer than one clip is made as shots (#1382).
	var longer map[string]any
	if !e.app.clipsOnlyByComfy(e.profile) {
		toolID, args, longer = asLongerVideo(e.profile, e.turnPrompt, toolID, args)
	}
	policy := publicPolicy(e.profile, toolID, effectivePolicy(tools.PolicyForProfile(e.profile, toolID), toolID, e.trace != nil && e.trace.sawUntrusted()))
	meta := map[string]any{}
	if e.conversationID != "" {
		meta["conversation_id"] = e.conversationID
	}
	if e.taskID != "" {
		meta["task_id"] = e.taskID
	}
	// A swarm's agent asks as its own chat does, saying which swarm and
	// agent asks (#1135). Allow for this session stays with its chat.
	if ref, ok := swarm.AgentFrom(e.ctx); ok {
		meta["swarm_id"] = ref.SwarmID
		meta["agent"] = ref.Label
		meta["agent_number"] = ref.N
	}
	// A longer video's card says how long it will take here (#790).
	if tools.Canonical(toolID) == "video.shots" {
		for k, v := range e.app.shotsEstimate(args) {
			meta[k] = v
		}
	}
	ctx = artifacts.WithConversation(ctx, e.conversationID)
	ctx = withChatProfile(ctx, e.profile.ID)
	// A heavy tool may run on another computer, as the profile allows.
	ctx = remotetools.WithPolicy(ctx, e.profile.NodePolicy)
	// The profile's web limit (#345).
	args, err := limitWebArgs(e.profile.Topics, toolID, args)
	if err != nil {
		e.progress(events.ToolFailed, map[string]any{"tool_id": toolID, "error": err.Error()})
		return nil, err
	}
	ctx = withMediaTurn(ctx, e.profile, e.keepsLocal())
	args = withMediaQuality(e.profile.Orchestration.MediaQuality, toolID, args)
	// A clip length the person asked for, whatever the model passed (#789).
	args = withAskedLength(e.turnPrompt, toolID, args)
	// A picture or clip says how far it has got while it's made here (#706).
	ctx = imagegen.WithProgress(ctx, func(p imagegen.Progress) {
		e.Emit(events.ToolProgress, map[string]any{
			"tool_id": toolID, "stage": p.Stage, "step": p.Step, "steps": p.Steps, "seconds_left": p.SecondsLeft,
			"shot": p.Shot, "shots": p.Shots,
		})
	})
	e.progress(events.ToolStarted, map[string]any{"tool_id": toolID, "args": args})
	if started := turnopts.ToolStartFrom(ctx); started != nil {
		started(tools.Canonical(toolID))
	}
	toolStarted := time.Now()
	ctx = mcp.WithAnswers(ctx, func(ans mcp.ToolAnswer) { e.keepPage(ctx, ans) })
	result, err := e.app.Tools.Execute(ctx, toolID, args, policy, "chat requested tool", meta)
	if err == nil {
		result, err = limitWebResult(e.profile.Topics, toolID, result)
	}
	if err == nil && longer != nil && result != nil {
		if _, ok := result["limited"]; !ok {
			result["limited"] = longer
		}
	}
	runlog.From(ctx).ToolCall(tools.Canonical(toolID), time.Since(toolStarted), err != nil)
	if err == nil && e.trace != nil {
		e.trace.setProject(turnopts.ProjectFrom(ctx))
		e.trace.tool(toolID, args, result)
		// A picture or clip smaller or shorter than asked is said under
		// the answer, so nothing is cut back silently (#529).
		e.trace.noticeIfNone(mediaLimitNotice(e.trace.lang, toolID, result))
	}
	if err != nil {
		e.progress(events.ToolFailed, map[string]any{"tool_id": toolID, "error": err.Error()})
	} else {
		e.progress(events.ToolCompleted, map[string]any{"tool_id": toolID})
	}
	return result, err
}

func (e *chatExecEnv) Emit(eventType string, payload map[string]any) {
	if payload == nil {
		payload = map[string]any{}
	} else {
		cp := make(map[string]any, len(payload)+4)
		for k, v := range payload {
			cp[k] = v
		}
		payload = cp
	}
	if e.conversationID != "" {
		if _, ok := payload["conversation_id"]; !ok {
			payload["conversation_id"] = e.conversationID
		}
	}
	// A picture or clip made without GPU acceleration takes minutes; the
	// app says so while it waits.
	if eventType == "chat.making_media" && e.app != nil {
		kind, _ := payload["kind"].(string)
		if e.app.mediaSlow(kind) && !e.app.madeByComfy(e.profile, kind) {
			payload["slow"] = true
		}
	}
	if e.taskID != "" {
		if _, ok := payload["task_id"]; !ok {
			payload["task_id"] = e.taskID
		}
	}
	e.progress(eventType, payload)
	traceEvent(runlog.From(e.ctx), eventType, payload)
	if e.trace != nil {
		switch eventType {
		case simple.EventPlanCreated:
			steps, _ := payload["steps"].([]string)
			parallel, _ := payload["parallel"].(bool)
			e.trace.planned(len(steps), parallel)
		case simple.EventReasoning:
			// The answer's thinking is kept with it (#701).
			if state, _ := payload["state"].(string); state == "done" {
				if answer, _ := payload["answer"].(bool); answer {
					ms, _ := payload["ms"].(int64)
					text, _ := payload["text"].(string)
					e.trace.thought(ms, text)
				}
			}
		case simple.EventEffort:
			if chosen, _ := payload["chosen"].(string); chosen != "" && chosen != string(huginn.EffortAuto) {
				e.trace.effort(huginn.ParseEffort(chosen))
			}
		case simple.EventVerified:
			issues, _ := payload["issues"].(int)
			fixed, _ := payload["fixed"].(int)
			figures, _ := payload["figures"].([]string)
			e.trace.verified(issues, fixed, figures)
		case simple.EventUnconfirmedAction:
			e.trace.unconfirmedAction()
		case simple.EventCommandRemoved:
			e.trace.commandRemoved()
		case simple.EventCodeChecked:
			issues, _ := payload["issues"].(int)
			fixed, _ := payload["fixed"].(int)
			remaining, _ := payload["remaining"].([]string)
			e.trace.codeChecked(issues, fixed, remaining)
		case simple.EventLinksChecked:
			issues, _ := payload["issues"].(int)
			fixed, _ := payload["fixed"].(int)
			remaining, _ := payload["remaining"].([]string)
			e.trace.linksChecked(issues, fixed, remaining)
		case simple.EventDeliberateDraft:
			if status, _ := payload["status"].(string); status != "running" {
				role, _ := payload["role"].(string)
				node, _ := payload["node_id"].(string)
				final, _ := payload["final"].(string)
				text, _ := payload["text"].(string)
				chosen, _ := payload["chosen"].(bool)
				name := ""
				if node != "" {
					name = e.app.nodeDisplayName(node)
				}
				e.trace.draft(contracts.DeliberationDraft{Role: role, ModelID: e.modelForRole(role), NodeID: node, NodeName: name,
					Final: final, Text: text, Chosen: chosen, Failed: status == "failed"})
			}
		case simple.EventDeliberateCritique:
			draft, _ := payload["draft"].(int)
			critic, _ := payload["critic"].(string)
			failed, _ := payload["failed"].(bool)
			claims, _ := payload["claims"].([]string)
			disagreements, _ := payload["disagreements"].([]string)
			likely, _ := payload["likely_errors"].([]string)
			e.trace.critique(contracts.DeliberationCritique{Draft: draft, Critic: critic, Failed: failed,
				Claims: claims, Disagreements: disagreements, LikelyErrors: likely})
		case simple.EventDeliberateDone:
			outcome, _ := payload["outcome"].(string)
			final, _ := payload["final"].(string)
			drafts, _ := payload["drafts"].(int)
			agreeing, _ := payload["agreeing"].(int)
			var judge *contracts.DeliberationJudge
			if judged, _ := payload["judged"].(bool); judged {
				role, _ := payload["judge_role"].(string)
				node, _ := payload["judge_node"].(string)
				judge = &contracts.DeliberationJudge{Role: role, ModelID: e.modelForRole(role), NodeID: node}
				if node != "" {
					judge.NodeName = e.app.nodeDisplayName(node)
				}
			}
			e.trace.deliberated(outcome, final, drafts, agreeing, judge)
		case swarm.EventNote:
			// A swarm that ran as one agent says why under the answer (#1135).
			if code, _ := payload["reason"].(string); code != "" {
				e.trace.noticeIfNone(swarmNotice(e.trace.lang, code))
			}
		case simple.EventConsistency:
			found, _ := payload["found"].(int)
			fixed, _ := payload["fixed"].(int)
			remaining, _ := payload["remaining"].([]string)
			e.trace.consistencyChecked(found, fixed, remaining)
		}
	}
	if e.app.Tools != nil && (eventType == events.ToolParsed || eventType == events.ToolFailed) {
		toolID, _ := payload["tool_id"].(string)
		status := "parsed"
		if accepted, ok := payload["accepted"].(bool); ok && !accepted {
			status = "rejected"
		}
		if eventType == events.ToolFailed {
			status = "failed"
		}
		if sanitized, _ := payload["sanitized"].(bool); sanitized {
			status = "sanitized"
		}
		errText, _ := payload["error"].(string)
		format, _ := payload["format"].(string)
		e.app.Tools.Note(tools.Activity{
			ToolID:  toolID,
			Status:  status,
			Summary: format,
			Error:   errText,
		})
	}
	if eventType == events.OrchestrationRole || eventType == "orchestration.role" {
		if nodeID, ok := payload["node_id"].(string); ok && nodeID != "" {
			if _, has := payload["node_name"]; !has {
				payload["node_name"] = e.app.nodeDisplayName(nodeID)
			}
		}
	}
	e.app.publish(e.ctx, events.New(eventType, payload))
}

func (e *chatExecEnv) NodeForRole(role string) (string, error) {
	e.mu.Lock()
	if e.roleNodes == nil {
		e.roleNodes = map[string]string{}
	}
	if e.roleModels == nil {
		e.roleModels = map[string]string{}
	}
	if id, ok := e.roleNodes[role]; ok && id != "" {
		e.mu.Unlock()
		return id, nil
	}
	if e.adapter != "" && e.app.Config != nil {
		// The adapter file lives here, so a specialized AI never leaves this computer.
		local := e.app.Config.Get().NodeID
		e.roleNodes[role] = local
		e.mu.Unlock()
		e.noteTraining(local)
		return local, nil
	}
	avoid := append([]string(nil), e.usedNodes...)
	excludedHere := slices.Clone(e.excluded)
	e.mu.Unlock()

	modelID := e.modelForRole(role)
	// A swarm's agent runs where the coordinator placed it (#1135), unless
	// its model failed there.
	if ref, ok := swarm.AgentFrom(e.ctx); ok && ref.NodeID != "" && ref.ModelID == modelID && !slices.Contains(excludedHere, ref.NodeID) {
		e.mu.Lock()
		e.roleNodes[role], e.roleModels[role], e.lastModel = ref.NodeID, modelID, modelID
		e.mu.Unlock()
		return ref.NodeID, nil
	}
	// A model on the external server runs there, chosen explicitly, never
	// for a profile or a chat that keeps work here (#111).
	if external.IsModel(modelID) {
		if err := externalAllowed(e.profileOffline(), e.keepsLocal()); err != nil {
			return "", err
		}
		local := e.app.Config.Get().NodeID
		e.mu.Lock()
		e.roleNodes[role], e.roleModels[role], e.lastModel = local, modelID, modelID
		e.mu.Unlock()
		return local, nil
	}
	e.mu.Lock()
	excluded := append([]string(nil), e.excluded...)
	e.mu.Unlock()
	nodeID, aside, err := e.app.placeRoleNoting(withWaker(e.placementContext(), e.noteWaking), e.profile, role, modelID, avoid, excluded, false)
	if err != nil {
		return "", err
	}
	e.noteTraining(nodeID)
	e.noteAside(aside, nodeID)

	e.mu.Lock()
	e.roleNodes[role] = nodeID
	e.roleModels[role] = modelID
	e.lastModel = modelID
	seen := false
	for _, id := range e.usedNodes {
		if id == nodeID {
			seen = true
			break
		}
	}
	if !seen && nodeID != "" {
		e.usedNodes = append(e.usedNodes, nodeID)
	}
	e.mu.Unlock()
	return nodeID, nil
}

// placementContext tells placement this turn's estimated size and where
// the chat's last turn ran (#836): the chat so far, which that computer has
// cached, and the new message, with room for the instructions around it.
func (e *chatExecEnv) placementContext() context.Context {
	prev := e.app.previousTurn(e.conversationID)
	tokens := tokensOf(e.turnPrompt) + promptOverhead
	if prev != nil {
		tokens += prev.Tokens
	}
	return withPlacementRequest(e.ctx, placementRequest{promptTokens: tokens, previous: prev})
}

// promptOverhead is the tokens a turn's instructions and reference
// material are assumed to add to its message.
const promptOverhead = 1000

func (e *chatExecEnv) modelForRole(role string) string {
	if id := e.agentModel(role); id != "" {
		return id
	}
	if id := profiles.RoleModel(e.profile, role); id != "" {
		return id
	}
	if e.modelOverride != "" {
		return e.modelOverride
	}
	for _, r := range e.profile.Roles {
		if r.ModelID != "" {
			return r.ModelID
		}
	}
	return ""
}

// TurnInstructions returns trusted instructions for this turn: a specialized
// AI's system instructions. The simple orchestrator places them ahead of its
// own system prompt.
// nowLine tells the model the date where the person is, and their time
// zone, such as "Friday, October 2, 2026 (AKDT, UTC-08:00, America/Juneau)".
// It's in the system prompt, which comes before the whole chat, so it
// changes only once a day: with the minute in it, about 1 turn in 9 read
// the whole chat again instead of reusing the model server's cache
// (#1524). The time is in timeNote, next to the question.
func nowLine(now time.Time, loc *time.Location) string {
	t := clockAt(now, loc)
	return "The current date for the user: " + t.Format("Monday, January 2, 2006") + " (" + zoneOf(t, loc) +
		"). The time is given with their message. Use them for anything relative to now, such as \"today\", \"this Friday\", or \"in 3 hours\"."
}

// timeNote is the time where the person is, such as "5:42 PM AKDT",
// sent with their message, after everything the model server keeps.
func timeNote(now time.Time, loc *time.Location) string {
	t := clockAt(now, loc)
	return "(Current time for the user: " + t.Format("3:04 PM MST") + ", " + t.Format("Monday") + ".)"
}

func clockAt(now time.Time, loc *time.Location) time.Time {
	if now.IsZero() {
		now = time.Now()
	}
	return now.In(loc)
}

func zoneOf(t time.Time, loc *time.Location) string {
	zone := t.Format("MST, UTC-07:00")
	if name := loc.String(); name != "" && name != "Local" && name != "UTC" {
		zone += ", " + name
	}
	return zone
}

// TimeNote is the time where the person is, for the orchestrator to send
// with their message (#1524).
func (e *chatExecEnv) TimeNote(ctx context.Context) string {
	tctx := e.ctx
	if tctx == nil {
		tctx = ctx
	}
	return timeNote(e.startedAt, locale.TimeZone(tctx))
}

func (e *chatExecEnv) TurnInstructions(ctx context.Context, prompt string) string {
	var parts []string
	var location string
	public := publicAudience(e.profile)
	// A profile that talks with strangers starts with Toskar's own rules
	// for that (#667).
	if public {
		parts = append(parts, publicRules)
	}
	// The administrator's topic rules come first, and nothing after them
	// changes them (#345).
	if block := topicBlock(e.profile.Topics); block != "" {
		parts = append(parts, block)
	}
	// A medical or legal profile's answers show where they come from and
	// what the material doesn't cover (#232).
	if rules := practiceRules(e.profile.Practice); rules != "" {
		parts = append(parts, rules)
	}
	if s := strings.TrimSpace(e.instructions); s != "" {
		parts = append(parts, s)
	}
	// The person wrote the project's instructions, so they're trusted like
	// their style (#1136). Files, pages, and tool results the chat reads are
	// reference material, never added here.
	if s := strings.TrimSpace(e.projectInstructions); s != "" {
		heading := projectInstructionsHeading
		if e.sharedProject {
			heading = sharedInstructionsHeading
		}
		parts = append(parts, heading+s)
	}
	// How the person likes answers (§38): style only, never permission.
	if e.app != nil {
		// Not for strangers: the owner's style and location are theirs (#667).
		if block := e.app.personalBlock(ctx, e.sharedProject); block != "" && !public {
			parts = append(parts, block)
		}
		// The language to answer in (multilingual spec §11), from the
		// person's own message: a worker's prompt in a plan is the planner's.
		message := e.turnPrompt
		if strings.TrimSpace(message) == "" {
			message = prompt
		}
		// Where they are, only for a question about nearby places, the
		// weather, or directions (#210). It changes from message to
		// message, so it goes near the end, with the time.
		if !public {
			location = e.app.locationBlock(ctx, message)
		}
		parts = append(parts, e.app.replyLanguage(ctx, e.conversationID, message, e.responseLanguage).Instruction())
	}
	tctx := e.ctx
	if tctx == nil {
		tctx = ctx
	}
	// Which model is answering, so "which model are you" isn't answered
	// with another maker's name from the model's training (#1346).
	if line := e.modelLine(ctx); line != "" && !public {
		parts = append(parts, line)
	}
	// What Yggdrasil can do comes from its own inventory (§37).
	if e.capabilities != "" && !public {
		parts = append(parts, e.capabilities)
	}
	// So does how to use it: the user guide ships with Yggdrasil.
	if e.guide != "" && !public {
		parts = append(parts, e.guide)
	}
	// Memories come from the person, so they are trusted instructions.
	if block := muninn.Block(e.memories); block != "" && !public {
		parts = append(parts, block)
	}
	// An answer spoken aloud, in live voice mode (#795).
	if turnopts.SpokenFrom(tctx) {
		parts = append(parts, spokenStyle)
	} else if style := glanceStyle(runlog.OriginFrom(tctx).Client); style != "" {
		// An answer on a watch, or read aloud in a car, is the whole answer.
		parts = append(parts, style)
	}
	// The app calling the API holds a key to this computer, so its system
	// messages are trusted too. They cannot change what tools may do.
	if e.opts != nil && strings.TrimSpace(e.opts.System) != "" {
		parts = append(parts, "Instructions from the application using the API:\n"+strings.TrimSpace(e.opts.System))
	}
	if location != "" {
		parts = append(parts, location)
	}
	// The model has no clock: "this Friday" or "in 3 hours" needs the date
	// and time where the person is. The date goes last because it changes
	// each day; the minute goes with the question, so the system prompt
	// stays the same from turn to turn and the model server reuses its work
	// on the whole chat, which a live voice turn feels (#795, #1524).
	parts = append(parts, nowLine(e.startedAt, locale.TimeZone(tctx)))
	return strings.Join(parts, "\n\n")
}

// UserLocation is where the person said they are, in Personal settings,
// for a look-up of places near them (#1381). A profile that talks with
// strangers doesn't get it (#667).
func (e *chatExecEnv) UserLocation(ctx context.Context) string {
	if e.app == nil || publicAudience(e.profile) {
		return ""
	}
	return e.app.personalLocation(ctx)
}

// modelLine tells the model its own name, such as Qwen 3.5 4B, and that it
// runs in Toskar on the person's own computers (#1346). Empty when the
// model isn't known yet.
func (e *chatExecEnv) modelLine(ctx context.Context) string {
	id := e.modelForRole("assistant")
	if id == "" || e.app == nil || e.app.Models == nil {
		return ""
	}
	name := id
	if m, err := e.app.Models.Get(ctx, id); err == nil && strings.TrimSpace(m.DisplayName) != "" {
		name = m.DisplayName
	}
	return "You are the model " + name + ", running in Toskar on the person's own computers, not on a cloud service. " +
		"If asked which model you are or who made you, say you are " + name + ", running on their computer, and don't name another assistant or company as yourself."
}

// ReferenceMaterial returns connected knowledge for this turn. It is
// untrusted content (§58), so the orchestrator delivers it as labelled data
// next to the question, never in the system prompt.
func (e *chatExecEnv) ReferenceMaterial(ctx context.Context, prompt string) string {
	parts := []string{}
	for _, block := range []string{e.attachmentBlock(ctx, prompt), e.knowledgeBlock(ctx, prompt)} {
		if block != "" {
			parts = append(parts, block)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (e *chatExecEnv) knowledgeBlock(ctx context.Context, prompt string) string {
	ids := append(append([]string(nil), e.profile.KnowledgeSources...), e.knowledge...)
	if len(ids) == 0 || e.app == nil || e.app.Mimir == nil {
		return ""
	}
	if ref, ok := swarm.AgentFrom(ctx); ok && ref.Search != "" {
		// A swarm agent looks up its part, not its instructions (#1182).
		prompt = ref.Search
	}
	// The profile may be what lets this person use a source (#1364).
	ctx = withChatProfile(ctx, e.profile.ID)
	hits, err := e.app.Mimir.Search(ctx, mimir.SearchInput{Query: prompt, SourceIDs: ids})
	if err != nil {
		e.Emit("knowledge.failed", map[string]any{"error": err.Error()})
		return ""
	}
	names := []string{}
	seen := map[string]bool{}
	for _, h := range hits {
		if !seen[h.SourceName] {
			seen[h.SourceName] = true
			names = append(names, h.SourceName)
		}
	}
	e.markLocalSources(ctx, hits)
	e.Emit("knowledge.retrieved", map[string]any{"passages": len(hits), "sources": names})
	if e.trace != nil {
		e.trace.knowledge(hits)
		if len(hits) == 0 && e.profile.Practice != "" && !huginn.SmallTalk(prompt) {
			e.trace.notMatched()
		}
	}
	return mimir.ContextBlock(hits, 0)
}

// ListNodesAdapter for task manager.
func (a *App) listNodes(ctx context.Context) ([]contracts.Node, error) {
	return a.listNodesWithHardware(ctx)
}

// switchModel points the turn at another model after the first one failed.
// Placement is redone for the new model.
// retryElsewhere keeps the model and places the turn again, never on
// failedNode, where the model just failed.
func (e *chatExecEnv) retryElsewhere(failedNode string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.excluded = append(e.excluded, failedNode)
	e.lastModel = ""
	e.roleNodes = nil
	e.roleModels = nil
	e.usedNodes = nil
}

// excludedNodes are the computers this turn no longer uses.
func (e *chatExecEnv) excludedNodes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.excluded...)
}

// keepsLocal reports whether the turn must stay on this computer.
func (e *chatExecEnv) keepsLocal() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.localOnly || e.adapter != ""
}

func (e *chatExecEnv) switchModel(profile profiles.Profile, modelID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.profile = profile
	e.modelOverride = modelID
	e.lastModel = ""
	e.roleNodes = nil
	e.roleModels = nil
	e.usedNodes = nil
}

// withModelTools marks a turn whose model cannot call tools. Its tools stay
// allowed, so the look-ups Toskar runs itself still give it the web; it is
// only not asked to call any. Denying them all, as before, left such a model
// answering current questions from memory.
//
// A model added from a file can call tools when its chat template takes
// them, whatever was stored when it was added (#1101).
func (a *App) withModelTools(ctx context.Context, profile profiles.Profile, modelID string) profiles.Profile {
	profile.ModelCallsNoTools = false
	if modelID != "" && a.Models != nil {
		if entry, ok := a.Models.Catalog().Get(modelID); ok && toolCallSupport(entry.Capabilities) == "unsupported" && !a.Models.TemplateTakesTools(ctx, modelID) {
			profile.ModelCallsNoTools = true
		}
	}
	return profile
}

// modelName is how a model is shown to the user.
func (a *App) modelName(modelID string) string {
	if a.Models != nil {
		if entry, ok := a.Models.Catalog().Get(modelID); ok && entry.DisplayName != "" {
			return entry.DisplayName
		}
	}
	return modelID
}

// keepStopped saves the part of an answer written before the user stopped
// the turn, marked as stopped, and tells every client the turn ended.
func (a *App) keepStopped(ctx context.Context, env *chatExecEnv, conversationID, full string) {
	// ctx is cancelled by now; the save must still happen.
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	ctx = context.WithoutCancel(ctx)
	kept := strings.TrimSpace(full) != ""
	env.trace.stopped(kept, timedOut)
	// Keep the answer so far; with none, keep a short note, so the stop is
	// visible and the sources and steps already gathered are not lost.
	content := full
	if !kept {
		content = "_Stopped before the answer was written._"
	}
	if conversationID != "" {
		if save, _ := a.Settings.GetBool(ctx, "save_chat_history", true); save {
			_, _ = env.saveAnswer(ctx, conversationID, content, env.trace.meta())
		}
	}
	a.publish(ctx, events.New(events.ChatStopped, map[string]any{
		"conversation_id": conversationID,
		"kept":            kept,
	}))
}

// noteTraining says once per turn that a training run holds this computer:
// that the answer may be slower when it runs here, or which computer
// answers instead.
func (e *chatExecEnv) noteTraining(nodeID string) {
	e.mu.Lock()
	if e.trainingNoted {
		e.mu.Unlock()
		return
	}
	e.trainingNoted = true
	e.mu.Unlock()
	local := ""
	if e.app.Config != nil {
		local = e.app.Config.Get().NodeID
	}
	if nodeID != "" && nodeID != local && e.app.isTraining() {
		name := nodeID
		if n, err := e.app.findPairedNode(e.ctx, nodeID); err == nil {
			name = nodeDisplayName(n)
		}
		e.trace.sharing(locale.T(e.trace.lang, "chat:steps.trainingMoved", map[string]any{"computer": name}))
		return
	}
	if busy, ok := e.app.trainingStep(e.trace.lang); ok {
		e.trace.sharing(busy)
	}
}

// TurnImages are the pictures, and video frames, shown to the model with
// this message.
func (e *chatExecEnv) TurnImages() []string {
	e.look(e.ctx)
	return e.images
}

// saveAnswer saves the turn's answer under its question (#447), or at the
// end of the chat when the question wasn't saved.
func (e *chatExecEnv) saveAnswer(ctx context.Context, conversationID, content string, meta *contracts.MessageMeta) (contracts.Message, error) {
	if e.turnMessageID != "" {
		return e.app.Conversations.AddReply(ctx, conversationID, e.turnMessageID, "assistant", content, meta)
	}
	return e.app.Conversations.AddMessageWithMeta(ctx, conversationID, "assistant", content, meta)
}

// acted reports an answer whose steps changed something: wrote or made a
// file, ran a command, or used Git. Retrying it doesn't undo them (#447).
func acted(meta *contracts.MessageMeta) bool {
	if meta == nil {
		return false
	}
	for _, s := range meta.Steps {
		switch s.Kind {
		case "write", "create", "command", "git":
			return true
		}
	}
	return false
}
