package huginn

import (
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestClassify(t *testing.T) {
	cases := map[string]Kind{
		"hi there":                                      Chat,
		"What is DNS?":                                  Chat,
		"What's my zip code format in Canada?":          Chat,
		"I take a yoga class on Mondays, any tips?":     Chat,
		"What's the weather in Denver?":                 Current,
		"Who won the game last night?":                  Current,
		"What is the latest news about the Mars rover?": Current,
		"Summarize https://example.com/post":            Current,
		"Fix the bug in my Python script":               Coding,
		"Why does `x := foo()` fail to compile?":        Coding,
		"Write a function that reverses a string":       Coding,
		"What's wrong with my C++ loop":                 Coding,
		"Compare the pros and cons of three NAS drives": Research,
		"Make a plan for moving to a new city":          Research,
		"Run the tests in this repo":                    Local,
		"What files are in my Downloads folder?":        Local,
		"List my files in this folder":                  Local,
		"How do I use underscore in names?":             Chat,
		"":                                              Chat,
	}
	for msg, want := range cases {
		if got := Classify(msg); got != want {
			t.Errorf("Classify(%q) = %s, want %s", msg, got, want)
		}
	}
	if got := Classify(strings.Repeat("Tell me a story about a fox. ", 30)); got != Research {
		t.Errorf("a long request = %s, want research", got)
	}
}

const gb = 1_000_000_000

func model(id string, mem uint64, tags, purpose []string, caps contracts.ModelCapabilities) contracts.Model {
	return contracts.Model{ID: id, DisplayName: id, Installed: true, MemoryNeeded: mem, Tags: tags, Purpose: purpose, Capabilities: caps}
}

var (
	tiny    = model("llama-1b", 1.6*gb, []string{"general", "fast"}, []string{"assistant", "general"}, contracts.ModelCapabilities{ToolCalling: true})
	mid     = model("qwen-7b", 6.4*gb, []string{"general"}, []string{"assistant", "general"}, contracts.ModelCapabilities{ToolCalling: true})
	coder   = model("coder-7b", 6.4*gb, []string{"coding"}, []string{"coding"}, contracts.ModelCapabilities{ToolCalling: true, Coding: true})
	big     = model("qwen-14b", 12*gb, []string{"general", "large", "reasoning"}, []string{"assistant", "general", "research"}, contracts.ModelCapabilities{ToolCalling: true})
	gemma   = model("gemma-9b", 8*gb, []string{"general", "large"}, []string{"assistant", "general"}, contracts.ModelCapabilities{})
	r1      = model("r1-7b", 6.4*gb, []string{"reasoning"}, []string{"research"}, contracts.ModelCapabilities{})
	vision  = model("llava-7b", 7*gb, []string{"vision", "general"}, []string{"assistant", "general"}, contracts.ModelCapabilities{})
	library = []contracts.Model{tiny, mid, coder, big, gemma, r1, vision}
)

func TestChooseMatchesTheRequest(t *testing.T) {
	const ram = 24 * gb // quick ≤ 9.6 GB, full ≤ 14.4 GB
	cases := []struct {
		kind Kind
		want string
	}{
		{Chat, "gemma-9b"},     // largest conversational model that loads fast
		{Coding, "coder-7b"},   // the coding model
		{Research, "qwen-14b"}, // largest that fits
		{Current, "qwen-14b"},  // must call tools; gemma cannot
		{Local, "qwen-14b"},
	}
	for _, c := range cases {
		got, ok := Choose(c.kind, library, ram)
		if !ok || got.Model.ID != c.want {
			t.Errorf("Choose(%s) = %s, want %s", c.kind, got.Model.ID, c.want)
		}
		if !strings.Contains(got.Reason("en"), c.kind.Describe("en")) || !strings.Contains(got.Reason("en"), got.Model.ID) {
			t.Errorf("reason = %q", got.Reason("en"))
		}
	}
}

func TestChooseQuickQuestionUsesTheLoadedModel(t *testing.T) {
	loaded := mid
	loaded.Status = "running"
	got, _ := Choose(Chat, []contracts.Model{tiny, loaded, gemma}, 24*gb)
	if got.Model.ID != "qwen-7b" {
		t.Fatalf("got %s, want the running qwen-7b", got.Model.ID)
	}
}

func TestChooseRespectsMemory(t *testing.T) {
	got, _ := Choose(Research, library, 8*gb) // full ≤ 4.8 GB
	if got.Model.ID != "llama-1b" {
		t.Fatalf("got %s on an 8 GB computer", got.Model.ID)
	}
	// Nothing fits: the smallest model is still better than no answer.
	got, ok := Choose(Chat, []contracts.Model{big, mid}, 4*gb)
	if !ok || got.Model.ID != "qwen-7b" {
		t.Fatalf("got %s %v", got.Model.ID, ok)
	}
	if _, ok := Choose(Chat, nil, 4*gb); ok {
		t.Fatal("no installed model must report false")
	}
}

func TestFallback(t *testing.T) {
	got, ok := Fallback("qwen-14b", library, 24*gb)
	if !ok || got.ID != "gemma-9b" {
		t.Fatalf("fallback from 14b = %s", got.ID)
	}
	if !Smaller(big, got) {
		t.Fatal("9b after 14b should be called out")
	}
	got, ok = Fallback("llama-1b", []contracts.Model{tiny, mid}, 24*gb)
	if !ok || got.ID != "qwen-7b" {
		t.Fatalf("fallback from the smallest = %s", got.ID)
	}
	if _, ok := Fallback("llama-1b", []contracts.Model{tiny}, 24*gb); ok {
		t.Fatal("no other model must report false")
	}
}

func TestSmallAndLarger(t *testing.T) {
	for p, want := range map[string]float64{"1B": 1, "3.8B": 3.8, "500M": 0.5, "14b": 14} {
		if got, ok := Billions(contracts.Model{Parameters: p}); !ok || got != want {
			t.Errorf("Billions(%q) = %v %v", p, got, ok)
		}
	}
	if _, ok := Billions(contracts.Model{Parameters: "large"}); ok {
		t.Error("an unreadable size is unknown")
	}
	a, b := tiny, mid
	a.Parameters, b.Parameters = "1B", "7B"
	if !Small(a) || Small(b) || Small(contracts.Model{}) {
		t.Fatal("small")
	}
	if got, ok := Larger([]contracts.Model{a, b}, 24*gb); !ok || got.ID != "qwen-7b" {
		t.Fatalf("larger = %v %v", got.ID, ok)
	}
	if _, ok := Larger([]contracts.Model{a}, 24*gb); ok {
		t.Fatal("nothing larger")
	}
}

func TestBudgets(t *testing.T) {
	if b := BudgetFor(EffortAuto, Chat); b.Effort != EffortFast || b.Plan || b.Corrections != 0 {
		t.Fatalf("auto chat = %+v", b)
	}
	if b := BudgetFor(EffortAuto, Research); b.Effort != EffortThorough || b.Pages != 2 || b.Corrections != 2 {
		t.Fatalf("auto research = %+v", b)
	}
	if b := BudgetFor(EffortAuto, Current); b.Effort != EffortBalanced {
		t.Fatalf("auto current = %+v", b)
	}
	if b := BudgetFor(EffortBalanced, Chat); b.Effort != EffortBalanced || !b.Plan {
		t.Fatalf("a chosen effort wins = %+v", b)
	}
	if ParseEffort(" Thorough ") != EffortThorough || ParseEffort("max") != EffortAuto {
		t.Fatal("parse")
	}
}

func TestChooseFollowsEffort(t *testing.T) {
	// Thorough takes the largest model even for a quick question.
	if got, _ := ChooseFor(Chat, EffortThorough, library, 24*gb); got.Model.ID != "qwen-14b" || !strings.Contains(got.Reason("en"), "Thorough effort") {
		t.Fatalf("thorough = %+v", got)
	}
	// Fast keeps research on a quick model that is already loaded.
	loaded := mid
	loaded.Status = "running"
	if got, _ := ChooseFor(Research, EffortFast, []contracts.Model{loaded, big}, 24*gb); got.Model.ID != "qwen-7b" {
		t.Fatalf("fast = %+v", got)
	}
}

func TestToolsFor(t *testing.T) {
	all := []string{"internet.search", "internet.open", "filesystem.search", "filesystem.read", "filesystem.write", "files.create", "terminal", "git.status", "git.diff", "git.commit", "git.push"}
	has := func(list []string, ids ...string) bool {
		for _, id := range ids {
			if !slices.Contains(list, id) {
				return false
			}
		}
		return true
	}
	// A plain question is answered directly, without tools (§64).
	if got := ToolsFor(Chat, "What is DNS?", all); len(got) != 0 {
		t.Fatalf("plain question offered %v", got)
	}
	if got := ToolsFor(Chat, "Search the web for how DNS works", all); !has(got, "internet.search") || has(got, "terminal") {
		t.Fatalf("web cue = %v", got)
	}
	// A request to find something offers the web, so the answer comes from
	// it and not from memory or "search for it yourself" (§21).
	for _, msg := range []string{
		"Can you recommend a good bike for someone up to 500lbs?",
		"Where can I buy a used kayak in Juneau?",
		"What's the best espresso machine under $200?",
		"Can you check for me please?",
		"How much does it cost?",
		"Is there a new Go release?",
	} {
		if got := ToolsFor(Chat, msg, all); !has(got, "internet.search") {
			t.Fatalf("%q offered %v", msg, got)
		}
	}
	for _, msg := range []string{"Suggest a name for my gray cat", "Write a haiku about autumn rain", "What is 17 times 23?"} {
		if got := ToolsFor(Chat, msg, all); len(got) != 0 {
			t.Fatalf("%q offered %v", msg, got)
		}
	}
	if got := ToolsFor(Chat, "Make a spreadsheet of these prices", all); !has(got, "files.create") || has(got, "internet.search") {
		t.Fatalf("file cue = %v", got)
	}
	if got := ToolsFor(Chat, "What's in notes.md?", all); !has(got, "filesystem.read") || has(got, "filesystem.write") {
		t.Fatalf("a file name offers reading = %v", got)
	}
	if got := ToolsFor(Coding, "Fix the bug in main.go", all); !has(got, "filesystem.write", "terminal", "git.diff") || has(got, "git.push") {
		t.Fatalf("coding = %v", got)
	}
	if got := ToolsFor(Local, "commit and push my changes", all); !has(got, "git.commit", "git.push") {
		t.Fatalf("git cues = %v", got)
	}
	images := []string{"image.generate", "image.edit", "files.create"}
	for msg, want := range map[string]string{
		"Draw a fox in the snow":                     "image.generate",
		"Can you make a picture of a lighthouse?":    "image.generate",
		"Make a watercolor of a lighthouse at dusk.": "image.generate",
		"Generate a logo for my bakery":              "image.generate",
		"Remove the background from photo.png":       "image.edit",
		"Change the sky in this image to sunset":     "image.edit",
	} {
		if got := ToolsFor(Chat, msg, images); !has(got, want) {
			t.Errorf("%q offered %v, want %s", msg, got, want)
		}
	}
	browse := []string{"browser.open", "browser.click", "browser.type", "internet.search"}
	for _, msg := range []string{"Go to example.com and click the pricing link", "Fill out the contact form on their website", "Take a screenshot of the page"} {
		if got := ToolsFor(Chat, msg, browse); !has(got, "browser.open", "browser.click") {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	film := []string{"video.generate", "image.generate"}
	for _, msg := range []string{"Make a short video of waves on a beach", "Animate this photo", "Bring this picture to life"} {
		if got := ToolsFor(Chat, msg, film); !has(got, "video.generate") {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	for _, msg := range []string{"Short clip of a dog running", "Can you make a video of the ocean?", "Haz un video de olas en la playa", "Erstelle ein Video von einem Hund", "How would you make a clip of rain?", "Do a clip of rain", "Make the clip longer"} {
		if got := ToolsFor(Chat, msg, film); !has(got, "video.generate") {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	// Talking about a clip isn't asking for one: offered the tool for the
	// first of these, a model made a new clip instead of answering.
	for _, msg := range []string{
		"Do these frames of a video change from one to the next, with something moving, or are they all the same picture?",
		"Look closely at each of these frames of a video. Is any frame garbled or corrupted?",
		"Does this video show a street or market with signs?",
		"Summarize this video",
		"What's a good video editor?",
		"Is the attached clip too dark?",
		"Transcribe my video",
	} {
		if got := ToolsFor(Chat, msg, film); slices.Contains(got, "video.generate") {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	mailCal := []string{"email.search", "email.read", "email.send", "calendar.search", "calendar.availability", "calendar.create"}
	for msg, want := range map[string]string{
		"Anything new in my inbox from Sam?":    "email.search",
		"Reply to Alice's message":              "email.send",
		"Am I free tomorrow afternoon?":         "calendar.availability",
		"Schedule a meeting with Sam on Friday": "calendar.create",
	} {
		if got := ToolsFor(Chat, msg, mailCal); !has(got, want) {
			t.Errorf("%q offered %v, want %s", msg, got, want)
		}
	}
	if got := ToolsFor(Chat, "What is a prime number?", mailCal); len(got) != 0 {
		t.Errorf("plain question offered %v", got)
	}
	maps := []string{"places.search", "places.details", "maps.route", "maps.distance"}
	for _, msg := range []string{"Find coffee near me in Juneau", "Directions from the airport to downtown", "How far is Anchorage from Juneau?", "Is the pharmacy open now?"} {
		if got := ToolsFor(Chat, msg, maps); !has(got, "places.search", "maps.route") {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	for _, msg := range []string{"Where is the bug in this function?", "Add a route to the API"} {
		if got := ToolsFor(Chat, msg, maps); len(got) != 0 {
			t.Errorf("%q offered %v", msg, got)
		}
	}
	if got := ToolsFor(Chat, "What is a pixel?", images); len(got) != 0 {
		t.Errorf("plain question offered %v", got)
	}
	// Only tools the profile has are offered.
	if got := ToolsFor(Local, "run the tests", []string{"terminal"}); len(got) != 1 {
		t.Fatalf("limited profile = %v", got)
	}
}

func TestDeflects(t *testing.T) {
	for _, answer := range []string{
		"I'm a text-based AI model, I don't have direct access to real-time location-based data.",
		`You can search for "Juneau weather" on a search engine like Google.`,
		"I'm not sure, the user needs to check a bike website for that.",
		"I'll search the web for you. [Searching on iPhone's Safari]",
		"You can find these by visiting specialty bike shops or online retailers. Websites like REI list them.",
	} {
		if !Deflects(answer) {
			t.Errorf("not caught: %q", answer)
		}
	}
	for _, answer := range []string{
		"Zize bikes are rated for riders up to 550 lbs: https://zizebikes.com/",
		"It is 48°F with light rain in Juneau.",
		"Paris is the capital of France.",
	} {
		if Deflects(answer) {
			t.Errorf("an answer was caught: %q", answer)
		}
	}
}

func TestSmallTalk(t *testing.T) {
	for _, message := range []string{"Hi! How are you?", "hello", "Thanks so much!", "Good morning, how's it going?", "ok"} {
		if !SmallTalk(message) {
			t.Errorf("not small talk: %q", message)
		}
	}
	for _, message := range []string{"", "Hi! What's the weather in Juneau?", "How are you supposed to season cast iron?", "Thanks. Can you check for me please?"} {
		if SmallTalk(message) {
			t.Errorf("small talk: %q", message)
		}
	}
}

// An answer that tells the person to make the file is caught; one that made
// it, or talks about documents otherwise, isn't (#281).
func TestTellsToMakeFile(t *testing.T) {
	for _, s := range []string{
		"You can copy this text and use any word processor to create your own PDF document, or I can help you with further instructions.",
		"Copy the recipe into Microsoft Word and save it as a PDF.",
		"Paste it into Google Docs, then use File > Download > PDF. You can create the PDF yourself in a minute.",
		"Use an online PDF converter to turn this into a file.",
	} {
		if !TellsToMakeFile(s) {
			t.Errorf("missed %q", s)
		}
	}
	for _, s := range []string{
		"Here is **recipes.pdf**. It's attached below.",
		"The document says the loaf bakes for 50 minutes.",
		"Word processors such as Pages and Word both open .docx files.",
		"Banana bread: mash three bananas, mix in the flour, and bake for an hour.",
	} {
		if TellsToMakeFile(s) {
			t.Errorf("flagged %q", s)
		}
	}
}

// "make" offers the shell only when it means the build tool.
func TestMakeIsntAlwaysAShellCommand(t *testing.T) {
	all := []string{"terminal", "image.generate"}
	if got := ToolsFor(Chat, "make a picture of a dog", all); slices.Contains(got, "terminal") {
		t.Fatalf("make a picture offered the terminal: %v", got)
	}
	for _, msg := range []string{"run make test", "make test is failing", "what's in the Makefile?"} {
		if got := ToolsFor(Chat, msg, all); !slices.Contains(got, "terminal") {
			t.Errorf("%q didn't offer the terminal: %v", msg, got)
		}
	}
}

func TestAboutThemselves(t *testing.T) {
	for _, message := range []string{
		"Where does my sister live?",
		"What's my dog's name?",
		"When is my wife's birthday?",
		"Who is my boss?",
		"Where do I live?",
		"What did I tell you about the trip?",
		"How old is my son?",
	} {
		if !AboutThemselves(message) {
			t.Errorf("not caught: %q", message)
		}
	}
	for _, message := range []string{
		"What should I feed my dog?",
		"Where can I buy a gift for my sister?",
		"What's the weather where my parents are?",
		"Where does the president live?",
		"How do I fix my laptop?",
	} {
		if AboutThemselves(message) {
			t.Errorf("caught: %q", message)
		}
	}
}

func TestIsTask(t *testing.T) {
	for _, msg := range []string{"Fix the failing test", "Set up this project", "Find and clear what's using disk space", "please run the tests", "Install the dependencies", "Clean up my downloads"} {
		if !IsTask(Classify(msg), msg, "terminal", "") {
			t.Errorf("%q isn't a task", msg)
		}
		if !IsTask(Classify(msg), msg, "web", "/p") {
			t.Errorf("%q in a chat with a folder should be a task", msg)
		}
		if IsTask(Classify(msg), msg, "web", "") {
			t.Errorf("%q is a task from the web", msg)
		}
	}
	for _, msg := range []string{"What's a good first car?", "hi there", "Write a poem about rain", "Make a picture of a dog"} {
		if IsTask(Classify(msg), msg, "terminal", "") {
			t.Errorf("%q is a task", msg)
		}
	}
	// Going on with work asked for before stays a task (#1111); a question
	// in the same chat stays a question.
	for _, msg := range []string{"Go ahead and make that fix in tally.go.", "go ahead", "Yes, do it", "OK, make the change", "Please continue", "try again", "Great, apply it"} {
		if !IsTask(Classify(msg), msg, "web", "/p") {
			t.Errorf("%q in a chat with a folder should go on as a task", msg)
		}
		if IsTask(Classify(msg), msg, "web", "") {
			t.Errorf("%q is a task in a chat with no folder", msg)
		}
	}
	for _, msg := range []string{"What does Sum do?", "Why does the test fail?", "Is this the right approach?", "Yesterday's build was fine, why not today?"} {
		if IsTask(Classify(msg), msg, "web", "/p") {
			t.Errorf("%q is a question, not a task", msg)
		}
	}
}

// Work asked for after a statement, or code to make or change, is a task in
// the terminal or with a folder; a question about a failure stays a question
// (#1135).
func TestIsTaskAnywhereInTheMessage(t *testing.T) {
	for _, msg := range []string{
		"The test in sum_test.go fails. Fix Sum so it passes.",
		"Write Reverse in strs/strs.go",
		"Make the tests for price/price.go pass",
		"The build is broken. Please fix it.",
		"go test fails on parser_test.go, fix it",
		"TestSum fails - can you fix it?",
		"I added a test. Make it pass by changing sum.go.",
		"Here's the problem: the tests fail. Fix the code, not the tests.",
		"Change Add in calc/calc.go to return an error",
		"The CI check fails on main, so fix whatever broke it.",
		"Rewrite parse.go to use bufio.",
	} {
		if !IsTask(Classify(msg), msg, "terminal", "") {
			t.Errorf("%q isn't a task", msg)
		}
		if !IsTask(Classify(msg), msg, "web", "/p") {
			t.Errorf("%q in a chat with a folder should be a task", msg)
		}
		if IsTask(Classify(msg), msg, "web", "") {
			t.Errorf("%q is a task from the web", msg)
		}
	}
	for _, msg := range []string{
		"Why does my test fail?",
		"Why does the build fail on CI?",
		"How do I fix a failing test?",
		"Why does my test fail, and how do I fix it?",
		"The tests fail sometimes. Is that normal?",
		"Explain what strs.go does.",
		"Is it possible to make tests faster?",
		"What would you change in sum.go?",
		"My build failed yesterday. What usually causes that?",
		"Which shell command lists hidden files?",
		"What does Sum do?",
	} {
		if IsTask(Classify(msg), msg, "terminal", "/p") {
			t.Errorf("%q is a question, not a task", msg)
		}
	}
}

// Continuing a clip offers video.extend; longer text doesn't (#155).
func TestExtendCue(t *testing.T) {
	avail := []string{"video.generate", "video.extend"}
	for _, msg := range []string{"Make the clip longer", "Extend this video by 3 seconds", "Continue the video: now a surfer paddles out", "What happens next in the clip?"} {
		if got := ToolsFor(Chat, msg, avail); !slices.Contains(got, "video.extend") {
			t.Errorf("%q: %v", msg, got)
		}
	}
	for _, msg := range []string{"Make the essay longer", "Continue the story", "Make a video of rain"} {
		if got := ToolsFor(Chat, msg, avail); slices.Contains(got, "video.extend") {
			t.Errorf("%q offered video.extend: %v", msg, got)
		}
	}
}

// A video longer than one clip offers video.shots; a short clip doesn't (#790).
func TestShotsCue(t *testing.T) {
	avail := []string{"video.generate", "video.extend", "video.shots"}
	for _, msg := range []string{"Make a 1-minute video of a day at the beach", "Make a video in three scenes: sunrise, noon, sunset", "Create a 30 second clip of a city waking up", "Make a short movie about a lost robot"} {
		if got := ToolsFor(Chat, msg, avail); !slices.Contains(got, "video.shots") {
			t.Errorf("%q: %v", msg, got)
		}
	}
	for _, msg := range []string{"Make a video of rain", "Make a 3 second clip of a cat", "Tell me a long story", "How long is this video?"} {
		if got := ToolsFor(Chat, msg, avail); slices.Contains(got, "video.shots") {
			t.Errorf("%q offered video.shots: %v", msg, got)
		}
	}
}

// Cutting a clip, or changing how it plays, offers video.edit and doesn't
// make a new clip; asking for a new clip doesn't offer it (#1311).
func TestRecutCue(t *testing.T) {
	avail := []string{"video.generate", "video.extend", "video.edit"}
	for _, msg := range []string{"Make the clip slower", "Trim this video to the first 2 seconds", "Play that clip backwards", "Speed the video up", "Slow it down in the clip, please: slow the clip down",
		"Can you loop the clip three times?", "Join the two clips", "Combine these videos into one", "Keep only the last second of the video", "Play my video at half speed",
		"Mach das Video langsamer", "Schneide den Clip auf 2 Sekunden", "Recorta el video", "Coupe la vidéo après 2 secondes", "Rallenta il video", "Corte o vídeo"} {
		got := ToolsFor(Chat, msg, avail)
		if !slices.Contains(got, "video.edit") || slices.Contains(got, "video.generate") {
			t.Errorf("%q: %v", msg, got)
		}
	}
	for _, msg := range []string{"Make a slow-motion video of the ocean", "Make a video of a train going faster and faster", "Make a clip of a loop of rope", "Cut the essay to 200 words", "Erstelle ein Video von einem Zug", "Join the meeting"} {
		if got := ToolsFor(Chat, msg, avail); slices.Contains(got, "video.edit") {
			t.Errorf("%q offered video.edit: %v", msg, got)
		}
	}
}
