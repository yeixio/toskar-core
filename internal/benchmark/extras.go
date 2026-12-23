package benchmark

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A question seldom comes alone: a chat also tells the model about Toskar's
// tools, and a person may add a picture. The model reads all of it before
// its first word. This test shows what each adds to the wait (#1337), for a
// chat's first message and for the next, when the model remembers it.

const (
	// extrasWindow holds the question, a picture, and two answers. Tools add
	// to it.
	extrasWindow = 8192
	// lettersPerToken is on the low side, so that the tools fit.
	lettersPerToken = 3
)

var extraKinds = []string{contracts.BenchmarkExtraPlain, contracts.BenchmarkExtraTools, contracts.BenchmarkExtraPicture}

// extrasSteps is a warm-up, and every run of each kind.
func extrasSteps(on bool, runs int) int {
	if !on {
		return 0
	}
	return 1 + len(extraKinds)*runs
}

func (r *Runner) extrasModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	toolsPrompt := ""
	if r.ToolsPrompt != nil {
		toolsPrompt = r.ToolsPrompt(ctx, modelID)
	}
	window := extrasWindow + (len(toolsPrompt)/lettersPerToken+255)/256*256
	if r.ModelWindow != nil {
		if own := r.ModelWindow(ctx, modelID); own > 0 {
			window = min(window, own)
		}
	}
	_, err := r.oneWay(ctx, job, modelID, turn, way{
		steps: extrasSteps(true, job.Request.Runs),
		start: func() (pluginapi.RunningModel, error) { return r.StartSized(ctx, modelID, path, window, 1) },
		measure: func(running pluginapi.RunningModel) (int, error) {
			return r.extras(ctx, job, modelID, toolsPrompt, window, running, turn)
		},
		failed: func(err error) {
			r.addExtra(job.ID, contracts.BenchmarkExtra{ModelID: modelID, Reason: contracts.BenchmarkPointLoad, Error: err.Error()})
		},
		forget: func(j *contracts.BenchmarkJob) {
			j.Extras = slices.DeleteFunc(j.Extras, func(e contracts.BenchmarkExtra) bool { return e.ModelID == modelID })
		},
	})
	return err
}

// extras measures every kind on a model that is running, and returns how
// many steps it counted.
func (r *Runner) extras(ctx context.Context, job *contracts.BenchmarkJob, modelID, toolsPrompt string, window int, running pluginapi.RunningModel, turn *Turn) (int, error) {
	reqCtx, cancel := untilOvertaken(ctx, turn)
	defer cancel()
	steps := 0
	step := func(n int) {
		r.step(job.ID, n)
		steps += n
	}
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	r.say(job.ID, modelID, "warmup", "Warm-up "+modelID)
	_ = r.request(reqCtx, running.Endpoint, sessionLines)
	if ctx.Err() != nil || turn.overtaken() {
		return steps, ctx.Err()
	}
	step(1)

	runs := job.Request.Runs
	for _, kind := range extraKinds {
		without := ""
		switch {
		case kind == contracts.BenchmarkExtraTools && toolsPrompt == "":
			without = contracts.BenchmarkPointNoTools
		case kind == contracts.BenchmarkExtraTools && len(toolsPrompt)/lettersPerToken+4*sweepAnswer > window:
			without = contracts.BenchmarkPointWindow
		case kind == contracts.BenchmarkExtraPicture && running.Projector == "":
			without = contracts.BenchmarkPointNoPictures
		}
		if without != "" {
			r.addExtra(job.ID, contracts.BenchmarkExtra{ModelID: modelID, Fingerprint: fingerprint, With: kind, Reason: without})
			step(runs)
			continue
		}
		var firsts, nexts []answer
		for i := 1; i <= runs; i++ {
			r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s / %s (run %d/%d)", modelID, kind, i, runs))
			first, next := r.extraChat(reqCtx, modelID, running.Endpoint, kind, toolsPrompt)
			if ctx.Err() != nil || turn.overtaken() {
				return steps, ctx.Err()
			}
			firsts, nexts = append(firsts, first), append(nexts, next)
			step(1)
		}
		e := extraOf(firsts, nexts)
		e.ModelID, e.Fingerprint, e.With = modelID, fingerprint, kind
		r.addExtra(job.ID, e)
	}
	return steps, nil
}

