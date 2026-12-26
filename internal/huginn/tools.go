package huginn

import (
	"github.com/yeixio/toskar-core/internal/inventory"
	"regexp"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/tools"
)

// Tool groups, by capability. A request is offered whole groups.
var toolGroups = map[string][]string{
	"web":    {"internet.search", "internet.open"},
	"read":   {"filesystem.search", "filesystem.read"},
	"write":  {"filesystem.write"},
	"create": {"files.create"},
	"sheet":  {"spreadsheet.analyze"},
	"code":   {"code.execute"},
	"listen": {"speech.transcribe"},
	"speak":  {"speech.synthesize"},
	"draw":   {"image.generate"},
	"film":   {"video.generate"},
	// extend continues a clip in the chat (#155).
	"extend": {"video.extend"},
	// shots makes a longer video as a series of shots (#790).
	"shots": {"video.shots"},
	// recut cuts, slows, reverses, or joins clips in the chat (#1311).
	"recut":   {"video.edit"},
	"browse":  {"browser.open", "browser.click", "browser.type", "browser.extract", "browser.download", "browser.screenshot", "browser.handover", "browser.close"},
	"places":  {"places.search", "places.details", "maps.route", "maps.distance"},
	"retouch": {"image.edit"},
	"shell":   {"terminal"},
	"gitr":    {"git.status", "git.diff", "git.log", "git.show"},
	"gitw":    {"git.add", "git.commit", "git.push"},
	// schedule drafts an automation the person confirms (#204).
	"schedule": {"automations.schedule"},
	// news reads the AI news, and results the latest results of the
	// person's automations, such as a morning briefing (toskar-apps#142).
	"news":    {"news.read"},
	"results": {"automations.results"},
	// data asks the person's databases and spreadsheets (#1372).
	"data": {"data.schema", "data.query", "data.remember"},
}

// Groups each kind of request gets before cues in the message add more.
var kindGroups = map[Kind][]string{
	// A plain question is answered directly; small models offered tools
	// for one reach for them (found by the quality set, §64). Cues in the
	// message still add what it asks for.
	Chat:     {},
	Current:  {"web", "create"},
	Research: {"web", "create", "read"},
	Coding:   {"web", "create", "read", "write", "shell", "gitr"},
	Local:    {"read", "write", "create", "shell", "gitr", "gitw"},
}

