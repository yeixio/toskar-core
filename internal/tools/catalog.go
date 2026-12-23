package tools

import (
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Capability IDs are the user-facing groups. Individual tools stay the model API.
const (
	CapInternet = "internet"
	CapFiles    = "files"
	CapShell    = "shell"
	CapGit      = "git"
	// CapCode runs code in a sandbox (Gungnir §20).
	CapCode = "code"
	// CapSpeech transcribes audio and reads text aloud (Gungnir §18–19).
	CapSpeech = "speech"
	// CapImage makes and edits images (Gungnir §17).
	CapImage = "image"
	// CapVideo makes short clips (Gungnir §27).
	CapVideo = "video"
	// CapBrowser uses web pages in an isolated browser (Gungnir §26).
	CapBrowser = "browser"
	// CapAutomations sets up tasks that run on a schedule (#204).
	CapAutomations = "automations"
)

// Definition is one registered tool: built in, from a connected service,
// or from an MCP tool source.
type Definition struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Summary is a short description for people, where Description is
	// written for the model (#1254). Empty is Description.
	Summary       string `json:"summary,omitempty"`
	Capability    string `json:"capability"`
	Source        string `json:"source"`
	Schema        string `json:"schema"`
	DefaultPolicy string `json:"default_policy"`
	Risk          string `json:"risk"` // read | create | write
	// Prefetch marks a connected service's read tool that Yggdrasil calls,
	// with no arguments, before the model answers a message about that
	// service, as it looks up the web first for current questions.
	Prefetch bool `json:"prefetch,omitempty"`
	// Cues are words that show a message is about this tool's service,
	// such as a connected home's device names.
	Cues []string `json:"cues,omitempty"`
	// Always offers the tool with every request, not only ones about its
	// service: a tool source the person set to always be available.
	Always bool `json:"always,omitempty"`

	// The rest describe the tool for the registry (Gungnir §7). Each is
	// optional; Describe works out what a definition leaves unset.
	Version int `json:"-"`
	// InputSchema is a full JSON Schema of the arguments, when the short
	// Schema above is not enough.
	InputSchema string   `json:"-"`
	Outputs     []string `json:"-"`
	// Level overrides the permission level worked out from risk and source.
	Level int `json:"-"`
	// Execution is local, remote, or either.
	Execution string `json:"-"`
	// Runtime is a runtime the tool needs, such as python.
	Runtime     string `json:"-"`
	GPU         bool   `json:"-"`
	Credentials bool   `json:"-"`
	// Progress marks a tool that reports progress while it runs.
	Progress bool `json:"-"`
}

// Risk levels. A create tool only adds a file to Yggdrasil's own store, so it
// changes nothing else on the computer.
const (
	RiskRead   = "read"
	RiskCreate = "create"
	RiskWrite  = "write"
)

// Contained reports whether a tool cannot change anything outside
// Yggdrasil: it reads, or it only creates a file in Yggdrasil's store.
func Contained(risk string) bool { return risk == RiskRead || risk == RiskCreate }

