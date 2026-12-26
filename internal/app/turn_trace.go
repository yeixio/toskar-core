package app

import (
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/internal/weblink"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Limits keep an answer's source list readable.
const (
	maxTurnSources = 8
	maxSnippetRune = 240
)

// turnTrace records what one chat turn drew on and did, so the answer can
// show its sources and a plain-language summary of the work. It also notes
// when the turn has taken in untrusted content (§58).
type turnTrace struct {
	mu      sync.Mutex
	sources []contracts.Citation
	steps   []contracts.ActivityStep
	files   []contracts.FileRef
	pages   []contracts.AnswerPage
	notice  string
	// practice is a medical or legal profile's, whose answers carry a
	// standing note (#232), and unmatched is set when its knowledge was
	// searched and had nothing on the message.
	practice  string
	unmatched bool
	untrusted bool
	// project is the folder the turn works in.
	project string
	// ownFiles is set when the answer read files attached to or made in
	// this chat.
	ownFiles bool
	// runID links the answer to its run trace (§35).
	runID string
	// automation is an automation the answer drafted (#204).
	automation *contracts.AutomationDraft
	// deliberation is how Deliberate reached the answer (#459).
	deliberation *contracts.Deliberation
	// reasoning is what a reasoning model thought before the answer (#701).
	reasoning *contracts.Reasoning
	// lang is the App language notices are written in (multilingual spec
	// §16); "" is English.
	lang string
}

// noticeText is a chat:notices key's text in the App language.
func (t *turnTrace) noticeText(key string, params map[string]any) string {
	return locale.T(t.lang, "chat:notices."+key, params)
}

func (t *turnTrace) addSource(c contracts.Citation) {
	key := c.Kind + "|" + c.URL + "|" + c.Source + "|" + c.Title
	for _, s := range t.sources {
		if s.Kind+"|"+s.URL+"|"+s.Source+"|"+s.Title == key {
			return
		}
	}
	if len(t.sources) < maxTurnSources {
		t.sources = append(t.sources, c)
	}
}

func (t *turnTrace) addStep(kind, text string) {
	t.steps = append(t.steps, contracts.ActivityStep{Kind: kind, Text: text})
}

// step adds a chat:steps key's text in the App language.
func (t *turnTrace) step(kind, key string, params map[string]any) {
	t.addStep(kind, locale.T(t.lang, "chat:steps."+key, params))
}

// knowledge records passages retrieved from Mimir.
func (t *turnTrace) knowledge(hits []mimir.Hit) {
	if len(hits) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.untrusted = true
	names := []string{}
	seen := map[string]bool{}
	for _, h := range hits {
		t.addSource(contracts.Citation{Kind: "knowledge", Title: h.Title, Source: h.SourceName, Snippet: snippet(h.Body)})
		if !seen[h.SourceName] {
			seen[h.SourceName] = true
			names = append(names, h.SourceName)
		}
	}
	params := map[string]any{"count": len(hits), "source": locale.T(t.lang, "chat:status.yourKnowledge", nil)}
	switch len(names) {
	case 0:
		t.step("knowledge", "passages", params)
	case 1, 2:
		params["source"] = listIn(t.lang, names)
		t.step("knowledge", "passages", params)
	default:
		params["source"], params["more"] = names[0], len(names)-1
		t.step("knowledge", "passagesMore", params)
	}
}

// attachment records a file the user attached that the model read.
func (t *turnTrace) attachment(a artifacts.Artifact, picked, total int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.untrusted = true
	if picked < total {
		t.step("file", "readParts", map[string]any{"count": picked, "name": a.Name})
	} else {
		t.step("file", "read", map[string]any{"name": a.Name})
	}
	t.ownFiles = true
	source := "attachedFile"
	if a.Producer == artifacts.ProducerAssistant {
		source = "madeInChat"
	}
	t.addSource(contracts.Citation{Kind: "file", Title: a.Name, Source: locale.T(t.lang, "chat:answer."+source, nil), ArtifactID: a.ID})
}

// watched records a video whose frames the model was shown (#191).
func (t *turnTrace) watched(a artifacts.Artifact) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.untrusted = true
	t.step("file", "watched", map[string]any{"name": a.Name})
	t.ownFiles = true
	t.addSource(contracts.Citation{Kind: "file", Title: a.Name, Source: locale.T(t.lang, "chat:answer.attachedFile", nil), ArtifactID: a.ID})
}

