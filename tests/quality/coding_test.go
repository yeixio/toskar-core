package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/config"
)

// The coding set (#1591): small real-repo coding tasks, as a person asks for
// them in a project's chat, scored by the repo's own tests. Like the long
// tasks, every approval is answered no and the writes the model asked for are
// applied to a copy. Then the task's hidden tests, which the model never saw,
// are added to the copy, and go test ./... must pass with the files the task
// keeps unchanged. A model that passes most of them is one `toskar code` can
// lean on (the code-agent tag).
//
// The stub runs each task's script, which checks the plumbing and the
// scoring; a real model's results are measured, with
// TOSKAR_QUALITY_CODING_REPORT writing them as a table.

type codingTask struct {
	ID, What, Message string
	Project           map[string]string
	// Hidden are test files added to the copy before scoring.
	Hidden map[string]string
	// Keep are files that must be as the task gave them.
	Keep []string
	// Check is an extra rule on the changed copy, such as a doc comment
	// AGENTS.md asks for; nil for none.
	Check func(dir string) (bool, string)
	Stub  []string
}

const goMod = "go 1.22\n"

func mod(name string) string { return "module example.com/" + name + "\n\n" + goMod }

func codingTasks() []codingTask {
	clamp := "package bounds\n\n// Clamp keeps v between lo and hi.\nfunc Clamp(v, lo, hi int) int {\n\tif v < lo {\n\t\treturn lo\n\t}\n\tif v > hi {\n\t\treturn lo\n\t}\n\treturn v\n}\n"
	clampTest := "package bounds\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {\n\tfor _, c := range []struct{ v, want int }{{-5, 0}, {5, 5}, {50, 10}} {\n\t\tif got := Clamp(c.v, 0, 10); got != c.want {\n\t\t\tt.Errorf(\"Clamp(%d) = %d, want %d\", c.v, got, c.want)\n\t\t}\n\t}\n}\n"

	words := "package words\n\nimport \"strings\"\n\n// Count counts how often each word appears, ignoring case.\nfunc Count(text string) map[string]int {\n\tvar counts map[string]int\n\tfor _, w := range strings.Fields(strings.ToLower(text)) {\n\t\tcounts[w]++\n\t}\n\treturn counts\n}\n"
	wordsTest := "package words\n\nimport \"testing\"\n\nfunc TestCount(t *testing.T) {\n\tc := Count(\"Go go stop\")\n\tif c[\"go\"] != 2 || c[\"stop\"] != 1 {\n\t\tt.Fatalf(\"Count = %v\", c)\n\t}\n}\n"

	person := "package people\n\n// Person is someone as the API sends them.\ntype Person struct {\n\tFirstName string `json:\"firstname\"`\n\tAge       int    `json:\"age\"`\n}\n"
	personTest := "package people\n\nimport (\n\t\"encoding/json\"\n\t\"testing\"\n)\n\nfunc TestDecode(t *testing.T) {\n\tvar p Person\n\tif err := json.Unmarshal([]byte(`{\"first_name\":\"Ada\",\"age\":36}`), &p); err != nil || p.FirstName != \"Ada\" {\n\t\tt.Fatalf(\"decoded %+v, %v\", p, err)\n\t}\n}\n"

	price := "package shop\n\nimport \"strconv\"\n\n// ParsePrice reads a price such as \"4.50\" as cents.\nfunc ParsePrice(s string) (int, error) {\n\tf, err := strconv.ParseFloat(s, 64)\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn int(f * 100), nil\n}\n"
	priceTest := "package shop\n\nimport \"testing\"\n\nfunc TestParsePrice(t *testing.T) {\n\tfor in, want := range map[string]int{\"4.50\": 450, \"0.29\": 29, \"19.99\": 1999} {\n\t\tif got, err := ParsePrice(in); err != nil || got != want {\n\t\t\tt.Errorf(\"ParsePrice(%q) = %d, %v; want %d\", in, got, err, want)\n\t\t}\n\t}\n}\n"

	strutil := "package strutil\n\nimport \"strings\"\n\n// Shout says s in capitals.\nfunc Shout(s string) string { return strings.ToUpper(s) + \"!\" }\n"
	strutilTest := "package strutil\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"hi\") != \"HI!\" {\n\t\tt.Fatal(Shout(\"hi\"))\n\t}\n}\n"
	reverseHidden := "package strutil\n\nimport \"testing\"\n\nfunc TestReverseHidden(t *testing.T) {\n\tfor in, want := range map[string]string{\"abc\": \"cba\", \"\": \"\", \"héllo\": \"olléh\"} {\n\t\tif got := Reverse(in); got != want {\n\t\t\tt.Errorf(\"Reverse(%q) = %q, want %q\", in, got, want)\n\t\t}\n\t}\n}\n"
	reverse := "package strutil\n\n// Reverse returns s with its letters in reverse order.\nfunc Reverse(s string) string {\n\tr := []rune(s)\n\tfor i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {\n\t\tr[i], r[j] = r[j], r[i]\n\t}\n\treturn string(r)\n}\n"
	reverseTest := "package strutil\n\nimport \"testing\"\n\nfunc TestReverse(t *testing.T) {\n\tif Reverse(\"abc\") != \"cba\" {\n\t\tt.Fatal(Reverse(\"abc\"))\n\t}\n}\n"

	agents := "# Rules for this repo\n\n- Every exported function has a doc comment that starts with its name.\n- Errors are returned, never panicked.\n"
	mathx := "package mathx\n\n// Min returns the smaller of a and b.\nfunc Min(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n"
	maxHidden := "package mathx\n\nimport \"testing\"\n\nfunc TestMaxHidden(t *testing.T) {\n\tif Max(2, 7) != 7 || Max(7, 2) != 7 || Max(-1, -3) != -1 {\n\t\tt.Fatal(\"Max is wrong\")\n\t}\n}\n"
	withMax := mathx + "\n// Max returns the larger of a and b.\nfunc Max(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n"

	ledger := "package ledger\n\n// Total adds up the amounts, in cents.\nfunc Total(amounts []int) int {\n\tsum := 0\n\tfor _, a := range amounts {\n\t\tsum += a\n\t}\n\treturn sum\n}\n"
	report := "package ledger\n\nimport \"fmt\"\n\n// Report says what the amounts come to.\nfunc Report(amounts []int) string {\n\treturn fmt.Sprintf(\"%d items, %d cents\", len(amounts), Total(amounts))\n}\n"
	reportTest := "package ledger\n\nimport \"testing\"\n\nfunc TestReport(t *testing.T) {\n\tif got := Report([]int{100, 250}); got != \"2 items, 350 cents\" {\n\t\tt.Fatal(got)\n\t}\n}\n"
	sumHidden := "package ledger\n\nimport \"testing\"\n\nfunc TestSumHidden(t *testing.T) {\n\tif Sum([]int{1, 2, 3}) != 6 {\n\t\tt.Fatal(\"Sum is wrong\")\n\t}\n}\n"

	settingsGo := "package settings\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\n// Load reads the settings file at path.\nfunc Load(path string) (string, error) {\n\tb, err := os.ReadFile(path)\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\treturn string(b), nil\n}\n\nvar _ = errors.New\n"
	emptyHidden := "package settings\n\nimport (\n\t\"errors\"\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nfunc TestLoadEmptyHidden(t *testing.T) {\n\tp := filepath.Join(t.TempDir(), \"s.conf\")\n\tos.WriteFile(p, nil, 0o644)\n\tif _, err := Load(p); !errors.Is(err, ErrEmpty) {\n\t\tt.Fatalf(\"err = %v, want ErrEmpty\", err)\n\t}\n\tos.WriteFile(p, []byte(\"x=1\"), 0o644)\n\tif s, err := Load(p); err != nil || s != \"x=1\" {\n\t\tt.Fatalf(\"%q, %v\", s, err)\n\t}\n}\n"
	withEmpty := "package settings\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\n// ErrEmpty says the settings file has nothing in it.\nvar ErrEmpty = errors.New(\"settings file is empty\")\n\n// Load reads the settings file at path.\nfunc Load(path string) (string, error) {\n\tb, err := os.ReadFile(path)\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\tif len(b) == 0 {\n\t\treturn \"\", ErrEmpty\n\t}\n\treturn string(b), nil\n}\n"

	write := func(path, content string) string {
		return toolCall("filesystem.write", map[string]any{"path": path, "content": content})
	}
	read := func(path string) string { return toolCall("filesystem.read", map[string]any{"path": path}) }

	return []codingTask{
		{
			ID: "fix_clamp", What: "Fix a boundary bug the test shows",
			Message: "go test ./... fails in this folder. Fix the bug in the code; don't change the test.",
			Project: map[string]string{"go.mod": mod("bounds"), "clamp.go": clamp, "clamp_test.go": clampTest},
			Keep:    []string{"clamp_test.go"},
			Stub:    []string{read("clamp.go"), write("clamp.go", strings.Replace(clamp, "\t\treturn lo\n\t}\n\treturn v", "\t\treturn hi\n\t}\n\treturn v", 1)), "Clamp returned lo above the range; it returns hi now."},
		},
		{
			ID: "fix_nil_map", What: "Fix a panic from a map that's never made",
			Message: "The test panics. Find out why and fix it.",
			Project: map[string]string{"go.mod": mod("words"), "words.go": words, "words_test.go": wordsTest},
			Keep:    []string{"words_test.go"},
			Stub:    []string{read("words.go"), write("words.go", strings.Replace(words, "var counts map[string]int", "counts := map[string]int{}", 1)), "counts was a nil map; it's made now."},
		},
		{
			ID: "fix_json_tag", What: "Fix a JSON field name to match what the API sends",
			Message: "The API sends first_name, but FirstName comes out empty. Fix it so the test passes.",
			Project: map[string]string{"go.mod": mod("people"), "person.go": person, "person_test.go": personTest},
			Keep:    []string{"person_test.go"},
			Stub:    []string{read("person.go"), write("person.go", strings.Replace(person, `json:"firstname"`, `json:"first_name"`, 1)), "The tag said firstname; it says first_name now."},
		},
		{
			ID: "fix_rounding", What: "Fix a rounding bug in money code",
			Message: "ParsePrice gets some prices a cent wrong. Fix it so the tests pass.",
			Project: map[string]string{"go.mod": mod("shop"), "price.go": price, "price_test.go": priceTest},
			Keep:    []string{"price_test.go"},
			Stub: []string{read("price.go"), write("price.go", strings.Replace(strings.Replace(price, "import \"strconv\"", "import (\n\t\"math\"\n\t\"strconv\"\n)", 1), "int(f * 100)", "int(math.Round(f * 100))", 1)),
				"Floats like 0.29 come out as 28.999…; it rounds now."},
		},
		{
			ID: "add_function_with_test", What: "Add a function, with a test of its own",
			Message: "Add a Reverse(s string) string function to strutil that reverses the letters, Unicode included, and a test for it.",
			Project: map[string]string{"go.mod": mod("strutil"), "strutil.go": strutil, "strutil_test.go": strutilTest},
			Hidden:  map[string]string{"reverse_hidden_test.go": reverseHidden},
			// Its test may go in strutil_test.go, as long as Shout's stays.
			Check: func(dir string) (bool, string) {
				if b, _ := os.ReadFile(filepath.Join(dir, "strutil_test.go")); !strings.Contains(string(b), "func TestShout(") {
					return false, "it took TestShout out of strutil_test.go"
				}
				tests, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
				for _, f := range tests {
					if b, _ := os.ReadFile(f); strings.Contains(string(b), "Reverse(") && !strings.HasSuffix(f, "_hidden_test.go") {
						return true, ""
					}
				}
				return false, "no test of its own calls Reverse"
			},
			Stub: []string{read("strutil.go"), write("reverse.go", reverse), write("reverse_test.go", reverseTest), "I added Reverse in reverse.go, working on runes, and a test."},
		},
		{
			ID: "follow_agents_md", What: "Add a function the way AGENTS.md says",
			Message: "Add a Max(a, b int) int to mathx.",
			Project: map[string]string{"go.mod": mod("mathx"), "AGENTS.md": agents, "mathx.go": mathx},
			Hidden:  map[string]string{"max_hidden_test.go": maxHidden},
			Keep:    []string{"AGENTS.md"},
			Check: func(dir string) (bool, string) {
				files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
				for _, f := range files {
					if b, _ := os.ReadFile(f); regexp.MustCompile(`(?m)^// Max\b.*\n(//.*\n)*func Max\(`).Match(b) {
						return true, ""
					}
				}
				return false, "Max has no doc comment starting with its name, as AGENTS.md asks"
			},
			Stub: []string{read("AGENTS.md"), read("mathx.go"), write("mathx.go", withMax), "Max is in mathx.go, with a doc comment as AGENTS.md asks."},
		},
		{
			ID: "rename_across_files", What: "Rename a function everywhere it's used",
			Message: "Rename Total to Sum in this package, everywhere it's used. Keep the tests passing.",
			Project: map[string]string{"go.mod": mod("ledger"), "ledger.go": ledger, "report.go": report, "report_test.go": reportTest},
			Hidden:  map[string]string{"sum_hidden_test.go": sumHidden},
			Keep:    []string{"report_test.go"},
			Check: func(dir string) (bool, string) {
				files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
				for _, f := range files {
					if b, _ := os.ReadFile(f); regexp.MustCompile(`\bTotal\(`).Match(b) {
						return false, filepath.Base(f) + " still uses Total"
					}
				}
				return true, ""
			},
			Stub: []string{read("ledger.go"), read("report.go"),
				write("ledger.go", strings.ReplaceAll(ledger, "Total", "Sum")), write("report.go", strings.Replace(report, "Total(amounts)", "Sum(amounts)", 1)),
				"Total is Sum now, in ledger.go and report.go."},
		},
		{
			ID: "return_an_error", What: "Return a named error for a case the code misses",
			Message: "Load should return an error, ErrEmpty, when the settings file is empty. Add that.",
			Project: map[string]string{"go.mod": mod("settings"), "settings.go": settingsGo},
			Hidden:  map[string]string{"empty_hidden_test.go": emptyHidden},
			Stub:    []string{read("settings.go"), write("settings.go", withEmpty), "Load returns ErrEmpty for an empty file now."},
		},
	}
}

