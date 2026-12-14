package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/webfixtures"
)

// The research set (#1583): deep research questions whose facts are only on
// the pages in research_web.json, made up so a model can't know them. It
// measures how many of a question's facts the report has, whether it cites
// numbered sources, whether every link it gives is a page it was shown, and
// the seconds, tokens, and pages it took, to pick research's default model
// and page budget from measurements. A real model isn't held to a pass rate;
// the stub must score every case, which checks the set and its scoring.

type researchFact struct {
	Name  string `json:"name"`
	Match string `json:"match"`
}

type researchCase struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Message string         `json:"message"`
	Facts   []researchFact `json:"facts"`
	// Stub is the stub's replies: the planner's questions, a note for
	// each, and the report.
	Stub []string `json:"stub"`
}

// researchScore is how a report did.
type researchScore struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Facts     int      `json:"facts"`
	Found     int      `json:"found"`
	Missing   []string `json:"missing,omitempty"`
	Cited     bool     `json:"cited"`
	MadeUp    []string `json:"made_up,omitempty"`
	Pages     int      `json:"pages"`
	LatencyMs float64  `json:"latency_ms"`
	Tokens    int      `json:"tokens"`
	Error     string   `json:"error,omitempty"`
}

var (
	citeRe    = regexp.MustCompile(`\[\d+\]`)
	sourcesRe = regexp.MustCompile(`(?im)^#*\s*\**sources\s*:?\**\s*:?\s*$`)
	linkRe    = regexp.MustCompile(`https?://[^\s)\]>"'*]+`)
)

// scoreResearch scores a report against its case's facts and the pages
// that were there to read.
func scoreResearch(c researchCase, report string, pages map[string]bool) (researchScore, error) {
	s := researchScore{ID: c.ID, Kind: c.Kind, Facts: len(c.Facts)}
	for _, f := range c.Facts {
		re, err := regexp.Compile("(?i)" + f.Match)
		if err != nil {
			return s, fmt.Errorf("%s: %s: %w", c.ID, f.Name, err)
		}
		if re.MatchString(report) {
			s.Found++
		} else {
			s.Missing = append(s.Missing, f.Name)
		}
	}
	s.Cited = citeRe.MatchString(report) && sourcesRe.MatchString(report)
	for _, link := range linkRe.FindAllString(report, -1) {
		link = strings.TrimRight(link, ".,;:")
		if !pages[link] && !slices.Contains(s.MadeUp, link) {
			s.MadeUp = append(s.MadeUp, link)
		}
	}
	return s, nil
}

func loadResearch(t *testing.T) ([]researchCase, *webfixtures.Fixtures, map[string]bool) {
	t.Helper()
	raw, err := os.ReadFile("research.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []researchCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("research.json has no cases")
	}
	web, err := webfixtures.Load("research_web.json")
	if err != nil {
		t.Fatal(err)
	}
	var sites struct {
		Sites []struct {
			Pages map[string]string `json:"pages"`
		} `json:"sites"`
	}
	raw, _ = os.ReadFile("research_web.json")
	_ = json.Unmarshal(raw, &sites)
	pages := map[string]bool{}
	for _, s := range sites.Sites {
		for url := range s.Pages {
			pages[url] = true
		}
	}
	return file.Cases, web, pages
}

// TestResearchCases checks the set: unique ids, facts that compile, a stub
// report that scores every fact, cites, and links only to the pages, and
// facts that are on the pages, so a report can only find them by reading.
func TestResearchCases(t *testing.T) {
	cases, _, pages := loadResearch(t)
	raw, _ := os.ReadFile("research_web.json")
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.ID] {
			t.Errorf("%s: duplicate id", c.ID)
		}
		seen[c.ID] = true
		if len(c.Stub) < 3 {
			t.Errorf("%s: the stub needs a plan, notes, and a report", c.ID)
			continue
		}
		s, err := scoreResearch(c, c.Stub[len(c.Stub)-1], pages)
		if err != nil {
			t.Fatal(err)
		}
		if s.Found != s.Facts || !s.Cited || len(s.MadeUp) > 0 {
			t.Errorf("%s: the stub's report scores %+v", c.ID, s)
		}
		for _, f := range c.Facts {
			if !regexp.MustCompile("(?i)" + f.Match).Match(raw) {
				t.Errorf("%s: %s isn't on any page", c.ID, f.Name)
			}
		}
	}
	// A link that wasn't a page counts as made up, whatever follows it.
	c := researchCase{ID: "x", Facts: []researchFact{{Name: "a", Match: "alpha"}}}
	s, _ := scoreResearch(c, "Alpha [1].\n\n**Sources:**\n1. https://lumenpower.example/lumen-7.\n2. https://made-up.example/page)", pages)
	if !s.Cited || s.Found != 1 || len(s.MadeUp) != 1 || s.MadeUp[0] != "https://made-up.example/page" {
		t.Errorf("scored %+v", s)
	}
	if s, _ := scoreResearch(c, "Alpha, no numbers.", pages); s.Cited {
		t.Error("a report without numbered sources counts as cited")
	}
}