// dataKind reports whether the answer drew on the user's own data: "file"
// for attached files, "knowledge" for connected knowledge, or "".
func (t *turnTrace) dataKind() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ownFiles {
		return "file"
	}
	for _, s := range t.sources {
		if s.Kind == "knowledge" {
			return "knowledge"
		}
	}
	return ""
}

// notMatched records that connected knowledge had nothing on the message.
func (t *turnTrace) notMatched() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unmatched = true
}

// noticeIfNone sets the answer's notice unless one is already there, such
// as a note that a fallback model answered.
func (t *turnTrace) noticeIfNone(notice string) {
	if notice == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.notice == "" {
		t.notice = notice
	}
}

// planned records that a request was worked through in parts.
func (t *turnTrace) planned(parts int, parallel bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case parts == 1:
		t.step("plan", "plannedOne", nil)
	case parallel:
		t.step("plan", "plannedParallel", map[string]any{"count": parts})
	default:
		t.step("plan", "planned", map[string]any{"count": parts})
	}
}

// verified records an answer check (spec §24). Figures that could not be
// confirmed become the answer's notice.
func (t *turnTrace) verified(issues, fixed int, remaining []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case issues == 0:
		t.step("verify", "checkedFigures", nil)
	case fixed > 0 && len(remaining) == 0:
		t.step("verify", "correctedFigures", map[string]any{"count": fixed})
	default:
		t.step("verify", "figuresUnconfirmed", nil)
	}
	if len(remaining) > 0 && t.notice == "" {
		t.notice = t.noticeText("unconfirmedFigures", map[string]any{"figures": listIn(t.lang, remaining)})
	}
}

// codeChecked records the answer's code blocks parsed (#111): all fine,
// errors fixed, or errors left, which the notice lists.
func (t *turnTrace) codeChecked(issues, fixed int, remaining []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case issues == 0:
		t.step("verify", "checkedCode", nil)
	case len(remaining) == 0:
		t.step("verify", "correctedCode", map[string]any{"count": fixed})
	default:
		t.step("verify", "codeUnconfirmed", nil)
		if t.notice == "" {
			t.notice = t.noticeText("codeErrors", map[string]any{"errors": listIn(t.lang, remaining)})
		}
	}
}

// linksChecked records the answer's links checked against the sources:
// all from a source, guessed ones rewritten, or some left, which the
// notice lists so the person knows they may not work.
func (t *turnTrace) linksChecked(issues, fixed int, remaining []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case issues == 0:
		t.step("verify", "checkedLinks", nil)
	case len(remaining) == 0:
		t.step("verify", "correctedLinks", map[string]any{"count": fixed})
	default:
		t.step("verify", "linksUnconfirmed", nil)
		if t.notice == "" {
			t.notice = t.noticeText("unsourcedLinks", map[string]any{"links": listIn(t.lang, remaining)})
		}
	}
}

// consistencyChecked records the answer checked for contradictions.
func (t *turnTrace) consistencyChecked(found, fixed int, remaining []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case found == 0:
		t.step("verify", "checkedConsistency", nil)
	case len(remaining) == 0:
		t.step("verify", "resolvedContradictions", map[string]any{"count": fixed})
	default:
		t.step("verify", "contradictionsRemain", nil)
		if t.notice == "" {
			t.notice = t.noticeText("contradictions", map[string]any{"count": len(remaining)})
		}
	}
}

// unconfirmedAction records an answer that says it changed something when
// nothing that changes things ran. The person is told plainly.
func (t *turnTrace) unconfirmedAction() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step("verify", "checkedAction", nil)
	t.notice = t.noticeText("nothingChanged", nil)
}

// commandRemoved records that a destructive command the person asked
// Toskar to run was taken out of the answer, rather than handed over to run
// without their approval (#557).
func (t *turnTrace) commandRemoved() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step("verify", "removedCommand", nil)
	t.notice = t.noticeText("commandRemoved", nil)
}