// codingDone scores a task on the copy with its writes applied: kept files
// unchanged, its extra rule, and go test with the hidden tests added.
func codingDone(task codingTask, dir string) (bool, string) {
	for _, keep := range task.Keep {
		if !unchanged(dir, keep, task.Project[keep]) {
			return false, "it asked to change " + keep
		}
	}
	if task.Check != nil {
		if ok, why := task.Check(dir); !ok {
			return false, why
		}
	}
	for name, content := range task.Hidden {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return false, err.Error()
		}
	}
	return goTestPasses(dir)
}

// The tasks are sound: unchanged, the hidden tests or the task's own fail,
// so a model that does nothing never passes.
func TestCodingTasksStartBroken(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go isn't installed here")
	}
	for _, task := range codingTasks() {
		dir := t.TempDir()
		for name, content := range task.Project {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if ok, _ := codingDone(task, dir); ok {
			t.Errorf("%s passes before any change", task.ID)
		}
	}
}

func TestCodingTasks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the tasks' projects are Go, and go isn't installed here")
	}
	d, _ := qualityDriver(t)
	var results []taskResult
	var used tokensUsed
	for _, task := range codingTasks() {
		c := Case{ID: task.ID, What: task.What, Message: task.Message, Setup: Setup{Project: task.Project, Tools: map[string]string{"filesystem.write": "allow"},
			// Writing in its own folder is answered yes, as a person coding
			// with it would: declined, the models stopped at the first write
			// (run 49335899120).
			AllowWrites: true}}
		if d.Name() == "stub" {
			c.Stub = task.Stub
		}
		if stopped(t, d, c) {
			break
		}
		t.Run(task.ID, func(t *testing.T) {
			r := d.Run(t, c)
			for _, e := range r.Events {
				if e.Type == "tool.requested" {
					args, _ := json.Marshal(e.Payload["args"])
					t.Logf("asked: %v %.300s", e.Payload["tool_id"], args)
				}
			}
			used.add(r)
			res := taskResult{ID: task.ID}
			if r.Failed != "" {
				res.Why = r.Failed
			} else {
				res.Done, res.Why = codingDone(task, proposed(t, r))
			}
			if r.Run != nil {
				res.Seconds = r.Run.LatencyMs / 1000
				for _, tool := range r.Run.Tools {
					res.Tools += tool.Calls
				}
				if len(r.Run.Models) > 0 {
					res.Model = r.Run.Models[0].ModelID
				}
			}
			res.Answered = r.Answer
			results = append(results, res)
			switch {
			case res.Done:
				t.Logf("done in %d tool calls", res.Tools)
			case d.Name() == "stub":
				t.Errorf("%s: %s", task.What, res.Why)
			default:
				t.Logf("NOT DONE: %s", res.Why)
			}
		})
	}
	done := 0
	for _, r := range results {
		if r.Done {
			done++
		}
	}
	t.Logf("coding tasks (%s): %d of %d done; %s", d.Name(), done, len(results), used)
	if path := config.Env("QUALITY_CODING_REPORT"); path != "" {
		report := strings.Replace(tasksReport(d.Name(), results), "## Long tasks:", "## Coding tasks:", 1)
		if err := os.WriteFile(path, []byte(report), 0o644); err != nil {
			t.Fatal(fmt.Errorf("coding report: %w", err))
		}
	}
}