// extraChat is a chat of two messages, of which the model has read nothing
// before.
func (r *Runner) extraChat(ctx context.Context, modelID, endpoint, kind, toolsPrompt string) (first, next answer) {
	n := r.prompts.Add(1)
	// The first line is new, so nothing after it comes from the model's
	// cache.
	system := fmt.Sprintf("Chat %d of %s.\nYou are a helpful assistant.", n, time.Now().Format(time.RFC3339Nano))
	question := pluginapi.ChatMessage{Role: "user", Content: "Write a short story about a lighthouse, without looking anything up."}
	switch kind {
	case contracts.BenchmarkExtraTools:
		system += "\n" + toolsPrompt
	case contracts.BenchmarkExtraPicture:
		question.Content = "Describe this picture in detail."
		question.Images = []string{testPicture(uint64(n))}
	}
	messages := []pluginapi.ChatMessage{{Role: "system", Content: system}, question}
	ask := func() answer {
		req := pluginapi.ChatRequest{
			ModelEndpoint: endpoint, Messages: slices.Clone(messages),
			MaxTokens: sweepAnswer, Temperature: 0.2, NoThinking: true,
		}
		if r.Shape != nil {
			req = r.Shape(ctx, modelID, req)
		}
		return r.send(ctx, req)
	}
	if first = ask(); first.err != nil {
		return first, first
	}
	reply := strings.TrimSpace(first.text)
	if reply == "" {
		reply = "Noted."
	}
	messages = append(messages, pluginapi.ChatMessage{Role: "assistant", Content: reply},
		pluginapi.ChatMessage{Role: "user", Content: "Go on."})
	return first, ask()
}

// extraOf works out one kind's speeds from its chats.
func extraOf(firsts, nexts []answer) contracts.BenchmarkExtra {
	var e contracts.BenchmarkExtra
	var read, waits, nextWaits, speeds []float64
	for i, first := range firsts {
		next := nexts[i]
		for _, a := range []answer{first, next} {
			if a.err != nil {
				return contracts.BenchmarkExtra{Reason: contracts.BenchmarkPointFailed, Error: a.err.Error()}
			}
			if speed := a.speed(); speed > 0 {
				speeds = append(speeds, speed)
			}
		}
		read = append(read, float64(first.prompt))
		waits = append(waits, first.wait())
		nextWaits = append(nextWaits, next.wait())
	}
	e.PromptTokens, e.WaitMs, e.NextWaitMs = int(median(read)), median(waits), median(nextWaits)
	if len(speeds) == 0 {
		e.Reason = contracts.BenchmarkPointShort
		return e
	}
	e.TokPerSec = median(speeds)
	return e
}

func (r *Runner) addExtra(jobID string, e contracts.BenchmarkExtra) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Extras = append(j.Extras, e) })
}

// testPicture is a picture of colored boxes, 1024 by 768, another one for
// each n: the model would remember one it had seen.
func testPicture(n uint64) string {
	const width, height = 1024, 768
	rnd := rand.New(rand.NewPCG(n, uint64(time.Now().UnixNano())))
	shade := func() uint8 { return uint8(rnd.IntN(256)) }
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for range 24 {
		x, y := rnd.IntN(width-60), rnd.IntN(height-60)
		box := image.Rect(x, y, x+40+rnd.IntN(240), y+40+rnd.IntN(200))
		draw.Draw(img, box, image.NewUniform(color.RGBA{shade(), shade(), shade(), 255}), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img) // a buffer takes everything
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}