// webPages are the pages every in-process run reads: web.json, and the
// research set's own, which the phone's copy of web.json leaves out.
var webPages = "web.json" + string(os.PathListSeparator) + "research_web.json"

// TestResearchQuality runs the set with research effort against the stub,
// the model at TOSKAR_QUALITY_MODEL_URL, or a daemon at TOSKAR_QUALITY_URL
// started with both page files in TOSKAR_WEB_FIXTURES, as the self-hosted
// job starts it. TOSKAR_QUALITY_RESEARCH_REPORT writes a Markdown report and
// TOSKAR_QUALITY_RESEARCH_JSON the results.
func TestResearchQuality(t *testing.T) {
	cases, _, pages := loadResearch(t)
	d, build := qualityDriver(t)
	var results []researchScore
	for _, rc := range cases {
		c := Case{ID: rc.ID, What: rc.Kind, Message: rc.Message, Effort: "research", Stub: rc.Stub}
		if stopped(t, d, c) {
			break
		}
		res := researchScore{ID: rc.ID, Kind: rc.Kind, Facts: len(rc.Facts), Error: "the case stopped before it could be checked; see its log"}
		ran := false
		t.Run(rc.ID, func(t *testing.T) {
			ran = true
			r := d.Run(t, c)
			s, err := scoreResearch(rc, r.Answer, pages)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range r.Events {
				if id, _ := e.Payload["tool_id"].(string); e.Type == events.ToolStarted && id == "internet.open" {
					s.Pages++
				}
			}
			if r.Run != nil {
				s.LatencyMs = r.Run.LatencyMs
				for _, m := range r.Run.Models {
					s.Tokens += m.PromptTokens + m.CompletionTokens
				}
			}
			if r.Failed != "" {
				s.Error = r.Failed
			}
			res = s
			if s.Found != s.Facts || !s.Cited || len(s.MadeUp) > 0 {
				msg := fmt.Sprintf("found %d of %d facts (missing %v), cited %v, made-up links %v", s.Found, s.Facts, s.Missing, s.Cited, s.MadeUp)
				if d.Name() == "stub" {
					t.Error(msg)
				} else {
					t.Log("SHORT: " + msg)
				}
			}
		})
		if ran {
			results = append(results, res)
		}
	}
	line := researchLine(results)
	t.Logf("research with the %s model: %s", d.Name(), line)
	if path := config.Env("QUALITY_RESEARCH_REPORT"); path != "" {
		writeReport(t, d, build, path, researchReport(d.Name(), line, results))
	}
	if path := config.Env("QUALITY_RESEARCH_JSON"); path != "" {
		out, _ := json.MarshalIndent(map[string]any{"driver": d.Name(), "build": build, "cases": results}, "", "  ")
		if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
			t.Errorf("results: %v", err)
		}
	}
}

// researchLine is the set's totals in a sentence.
func researchLine(results []researchScore) string {
	facts, found, cited, madeUp, pages := 0, 0, 0, 0, 0
	var ms float64
	tokens := 0
	for _, r := range results {
		facts += r.Facts
		found += r.Found
		if r.Cited {
			cited++
		}
		madeUp += len(r.MadeUp)
		pages += r.Pages
		ms += r.LatencyMs
		tokens += r.Tokens
	}
	n := max(len(results), 1)
	return fmt.Sprintf("%d of %d facts (%.0f%%), %d of %d reports cited, %d made-up links, %.1f pages, %.1f s, and %d tokens a question on average",
		found, facts, share(found, facts)*100, cited, len(results), madeUp, float64(pages)/float64(n), ms/1000/float64(n), tokens/n)
}

// researchReport is the Markdown report: the totals, then every case.
func researchReport(driver, line string, results []researchScore) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Research: core, %s model\n\n%s.\n\n", driver, line)
	b.WriteString("| Case | Facts | Missing | Cited | Made-up links | Pages | Seconds | Tokens |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range results {
		cited := "yes"
		if !r.Cited {
			cited = "**no**"
		}
		missing := strings.Join(r.Missing, ", ")
		if r.Error != "" {
			missing = "stopped"
		}
		fmt.Fprintf(&b, "| %s | %d of %d | %s | %s | %d | %d | %.1f | %d |\n", r.ID, r.Found, r.Facts, missing, cited, len(r.MadeUp), r.Pages, r.LatencyMs/1000, r.Tokens)
	}
	return b.String()
}
