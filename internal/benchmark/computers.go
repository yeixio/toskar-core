package benchmark

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Several computers with the same model can share a pile of questions, such
// as a swarm's. This test shows what that's worth (#1337): each computer
// answers questions alone, one at a time, and then all of them take the next
// from the same pile. One model is never split across computers.

const (
	// computersLines is how much of the log each question has, about 500
	// tokens.
	computersLines  = 512 / 28
	computersWindow = 2048
	// computersEach is how many questions there are for each computer, times
	// the runs.
	computersEach = 2
	// computersSteps are a warm-up, each computer alone, and all together.
	computersSteps = 3
)

// Computer is one that can answer a benchmark's questions.
type Computer struct {
	ID, Name string
	// Chat asks its model; nil for this computer, whose model the runner
	// starts.
	Chat ChatFunc
}

func computersStepsOf(on bool) int {
	if !on {
		return 0
	}
	return computersSteps
}

func (r *Runner) computersModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	computers := r.Computers(ctx, modelID)
	if len(computers) < 2 {
		r.addTogether(job.ID, contracts.BenchmarkTogether{ModelID: modelID, Reason: contracts.BenchmarkPointNoOthers})
		r.step(job.ID, computersSteps)
		return nil
	}
	_, err := r.oneWay(ctx, job, modelID, turn, way{
		steps: computersSteps,
		start: func() (pluginapi.RunningModel, error) { return r.StartSized(ctx, modelID, path, computersWindow, 1) },
		measure: func(running pluginapi.RunningModel) (int, error) {
			return r.together(ctx, job, modelID, computers, running, turn)
		},
		failed: func(err error) {
			r.addTogether(job.ID, contracts.BenchmarkTogether{ModelID: modelID, Reason: contracts.BenchmarkPointLoad, Error: err.Error()})
		},
		forget: func(j *contracts.BenchmarkJob) {
			j.Together = slices.DeleteFunc(j.Together, func(t contracts.BenchmarkTogether) bool { return t.ModelID == modelID })
		},
	})
	return err
}

// together measures each computer alone and all of them, with this one's
// model running, and returns how many steps it counted.
func (r *Runner) together(ctx context.Context, job *contracts.BenchmarkJob, modelID string, computers []Computer, running pluginapi.RunningModel, turn *Turn) (int, error) {
	reqCtx, cancel := untilOvertaken(ctx, turn)
	defer cancel()
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	add := func(of []Computer, t contracts.BenchmarkTogether) {
		t.ModelID, t.Fingerprint = modelID, fingerprint
		if t.Computers == nil {
			for _, c := range of {
				t.Computers = append(t.Computers, contracts.BenchmarkComputer{NodeID: c.ID, NodeName: c.Name})
			}
		}
		r.addTogether(job.ID, t)
	}

	// A paired computer loads the model for its first question.
	r.say(job.ID, modelID, "warmup", fmt.Sprintf("Warm-up %s on %d computers", modelID, len(computers)))
	warm := make([]answer, len(computers))
	var wg sync.WaitGroup
	for i, c := range computers {
		wg.Go(func() { warm[i] = r.question(reqCtx, c, running.Endpoint) })
	}
	wg.Wait()
	if ctx.Err() != nil || turn.overtaken() {
		return 0, ctx.Err()
	}
	r.step(job.ID, 1)

	each := computersEach * job.Request.Runs
	var ready []Computer
	for i, c := range computers {
		if err := warm[i].err; err != nil {
			add([]Computer{c}, contracts.BenchmarkTogether{Reason: contracts.BenchmarkPointFailed, Error: err.Error()})
			continue
		}
		r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s on %s", modelID, c.Name))
		alone := r.pile(reqCtx, []Computer{c}, running.Endpoint, each)
		if ctx.Err() != nil || turn.overtaken() {
			return 1, ctx.Err()
		}
		add([]Computer{c}, alone)
		if alone.Reason == "" {
			ready = append(ready, c)
		}
	}
	r.step(job.ID, 1)
	if len(ready) > 1 {
		r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s on %d computers together", modelID, len(ready)))
		all := r.pile(reqCtx, ready, running.Endpoint, each*len(ready))
		if ctx.Err() != nil || turn.overtaken() {
			return 2, ctx.Err()
		}
		add(ready, all)
	}
	r.step(job.ID, 1)
	return computersSteps, nil
}

// question asks a computer one question that its model hasn't seen.
func (r *Runner) question(ctx context.Context, c Computer, endpoint string) answer {
	req := pluginapi.ChatRequest{Messages: r.shipments(computersLines), MaxTokens: sweepAnswer, Temperature: 0.2}
	if c.Chat != nil {
		return timed(ctx, c.Chat, req)
	}
	req.ModelEndpoint = endpoint
	return r.send(ctx, req)
}

// pile has computers answer n questions, each taking the next one when it
// has answered its last.
func (r *Runner) pile(ctx context.Context, computers []Computer, endpoint string, n int) contracts.BenchmarkTogether {
	questions := make(chan struct{}, n)
	for range n {
		questions <- struct{}{}
	}
	close(questions)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make([][]answer, len(computers))
	var once sync.Once
	var failed error
	start := time.Now()
	var wg sync.WaitGroup
	for i, c := range computers {
		wg.Go(func() {
			for range questions {
				a := r.question(ctx, c, endpoint)
				answers[i] = append(answers[i], a)
				if a.err != nil {
					// The others needn't finish: the time is no use.
					once.Do(func() { failed = a.err })
					cancel()
					return
				}
			}
		})
	}
	wg.Wait()
	if failed != nil {
		return contracts.BenchmarkTogether{Reason: contracts.BenchmarkPointFailed, Error: failed.Error()}
	}
	t := contracts.BenchmarkTogether{Seconds: time.Since(start).Seconds()}
	tokens := 0
	for i, c := range computers {
		for _, a := range answers[i] {
			tokens += a.tokens
		}
		t.Answers += len(answers[i])
		t.Computers = append(t.Computers, contracts.BenchmarkComputer{NodeID: c.ID, NodeName: c.Name, Answers: len(answers[i])})
	}
	if t.Seconds > 0 {
		t.TokPerSec = float64(tokens) / t.Seconds
	}
	return t
}

func (r *Runner) addTogether(jobID string, t contracts.BenchmarkTogether) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Together = append(j.Together, t) })
}
