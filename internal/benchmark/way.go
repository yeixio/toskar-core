package benchmark

import (
	"context"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// way is one of the ways a test starts and measures a model.
type way struct {
	// steps is how many steps it counts.
	steps int
	start func() (pluginapi.RunningModel, error)
	// usable, when set, says whether the test makes sense for the model as
	// it started. When not, usable records why and counts the steps.
	usable func(pluginapi.RunningModel) bool
	// measure returns how many steps it counted. It ends early, without an
	// error, when a chat overtakes it.
	measure func(pluginapi.RunningModel) (int, error)
	// failed records that the model didn't start.
	failed func(error)
	// forget takes what measure recorded off the job.
	forget func(*contracts.BenchmarkJob)
}

// oneWay measures a model one way, on its own. A chat of the person's goes
// first, and the way is then measured from its start again. It returns
// whether to go on with the test's other ways.
func (r *Runner) oneWay(ctx context.Context, job *contracts.BenchmarkJob, modelID string, turn *Turn, w way) (more bool, err error) {
	for {
		if err := r.again(ctx, job, modelID, turn); err != nil {
			return false, err
		}
		r.say(job.ID, modelID, "loading", "Loading "+modelID)
		r.stopOthers(ctx, "")
		running, err := w.start()
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if turn.overtaken() {
				continue
			}
			w.failed(err)
			r.step(job.ID, w.steps)
			return true, nil
		}
		if w.usable != nil && !w.usable(running) {
			r.stop(ctx, running.ID)
			return false, nil
		}
		steps, err := w.measure(running)
		if err == nil && turn.overtaken() && steps < w.steps {
			// The chat may be using the model, so it isn't stopped here.
			r.step(job.ID, -steps)
			r.patch(job.ID, w.forget)
			continue
		}
		r.stop(ctx, running.ID)
		return err == nil, err
	}
}

// untilOvertaken is a context for requests that end at once when a chat
// wants the computer.
func untilOvertaken(ctx context.Context, turn *Turn) (context.Context, context.CancelFunc) {
	reqCtx, cancel := context.WithCancel(ctx)
	go func(overtaken <-chan struct{}) {
		select {
		case <-overtaken:
			cancel()
		case <-reqCtx.Done():
		}
	}(turn.Overtaken)
	return reqCtx, cancel
}
