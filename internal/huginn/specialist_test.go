package huginn

import (
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

var tireShop = Specialist{
	ID: "sai:tire-assistant", Name: "Tire Assistant", Goal: "Help tire shop customers find the right tires",
	Questions: []string{
		"What tire size fits a 2018 Honda Civic?",
		"Do you have winter tires in 225/45R17?",
		"How much is a tire rotation and balance?",
		"Which all-season tires are quiet on the highway?",
		"What does the load index on a tire mean?",
		"Can I mix winter and all-season tires?",
	},
}

var recipes = Specialist{
	ID: "sai:kitchen", Name: "Kitchen Helper", Goal: "Suggest recipes from what is in the pantry",
	Questions: []string{"What can I cook with rice and beans?", "A quick recipe with chicken and rice?", "Dessert recipe without eggs?"},
}

func TestChooseSpecialist(t *testing.T) {
	list := []Specialist{recipes, tireShop}
	for _, tc := range []struct {
		message string
		kind    Kind
		want    string
	}{
		{"What winter tires fit a 2019 Civic?", Chat, "sai:tire-assistant"},
		{"Is a tire rotation worth it before winter?", Chat, "sai:tire-assistant"},
		{"Ask the Tire Assistant: hello there", Chat, "sai:tire-assistant"},
		{"Give me a recipe using rice and chicken", Chat, "sai:kitchen"},
		// Not about either.
		{"What is the capital of France?", Chat, ""},
		{"Write a poem about the ocean and the sky", Chat, ""},
		// One topic word in a long, unrelated message is not enough.
		{"Explain how the federal reserve sets interest rates and why a tire company would care about inflation trends", Research, ""},
		// Needs tools, current information, or code: never a specialist.
		{"What are winter tire prices today?", Current, ""},
		{"Write a Python script that lists tire sizes", Coding, ""},
		{"Find tire invoices in my Documents folder", Local, ""},
		{"", Chat, ""},
	} {
		got, reason, ok := ChooseSpecialist(tc.message, tc.kind, list)
		if tc.want == "" {
			if ok {
				t.Errorf("%q routed to %s (%s)", tc.message, got.ID, reason)
			}
			continue
		}
		if !ok || got.ID != tc.want {
			t.Errorf("%q = %q, want %s", tc.message, got.ID, tc.want)
			continue
		}
		if !strings.HasPrefix(reason.Render("en"), "Auto chose "+got.Name) {
			t.Errorf("reason = %q", reason)
		}
	}
	if _, reason, _ := ChooseSpecialist("What winter tires fit a 2019 Civic?", Chat, list); !strings.Contains(reason.Render("en"), "(tire, winter)") {
		t.Errorf("reason = %q", reason)
	}
	if _, _, ok := ChooseSpecialist("What winter tires fit a 2019 Civic?", Chat, nil); ok {
		t.Error("routed with no specialists")
	}
}

func TestSupportingModelsNeverAnswer(t *testing.T) {
	chat := contracts.Model{ID: "llama-3.2-1b-q4", DisplayName: "Llama 3.2 1B", Installed: true, MemoryNeeded: 2 << 30, Tags: []string{"general"}}
	embed := contracts.Model{ID: "nomic-embed-text-v1.5-q4", Installed: true, MemoryNeeded: 4 << 30, Status: "running"}
	rerank := contracts.Model{ID: "custom", DisplayName: "BGE Reranker v2", Installed: true, MemoryNeeded: 3 << 30}
	classifier := contracts.Model{ID: "intent", Installed: true, Purpose: []string{"classifier"}, MemoryNeeded: 3 << 30}
	listed := contracts.Model{ID: "listed", Installed: true, SupportRole: contracts.SupportEmbedding, MemoryNeeded: 5 << 30}
	for m, want := range map[*contracts.Model]string{&chat: "", &embed: "embedding", &rerank: "reranker", &classifier: "classifier", &listed: "embedding"} {
		if got := SupportRoleOf(*m); got != want {
			t.Errorf("%s: role %q, want %q", m.ID, got, want)
		}
	}
	all := []contracts.Model{embed, rerank, classifier, listed, chat}
	for _, k := range []Kind{Chat, Research, Coding, Current} {
		if c, ok := ChooseFor(k, EffortThorough, all, 0); !ok || c.Model.ID != chat.ID {
			t.Errorf("%s chose %q", k, c.Model.ID)
		}
	}
	if m, ok := Fallback("other", append(all, contracts.Model{ID: "other", Installed: true}), 0); !ok || m.ID != chat.ID {
		t.Errorf("fallback = %q", m.ID)
	}
	if _, ok := ChooseFor(Chat, EffortAuto, []contracts.Model{embed}, 0); ok {
		t.Error("an embedding model was chosen to chat")
	}
}

func TestToolsForConnectedServices(t *testing.T) {
	available := []string{"internet.search", "github.search", "github.issue", "homeassistant.states", "homeassistant.call"}
	tools.SetConnected("homeassistant", []tools.Definition{
		{ID: "homeassistant.states", Risk: tools.RiskRead},
		{ID: "homeassistant.call", Risk: tools.RiskWrite},
	})
	t.Cleanup(func() { tools.SetConnected("homeassistant", nil) })
	has := func(list []string, id string) bool {
		for _, v := range list {
			if v == id {
				return true
			}
		}
		return false
	}
	gh := ToolsFor(Chat, "What open issues are there in yeixio/toskar-core?", available)
	if !has(gh, "github.search") || has(gh, "homeassistant.states") {
		t.Errorf("issues question offered %v", gh)
	}
	ha := ToolsFor(Local, "Turn off the kitchen lights", available)
	if !has(ha, "homeassistant.call") || has(ha, "github.search") {
		t.Errorf("lights request offered %v", ha)
	}
	// A question is never offered a way to change something.
	q := ToolsFor(Current, "Which lights are on right now?", available)
	if !has(q, "homeassistant.states") || has(q, "homeassistant.call") {
		t.Errorf("lights question offered %v", q)
	}
	// Words the service taught, such as device names.
	tools.SetConnected("homeassistant", []tools.Definition{
		{ID: "homeassistant.states", Risk: tools.RiskRead, Cues: []string{"porch temperature"}},
		{ID: "homeassistant.call", Risk: tools.RiskWrite, Cues: []string{"porch temperature"}},
	})
	if got := ToolsFor(Chat, "What is the porch temperature?", available); !has(got, "homeassistant.states") || has(got, "homeassistant.call") {
		t.Errorf("device question offered %v", got)
	}
	if got := ToolsFor(Chat, "What temperature should I bake bread at?", available); has(got, "homeassistant.states") {
		t.Errorf("unrelated question offered %v", got)
	}
	if got := ToolsFor(Chat, "Ask Home Assistant what the porch temperature is", available); !has(got, "homeassistant.states") {
		t.Errorf("named service offered %v", got)
	}
	if got := ToolsFor(Chat, "What is the capital of France?", available); has(got, "github.search") || has(got, "homeassistant.states") {
		t.Errorf("unrelated question offered %v", got)
	}
}

func TestToolsForMCPSources(t *testing.T) {
	available := []string{"internet.search", "linear.list_issues", "linear.create_issue", "time.get_current_time"}
	tools.SetConnected("mcp:linear", []tools.Definition{
		{ID: "linear.list_issues", Risk: tools.RiskRead, Cues: []string{"linear", "ticket", "tickets"}},
		{ID: "linear.create_issue", Risk: tools.RiskWrite, Cues: []string{"linear", "ticket", "tickets"}},
	})
	tools.SetConnected("mcp:time", []tools.Definition{{ID: "time.get_current_time", Risk: tools.RiskRead, Always: true}})
	t.Cleanup(func() {
		tools.SetConnected("mcp:linear", nil)
		tools.SetConnected("mcp:time", nil)
	})
	has := func(list []string, id string) bool {
		for _, v := range list {
			if v == id {
				return true
			}
		}
		return false
	}
	if got := ToolsFor(Chat, "Which tickets are assigned to me?", available); !has(got, "linear.list_issues") || has(got, "linear.create_issue") {
		t.Errorf("ticket question offered %v", got)
	}
	if got := ToolsFor(Chat, "Add a ticket in Linear for the login bug", available); !has(got, "linear.create_issue") {
		t.Errorf("ticket request offered %v", got)
	}
	// A source set to always be offered comes with every request.
	got := ToolsFor(Chat, "What is the capital of France?", available)
	if !has(got, "time.get_current_time") || has(got, "linear.list_issues") {
		t.Errorf("unrelated question offered %v", got)
	}
}

func TestClaimsAction(t *testing.T) {
	for _, a := range []string{"Done! Your Downloads folder is now empty.", "I've deleted the files.", "The email has been sent.", "I successfully pushed the commit."} {
		if !ClaimsAction(a) {
			t.Errorf("missed %q", a)
		}
	}
	for _, a := range []string{"I did not delete anything.", "You can delete them with rm.", "Deleted files go to the Trash.", "The capital of France is Paris."} {
		if ClaimsAction(a) {
			t.Errorf("false alarm %q", a)
		}
	}
}

// A flight question is offered the flight look-up (#710), and an ordinary
// message with a number isn't.
func TestToolsForFlights(t *testing.T) {
	available := []string{"internet.search", "flights.status"}
	tools.SetConnected("flights", []tools.Definition{{ID: "flights.status", Risk: tools.RiskRead}})
	t.Cleanup(func() { tools.SetConnected("flights", nil) })
	offered := func(msg string) bool {
		for _, id := range ToolsFor(Current, msg, available) {
			if id == "flights.status" {
				return true
			}
		}
		return false
	}
	for _, msg := range []string{"American Airlines flight 3595 what gate in Chicago this morning?", "Is AA3595 on time?", "When does UA 912 land?", "what's the boarding time for my DL1"} {
		if !offered(msg) {
			t.Errorf("%q wasn't offered the flight look-up", msg)
		}
	}
	for _, msg := range []string{"Count to 100", "What happened in 2024?", "Turn the volume up to 40"} {
		if offered(msg) {
			t.Errorf("%q was offered the flight look-up", msg)
		}
	}
}

// Sonarr is looked at for the person's own shows, and offered a search only
// when they ask for one (#1309).
func TestToolsForSonarr(t *testing.T) {
	available := []string{"internet.search", "sonarr.overview", "sonarr.search"}
	tools.SetConnected("sonarr", []tools.Definition{{ID: "sonarr.overview", Risk: tools.RiskRead}, {ID: "sonarr.search", Risk: tools.RiskWrite}})
	t.Cleanup(func() { tools.SetConnected("sonarr", nil) })
	for message, want := range map[string][2]bool{
		"What's on this week in Sonarr?":                         {true, false},
		"When is the next episode of Severance?":                 {true, false},
		"Search Sonarr for the missing episodes of Severance":    {true, true},
		"Which of my shows are missing episodes?":                {true, false},
		"My laptop is slow while downloading a big file":         {false, false},
		"Search for a good recipe with leeks":                    {false, false},
		"What are the best movies of 2024, and who made them?":   {false, false},
		"Find me the missing key in this JSON: {\"a\": 1, \"b\"": {false, false},
	} {
		got := ToolsFor(Chat, message, available)
		if has := [2]bool{slices.Contains(got, "sonarr.overview"), slices.Contains(got, "sonarr.search")}; has != want {
			t.Errorf("%q was offered %v", message, got)
		}
	}
}

// Jellyfin is looked at for what the person has or could watch, and a Seerr
// request is answered only when they ask to (#1309).
func TestToolsForJellyfinAndSeerr(t *testing.T) {
	available := []string{"internet.search", "jellyfin.library", "seerr.requests", "seerr.answer"}
	tools.SetConnected("jellyfin", []tools.Definition{{ID: "jellyfin.library", Risk: tools.RiskRead}})
	tools.SetConnected("seerr", []tools.Definition{{ID: "seerr.requests", Risk: tools.RiskRead}, {ID: "seerr.answer", Risk: tools.RiskWrite}})
	t.Cleanup(func() { tools.SetConnected("jellyfin", nil); tools.SetConnected("seerr", nil) })
	for message, want := range map[string][3]bool{
		"Do we have Dune in Jellyfin?":                   {true, false, false},
		"Do I have any Batman movies?":                   {true, false, false},
		"What's a good comedy to watch tonight?":         {true, false, false},
		"What should we watch tonight?":                  {true, false, false},
		"Any new movie requests?":                        {false, true, false},
		"Approve the request for Dune in Seerr":          {false, true, true},
		"Which stocks should I watch out for this year?": {false, false, false},
		"Write a feature request for a dark mode":        {false, false, false},
		"What are the best movies of 2024?":              {false, false, false},
	} {
		got := ToolsFor(Chat, message, available)
		if has := [3]bool{slices.Contains(got, "jellyfin.library"), slices.Contains(got, "seerr.requests"), slices.Contains(got, "seerr.answer")}; has != want {
			t.Errorf("%q was offered %v", message, got)
		}
	}
}

// Plex's name is part of other words, which aren't about it (#1309).
func TestAboutPlex(t *testing.T) {
	for message, want := range map[string]bool{
		"What's new on Plex?":          true,
		"Explain this complex theorem": false,
		"Ask Perplexity":               false,
	} {
		if got := aboutService("plex", message); got != want {
			t.Errorf("%q about Plex: %v", message, got)
		}
	}
}

// Lidarr is looked at for the person's own music (#1309).
func TestAboutLidarr(t *testing.T) {
	for message, want := range map[string]bool{
		"What albums are coming out this month?": true,
		"Any missing albums?":                    true,
		"When is the next album by Air?":         true,
		"What's the best way to learn guitar?":   false,
		"Make a photo album for grandma":         false,
	} {
		if got := aboutService("lidarr", message); got != want {
			t.Errorf("%q about Lidarr: %v", message, got)
		}
	}
	if !asksToAct("lidarr", "Download the new Air album") || asksToAct("lidarr", "Any missing albums?") {
		t.Error("asking to search was misread")
	}
}
