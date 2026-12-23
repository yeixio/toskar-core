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

// A long chat measures one conversation message by message (#1337): as it
// grows, does the model keep its speed, and does the wait stay short because
// it remembers what it has read?

const (
	defaultSessionTurns = 24
	minSessionTurns     = 4
	maxSessionTurns     = 100
	// sessionLines is how much of the shipping log each message carries.
	sessionLines = 8
	// sessionTurnTokens is about the most a message and its answer add:
	// eight lines, the question, the answer, and the chat template.
	sessionTurnTokens = 512
)

// sessionQuestions are asked in turn, so that answers differ and a model
// that guesses ahead from earlier text isn't flattered.
var sessionQuestions = []string{
	"Write a short report on these shipments for a manager.",
	"Write a letter to a customer about one of these deliveries.",
	"Explain what could go wrong with these, and how to prevent it.",
	"Tell the story of one of these parcels, from its own point of view.",
	"Suggest how the warehouse could work faster, with reasons.",
	"Write interview questions for a new driver on these routes.",
}

// sessionOf fills in and checks a long chat.
func sessionOf(s contracts.BenchmarkSession) (*contracts.BenchmarkSession, error) {
	if s.Turns == 0 {
		s.Turns = defaultSessionTurns
	}
	if s.Turns < minSessionTurns || s.Turns > maxSessionTurns {
		return nil, fmt.Errorf("a long chat is %d to %d messages", minSessionTurns, maxSessionTurns)
	}
	return &s, nil
}

// sessionSteps is a warm-up and a step for each message.
func sessionSteps(s *contracts.BenchmarkSession) int {
	if s == nil {
		return 0
	}
	return 1 + s.Turns
}

// sessionModel measures one long chat with a model. A chat of the person's
// that starts meanwhile goes first, and the test then begins its own again:
// what the model remembered of it is gone, so going on would measure that.
func (r *Runner) sessionModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	turns := job.Request.Session.Turns
	window := (turns+1)*sessionTurnTokens + sweepMargin
	if r.ModelWindow != nil {
		if own := r.ModelWindow(ctx, modelID); own > 0 {
			window = min(window, own)
		}
	}
	skip := func(reason, message string) {
		r.addTurn(job.ID, contracts.BenchmarkTurn{ModelID: modelID, Turn: 1, Reason: reason, Error: message})
		r.step(job.ID, 1+turns)
	}
	for {
		if err := r.again(ctx, job, modelID, turn); err != nil {
			return err
		}
		if window < (minSessionTurns+1)*sessionTurnTokens {
			skip(contracts.BenchmarkPointWindow, "")
			return nil
		}
		r.say(job.ID, modelID, "loading", "Loading "+modelID)
		r.stopOthers(ctx, "")
		running, err := r.StartSized(ctx, modelID, path, window, 1)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if turn.overtaken() {
				continue
			}
			skip(contracts.BenchmarkPointLoad, err.Error())
			return nil
		}
		steps, err := r.session(ctx, job, modelID, turns, running, turn)
		if err == nil && turn.overtaken() && steps < 1+turns {
			// The chat may be using the model, so it isn't stopped here.
			r.step(job.ID, -steps)
			r.patch(job.ID, func(j *contracts.BenchmarkJob) {
				j.Turns = slices.DeleteFunc(j.Turns, func(t contracts.BenchmarkTurn) bool { return t.ModelID == modelID })
			})
			continue
		}
		r.stop(ctx, running.ID)
		return err
	}
}

// again gives the turn up when a chat overtook it, and waits for the next.
func (r *Runner) again(ctx context.Context, job *contracts.BenchmarkJob, modelID string, turn *Turn) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !turn.overtaken() {
		return nil
	}
	turn.end()
	next, err := r.admit(ctx, job.ID, modelID)
	if err != nil {
		*turn = Turn{}
		return err
	}
	*turn = next
	return nil
}

// session has the conversation, and returns how many steps it counted. It
// ends early, without an error, when a chat overtakes it.
func (r *Runner) session(ctx context.Context, job *contracts.BenchmarkJob, modelID string, turns int, running pluginapi.RunningModel, turn *Turn) (int, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func(overtaken <-chan struct{}) {
		select {
		case <-overtaken:
			cancel()
		case <-reqCtx.Done():
		}
	}(turn.Overtaken)

	steps := 0
	step := func(n int) {
		r.step(job.ID, n)
		steps += n
	}
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	r.say(job.ID, modelID, "warmup", "Warm-up "+modelID)
	_ = r.request(reqCtx, running.Endpoint, sessionLines)
	if err := ctx.Err(); err != nil {
		return steps, err
	}
	if turn.overtaken() {
		return steps, nil
	}
	step(1)

	lines := strings.Split(strings.TrimSpace(shippingLines(turns*sessionLines)), "\n")
	// The first line is new, so nothing of the chat is in the model's cache.
	messages := []pluginapi.ChatMessage{}
	before, last := 0, 0
	for i := range turns {
		// Another message and answer as long as the longest so far must fit.
		if running.Context > 0 && before+max(last, sessionTurnTokens) > running.Context {
			step(turns - i)
			return steps, nil
		}
		text := strings.Join(lines[i*sessionLines:min((i+1)*sessionLines, len(lines))], "\n") + "\n" + sessionQuestions[i%len(sessionQuestions)]
		if i == 0 {
			text = fmt.Sprintf("Log %d of %s.\n", r.prompts.Add(1), time.Now().Format(time.RFC3339Nano)) + text
		}
		messages = append(messages, pluginapi.ChatMessage{Role: "user", Content: text})
		r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s / message %d of %d", modelID, i+1, turns))
		a := r.ask(reqCtx, running.Endpoint, slices.Clone(messages))
		if err := ctx.Err(); err != nil {
			return steps, err
		}
		if turn.overtaken() {
			return steps, nil
		}
		p := turnOf(a)
		p.ModelID, p.Fingerprint, p.Turn = modelID, fingerprint, i+1
		r.addTurn(job.ID, p)
		if a.err != nil {
			// The rest would build on an answer that never came.
			step(turns - i)
			return steps, nil
		}
		step(1)
		reply := strings.TrimSpace(a.text)
		if reply == "" {
			// It spent the whole answer thinking, which a chat doesn't keep.
			reply = "Noted."
		}
		messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: reply})
		size := a.prompt + a.tokens
		before, last = size, max(last, size-before)
	}
	return steps, nil
}

// turnOf works out one message's speeds.
func turnOf(a answer) contracts.BenchmarkTurn {
	var p contracts.BenchmarkTurn
	if a.err != nil {
		p.Reason, p.Error = contracts.BenchmarkPointFailed, a.err.Error()
		return p
	}
	p.PromptTokens = a.prompt
	p.WaitMs = a.pieces[0].Sub(a.sent).Seconds() * 1000
	if a.metrics != nil {
		p.CachedTokens = a.metrics.CachedTokens
	}
	if p.TokPerSec = a.speed(); p.TokPerSec == 0 {
		p.Reason = contracts.BenchmarkPointShort
	}
	return p
}

func (r *Runner) addTurn(jobID string, p contracts.BenchmarkTurn) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Turns = append(j.Turns, p) })
}