var (
	// cueData is a question about records: totals, counts, customers,
	// orders, a database or a table (#1372).
	cueData  = regexp.MustCompile(`(?i)\b(databases?|sql|quer(y|ies)|tables?|spreadsheets?|csv|xlsx|records?|customers?|orders?|invoices?|sales|revenue|inventory|how many|total|top \d+|count|sum|average|per (month|week|day|year|customer)|last (month|quarter|year)|this (month|quarter|year))\b`)
	cueRead  = regexp.MustCompile(`(?i)(\b(files?|folders?|director(y|ies)|documents?|workspace|repo|repository|project|readme|log file)\b|[~./][\w./-]*/[\w.-]+|\b\w+\.(go|py|js|ts|tsx|md|txt|json|ya?ml|toml|csv|log|sh)\b)`)
	cueWrite = regexp.MustCompile(`(?i)\b(save|write|edit|update|change|fix|rename|append|create)\b.{0,40}\b(file|files|folder|config|readme|script)\b`)
	// "make" is the build tool only as one: "make test", a Makefile, or
	// "run make" (which "run" covers). "Make a picture of a dog" isn't a
	// shell command (#391 follow-up).
	cueShell   = regexp.MustCompile(`(?i)\b(run|execute|install|build|compile|terminal|command|shell|script|npm|pnpm|pip|brew|go test|go build|makefile|make (test|build|install|clean|all|check|lint|dev|ci|release|run))\b`)
	cueGit     = regexp.MustCompile(`(?i)\b(git|commit|branch|diff|merge|rebase|staged|push|pull request)\b`)
	cueGitW    = regexp.MustCompile(`(?i)\b(commit|stage|push)\b`)
	cueMake    = regexp.MustCompile(`(?i)\b(make|create|write|generate|export|save|build)\b.{0,40}\b(files?|spreadsheets?|documents?|docs?|csv|xlsx|pdf|tables?|reports?|lists?)\b`)
	cueCode    = regexp.MustCompile(`(?i)\b(calculat\w*|comput\w*|analy[sz]\w*|plot\w*|charts?|graphs?|python|statistic\w*|regression|correlat\w*|simulat\w*|forecast\w*|average|median|percentiles?|run (this|the|my) code)\b`)
	cueListen  = regexp.MustCompile(`(?i)\b(transcri\w*|recordings?|voice (notes?|memos?|messages?)|audio|podcasts?|what (does|did) (it|she|he|they) say)\b`)
	cueSpeak   = regexp.MustCompile(`(?i)(\b(read (it|this|that|them)?\s*(aloud|out loud)|out loud|aloud|text to speech|narrat\w*|voice ?over|audio version|say it)\b)`)
	cueDraw    = regexp.MustCompile(`(?i)(\b(draw|paint|sketch|illustrat\w*|render)\b|\b(make|create|generate|design|produce|give me)\b.{0,40}\b` + inventory.PictureNouns + `\b)`)
	cueRetouch = regexp.MustCompile(`(?i)\b(edit|change|retouch|recolou?r|remove|replace|turn|make|add)\b.{0,40}\b(images?|pictures?|photos?|backgrounds?|\w+\.(png|jpe?g))\b`)
	cuePlaces  = regexp.MustCompile(`(?i)(\b(near (me|here|by)|nearby|nearest|closest|directions?|route (from|between)|how (far|long does it take)|distance (from|to|between)|drive (from|to)|walk (from|to)|get (from|to)|address (of|for)|open now|opening hours|restaurants?|caf[eé]s?|pharmac(y|ies)|gas stations?)\b)`)
	cueFilm    = regexp.MustCompile(`(?i)\b(videos?|clips?|animat\w*|movies?|footage|gifs?|bring (it|this|that|the|my)( \w+)? to life|make (it|this) move)\b`)
	// Continuing a clip: "make the clip longer", "extend this video".
	cueExtend = regexp.MustCompile(`(?i)\b(continue|extend|lengthen|longer|keep (it )?going|what happens next|next (part|scene|shot))\b`)
	// A longer video: a minute, scenes, a story, or more than 5 seconds.
	cueShots = regexp.MustCompile(`(?i)\b(minutes?|mins?|long|longer|scenes?|shots?|story|stories|series|episodes?|trailer|short (film|movie)|([6-9]|[1-9]\d+)[ -]?(s|secs?|seconds?))\b`)
	// A clip's frames are about a clip that exists, whatever else is said.
	cueFrames = regexp.MustCompile(`(?i)\bframes? of\b`)
	// A clip that's already there: this video, the attached clip.
	cueClipThere = regexp.MustCompile(`(?i)\b(this|that|these|those|the|my|your|attached)( \w+){0,2} (videos?|clips?|movies?|footage|gifs?)\b`)
	// The same in the other languages whose letters cueFilm reads: das Video,
	// este clip, la vidéo, questo video.
	cueClipThereElse = regexp.MustCompile(`(?i)(^|\s)(das|der|den|dieses|diesen|mein(en)?|el|este|ese|mi|la|le|les|cette|ce|ma|mon|il|questo|quel|mio|o|esse|meu|os|los|las|die) (clips?|v[ií]d[eé]os?)($|[\s.,;:!?])`)
	// Cutting a clip, or changing how it plays (#1311).
	cueRecut     = regexp.MustCompile(`(?i)\b(trim\w*|cut|shorten|shorter|slow(er)?( \w+){0,2} down|slower|slow[- ]?mo(tion)?|speed( \w+){0,3} up|faster|(half|double|twice)( the)? speed|reversed?|in reverse|backwards?|loop(ed|s|ing)?|boomerang|repeat|join|combine|merge|stitch|splice|(keep|remove|drop|delete)( only| just)?( the)? (first|last))\b`)
	cueRecutElse = regexp.MustCompile(`(?i)(^|\s)(k[uü]rz\w*|schneid\w*|langsamer|schneller|r[uü]ckw[aä]rts|wiederhol\w*|verbind\w*|rec[oó]rt\w*|c[oó]rt[ae]\w*|ralent\w*|aceler\w*|m[aá]s (lento|r[aá]pido)|al rev[eé]s|rep[ií]te\w*|une|coupe\w*|raccourci\w*|acc[eé]l[eè]r\w*|[aà] l'envers|r[eé]p[eè]te\w*|taglia\w*|accorcia\w*|rallenta\w*|accelera\w*|al contrario|ripeti\w*|unisci\w*|mais (lento|r[aá]pido)|desaceler\w*|ao contr[aá]rio|repita|junte)($|[\s.,;:!?])`)
	// A question, by its first word.
	cueQuestion = regexp.MustCompile(`(?i)^\W*(do|does|did|is|are|was|were|has|have|what|what's|whats|which|who|where|when|why|how|should|will)\b`)
	// Asks to make one, even in a question: "Can you make a video?", "Do a clip of rain".
	cueClipMake = regexp.MustCompile(`(?i)\b(make|create|generate|produce|film|shoot|render)\b|^\W*do (a|an|me)\b`)
	cueBrowse   = regexp.MustCompile(`(?i)(\b(browser|click|fill (in|out)|sign up|add to (my )?cart|on (the|that|their) (site|page|website)|log ?in to|screenshot|navigate to)\b|\bgo to \S+\.\w{2,}\b)`)
	cueSheet    = regexp.MustCompile(`(?i)\b(spreadsheets?|xlsx|csv|excel|workbooks?|sheets?)\b`)
	cueSchedule = regexp.MustCompile(`(?i)\b(remind me|automat(e|ion|ions)|recurring|on a schedule|schedule (a|an|this|that|it|the) (task|job|check|summary|report|reminder))\b`)
	cueWeb      = regexp.MustCompile(`(?i)(\b(search|web|online|internet|look up|website|url|links?|news|latest)\b|https?://)`)
)