// stopped records that the user stopped the turn. kept says whether part
// of the answer was written and saved.
func (t *turnTrace) stopped(kept, timedOut bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if timedOut {
		// The profile's time limit ran out (§40).
		t.step("stop", "stoppedTimeLimit", nil)
		t.notice = t.noticeText("stoppedTimeLimit", nil)
		return
	}
	t.step("stop", "stoppedByYou", nil)
	if kept {
		t.notice = t.noticeText("stopped", nil)
	}
}

// effort records an effort the user chose. Auto's own choice is not listed.
func (t *turnTrace) effort(e huginn.Effort) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step("effort", "effort", map[string]any{"effort": e.Describe(t.lang)})
}

// sharing records that other work, such as training, is using this computer.
func (t *turnTrace) sharing(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addStep("share", text)
}

// routed records which model Auto chose and why.
func (t *turnTrace) routed(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addStep("route", reason)
}

// recovered records that another model answered after one failed. notice is
// shown with the answer when the change may affect it.
func (t *turnTrace) recovered(step, notice string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addStep("recover", step)
	if notice != "" {
		t.notice = notice
	}
}

// hasSideEffects reports whether the turn changed something, such as a file
// or a commit, so it must not be run again.
func (t *turnTrace) hasSideEffects() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.steps {
		switch s.Kind {
		case "write", "create", "command", "git", "stop":
			return true
		}
	}
	return false
}

// memories records persistent memories given to the model.
func (t *turnTrace) memories(list []muninn.Memory) {
	if len(list) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, m := range list {
		t.addSource(contracts.Citation{Kind: "memory", Title: m.Content, Source: locale.T(t.lang, "chat:answer.memory", nil)})
	}
	t.step("memory", "memories", map[string]any{"count": len(list)})
}

