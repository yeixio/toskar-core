package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/qualityscore"
)

// caseAreas reads areas.json: what each case is about, by its ID.
func caseAreas() (map[string]string, error) {
	raw, err := os.ReadFile("areas.json")
	if err != nil {
		return nil, err
	}
	var file struct {
		Areas map[string][]string `json:"areas"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for area, ids := range file.Areas {
		for _, id := range ids {
			if was, twice := out[id]; twice {
				return nil, fmt.Errorf("%s is in %s and %s", id, was, area)
			}
			out[id] = area
		}
	}
	return out, nil
}

// areaLine says how many runs passed in each area, such as "lookup 30 of 33,
// direct 15 of 15", which qualityscore.AreasOf reads. It's empty when a case
// has no area: counts that don't add up to the score would mislead.
func areaLine(rows []reportRow) string {
	of, err := caseAreas()
	if err != nil {
		return ""
	}
	counts := map[string]qualityscore.Passed{}
	for _, row := range rows {
		area, ok := of[row.Case.ID]
		if !ok {
			return ""
		}
		c := counts[area]
		c.Of++
		if len(row.Failures) == 0 {
			c.Passed++
		}
		counts[area] = c
	}
	var parts []string
	for _, area := range qualityscore.Areas["quality"] {
		if c := counts[area]; c.Of > 0 {
			parts = append(parts, fmt.Sprintf("%s %d of %d", area, c.Passed, c.Of))
		}
	}
	return strings.Join(parts, ", ")
}

// TestEveryCaseHasAnArea holds areas.json to cases.json, and to the areas the
// results have words for.
func TestEveryCaseHasAnArea(t *testing.T) {
	of, err := caseAreas()
	if err != nil {
		t.Fatal(err)
	}
	real := map[string]bool{}
	for _, c := range loadCases(t).Cases {
		if c.StubOnly {
			continue
		}
		real[c.ID] = true
		if !slices.Contains(qualityscore.Areas["quality"], of[c.ID]) {
			t.Errorf("%s has area %q: put it in one of %v in areas.json", c.ID, of[c.ID], qualityscore.Areas["quality"])
		}
	}
	for id := range of {
		if !real[id] {
			t.Errorf("areas.json has %s, which isn't a case for real models", id)
		}
	}
	for _, c := range loadReasoning(t) {
		if !slices.Contains(qualityscore.Areas["reasoning"], c.Kind) {
			t.Errorf("%s: the results have no words for the kind %q", c.ID, c.Kind)
		}
	}
}

// The reports this package writes are the ones qualityscore reads.
func TestReportsSayTheirAreas(t *testing.T) {
	row := func(id string, failures ...string) reportRow {
		return reportRow{Case: Case{ID: id}, Failures: failures}
	}
	rows := []reportRow{row("capital"), row("weather_phrasing_1", "no web source"), row("weather_phrasing_2")}
	report := markdownReport("real", rows, summary{}, 0.9, verdict{})
	got := qualityscore.AreasOf("quality", report)
	if len(got) != 2 || got["lookup"] != (qualityscore.Passed{Passed: 1, Of: 2}) || got["direct"] != (qualityscore.Passed{Passed: 1, Of: 1}) {
		t.Errorf("read %v from:\n%s", got, report)
	}
	if line := areaLine(append(rows, row("a_case_with_no_area"))); line != "" {
		t.Errorf("counts that leave a case out: %q", line)
	}

	results := []reasoningResult{{ID: "a", Kind: "math", Correct: true}, {ID: "b", Kind: "math"}, {ID: "c", Kind: "trick", Correct: true}}
	report = reasoningReport("real", "single", results, summarize(results))
	got = qualityscore.AreasOf("reasoning", report)
	if len(got) != 2 || got["math"] != (qualityscore.Passed{Passed: 1, Of: 2}) || got["trick"] != (qualityscore.Passed{Passed: 1, Of: 1}) {
		t.Errorf("read %v from:\n%s", got, report)
	}
}