// AsksToRecut reports a message about cutting a clip that's already there, or
// changing how it plays: "make the clip slower", "keep the last two seconds
// of this video". It isn't a request for a new clip.
func AsksToRecut(message string) bool {
	return cueRecut.MatchString(message) && cueClipThere.MatchString(message) ||
		cueRecutElse.MatchString(message) && cueClipThereElse.MatchString(message)
}

// ToolsFor picks the tools worth offering for a request (spec §16): the
// groups its kind needs, plus any the message asks for, limited to the
// tools the profile has. Offering fewer tools keeps small models from
// reaching for the wrong one, and keeps the prompt short.
// AsksForClip reports a message that wants a clip made, not one that only
// talks about one. "Do these frames of a video change?" made a new clip,
// minutes of work and no answer. The words for a clip are much the same in many
// languages, so this keeps cueFilm's reach and only leaves out what's clearly
// about a clip that's already there, or an English question that doesn't ask
// to make one.
func AsksForClip(message string) bool {
	switch {
	case !cueFilm.MatchString(message), cueFrames.MatchString(message), AsksToRecut(message):
		return false
	case cueClipMake.MatchString(message):
		return true
	}
	return !cueClipThere.MatchString(message) && !cueQuestion.MatchString(message)
}

func ToolsFor(k Kind, message string, available []string) []string {
	want := map[string]bool{}
	for _, g := range kindGroups[k] {
		want[g] = true
	}
	if cueRead.MatchString(message) {
		want["read"] = true
	}
	if cueWrite.MatchString(message) {
		want["read"], want["write"] = true, true
	}
	if cueShell.MatchString(message) {
		want["shell"] = true
	}
	if cueGit.MatchString(message) {
		want["gitr"] = true
		if cueGitW.MatchString(message) {
			want["gitw"] = true
		}
	}
	// A request for places is looked up on the web first (#1126), so it
	// needs web search offered.
	if cueWeb.MatchString(message) || tools.MessageAsksToFind(message) || tools.MessageAsksForPlaces(message) {
		want["web"] = true
	}
	if cueMake.MatchString(message) {
		want["create"] = true
	}
	if cueSheet.MatchString(message) {
		want["sheet"] = true
	}
	if cueCode.MatchString(message) {
		want["code"] = true
	}
	if cueListen.MatchString(message) {
		want["listen"] = true
	}
	if cueSpeak.MatchString(message) {
		want["speak"] = true
	}
	if cuePlaces.MatchString(message) {
		want["places"] = true
	}
	if cueBrowse.MatchString(message) {
		want["browse"] = true
	}
	if AsksForClip(message) {
		want["film"] = true
	}
	if cueExtend.MatchString(message) && cueFilm.MatchString(message) {
		want["extend"] = true
	}
	if AsksToRecut(message) {
		want["recut"] = true
	}
	if cueShots.MatchString(message) && AsksForClip(message) {
		want["shots"] = true
	}
	if cueDraw.MatchString(message) {
		want["draw"] = true
	}
	if cueRetouch.MatchString(message) {
		want["retouch"] = true
	}
	// Words in every language with request words find a repeating
	// schedule, such as "every morning" or "jeden Montag".
	if cueSchedule.MatchString(message) || automations.Recurring(message) {
		want["schedule"] = true
	}
	// Words in each of the app's languages ask for the AI news or an
	// automation's latest result (i18n/lookups).
	if AsksForNews(message) {
		want["news"] = true
	}
	if AsksForResults(message) {
		want["results"] = true
	}
	if cueData.MatchString(message) {
		want["data"] = true
	}
	var out []string
	for _, id := range available {
		for g, ids := range toolGroups {
			if want[g] && slices.Contains(ids, id) {
				out = append(out, id)
				break
			}
		}
		// Tools outside the built-in groups, such as connected services
		// and MCP tool sources, are offered when the message names the
		// service or its subject, or always when the person said so.
		// One that changes something also needs the message to ask for a
		// change, so a question is never offered a way to act.
		if grouped(id) {
			continue
		}
		def, known := tools.Lookup(id)
		service, _, _ := strings.Cut(id, ".")
		if (known && def.Always) || aboutService(service, message) {
			if known && def.Risk == tools.RiskWrite && !asksToAct(service, message) {
				continue
			}
			out = append(out, id)
		}
	}
	return out
}