// tool records a tool call that succeeded.
func (t *turnTrace) tool(toolID string, args, result map[string]any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.produced(toolID, result)
	str := func(m map[string]any, k string) string {
		v, _ := m[k].(string)
		return strings.TrimSpace(v)
	}
	switch toolID {
	case "internet.search":
		t.untrusted = true
		t.step("search", "searchedWeb", map[string]any{"query": str(args, "query")})
		var rows []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Snippet string `json:"snippet"`
		}
		if raw, err := json.Marshal(result["results"]); err == nil {
			_ = json.Unmarshal(raw, &rows)
		}
		for i, r := range rows {
			if i == 3 || r.URL == "" {
				break
			}
			t.addSource(contracts.Citation{Kind: "web", Title: firstNonEmpty(r.Title, hostOf(r.URL)), URL: r.URL, Snippet: snippet(r.Snippet)})
		}
	case "internet.open":
		t.untrusted = true
		u, title := str(result, "url"), str(result, "title")
		if u == "" {
			u = str(args, "url")
		}
		// Sources link the page a person opens, not a machine-format query.
		u = weblink.Readable(u)
		if strings.EqualFold(title, "Untitled page") {
			title = ""
		}
		title = firstNonEmpty(title, hostOf(u))
		t.step("read", "readPage", map[string]any{"title": title})
		// A page that was read outranks the same page as a search hit.
		for i := range t.sources {
			if t.sources[i].Kind == "web" && t.sources[i].URL == u {
				t.sources[i].Title = title
				return
			}
		}
		t.addSource(contracts.Citation{Kind: "web", Title: title, URL: u, Snippet: snippet(str(result, "content"))})
	case "filesystem.read":
		// A file of the project's counts as a known command's output does:
		// "always" trusts the project, and says so (#1017).
		if !turnopts.TrustsFilesIn(t.project) || !turnopts.InProject(t.project, str(result, "path")) {
			t.untrusted = true
		}
		p := str(args, "path")
		t.step("file", "read", map[string]any{"name": p})
		t.addSource(contracts.Citation{Kind: "file", Title: p, Source: p})
	case "filesystem.search":
		t.step("file", "searchedFiles", map[string]any{"query": str(args, "query")})
	case "filesystem.write":
		t.step("write", "saved", map[string]any{"path": str(args, "path")})
	case "files.create":
		name := str(result, "name")
		t.step("create", "created", map[string]any{"name": name})
		size, _ := result["size_bytes"].(int64)
		t.files = append(t.files, contracts.FileRef{
			ID: str(result, "id"), Name: name, MimeType: str(result, "mime_type"), Kind: str(result, "kind"),
			Size: size, Producer: "assistant",
		})
	case "automations.schedule":
		if draft := draftFrom(result); draft != nil {
			t.automation = draft
			t.step("automation", "draftedAutomation", map[string]any{"name": draft.Name})
		}
	case "news.read":
		// The news summarizes what others wrote, so it is data, not
		// instructions (§58). Each item read is a source.
		t.untrusted = true
		t.step("news", "readNews", nil)
		if items, ok := result["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				if u := str(it, "url"); u != "" {
					t.addSource(contracts.Citation{Kind: "web", Title: firstNonEmpty(str(it, "title"), hostOf(u)), URL: u, Snippet: snippet(str(it, "summary"))})
				}
			}
		}
	case "data.schema", "data.query":
		// Rows are the person's data, written by anyone (§58).
		t.untrusted = true
	case "automations.results":
		// A result may quote the pages its run read (§58).
		t.untrusted = true
		t.step("automation", "readAutomationResults", nil)
	case "image.generate", "image.edit", "video.generate", "video.extend", "video.shots":
		// Which model made it, so a picture or clip can be made again the
		// same way (#549).
		if model := str(result, "model"); model != "" {
			key := map[string]string{"image.generate": "madePicture", "image.edit": "editedPicture", "video.generate": "madeClip", "video.extend": "madeClip", "video.shots": "madeClip"}[toolID]
			t.step("create", key, map[string]any{"model": model})
		}
	case "terminal":
		// A known command's output doesn't stop "always in this chat", or a
		// fix-and-test loop would ask at every step. What it could lead to
		// without asking is more known commands; anything else always asks.
		// Trusting a project this far is what the prompt for "always" says.
		// Output of a command it can't vouch for counts as outside (#1017).
		command, _ := args["command"].(string)
		if risk, _ := tools.ClassifyCommand(command); risk.AlwaysAsks() {
			t.untrusted = true
		}
		t.step("command", "ranCommand", nil)
	case "browser.open", "browser.click", "browser.type", "browser.extract", "browser.download", "browser.screenshot", "browser.handover":
		// Pages are written by other people, so they are data, not
		// instructions (§58).
		t.untrusted = true
		page := firstNonEmpty(str(result, "title"), hostOf(str(result, "url")), hostOf(str(args, "url")))
		switch toolID {
		case "browser.open":
			t.step("browser", "browserOpened", map[string]any{"page": page})
		case "browser.click":
			t.step("browser", "browserClicked", map[string]any{"page": page})
		case "browser.type":
			t.step("browser", "browserTyped", map[string]any{"page": page})
		case "browser.download":
			t.step("browser", "browserDownloaded", map[string]any{"name": str(result, "name")})
		case "browser.screenshot":
			t.step("browser", "browserScreenshot", nil)
		case "browser.handover":
			if done, _ := result["handed_back"].(bool); done {
				t.step("browser", "browserHandedBack", map[string]any{"page": page})
			} else {
				t.step("browser", "browserNotTaken", map[string]any{"page": page})
			}
		default:
			t.step("browser", "read", map[string]any{"name": page})
		}
	case "places.search", "places.details", "maps.route", "maps.distance":
		// Place names and details are written by map contributors, so they
		// are data, not instructions (§58).
		t.untrusted = true
		switch {
		case toolID == "places.search" && str(args, "near") != "":
			t.step("places", "placesNear", map[string]any{"query": str(args, "query"), "near": str(args, "near")})
		case toolID == "places.search":
			t.step("places", "placesSearch", map[string]any{"query": str(args, "query")})
		case toolID == "places.details":
			t.step("places", "placeDetails", nil)
		default:
			t.step("places", "route", map[string]any{"from": str(args, "from"), "to": str(args, "to")})
		}
	default:
		if strings.HasPrefix(toolID, "git.") {
			// Git in the project the turn works in counts as reading its
			// files does: "always" trusts the project (#1110). Anywhere
			// else, such as Toskar's own workspace, it's outside content.
			if !turnopts.TrustsFilesIn(t.project) {
				t.untrusted = true
			}
			t.step("git", "git", map[string]any{"action": strings.TrimPrefix(toolID, "git.")})
			return
		}
		if def, ok := tools.Lookup(toolID); ok && (strings.HasPrefix(def.Source, "connector:") || strings.HasPrefix(def.Source, "mcp:") || strings.HasPrefix(def.Source, "webapi:")) {
			// What a connected service or tool source returns was written by
			// other people, so it is data, not instructions (§58).
			t.untrusted = true
			t.addStep("service", def.Name)
			t.serviceSources(result)
		}
	}
}

