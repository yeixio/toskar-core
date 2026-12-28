package benchmark

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A fast model isn't worth much when it's wrong. This test asks each model
// the quality set's questions with one right answer and counts what it gets
// right (#1819), as the phone's answer test does. It uses no tools, and a
// model that can answer without thinking first does.

const (
	// answersWindow holds a question and the longest answer.
	answersWindow = 8192
	// answersTokens lets a model that always thinks get to its answer.
	answersTokens = 4096
	// maxFinal keeps a wrong answer to what a person can compare.
	maxFinal = 200
)

// answersSteps is every question, once.
func answersSteps(on bool) int {
	if !on {
		return 0
	}
	return len(Questions())
}

func (r *Runner) answersModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	window := answersWindow
	if r.ModelWindow != nil {
		if own := r.ModelWindow(ctx, modelID); own > 0 {
			window = min(window, own)
		}
	}
	_, err := r.oneWay(ctx, job, modelID, turn, way{
		steps: answersSteps(true),
		start: func() (pluginapi.RunningModel, error) { return r.StartSized(ctx, modelID, path, window, 1) },
		measure: func(running pluginapi.RunningModel) (int, error) {
			return r.answers(ctx, job, modelID, window, running, turn)
		},
		failed: func(err error) {
			r.addAnswers(job.ID, contracts.BenchmarkAnswers{ModelID: modelID, Reason: contracts.BenchmarkPointLoad, Error: err.Error()})
		},
		forget: func(j *contracts.BenchmarkJob) {
			j.Answers = slices.DeleteFunc(j.Answers, func(a contracts.BenchmarkAnswers) bool { return a.ModelID == modelID })
		},
	})
	return err
}

// answers asks a running model every question, and returns how many steps it
// counted. The result counts only once every question is answered: a score
// out of fewer couldn't be compared.
func (r *Runner) answers(ctx context.Context, job *contracts.BenchmarkJob, modelID string, window int, running pluginapi.RunningModel, turn *Turn) (int, error) {
	reqCtx, cancel := untilOvertaken(ctx, turn)
	defer cancel()
	out := contracts.BenchmarkAnswers{ModelID: modelID, Fingerprint: r.fingerprint(ctx, job.ID, modelID, running)}
	questions := Questions()
	start := time.Now()
	for i, q := range questions {
		r.say(job.ID, modelID, "measuring", fmt.Sprintf("Asking %s question %d of %d", modelID, i+1, len(questions)))
		req := pluginapi.ChatRequest{
			ModelEndpoint: running.Endpoint, Messages: []pluginapi.ChatMessage{{Role: "user", Content: q.Message + QuestionAsk}},
			// Half the window at most, so a small one holds the question too.
			MaxTokens: min(answersTokens, window/2), NoThinking: true,
		}
		if r.Shape != nil {
			req = r.Shape(ctx, modelID, req)
		}
		a := r.send(reqCtx, req)
		if ctx.Err() != nil || turn.overtaken() {
			return i, ctx.Err()
		}
		// A model that finishes without a word has given a wrong answer. Any
		// other error is the runtime's, and says nothing about the model.
		if silent := len(a.pieces) == 0 && a.metrics != nil; a.err != nil && !silent {
			r.addAnswers(job.ID, contracts.BenchmarkAnswers{ModelID: modelID, Fingerprint: out.Fingerprint, Reason: contracts.BenchmarkPointFailed, Error: a.err.Error()})
			r.step(job.ID, len(questions)-i)
			return len(questions), nil
		}
		countAnswer(&out, q, FinalAnswer(a.text))
		r.step(job.ID, 1)
	}
	out.Seconds = time.Since(start).Seconds()
	r.addAnswers(job.ID, out)
	return len(questions), nil
}

// countAnswer adds one question's outcome to a result.
func countAnswer(out *contracts.BenchmarkAnswers, q Question, final string) {
	at := slices.IndexFunc(out.Kinds, func(k contracts.BenchmarkAnswerKind) bool { return k.Kind == q.Kind })
	if at < 0 {
		at = len(out.Kinds)
		out.Kinds = append(out.Kinds, contracts.BenchmarkAnswerKind{Kind: q.Kind})
	}
	out.Of++
	out.Kinds[at].Of++
	if right, _ := q.Right(final); right {
		out.Right++
		out.Kinds[at].Right++
		return
	}
	if runes := []rune(final); len(runes) > maxFinal {
		final = strings.TrimSpace(string(runes[:maxFinal])) + "…"
	}
	out.Wrong = append(out.Wrong, contracts.BenchmarkWrongAnswer{Question: q.Message, Answer: final, Solution: q.Solution})
}

func (r *Runner) addAnswers(jobID string, a contracts.BenchmarkAnswers) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Answers = append(j.Answers, a) })
}