// cueLibrary is a question about the person's own movies and shows (#1309).
var cueLibrary = regexp.MustCompile(`(?i)\b(my (tv )?(movies?|films?|shows|series)|((what|something|anything|movies?|films?|shows?|series|comedy|thriller|documentary) (\w+ ){0,3}(to|should (i|we)) watch|(recently|newly) added|movie night)|do (i|we) have .{0,40}\b(movies?|films?|shows?|series|episodes?)|who'?s watching)\b`)

// serviceCues are what a message says when it is about a connected service
// without naming it (§32).
var serviceCues = map[string]*regexp.Regexp{
	"github":   regexp.MustCompile(`(?i)\b(git ?hub|issues?|pull requests?|PRs?)\b`),
	"email":    regexp.MustCompile(`(?i)\b(e-?mails?|inbox|mail|messages? from|unread|newsletters?|replies|reply to)\b`),
	"calendar": regexp.MustCompile(`(?i)\b(calendar|schedule|meetings?|appointments?|events?|agenda|free (time|on|at|this|next|tomorrow)|busy|available|availability|book (a|an|time)|reschedule|tomorrow|this week|next week)\b`),
	// A flight's number, or a question about one's gate or times (#710).
	"flights": regexp.MustCompile(`(?i:\b(flights?|gates?|boarding|departures?|arrivals?|layover|delayed)\b)|\b([A-Z]{2}|[A-Z][0-9]|[0-9][A-Z])[0-9]{1,4}\b|\b[A-Z]{2} [0-9]{2,4}\b`),
	// The person's own shows and movies, not any (#1309): "when is the new
	// episode of Severance?" is worth a look there, "best movies of 2024"
	// isn't.
	"sonarr":        regexp.MustCompile(`(?i)\b(my (tv )?(shows|series)|(new|next|latest|missing) episodes?|episodes? (of|air|airs|airing)|tv shows? (tonight|this week|today|tomorrow)|what'?s downloading)\b`),
	"radarr":        regexp.MustCompile(`(?i)\b(my movies?|missing movies?|movies? (library|coming|tonight|this week|this month)|what'?s downloading)\b`),
	"lidarr":        regexp.MustCompile(`(?i)\b(my (music|albums?|artists?)|missing albums?|(new|next|latest) albums? (by|from|of|out)|albums? (are |is )?(coming|out) (out |this |next )*(soon|week|month)|what'?s downloading)\b`),
	"jellyfin":      cueLibrary,
	"plex":          cueLibrary,
	"seerr":         regexp.MustCompile(`(?i)\b(overseerr|jellyseerr|(movie|film|show|series|media) requests?|requested (a |any |the )?(movies?|films?|shows?|series))\b`),
	"homeassistant": regexp.MustCompile(`(?i)(\bhome ?assistant\b|\b(lights?|lamps?|thermostat|heating|switch(es)?|sensors?|garage door|front door|locks?|fans?|blinds)\b)`),
}

