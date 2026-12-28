package benchmark

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func TestQuestionsAreTheQualitySets(t *testing.T) {
	want, err := os.ReadFile("../../tests/quality/reasoning.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(questionsJSON) {
		t.Error("questions.json isn't tests/quality/reasoning.json; copy it over")
	}
	// The page says how many there are (ANSWER_QUESTIONS in
	// BenchmarkPanel.tsx), and so does the user guide.
	if n := len(Questions()); n != 39 {
		t.Errorf("%d questions; the page and the guide say 39", n)
	}
}

// answering is a model that gives reply's answer to each question.
func answering(r *Runner, reply func(n int, q Question) (string, error)) *[]pluginapi.ChatRequest {
	asked := &[]pluginapi.ChatRequest{}
	r.Chat = func(_ context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		n := len(*asked)
		*asked = append(*asked, req)
		text, err := reply(n, Questions()[n%len(Questions())])
		if err != nil {
			return nil, err
		}
		ch := make(chan pluginapi.ChatChunk, 2)
		if text != "" {
			ch <- pluginapi.ChatChunk{Content: text}
		}
		ch <- pluginapi.ChatChunk{Done: true, Metrics: &pluginapi.GenerationMetrics{CompletionTokens: 5}}
		close(ch)
		return ch, nil
	}
	return asked
}

func answersJob(t *testing.T, r *Runner) contracts.BenchmarkAnswers {
	t.Helper()
	got := finish(t, r, contracts.BenchmarkRequest{ModelIDs: []string{"m"}, Answers: true})
	if got.Status != contracts.BenchmarkCompleted || len(got.Samples) != 0 || got.Progress.CompletedSteps != got.Progress.TotalSteps || len(got.Answers) != 1 {
		t.Fatalf("status %s (%s), %d samples, %d answers, progress %+v", got.Status, got.Error, len(got.Samples), len(got.Answers), got.Progress)
	}
	return got.Answers[0]
}

func TestAnswersAreCounted(t *testing.T) {
	f := &fakeModel{}
	r := f.runner()
	long := strings.Repeat("no idea ", 100)
	asked := answering(r, func(n int, q Question) (string, error) {
		switch n {
		case 0:
			return "Final answer: " + long, nil
		case 1:
			return "", nil // it thought until its tokens ran out
		}
		return "Working it out.\n**Final answer:** " + q.Solution, nil
	})
	got := answersJob(t, r)
	total := len(Questions())
	if got.Right != total-2 || got.Of != total || got.Reason != "" || got.Fingerprint == "" || len(got.Wrong) != 2 {
		t.Fatalf("result %+v", got)
	}
	if w := got.Wrong[0]; w.Question != Questions()[0].Message || w.Solution != Questions()[0].Solution || len(w.Answer) > maxFinal+len("…") {
		t.Errorf("wrong %+v", w)
	}
	if got.Wrong[1].Answer != "" {
		t.Errorf("no answer is %q", got.Wrong[1].Answer)
	}
	right, of := 0, 0
	for _, k := range got.Kinds {
		right, of = right+k.Right, of+k.Of
	}
	if len(got.Kinds) != 4 || right != got.Right || of != got.Of {
		t.Errorf("kinds %+v", got.Kinds)
	}
	if req := (*asked)[0]; !req.NoThinking || !strings.HasSuffix(req.Messages[0].Content, QuestionAsk) || req.MaxTokens != answersTokens {
		t.Errorf("asked %+v", req)
	}
	if len(f.starts) != 1 || f.stops != 1 {
		t.Errorf("starts %v, stops %d", f.starts, f.stops)
	}
}

// A runtime that stops says nothing about the model, so there's no score.
func TestAnswersWithoutARuntimeHaveNoScore(t *testing.T) {
	f := &fakeModel{}
	r := f.runner()
	asked := answering(r, func(n int, q Question) (string, error) {
		if n == 5 {
			return "", errors.New("out of memory")
		}
		return "Final answer: " + q.Solution, nil
	})
	got := answersJob(t, r)
	if got.Reason != contracts.BenchmarkPointFailed || got.Error != "out of memory" || got.Of != 0 || len(*asked) != 6 {
		t.Errorf("result %+v after %d questions", got, len(*asked))
	}
}
