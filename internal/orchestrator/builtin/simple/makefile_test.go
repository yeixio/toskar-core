package simple

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/swarm"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func TestAskedForFile(t *testing.T) {
	cases := map[string]fileRequest{
		"Create a spreadsheet file named tires.xlsx with columns item and price": {Name: "tires.xlsx", Table: true},
		"Can you make me a spreadsheet of these prices?":                         {Name: "spreadsheet.xlsx", Table: true},
		"Export this as a CSV":                               {Name: "data.csv", Table: true},
		"Write a short report on the trip":                   {Name: "document.md"},
		"Put the summary in a markdown file called notes.md": {Name: "notes.md"},
		// #281: a PDF or Word file, asked for either way.
		"Make a PDF of that.":                        {Name: "document.pdf"},
		"Can I have that recipe as a PDF?":           {Name: "document.pdf"},
		"Turn it into a Word document":               {Name: "document.docx"},
		"Save the recipe as 10_Loaf_Pan_Recipes.pdf": {Name: "10_Loaf_Pan_Recipes.pdf"},
		// #510: a web page or a script, asked for by its name.
		"Save a simple web page as hours.html that lists our opening hours": {Name: "hours.html"},
		"Write a Python script saved as convert.py that converts Celsius":   {Name: "convert.py"},
	}
	for msg, want := range cases {
		got, ok := askedForFile(msg)
		if !ok || got != want {
			t.Errorf("askedForFile(%q) = %+v %v, want %+v", msg, got, ok, want)
		}
	}
	for _, msg := range []string{"What is a CSV file?", "How do I open a spreadsheet?", "Summarize this file.", "How do I save this as a PDF?", "What's in the PDF?",
		// #965: code that works on a file is code, not the file.
		"Write a Python script that reads a CSV of orders, totals them per customer, and prints the top three.",
		"Write a Python script that converts a CSV to JSON",
		"Write a function that parses a spreadsheet",
		"Make a small tool that exports my notes as a PDF",
		"Give me a SQL query that turns this table into a CSV"} {
		if _, ok := askedForFile(msg); ok {
			t.Errorf("%q is not a request for a file", msg)
		}
	}
}

func TestFileBody(t *testing.T) {
	if got := fileBody("Sure! Here it is:\n```csv\nitem,price\nTire,189.99\n```\nLet me know!", true); got != "item,price\nTire,189.99" {
		t.Fatalf("fenced = %q", got)
	}
	if got := fileBody("Here is your data:\nitem,price\nTire,1", true); got != "item,price\nTire,1" {
		t.Fatalf("prose before the table = %q", got)
	}
	if got := fileBody("# Trip\n\nIt went well.", false); got != "# Trip\n\nIt went well." {
		t.Fatalf("plain = %q", got)
	}
}

type fileEnv struct {
	scriptedEnv
	created map[string]any
}

func (e *fileEnv) ExecuteTool(ctx context.Context, toolID string, args map[string]any) (map[string]any, error) {
	e.tools++
	e.created = args
	return map[string]any{"name": args["name"]}, nil
}

func TestFileRequestsAreMadeByYggdrasil(t *testing.T) {
	env := &fileEnv{scriptedEnv: scriptedEnv{replies: []string{"```csv\nitem,price\nTire,189.99\nWiper,12\n```"}}}
	events, err := New().Run(context.Background(), contracts.Task{Prompt: "Create a spreadsheet named tires.xlsx of the prices"}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "allow"}},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for evt := range events {
		if evt.Type == "agent.message" {
			text += evt.Content
		}
	}
	if env.tools != 1 || env.created["name"] != "tires.xlsx" || env.created["content"] != "item,price\nTire,189.99\nWiper,12" {
		t.Fatalf("created %+v", env.created)
	}
	if text != "Here is **tires.xlsx**, with 2 rows. It's attached below." {
		t.Fatalf("reply = %q", text)
	}
	last := env.seen[0][len(env.seen[0])-1]
	if last.Role != "user" || !strings.Contains(last.Content, "as CSV: a header row") {
		t.Fatalf("the instruction must ride on the user turn: %+v", last)
	}
	for i := 1; i < len(env.seen[0]); i++ {
		if env.seen[0][i].Role == env.seen[0][i-1].Role && env.seen[0][i].Role != "system" {
			t.Fatal("roles must alternate")
		}
	}
	_ = pluginapi.ChatMessage{}
}

