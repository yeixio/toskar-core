package qualityscore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const reportFolderPrefix = "quality-report-real-models-"

// Publish adds a scheduled run's scores to results.json. The reports folder
// holds a quality-report-real-models-<model> folder per model, as the Quality
// workflow uploads them. A model gets a row only when its reports say they
// tested that model: "recommended" stands for several, and a report naming
// another means the run didn't test the one it was asked to. Only a complete
// row is published, with a score from every one of Sets and its performance,
// so every row can be compared and has a Score, or a model that didn't run at all,
// which says so and why. Publishing the same run again adds nothing. It says
// what it did on log.
func Publish(reports, resultsPath string, version int, names map[string]string, source string, now time.Time, log func(string)) error {
	raw, err := os.ReadFile(resultsPath)
	if err != nil {
		return err
	}
	var results struct {
		Results []Row `json:"results"`
	}
	if err := json.Unmarshal(raw, &results); err != nil {
		return fmt.Errorf("%s: %w", resultsPath, err)
	}
	done := map[string]bool{}
	for _, r := range results.Results {
		if r.Source == source {
			done[r.Model] = true
		}
	}
	folders, err := filepath.Glob(filepath.Join(reports, reportFolderPrefix+"*"))
	if err != nil {
		return err
	}
	sort.Strings(folders)
	added := ""
	for _, folder := range folders {
		model := strings.TrimPrefix(filepath.Base(folder), reportFolderPrefix)
		if done[model] {
			continue
		}
		name := names[model]
		if name == "" {
			name = model
		}
		row, why := weeklyRow(model, folder)
		if why != "" {
			log(fmt.Sprintf("No row for %s: %s.", model, why))
			continue
		}
		row.Name, row.MethodVersion, row.Source = name, version, source
		row.Date = now.UTC().Format("2006-01-02")
		line, err := RowLine(row)
		if err != nil {
			return err
		}
		log(line)
		if down := Dropped(row, results.Results); down != "" {
			// GitHub shows a line like this on the run's page, not only in its log.
			log("::warning title=A model scored lower::" + down)
		}
		added += ",\n    " + line
	}
	if added == "" {
		return nil
	}
	// Each row stays on its own line, so the file's history shows what was added.
	end := bytes.LastIndex(raw, []byte("\n  ]"))
	if end < 0 {
		return fmt.Errorf("%s: no list of results to add to", resultsPath)
	}
	out := string(raw[:end]) + added + string(raw[end:])
	return os.WriteFile(resultsPath, []byte(out), 0o644)
}

// dropPoints is how far a model's score may fall between two runs before the
// second says so (#1825). Runs of one model differ by a few points on their own.
const dropPoints = 10

// Dropped says in words that row's score is more than dropPoints below the
// one before it, or "" when it isn't: the same model's latest row on the same
// hardware, scored the same way. A fall like that is more often Toskar's or
// llama.cpp's doing than the model's, whose file hasn't changed.
func Dropped(row Row, published []Row) string {
	score, ok := Score(row.Scores)
	if !ok {
		return ""
	}
	var before *Row
	for i := range published {
		p := &published[i]
		if p.Model != row.Model || p.Hardware != row.Hardware || p.MethodVersion != row.MethodVersion || p.Source == row.Source {
			continue
		}
		if _, ok := Score(p.Scores); ok && (before == nil || p.Date >= before.Date) {
			before = p
		}
	}
	if before == nil {
		return ""
	}
	was, _ := Score(before.Scores)
	if was-score <= dropPoints {
		return ""
	}
	return fmt.Sprintf("%s scored %d on %s, down from %d on %s (%s).", row.Name, score, row.Hardware, was, before.Date, before.Source)
}

// weeklyRow is a model's row, without what its folder doesn't say, or why it has none.
func weeklyRow(model, folder string) (Row, string) {
	row := Row{Model: model, Scores: map[string]Passed{}}
	performance, err := ReadPerformance(filepath.Join(folder, PerformanceFile), model)
	if err != nil {
		return row, "no performance figures: " + err.Error()
	}
	row.Runs, row.Why, row.OS = performance.Runs, performance.Why, performance.OS
	// A model that doesn't run has no scores to compare: this is its whole result.
	if performance.Runs == RunsNo {
		row.Hardware = performance.Hardware
		if row.Hardware == "" {
			return row, "its report doesn't name the computer"
		}
		return row, ""
	}
	for _, set := range Sets {
		raw, err := os.ReadFile(filepath.Join(folder, set.Report))
		if err != nil {
			continue
		}
		tested, ok := TestedOn(string(raw))
		if !ok {
			continue
		}
		if tested.Model != model {
			return row, "its report says it tested " + tested.Model
		}
		if row.Hardware == "" {
			row.Hardware = tested.Hardware
		}
		if score, ok := ScoreOf(set.Name, string(raw)); ok {
			row.Scores[set.Name] = score
		}
		row.AddAreas(set.Name, string(raw))
		if set.Name == "reasoning" {
			row.SecondsPerQuestion = SecondsPerQuestion(string(raw))
		}
	}
	if _, complete := Score(row.Scores); !complete {
		return row, "its reports don't have a score from all of " + setNames()
	}
	row.Performance = performance
	return row, ""
}

func setNames() string {
	names := make([]string, len(Sets))
	for i, set := range Sets {
		names[i] = set.Name
	}
	return strings.Join(names, ", ")
}

// RowLine is a row in the results file's own style: one line, with spaces after
// its colons and commas.
func RowLine(row Row) (string, error) {
	var compact bytes.Buffer
	enc := json.NewEncoder(&compact)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(row); err != nil {
		return "", err
	}
	var out strings.Builder
	inString, escaped := false, false
	for _, r := range strings.TrimSpace(compact.String()) {
		out.WriteRune(r)
		switch {
		case escaped:
			escaped = false
		case inString && r == '\\':
			escaped = true
		case r == '"':
			inString = !inString
		case !inString && (r == ':' || r == ','):
			out.WriteRune(' ')
		}
	}
	return out.String(), nil
}

// ListedModel is one of the models quality runs work through (quality/models.json).
type ListedModel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes uint64 `json:"size_bytes"`
	Downloads int64  `json:"downloads"`
	SourceURL string `json:"source_url,omitempty"`
}

// ReadModelList reads quality/models.json.
func ReadModelList(path string) ([]ListedModel, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list struct {
		Models []ListedModel `json:"models"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return list.Models, nil
}

// NextModels picks what a scheduled run measures: the list's models with no
// result from a scheduled run at this version, in the list's order, and then
// the ones whose result is oldest. So a few a week slowly cover the list, and
// then keep it fresh.
func NextModels(list []ListedModel, results []Row, version, count int) []string {
	const scheduled = "/actions/runs/"
	latest := map[string]string{}
	for _, r := range results {
		if r.MethodVersion == version && strings.Contains(r.Source, scheduled) && r.Date > latest[r.Model] {
			latest[r.Model] = r.Date
		}
	}
	ordered := make([]ListedModel, len(list))
	copy(ordered, list)
	sort.SliceStable(ordered, func(i, j int) bool { return latest[ordered[i].ID] < latest[ordered[j].ID] })
	next := []string{}
	for _, m := range ordered {
		if len(next) == count {
			break
		}
		next = append(next, m.ID)
	}
	return next
}

// ReadResults reads the rows of quality/results.json.
func ReadResults(path string) ([]Row, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var results struct {
		Results []Row `json:"results"`
	}
	if err := json.Unmarshal(raw, &results); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return results.Results, nil
}
