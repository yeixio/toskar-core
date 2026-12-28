package benchmark

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
)

// questions.json is a copy of the quality set's reasoning questions
// (tests/quality/reasoning.json); a test keeps the two the same.
//
//go:embed questions.json
var questionsJSON []byte

// Question has one right answer.
type Question struct {
	ID string `json:"id"`
	// Kind is math, logic, multihop, or trick.
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// Answer must match the final answer; Wrong is the tempting mistake.
	Answer string `json:"answer"`
	Wrong  string `json:"wrong"`
	// Solution is the right answer as a person reads it.
	Solution string `json:"solution"`
}

// QuestionAsk is added to every question, so the final answer can be found.
const QuestionAsk = "\n\nGive your final answer on the last line, as: Final answer: …"

// Questions are the ones a benchmark asks.
var Questions = sync.OnceValue(func() []Question {
	var file struct {
		Cases []Question `json:"cases"`
	}
	// A test reads the file, so it can't be broken in a release.
	_ = json.Unmarshal(questionsJSON, &file)
	return file.Cases
})

var finalLine = regexp.MustCompile(`(?i)final answer\s*[:：]?`)

// FinalAnswer is the part of an answer that counts: after its last "Final
// answer", or its last line when it has none.
func FinalAnswer(answer string) string {
	if locs := finalLine.FindAllStringIndex(answer, -1); len(locs) > 0 {
		return strings.TrimSpace(strings.Trim(answer[locs[len(locs)-1][1]:], " *_:"))
	}
	lines := strings.Split(strings.TrimSpace(answer), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Right reports whether a final answer is right: it matches the question's
// answer, and when it also matches the tempting mistake, the right one comes
// first ("Cara (Ben has the fish)" is right; "$0.10, I mean $0.05" is not).
func (q Question) Right(final string) (bool, error) {
	right, err := regexp.Compile("(?i)" + q.Answer)
	if err != nil {
		return false, err
	}
	at := right.FindStringIndex(final)
	if at == nil || q.Wrong == "" {
		return at != nil, nil
	}
	wrong, err := regexp.Compile("(?i)" + q.Wrong)
	if err != nil {
		return false, err
	}
	w := wrong.FindStringIndex(final)
	return w == nil || w[0] >= at[0], nil
}