// A model that makes the file itself, as gpt-oss does when it's offered
// tools (#1140), had its call saved as the file: its contents are the
// call's. Another call is no file's contents, and the turn goes on as usual.
func TestFileMadeByTheModelsOwnCall(t *testing.T) {
	call := `{"tool_call":{"args":{"name":"data.csv","content":"Planet,Order\nMercury,1\nVenus,2\nEarth,3\nMars,4"},"id":"files.create"}}`
	env := &fileEnv{scriptedEnv: scriptedEnv{replies: []string{call}}}
	events, err := New().Run(context.Background(), contracts.Task{Prompt: "Make a CSV of the first four planets in order from the sun."}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "allow"}},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for evt := range events {
		if evt.Type == "agent.message" {
			text += evt.Content
		}
	}
	if env.tools != 1 || env.created["name"] != "data.csv" || env.created["content"] != "Planet,Order\nMercury,1\nVenus,2\nEarth,3\nMars,4" {
		t.Fatalf("created %+v", env.created)
	}
	if text != "Here is **data.csv**, with 4 rows. It's attached below." {
		t.Fatalf("reply = %q", text)
	}

	for reply, want := range map[string]string{
		call: "Planet,Order\nMercury,1\nVenus,2\nEarth,3\nMars,4",
		`{"tool_call":{"args":{"query":"planets"},"id":"internet.search"}}`:                                          "",
		`<tool_call>{"name":"filesystem.write","arguments":{"path":"sort.go","content":"package main"}}</tool_call>`: "package main",
		"Planet\nMercury": "Planet\nMercury",
		// Regression: toskar-core#1650
		`filesystem.write {"path":"hours.html","content":"<p class=\"x\">Monday\u2013Friday</p>\n<p>8 to 6</p>"}`: "<p class=\"x\">Monday\u2013Friday</p>\n<p>8 to 6</p>",
		"hours.html\nfilesystem.write {\"path\":\"hours.html\",\"content\":\"<p>\nMonday\\n</p>\"}":               "<p>\nMonday\n</p>",
		`files.create({"content":"<p class="x">Monday</p>\n<p>8 to 6","name":"hours.html"})`:                      "<p class=\"x\">Monday</p>\n<p>8 to 6",
		`filesystem.write {"path":"hours.html","content":"<h1>Hours</h1>\n<p>Mon`:                                 "<h1>Hours</h1>\n<p>Mon",
		"filesystem.write saves a file, and takes {\"path\":\"x\"}.":                                              "filesystem.write saves a file, and takes {\"path\":\"x\"}.",
		"notes.md\nBuy milk": "notes.md\nBuy milk",
	} {
		if got := fileContent(reply); got != want {
			t.Errorf("fileContent(%q) = %q, want %q", reply, got, want)
		}
	}
}

func TestFileRequestNeedsPermission(t *testing.T) {
	env := &fileEnv{scriptedEnv: scriptedEnv{replies: []string{"ok"}}}
	events, _ := New().Run(context.Background(), contracts.Task{Prompt: "Create a spreadsheet of the prices"}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "ask"}},
	}, env)
	for range events {
	}
	if env.tools != 0 {
		t.Fatal("a file was made without permission")
	}
}

// "Make a PDF of that" makes the PDF, from the conversation (#281).
func TestPDFRequestIsMade(t *testing.T) {
	env := &fileEnv{scriptedEnv: scriptedEnv{replies: []string{"# Banana bread\n\nMash three bananas, then bake for an hour."}}}
	events, err := New().Run(context.Background(), contracts.Task{Prompt: "Make a PDF of that."}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "allow"}},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	if env.created["name"] != "document.pdf" || !strings.HasPrefix(env.created["content"].(string), "# Banana bread") {
		t.Fatalf("created %+v", env.created)
	}
}