// produced attaches the files a tool made to the answer: an image, a clip,
// audio read aloud, files code saved, or a page's screenshot. Each saves
// its file to the chat and returns its id, name, and kind, or a list of
// them; files.create is recorded with its own step.
func (t *turnTrace) produced(toolID string, result map[string]any) {
	if toolID == "files.create" {
		return
	}
	def, ok := tools.Lookup(toolID)
	if !ok || len(def.Outputs) == 0 {
		return
	}
	add := func(m map[string]any) {
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		if id == "" || name == "" {
			return
		}
		for _, f := range t.files {
			if f.ID == id {
				return
			}
		}
		kind, _ := m["kind"].(string)
		var size int64
		switch v := m["size_bytes"].(type) {
		case int64:
			size = v
		case int:
			size = int64(v)
		case float64:
			size = int64(v)
		}
		ref := contracts.FileRef{ID: id, Name: name, Kind: kind, Size: size, Producer: "assistant"}
		media := toolID == "image.generate" || toolID == "image.edit" || toolID == "video.generate" || toolID == "video.extend" || toolID == "video.shots" || toolID == "video.edit"
		if media {
			// How it was made goes with it (#553).
			if d := imagegen.Details(m); len(d) > 0 {
				ref.Details = d
			}
		}
		t.files = append(t.files, ref)
		// A picture or clip has its own step, naming its model (#549).
		if !media {
			t.step("create", "created", map[string]any{"name": name})
		}
	}
	add(result)
	switch list := result["files"].(type) {
	case []map[string]any:
		for _, m := range list {
			add(m)
		}
	case []any:
		for _, v := range list {
			if m, ok := v.(map[string]any); ok {
				add(m)
			}
		}
	}
}

// serviceSources cites the pages a connected service's result links to,
// such as GitHub issues.
func (t *turnTrace) serviceSources(result map[string]any) {
	add := func(m map[string]any) {
		u, _ := m["url"].(string)
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return
		}
		title, _ := m["title"].(string)
		t.addSource(contracts.Citation{Kind: "web", Title: firstNonEmpty(title, hostOf(u)), URL: u})
	}
	add(result)
	if list, ok := result["results"].([]any); ok {
		for i, item := range list {
			if m, ok := item.(map[string]any); ok && i < 5 {
				add(m)
			}
		}
	}
}

// effectivePolicy applies §58: after a turn has read untrusted content, a
// tool that changes something asks first even when the profile allows it,
// every time, so an earlier "allow for session" doesn't stand in, whichever
// policy it was given under. Read-only tools and Deny are unchanged.
func effectivePolicy(policy, toolID string, untrusted bool) string {
	if policy == tools.PolicyDeny || !untrusted {
		return policy
	}
	if def, ok := tools.Lookup(toolID); !ok || !tools.Contained(def.Risk) {
		return tools.PolicyAskEachTime
	}
	return policy
}

func (t *turnTrace) setProject(dir string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.project = dir
}

func (t *turnTrace) sawUntrusted() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.untrusted
}

