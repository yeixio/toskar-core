package benchmark

import (
	"context"
	"fmt"
	"slices"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A model bigger than the graphics card runs partly on the processor. This
// test shows what that costs (#1337): the same model with as many layers on
// the card as fit, then three quarters, half, and a quarter of those, and
// last with none.

const (
	// offloadLines is how much of the log each prompt has, about 1,000
	// tokens: enough to tell the reading speed, and not a long wait on a
	// processor.
	offloadLines  = 1024 / 28
	offloadWindow = 2048
	offloadWays   = 5
)

func offloadSteps(on bool, runs int) int {
	if !on {
		return 0
	}
	return offloadWays * (1 + runs)
}

// offloadLayers are how many layers each way has on the card, when most fit:
// fewer ways for a model with very few.
func offloadLayers(most int) []int {
	var out []int
	for quarter := offloadWays - 1; quarter >= 0; quarter-- {
		if n := most * quarter / (offloadWays - 1); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// offloadModel measures a model with less and less of it on the card.
func (r *Runner) offloadModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	perWay := 1 + job.Request.Runs
	if r.ModelWindow != nil {
		if own := r.ModelWindow(ctx, modelID); own > 0 && own < offloadWindow {
			r.addOffload(job.ID, contracts.BenchmarkOffload{ModelID: modelID, Reason: contracts.BenchmarkPointWindow})
			r.step(job.ID, offloadWays*perWay)
			return nil
		}
	}
	// The first way says how many layers there are, and how many fit.
	layers, total := []int{0}, 0
	for i := 0; i < len(layers); i++ {
		ask, want := layers[i], layers[i]
		if i > 0 && ask == 0 {
			ask = pluginapi.NoGPULayers
		}
		known := i > 0
		more, err := r.oneWay(ctx, job, modelID, turn, way{
			steps: perWay,
			start: func() (pluginapi.RunningModel, error) { return r.StartSplit(ctx, modelID, path, offloadWindow, ask) },
			usable: func(running pluginapi.RunningModel) bool {
				if known {
					return true
				}
				if acc := running.Acceleration; acc != nil && acc.LayersOffloaded > 0 && acc.LayersTotal > 0 {
					layers, total = offloadLayers(acc.LayersOffloaded), acc.LayersTotal
					want = layers[0]
					return true
				}
				r.addOffload(job.ID, contracts.BenchmarkOffload{ModelID: modelID, Reason: contracts.BenchmarkPointNoCard})
				r.step(job.ID, offloadWays*perWay)
				return false
			},
			measure: func(running pluginapi.RunningModel) (int, error) {
				return r.offload(ctx, job, modelID, want, total, running, turn)
			},
			failed: func(err error) {
				r.addOffload(job.ID, contracts.BenchmarkOffload{
					ModelID: modelID, Layers: want, LayersTotal: total, Reason: contracts.BenchmarkPointLoad, Error: err.Error(),
				})
			},
			// The result is recorded last, so there is never part of one.
			forget: func(*contracts.BenchmarkJob) {},
		})
		if err != nil || !more {
			return err
		}
	}
	r.step(job.ID, (offloadWays-len(layers))*perWay)
	return nil
}

// offload measures a model that is running with some of its layers on the
// card, and returns how many steps it counted.
func (r *Runner) offload(ctx context.Context, job *contracts.BenchmarkJob, modelID string, layers, total int, running pluginapi.RunningModel, turn *Turn) (int, error) {
	reqCtx, cancel := untilOvertaken(ctx, turn)
	defer cancel()
	where := fmt.Sprintf("%d of %d layers on the card", layers, total)
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	r.say(job.ID, modelID, "warmup", fmt.Sprintf("Warm-up %s / %s", modelID, where))
	_ = r.request(reqCtx, running.Endpoint, sessionLines)
	if ctx.Err() != nil || turn.overtaken() {
		return 0, ctx.Err()
	}
	r.step(job.ID, 1)
	steps := 1
	var rounds [][]answer
	for i := 1; i <= job.Request.Runs; i++ {
		r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s / %s (run %d/%d)", modelID, where, i, job.Request.Runs))
		round := r.round(reqCtx, running.Endpoint, offloadLines, 1)
		if ctx.Err() != nil || turn.overtaken() {
			return steps, ctx.Err()
		}
		rounds = append(rounds, round)
		r.step(job.ID, 1)
		steps++
	}
	p := pointOf(rounds, 1)
	o := contracts.BenchmarkOffload{
		ModelID: modelID, Fingerprint: fingerprint, Layers: layers, LayersTotal: total,
		TokPerSec: p.TokPerSec, PromptTokPerSec: p.PromptTokPerSec, WaitMs: p.WaitMs, Reason: p.Reason, Error: p.Error,
	}
	if acc := running.Acceleration; acc != nil && layers > 0 {
		o.GPUMemoryBytes = acc.GPUMemoryBytes
	}
	r.addOffload(job.ID, o)
	return steps, nil
}

func (r *Runner) addOffload(jobID string, o contracts.BenchmarkOffload) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Offloads = append(j.Offloads, o) })
}