// An answer that tells the person to make the file is asked for once more,
// and the model makes it (#281).
func TestMakeItYourselfIsAskedAgain(t *testing.T) {
	env := &fileEnv{scriptedEnv: scriptedEnv{replies: []string{
		"You can copy this text and use any word processor to create your own PDF document.",
		`{"tool_call":{"id":"files.create","args":{"name":"recipe.pdf","content":"# Banana bread"}}}`,
		"Here's recipe.pdf, attached below.",
	}}}
	events, err := New().Run(context.Background(), contracts.Task{Prompt: "I'd like to keep this recipe somewhere."}, contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "allow"}},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for evt := range events {
		if evt.Type == "agent.message" {
			text += evt.Content
		}
	}
	if env.created["name"] != "recipe.pdf" {
		t.Fatalf("created %+v", env.created)
	}
	if strings.Contains(text, "word processor") || !strings.Contains(text, "recipe.pdf") {
		t.Fatalf("reply = %q", text)
	}
	if last := env.seen[1][len(env.seen[1])-1]; last.Role != "user" || last.Content != makeTheFile {
		t.Fatalf("the retry asked %+v", last)
	}
	// The message didn't ask for a file, so files.create is offered for the retry.
	if strings.Contains(env.seen[0][0].Content, "files.create") || !strings.Contains(env.seen[1][0].Content, "files.create") {
		t.Fatal("files.create should be offered only for the retry")
	}
}

// toolIDEnv records which tools a turn ran.
type toolIDEnv struct {
	*roleEnv
	ran []string
}

func (e *toolIDEnv) ExecuteTool(_ context.Context, toolID string, _ map[string]any) (map[string]any, error) {
	e.ran = append(e.ran, toolID)
	return map[string]any{"ok": true}, nil
}

// A task, or a swarm agent's part, that names a file writes it in the folder
// with the task's tools, not as a chat attachment; an ordinary chat still
// makes the file (#1135).
func TestTaskWritesANamedFileInItsFolder(t *testing.T) {
	const prompt = "Write Reverse in strs/strs.go"
	profile := contracts.AIProfile{
		Roles: []contracts.ModelRole{{Role: "assistant", ModelID: "m"}},
		Tools: []contracts.ToolPolicy{{ToolID: "files.create", Policy: "allow"}, {ToolID: "filesystem.write", Policy: "allow"}, {ToolID: "filesystem.read", Policy: "allow"}},
	}
	write := `<tool_call>{"name":"filesystem.write","arguments":{"path":"strs/strs.go","content":"package strs"}}</tool_call>`
	run := func(ctx context.Context, prompt string) []string {
		t.Helper()
		inner := newRoleEnv(map[string]string{"assistant": write})
		inner.sequence["assistant"] = []string{"Done: wrote Reverse in strs/strs.go.", "Done.", "Done."}
		env := &toolIDEnv{roleEnv: inner}
		events, err := New().Run(ctx, contracts.Task{Prompt: prompt}, profile, env)
		if err != nil {
			t.Fatal(err)
		}
		for range events {
		}
		return env.ran
	}
	folder := t.TempDir()
	task := turnopts.WithProject(context.Background(), folder)
	if ran := strings.Join(run(task, prompt), ","); ran != "filesystem.write" {
		t.Errorf("a task ran %q", ran)
	}
	agent := swarm.WithAgent(task, swarm.AgentRef{SwarmID: "s1", N: 1, Task: true})
	if ran := strings.Join(run(agent, prompt), ","); ran != "filesystem.write" {
		t.Errorf("an agent ran %q", ran)
	}
	// An ordinary chat with no folder still makes the file.
	if ran := strings.Join(run(context.Background(), "Write a Go program that sorts lines, as sort.go"), ","); ran != "files.create" {
		t.Errorf("a chat ran %q", ran)
	}
}