// BuiltinCatalog is the single list of tools shipped with Yggdrasil.
func BuiltinCatalog() []Definition {
	return []Definition{
		{ID: "internet.search", Name: "Web Search", Description: "Search the public internet and return titles, links, and snippets.", Capability: CapInternet, Source: "builtin", Schema: `{"query":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "places.search", Name: "Find Places", Description: "Find places with OpenStreetMap: a kind of place near somewhere (\"query\": \"coffee\", \"near\": \"Juneau, AK\" or \"58.30,-134.42\"), or a place or address by name. Returns names, addresses, distances in km and miles, opening hours, and ids for places.details. Leave \"near\" out for a kind of place near the user: it then uses the location they set in Personal settings, when they set one (\"near_from\" says so). Otherwise use the place they name, or where their notes say they live.", Capability: CapInternet, Source: "builtin", Schema: `{"query":"string","near":"string","radius_m":"integer","limit":"integer"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "places.details", Name: "Place Details", Description: "Look up one place from places.search by its id, such as node/3430732134: address, opening hours, phone, and website.", Capability: CapInternet, Source: "builtin", Schema: `{"id":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "maps.route", Name: "Directions", Description: "Turn-by-turn directions between two places (names, addresses, or lat,lon) with OpenStreetMap: distance in km and miles, minutes, and steps. \"mode\" is driving (default), walking, or cycling. Leave \"from\" out to start from the location the user set in Personal settings, when they set one.", Capability: CapInternet, Source: "builtin", Schema: `{"from":"string","to":"string","mode":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "maps.distance", Name: "Distance", Description: "How far apart two places are, in a straight line and by road or path, and how long it takes. \"mode\" is driving (default), walking, or cycling. Leave \"from\" out to measure from the location the user set in Personal settings, when they set one.", Capability: CapInternet, Source: "builtin", Schema: `{"from":"string","to":"string","mode":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "browser.open", Name: "Open Page in Browser", Description: "Open a web page in an isolated browser for this chat (a fresh profile, never the user's own), when a page needs JavaScript or interaction; for simply reading a page, internet.open is faster. Returns the page's text and its links, buttons, and fields, each with a ref for browser.click and browser.type.", Capability: CapBrowser, Source: "builtin", Schema: `{"url":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Level: LevelReadExternal},
		{ID: "browser.click", Name: "Click in Browser", Description: "Click a link or button on the open page by its ref, and return the page after. The user approves clicks.", Capability: CapBrowser, Source: "builtin", Schema: `{"ref":"integer"}`, DefaultPolicy: PolicyAsk, Risk: RiskWrite},
		{ID: "browser.type", Name: "Type in Browser", Description: "Type text into a field on the open page by its ref; \"submit\" presses Enter after. Never passwords, payment details, or codes: those fields are refused; ask with browser.handover for the user to enter them. The user approves typing.", Capability: CapBrowser, Source: "builtin", Schema: `{"ref":"integer","text":"string","submit":"boolean"}`, DefaultPolicy: PolicyAsk, Risk: RiskWrite},
		{ID: "browser.extract", Name: "Read Page", Description: "Read more of the open page: \"what\" is text (default, the whole page), links, or tables.", Capability: CapBrowser, Source: "builtin", Schema: `{"what":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Level: LevelReadExternal},
		{ID: "browser.download", Name: "Download from Browser", Description: "Download a file the open page links to (\"ref\" of the link, or its \"url\"), keeping the page's sign-in, into this chat, up to 25 MB. The user approves downloads.", Capability: CapBrowser, Source: "builtin", Schema: `{"ref":"integer","url":"string"}`, DefaultPolicy: PolicyAsk, Risk: RiskWrite, Outputs: []string{OutputFile}},
		{ID: "browser.screenshot", Name: "Screenshot Page", Description: "Attach a picture of what the open page shows, for the user to see.", Capability: CapBrowser, Source: "builtin", Schema: `{}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Level: LevelReadExternal, Outputs: []string{OutputImage}},
		{ID: "browser.handover", Name: "Ask You to Take Over", Description: "Ask the user to take over the open page and do what you can't: sign in, solve a CAPTCHA, or enter a password, payment details, or a code. \"reason\" tells them what to do, in one short sentence in their language. Waits until they hand the page back, and returns the page as it is then.", Capability: CapBrowser, Source: "builtin", Schema: `{"reason":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Level: LevelReadExternal},
		{ID: "browser.close", Name: "Close Browser", Description: "Close this chat's browser and forget its pages and sign-ins.", Capability: CapBrowser, Source: "builtin", Schema: `{}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "internet.open", Name: "Open Web Page", Description: "Open a web page and return readable text.", Capability: CapInternet, Source: "builtin", Schema: `{"url":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "filesystem.search", Name: "Find Files", Description: "Search file names in the workspace.", Capability: CapFiles, Source: "builtin", Schema: `{"query":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "filesystem.read", Name: "Read File", Description: "Read a file in the workspace.", Capability: CapFiles, Source: "builtin", Schema: `{"path":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "filesystem.write", Name: "Write File", Description: "Create or replace a file in the workspace.", Capability: CapFiles, Source: "builtin", Schema: `{"path":"string","content":"string"}`, DefaultPolicy: PolicyAllow, Risk: "write"},
		{ID: "files.create", Name: "Create File", Description: "Create a file the user can download: a Word document (.docx) or PDF (.pdf) written in Markdown, a document (.md, .txt, .html), data (.json, .csv), a spreadsheet (.xlsx, given as CSV text; a line \"## Sheet: Name\" starts another sheet, and a cell starting with = is a formula), or code. Use it when the user asks for a file, a spreadsheet, a PDF, or a document.", Capability: CapFiles, Source: "builtin", Schema: `{"name":"string","content":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate},
		{ID: "spreadsheet.analyze", Name: "Analyze Spreadsheet", Description: "Summarize a spreadsheet (.xlsx, .csv) attached to or made in this chat: each sheet's rows, and each column's type, count, minimum, maximum, average, and total, or its most common values, with the first rows. Use it to answer questions about a spreadsheet's whole contents.", Capability: CapFiles, Source: "builtin", Schema: `{"file":"string","sheet":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "speech.transcribe", Name: "Transcribe Audio", Description: "Transcribe an audio file (.wav, .mp3, .m4a, .ogg, .flac, .webm) attached to this chat, on this computer: what it says, its language, and timed segments. \"quality\" is fast (default) or accurate; \"language\" is a code such as de, or empty to detect it.", Capability: CapSpeech, Source: "builtin", Schema: `{"file":"string","quality":"string","language":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead,
			Runtime: "python", Outputs: []string{OutputText}},
		{ID: "speech.synthesize", Name: "Read Aloud", Description: "Read text aloud, on this computer, as an audio file attached to the answer that can be played. Use it when the user asks to hear something, or for narration. Without \"voice\", the voice is the one for the text's language, or for \"language\" (a code such as de) when given. \"voice\" is a Piper voice such as en_US-lessac-medium or de_DE-thorsten-medium.", Capability: CapSpeech, Source: "builtin", Schema: `{"text":"string","voice":"string","language":"string","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Runtime: "python", Outputs: []string{OutputAudio}},
		{ID: "image.generate", Name: "Generate Image", Description: "Make an image from a description, on this computer, attached to the answer as a PNG. Describe the subject, setting, style, and lighting in \"prompt\". \"width\" and \"height\" are pixels (default 1024 each, up to 1536); \"seed\" repeats an earlier image. \"quality\" is fast, balanced, or best; leave it out unless the person asks for a quick draft or high quality.", Capability: CapImage, Source: "builtin", Schema: `{"prompt":"string","width":"integer","height":"integer","seed":"integer","quality":"string","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Runtime: "sdcpp", Outputs: []string{OutputImage}},
		{ID: "video.generate", Name: "Generate Video", Description: "Make a short clip, on this computer, attached to the answer as a video that plays: from a description in \"prompt\" (subject, motion, camera, style), or from an image in this chat (\"image\" is its name) brought to life. \"seconds\" is 1 to 5 (default 2); a longer length asked for is made as a longer video of shots joined into one. It takes several minutes, so say so. \"width\" and \"height\" default to 832×480 landscape, or the image's shape. \"quality\" is fast, balanced, or best; leave it out unless the person asks for a quick draft or high quality.", Capability: CapVideo, Source: "builtin", Schema: `{"prompt":"string","image":"string","seconds":"number","width":"integer","height":"integer","seed":"integer","quality":"string","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Runtime: "sdcpp", Outputs: []string{OutputVideo}},
		{ID: "video.extend", Name: "Continue Video", Description: "Continue a clip in this chat, on this computer: the next part starts from its last frame, and the two are joined into one longer clip attached to the answer. \"clip\" is the clip's name (leave it out for the newest clip); \"prompt\" says what happens next (leave it out to go on as before); \"seconds\" is how much to add, 1 to 5 (default 2). It takes several minutes, so say so.", Capability: CapVideo, Source: "builtin", Schema: `{"clip":"string","prompt":"string","seconds":"number","seed":"integer","quality":"string","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Runtime: "sdcpp", Outputs: []string{OutputVideo}},
		{ID: "video.edit", Name: "Edit Video", Description: "Cut, slow down, speed up, reverse, repeat, or join clips that are already in this chat, in seconds, attached to the answer as a new clip. \"clip\" is the clip's name (leave it out for the newest clip). \"start\" and \"end\" are the seconds to keep, such as 1 and 3; a negative \"start\" counts from the end, so -2 keeps the last two seconds, and a negative \"end\" leaves that many off the end. \"join\" is the names of clips to play after it, in order. \"reverse\" true plays it backwards. \"speed\" is 2 for twice as fast, 0.5 for half as fast. \"repeat\" is how many times it plays in all, up to 20. Give only what was asked for. It can't change what a clip shows, such as its colors, people, or background; say so if asked.", Capability: CapVideo, Source: "builtin", Schema: `{"clip":"string","start":"number","end":"number","join":"array","reverse":"boolean","speed":"number","repeat":"integer","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Outputs: []string{OutputVideo}},
		{ID: "video.shots", Name: "Make a Longer Video", Description: "Make a video longer than one clip, on this computer, as a series of shots joined into one video attached to the answer. Use it for anything over 5 seconds, such as \"a 1-minute video of a day at the beach\". \"shots\" is the scenes in order, each {\"prompt\": what happens, with subject, motion, and camera; \"seconds\": 1 to 5, default 5}, at most 24; plan about one shot per 5 seconds asked for. Each shot starts from the last frame of the one before, so write them as one continuous scene that moves on. \"style\" is a line added to every shot so the look, faces, and clothes stay the same, such as \"golden-hour light, 35mm film, a woman in a red raincoat\". \"image\" is a picture in this chat to start from. The person sees the shots and how long they take and says go before anything is made. Each shot takes several minutes or more, so say so.", Capability: CapVideo, Source: "builtin", Schema: `{"shots":"array","style":"string","image":"string","width":"integer","height":"integer","seed":"integer","quality":"string","name":"string"}`, DefaultPolicy: PolicyAsk, Risk: RiskCreate,
			Runtime: "sdcpp", Outputs: []string{OutputVideo}},
		{ID: "comfyui.run", Name: "ComfyUI Workflow", Description: "Run a workflow an Admin saved for their ComfyUI, such as an upscale, a background removal, or pictures in a set style. \"workflow\" is its name (the error lists them; leave it out when there is one); \"prompt\" says what to make, \"negative\" what to avoid; \"file\" is a picture in this chat for workflows that take one; \"width\", \"height\", and \"seed\" are optional. The pictures and clips it saves are attached to the answer. It can take minutes, so say so.", Capability: CapImage, Source: "builtin", Schema: `{"workflow":"string","prompt":"string","negative":"string","file":"string","width":"integer","height":"integer","seed":"integer"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Outputs: []string{OutputImage, OutputVideo}},
		{ID: "image.edit", Name: "Edit Image", Description: "Change a PNG or JPEG image in this chat from an instruction, on this computer, such as \"make it night\" or \"remove the car\". \"file\" is the image's name; the changed image is attached to the answer as a new file.", Capability: CapImage, Source: "builtin", Schema: `{"file":"string","prompt":"string","seed":"integer","name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate,
			Runtime: "sdcpp", Outputs: []string{OutputImage}},
		{ID: "code.execute", Name: "Run Code", Description: "Run Python in a sandbox for calculations, data analysis, and charts, with numpy, pandas, and matplotlib. It has no network and sees only files you list from this chat (\"files\": [\"sales.xlsx\"]), read from its working folder. Print results; files it saves there (.png, .csv, .xlsx, .pdf, and so on) are attached to the answer. Use matplotlib's savefig for charts.", Capability: CapCode, Source: "builtin", Schema: `{"code":"string","files":"array"}`, DefaultPolicy: PolicyAsk, Risk: RiskWrite,
			Level: LevelHighImpact, Runtime: "python", Outputs: []string{OutputText, OutputFile}},
		{ID: "automations.schedule", Name: "Schedule Task", Description: "Set up a task that runs on a schedule, such as \"every morning at 8, summarize the news\" or \"check this price every day and tell me if it drops below $500\". \"request\" is what to do and when, in the user's words and language. It shows the user a card to confirm; nothing is scheduled until they press Create, so tell them to check it.", Capability: CapAutomations, Source: "builtin", Schema: `{"request":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		// The AI news and the person's automation results, to read out in any
		// chat, such as in the car (toskar-apps#142). A message that asks for
		// them gets them before the model answers, as a service's data does.
		{ID: "news.read", Name: "AI News", Description: "Today's AI news from toskar.ai: new open models, runtime releases, and the labs' announcements, newest first, each with a title, a one-line summary, and its source. Use it, not web search, when the user asks for the AI news. \"count\" is how many items, 1 to 10 (default 5).", Capability: CapInternet, Source: "builtin", Schema: `{"count":"integer"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Prefetch: true},
		{ID: "automations.results", Name: "Automation Results", Description: "The latest result of each of the user's own automations, such as a morning briefing: its name, when it ran, and what it said, most recent first. \"name\" narrows it to automations whose name contains it, such as \"briefing\"; leave it empty for all. Use it when the user asks what's in their briefing or what an automation found.", Capability: CapAutomations, Source: "builtin", Schema: `{"name":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead, Prefetch: true},
		{ID: "data.schema", Name: "Data Tables", Description: "The tables, columns, a few sample rows, and saved term meanings of a database or spreadsheet connected in Knowledge. \"source\" is its name; leave it empty to list the sources. Call it before data.query.", Capability: CapFiles, Source: "builtin", Schema: `{"source":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "data.query", Name: "Query Data", Description: "Run one read-only SQL SELECT on a database or spreadsheet connected in Knowledge and get its rows (at most 200). Use it to answer questions such as totals, counts, top customers, or a month's sales. Aggregate in SQL rather than reading every row.", Capability: CapFiles, Source: "builtin", Schema: `{"source":"string","sql":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskRead},
		{ID: "data.remember", Name: "Remember Data Meaning", Description: "Save what a term means in a connected database or spreadsheet, such as \"active customer\" meaning an order in the last 90 days, after the user explains it. Saved meanings come back with data.schema.", Capability: CapFiles, Source: "builtin", Schema: `{"source":"string","term":"string","meaning":"string"}`, DefaultPolicy: PolicyAllow, Risk: RiskCreate},
		{ID: "terminal", Name: "Terminal", Description: TerminalDescription(runtime.GOOS), Capability: CapShell, Source: "builtin", Schema: `{"command":"string"}`, DefaultPolicy: PolicyAllow, Risk: "write"},
		{ID: "git.status", Name: "Git Status", Description: "Show changed files in the workspace.", Capability: CapGit, Source: "builtin", Schema: `{}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "git.diff", Name: "Git Diff", Description: "Show the current git diff.", Capability: CapGit, Source: "builtin", Schema: `{"path":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "git.log", Name: "Git Log", Description: "Show recent commits.", Capability: CapGit, Source: "builtin", Schema: `{"path":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "git.show", Name: "Git Show", Description: "Show one commit.", Capability: CapGit, Source: "builtin", Schema: `{"revision":"string"}`, DefaultPolicy: PolicyAllow, Risk: "read"},
		{ID: "git.add", Name: "Git Add", Description: "Stage files for commit.", Capability: CapGit, Source: "builtin", Schema: `{"path":"string"}`, DefaultPolicy: PolicyAllow, Risk: "write"},
		{ID: "git.commit", Name: "Git Commit", Description: "Create a git commit.", Capability: CapGit, Source: "builtin", Schema: `{"message":"string"}`, DefaultPolicy: PolicyAllow, Risk: "write"},
		{ID: "git.push", Name: "Git Push", Description: "Push commits to the remote.", Capability: CapGit, Source: "builtin", Schema: `{"remote":"string","branch":"string"}`, DefaultPolicy: PolicyAllow, Risk: "write"},
	}
}

func Lookup(id string) (Definition, bool) {
	id = Canonical(id)
	for _, def := range Catalog() {
		if def.ID == id {
			return def, true
		}
	}
	return Definition{}, false
}

// PolicyForProfile returns the stored policy, or deny when the profile does not list the tool.
func PolicyForProfile(profile contracts.AIProfile, toolID string) string {
	toolID = Canonical(toolID)
	for _, tool := range profile.Tools {
		if tool.ToolID == toolID {
			if strings.TrimSpace(tool.Policy) == "" {
				return PolicyDeny
			}
			return tool.Policy
		}
	}
	return PolicyDeny
}

// Connected tools come from services the user connected (spec §32) and
// from MCP tool sources. They change while the daemon runs, so they live
// beside the built-in catalog.
// SourceClientPrefix starts the source of an app's own tools, sent with one
// chat request (#1593): only that turn gets them.
const SourceClientPrefix = "client:"

var (
	connectedMu sync.RWMutex
	connected   = map[string][]Definition{}
)

// SetConnected replaces the tools a connected service provides; nil
// removes them.
func SetConnected(source string, defs []Definition) {
	connectedMu.Lock()
	defer connectedMu.Unlock()
	if len(defs) == 0 {
		delete(connected, source)
		return
	}
	connected[source] = append([]Definition(nil), defs...)
}

// ConnectedDefinitions lists the tools of every connected service, sorted by id.
func ConnectedDefinitions() []Definition {
	connectedMu.RLock()
	defer connectedMu.RUnlock()
	var out []Definition
	for _, defs := range connected {
		out = append(out, defs...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Catalog is every tool: built in, then connected services.
func Catalog() []Definition {
	return append(BuiltinCatalog(), ConnectedDefinitions()...)
}

// WithConnected gives a profile the tools of connected services it does not
// list yet, at each tool's default policy: reading allowed, changes asked
// first. A policy the profile already sets for one, such as deny, stays.
func WithConnected(profile contracts.AIProfile) contracts.AIProfile {
	defs := ConnectedDefinitions()
	if len(defs) == 0 {
		return profile
	}
	add := make([]contracts.ToolPolicy, 0, len(defs))
	for _, def := range defs {
		// An app's own tools are its chat's alone (#1593).
		if strings.HasPrefix(def.Source, SourceClientPrefix) {
			continue
		}
		add = append(add, contracts.ToolPolicy{ToolID: def.ID, Policy: def.DefaultPolicy})
	}
	profile.Tools = MergeMissingTools(profile.Tools, add)
	return profile
}

// Enabled reports tools this profile will actually expose to a model.
func Enabled(profile contracts.AIProfile, globallyDisabled map[string]struct{}) []Definition {
	var out []Definition
	for _, def := range Catalog() {
		if _, off := globallyDisabled[def.ID]; off {
			continue
		}
		if strings.EqualFold(PolicyForProfile(profile, def.ID), PolicyDeny) {
			continue
		}
		out = append(out, def)
	}
	return out
}

// PromptFor tells the model only about tools this profile actually has.
func PromptFor(profile contracts.AIProfile) string {
	enabled := Enabled(profile, nil)
	if len(enabled) == 0 {
		return ""
	}
	var lines []string
	internet, changes, unasked := false, false, false
	for _, def := range enabled {
		if def.Capability == CapInternet {
			internet = true
		}
		if def.Risk == RiskWrite {
			changes = true
			if strings.EqualFold(strings.TrimSpace(PolicyForProfile(profile, def.ID)), PolicyAllow) {
				unasked = true
			}
		}
		lines = append(lines, "- "+def.ID+" "+def.Schema+" — "+def.Description)
	}
	prompt := "You have access to tools. Use them when they improve the accuracy or freshness of your answer.\n" +
		"When a tool is needed, call it directly. Do not explain that you are about to use a tool unless doing so is important to the user. Never expose function-call syntax, tool names, internal JSON, or execution protocol in your response.\n" +
		"To call a tool, reply with ONLY this JSON and nothing else:\n" +
		`{"tool_call":{"id":"<tool_id>","args":{...}}}` + "\n" +
		"Available tools:\n" + strings.Join(lines, "\n") + "\n" +
		"After tool results arrive, answer the user in plain text."
	if internet {
		prompt += "\nYou can search and open web pages. For current information, recent events, live data, websites, or facts that may have changed since training, use internet.search and internet.open before answering. Do not tell the user to search the web themselves."
	}
	if changes {
		// A small model told it may delete files often says it can't, then
		// hands the person the command to run (rm -rf) instead. Whether the
		// tools ask is said as the profile has it (#1206).
		if unasked {
			prompt += "\nYou can change things on this computer with the tools above. Some of them run without asking the person, so change only what they asked for, and say what you changed. Do not say you are unable to, and never give the person a command that deletes or overwrites files to run themselves."
		} else {
			prompt += "\nYou can change things on this computer with the tools above. Tools that change things ask the person to approve first, so when asked to make a change, call the tool and let them decide. Do not say you are unable to, and never give the person a command that deletes or overwrites files to run themselves."
		}
	}
	return prompt
}

// MergeMissingTools appends tools that are absent. Existing policies stay as they are.
func MergeMissingTools(existing, additions []contracts.ToolPolicy) []contracts.ToolPolicy {
	seen := map[string]struct{}{}
	out := append([]contracts.ToolPolicy(nil), existing...)
	for _, tool := range existing {
		seen[tool.ToolID] = struct{}{}
	}
	for _, tool := range additions {
		if tool.ToolID == "" {
			continue
		}
		if _, ok := seen[tool.ToolID]; ok {
			continue
		}
		out = append(out, tool)
		seen[tool.ToolID] = struct{}{}
	}
	return out
}

// TerminalDescription tells the model what its commands run in, so it writes
// them for that shell.
func TerminalDescription(goos string) string {
	if goos == "windows" {
		return "Run a PowerShell command on this computer."
	}
	return "Run a shell command on this computer."
}

// summaries are the built-in tools' descriptions for people, for those whose
// Description tells the model how to call them (#1254).
var summaries = map[string]string{
	"places.search":        "Find places, businesses, and addresses, with opening hours and distances.",
	"places.details":       "Look up a place's address, opening hours, phone, and website.",
	"maps.route":           "Turn-by-turn directions between two places.",
	"maps.distance":        "How far apart two places are, and how long it takes to get there.",
	"browser.open":         "Open a web page in a private browser for this chat.",
	"browser.click":        "Click a link or button on the open page. You approve each click.",
	"browser.type":         "Type into a field on the open page. Never passwords or payment details.",
	"browser.extract":      "Read text, links, or tables from the open page.",
	"browser.download":     "Download a file the open page links to.",
	"browser.screenshot":   "Show a picture of the open page.",
	"browser.handover":     "Ask you to take over the open page, such as to sign in.",
	"files.create":         "Make a Word document, PDF, spreadsheet, or other file to download.",
	"spreadsheet.analyze":  "Summarize a spreadsheet in this chat, column by column.",
	"speech.transcribe":    "Turn an audio file in this chat into text, on this computer.",
	"speech.synthesize":    "Read text aloud as an audio file, on this computer.",
	"image.generate":       "Make an image from a description, on this computer.",
	"video.generate":       "Make a short video clip, on this computer.",
	"video.extend":         "Continue a clip in this chat, making it longer, on this computer.",
	"video.edit":           "Cut, slow down, speed up, reverse, repeat, or join clips in this chat.",
	"video.shots":          "Make a longer video as a series of shots, on this computer.",
	"image.edit":           "Change an image in this chat from an instruction, on this computer.",
	"comfyui.run":          "Run a workflow saved for your ComfyUI, such as an upscale.",
	"code.execute":         "Run Python in a sandbox for calculations, data analysis, and charts.",
	"automations.schedule": "Set up a task that runs on a schedule, such as a morning briefing.",
	"news.read":            "Today's AI news from toskar.ai.",
	"automations.results":  "The latest result of each of your automations.",
	"data.schema":          "See the tables in a database or spreadsheet connected in Knowledge.",
	"data.query":           "Answer questions from a connected database or spreadsheet.",
	"data.remember":        "Remember what a term means in your data.",
}