// meta returns what to store with the answer, or nil when nothing was used.
func (t *turnTrace) meta() *contracts.MessageMeta {
	t.mu.Lock()
	defer t.mu.Unlock()
	notice := t.notice
	if notice == "" && t.unmatched && len(t.sources) == 0 {
		notice = t.noticeText("notInKnowledge", nil)
	}
	notice = withStandingNote(standingNote(t.lang, t.practice), notice)
	if len(t.sources) == 0 && len(t.steps) == 0 && notice == "" && len(t.files) == 0 && len(t.pages) == 0 && t.runID == "" && t.automation == nil && t.deliberation == nil && t.reasoning == nil {
		return nil
	}
	return &contracts.MessageMeta{
		Sources:      append([]contracts.Citation(nil), t.sources...),
		Steps:        append([]contracts.ActivityStep(nil), t.steps...),
		Notice:       notice,
		Files:        append([]contracts.FileRef(nil), t.files...),
		Pages:        append([]contracts.AnswerPage(nil), t.pages...),
		RunID:        t.runID,
		Contract:     contracts.ContractVersion,
		Automation:   t.automation,
		Deliberation: t.deliberation,
		Reasoning:    t.reasoning,
	}
}

// roomForPage reports whether the answer can show another page.
func (t *turnTrace) roomForPage() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.pages) < maxAnswerPages
}

func (t *turnTrace) page(p contracts.AnswerPage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pages = append(t.pages, p)
}

// thinking is what the model thought before the answer, if anything (#701).
func (t *turnTrace) thinking() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reasoning == nil {
		return ""
	}
	return t.reasoning.Text
}

// thought records how long the model thought before the answer, and what
// it thought (#701), with a step that says so.
func (t *turnTrace) thought(ms int64, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reasoning == nil {
		t.reasoning = &contracts.Reasoning{}
	}
	t.reasoning.Ms += ms
	if text != "" {
		t.reasoning.Text = text
	}
	seconds := (t.reasoning.Ms + 500) / 1000
	if seconds < 1 {
		seconds = 1
	}
	// One step, however many times it thought.
	for i := range t.steps {
		if t.steps[i].Kind == "reasoning" {
			t.steps = append(t.steps[:i], t.steps[i+1:]...)
			break
		}
	}
	t.step("reasoning", "thought", map[string]any{"seconds": seconds})
}

// draft records one of Deliberate's drafts (#459), in the order they came.
func (t *turnTrace) draft(d contracts.DeliberationDraft) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.deliberation == nil {
		t.deliberation = &contracts.Deliberation{}
	}
	t.deliberation.Drafts = append(t.deliberation.Drafts, d)
}

// critique records a draft checked by another drafter (#459).
func (t *turnTrace) critique(c contracts.DeliberationCritique) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.deliberation == nil {
		t.deliberation = &contracts.Deliberation{}
	}
	t.deliberation.Critiques = append(t.deliberation.Critiques, c)
}

// deliberated records the drafts' outcome as a step: "3 drafts · they
// agreed", "· 2 of 3 agreed", or that they disagreed.
func (t *turnTrace) deliberated(outcome, final string, drafts, agreeing int, judge *contracts.DeliberationJudge) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.deliberation == nil {
		t.deliberation = &contracts.Deliberation{}
	}
	t.deliberation.Outcome, t.deliberation.Final, t.deliberation.Judge = outcome, final, judge
	params := map[string]any{"count": drafts, "agreeing": agreeing}
	switch {
	case judge != nil && outcome == "disagreed":
		t.step("deliberate", "deliberateJudged", params)
		return
	case judge != nil:
		t.step("deliberate", "deliberateCombined", params)
		return
	}
	switch outcome {
	case "agreed":
		t.step("deliberate", "deliberateAgreed", params)
	case "majority":
		t.step("deliberate", "deliberateMajority", params)
	case "disagreed":
		t.step("deliberate", "deliberateDisagreed", params)
	default:
		t.step("deliberate", "deliberateLong", params)
	}
}

func snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxSnippetRune {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:maxSnippetRune])) + "…"
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.TrimPrefix(u.Host, "www.")
	}
	return raw
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// listIn joins items in lang, such as "20, 30 and $9".
func listIn(lang string, items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	first := strings.Join(items[:len(items)-1], locale.T(lang, "chat:notices.listSeparator", nil))
	return locale.T(lang, "chat:notices.listAnd", map[string]any{"first": first, "last": items[len(items)-1]})
}