// cueAction is a message asking to change something rather than to know.
var cueAction = regexp.MustCompile(`(?i)\b(turn|switch|set|dim|brighten|open|close|lock|unlock|start|stop|toggle|activate|run|comment|reply|respond|post|write|add|reopen|label|assign|tell them|send|draft|archive|schedule|book|reschedule|move|cancel|create|put)\b`)

// cueSearch is what asks Sonarr, Radarr, or Lidarr to look for something. In other
// services these words only read.
var cueSearch = regexp.MustCompile(`(?i)\b(search|download|look for|find|get|grab|start|add|put)\b`)

// cueAnswer is what answers a request in Seerr.
var cueAnswer = regexp.MustCompile(`(?i)\b(approve|accept|allow|decline|deny|reject|answer)\b`)

// asksToAct reports a message that asks a service to do something.
func asksToAct(service, message string) bool {
	if service == "sonarr" || service == "radarr" || service == "lidarr" {
		return cueSearch.MatchString(message)
	}
	if service == "seerr" {
		return cueAnswer.MatchString(message)
	}
	return cueAction.MatchString(message)
}

func aboutService(service, message string) bool {
	lower := strings.ToLower(message)
	// A short name is part of other words, as Plex is of complex.
	if len(service) > 4 && strings.Contains(lower, service) || containsWord(lower, service) {
		return true
	}
	if re, ok := serviceCues[service]; ok && re.MatchString(message) {
		return true
	}
	// Words the service itself taught, such as its device names.
	for _, def := range tools.ConnectedDefinitions() {
		if !strings.HasPrefix(def.ID, service+".") {
			continue
		}
		for _, cue := range def.Cues {
			if containsWord(lower, strings.ToLower(cue)) {
				return true
			}
		}
	}
	return false
}

func containsWord(text, word string) bool {
	if len(word) < 3 {
		return false
	}
	for i := 0; ; {
		k := strings.Index(text[i:], word)
		if k < 0 {
			return false
		}
		start, end := i+k, i+k+len(word)
		before := start == 0 || !isWordByte(text[start-1])
		after := end == len(text) || !isWordByte(text[end])
		if before && after {
			return true
		}
		i = start + 1
	}
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

func grouped(id string) bool {
	for _, ids := range toolGroups {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}
