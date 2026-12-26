package benchmark

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A sweep measures a model answering several requests at once (#837): how
// fast it writes for all of them together, and for each one.

const (
	// sweepAnswer is how many tokens each answer has.
	sweepAnswer = 128
	// sweepMargin is the room a window has besides the prompt and answer,
	// for a prompt a little longer than asked for and the chat template.
	sweepMargin = 384
	// maxConcurrency and the sizes below bound how long a sweep takes.
	maxConcurrency   = 32
	minSweepPrompt   = 128
	maxSweepPrompt   = 131072
	maxSweepVariants = 6
)

var (
	defaultConcurrency  = []int{1, 2, 4, 8}
	defaultPromptTokens = []int{512, 4096, 16384}
)

// sweepOf fills in and checks a sweep, sorted and without repeats.
func sweepOf(s contracts.BenchmarkSweep) (*contracts.BenchmarkSweep, error) {
	if len(s.Concurrency) == 0 {
		s.Concurrency = defaultConcurrency
	}
	if len(s.PromptTokens) == 0 {
		s.PromptTokens = defaultPromptTokens
	}
	out := &contracts.BenchmarkSweep{Concurrency: sortedSet(s.Concurrency), PromptTokens: sortedSet(s.PromptTokens)}
	if len(out.Concurrency) > maxSweepVariants || len(out.PromptTokens) > maxSweepVariants {
		return nil, fmt.Errorf("choose at most %d numbers of requests and %d prompt lengths", maxSweepVariants, maxSweepVariants)
	}
	if out.Concurrency[0] < 1 || out.Concurrency[len(out.Concurrency)-1] > maxConcurrency {
		return nil, fmt.Errorf("requests at once must be 1 to %d", maxConcurrency)
	}
	if out.PromptTokens[0] < minSweepPrompt || out.PromptTokens[len(out.PromptTokens)-1] > maxSweepPrompt {
		return nil, fmt.Errorf("prompt lengths must be %d to %d tokens", minSweepPrompt, maxSweepPrompt)
	}
	return out, nil
}

func sortedSet(in []int) []int {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// sweepSteps is how many rounds a sweep takes for one model, warm-ups
// included.
func sweepSteps(s *contracts.BenchmarkSweep, runs int) int {
	if s == nil {
		return 0
	}
	return len(s.PromptTokens) * (1 + len(s.Concurrency)*runs)
}

// sweepModel measures every prompt length with every number of requests.
// Each length starts the model anew with a window just big enough, so that
// as many requests as possible fit the memory.
//
// A chat or automation that starts meanwhile goes first (#1707): it may need
// the memory, or the model with another window, and it would slow what's
// being measured. The round under way is dropped, and once the chat is over
// the sweep goes on from there, with the points it has.
func (r *Runner) sweepModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	sweep, runs := job.Request.Sweep, job.Request.Runs
	for _, length := range sweep.PromptTokens {
		window := (length + sweepAnswer + sweepMargin + 255) / 256 * 256
		left := sweepLeft{counts: sweep.Concurrency, warmUp: 1}
		skip := func(reason, message string) {
			for _, n := range left.counts {
				r.addPoint(job.ID, contracts.BenchmarkPoint{
					ModelID: modelID, PromptTokens: length, Concurrency: n, Reason: reason, Error: message,
				})
			}
			r.step(job.ID, left.warmUp+len(left.counts)*runs)
			left.counts = nil
		}
		for len(left.counts) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if turn.overtaken() {
				turn.end()
				next, err := r.admit(ctx, job.ID, modelID)
				if err != nil {
					*turn = Turn{}
					return err
				}
				*turn = next
			}
			if r.ModelWindow != nil {
				if own := r.ModelWindow(ctx, modelID); own > 0 && own < window {
					skip(contracts.BenchmarkPointWindow, "")
					continue
				}
			}
			r.say(job.ID, modelID, "loading", "Loading "+modelID)
			r.stopOthers(ctx, "")
			running, err := r.startSweep(ctx, modelID, path, window, left.counts[len(left.counts)-1], turn)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if !turn.overtaken() {
					skip(contracts.BenchmarkPointLoad, err.Error())
				}
				continue
			}
			if running.Context > 0 && running.Context < length+sweepAnswer {
				skip(contracts.BenchmarkPointWindow, "")
				r.stop(ctx, running.ID)
				continue
			}
			err = r.sweepLength(ctx, job, modelID, length, running, turn, &left)
			if err == nil && len(left.counts) > 0 {
				// The chat may be using the model, so it isn't stopped here;
				// the next start does that, after the chat.
				continue
			}
			// Its window and slots were the test's, so the next chat starts
			// it again as usual.
			r.stop(ctx, running.ID)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// sweepLeft is what's still to measure of one prompt length.
type sweepLeft struct {
	counts []int // numbers of requests at once
	warmUp int   // steps of warm-up not yet counted: 1, then 0
}

// startSweep starts a model for most requests at once, or for fewer when
// that many don't fit.
func (r *Runner) startSweep(ctx context.Context, modelID, path string, window, most int, turn *Turn) (pluginapi.RunningModel, error) {
	slots := most
	if r.MaxSlots > 0 {
		slots = min(slots, r.MaxSlots)
	}
	for {
		running, err := r.StartSized(ctx, modelID, path, window, slots)
		if err == nil {
			if running.Slots == 0 {
				running.Slots = slots
			}
			return running, nil
		}
		if slots == 1 || ctx.Err() != nil || turn.overtaken() {
			return running, err
		}
		slots /= 2
	}
}

// sweepLength measures one prompt length on a model that is running, and
// takes what it measured off left. It stops early, without an error, when
// the turn is overtaken.
func (r *Runner) sweepLength(ctx context.Context, job *contracts.BenchmarkJob, modelID string, length int, running pluginapi.RunningModel, turn *Turn, left *sweepLeft) error {
	// Requests end at once when a chat wants the computer.
	reqCtx, cancel := untilOvertaken(ctx, turn)
	defer cancel()

	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	r.say(job.ID, modelID, "warmup", fmt.Sprintf("Warm-up %s / %d tokens", modelID, length))
	// The warm-up also tells how many tokens a line takes this model. It is
	// shorter than the prompts, so that it fits whatever it takes.
	lines := max(4, int(float64(length)*0.6/tokensPerLine))
	warm := r.request(reqCtx, running.Endpoint, lines)
	if err := ctx.Err(); err != nil {
		return err
	}
	if turn.overtaken() {
		return nil
	}
	r.step(job.ID, left.warmUp)
	left.warmUp = 0
	if warm.err == nil && warm.prompt > 0 {
		lines = max(1, int(float64(lines)*float64(length)/float64(warm.prompt)))
	} else {
		lines = max(1, int(float64(length)/tokensPerLine))
	}
	for len(left.counts) > 0 {
		n := left.counts[0]
		var rounds [][]answer
		var used energy
		for i := 1; i <= job.Request.Runs; i++ {
			r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s / %d tokens, %d at once (run %d/%d)",
				modelID, length, n, i, job.Request.Runs))
			var round []answer
			took := r.metered(reqCtx, func() { round = r.round(reqCtx, running.Endpoint, lines, n) })
			if err := ctx.Err(); err != nil {
				return err
			}
			if turn.overtaken() {
				// These runs are measured again.
				r.step(job.ID, -len(rounds))
				return nil
			}
			rounds = append(rounds, round)
			used = append(used, took)
			r.step(job.ID, 1)
		}
		p := pointOf(rounds, min(n, running.Slots))
		p.ModelID, p.Fingerprint, p.PromptTokens, p.Concurrency, p.Slots = modelID, fingerprint, length, n, running.Slots
		p.CardWatts, p.CardJoulesPerToken = used.of(rounds)
		p.MemoryBytes = running.MemoryBytes()
		r.addPoint(job.ID, p)
		if n == 1 {
			r.learn(modelID, rounds)
		}
		left.counts = left.counts[1:]
	}
	return nil
}

// learn gives placement the speeds of requests that ran alone.
func (r *Runner) learn(modelID string, rounds [][]answer) {
	if r.Measured == nil {
		return
	}
	for _, round := range rounds {
		for _, a := range round {
			if a.err == nil && a.metrics != nil {
				r.Measured(contracts.BenchmarkSample{
					ModelID: modelID, PromptTokens: a.metrics.PromptTokens, CompletionTokens: a.metrics.CompletionTokens,
					PromptTokPerSec: a.metrics.PromptTokPerSec, EvalTokPerSec: a.metrics.EvalTokPerSec,
				})
			}
		}
	}
}

// answer is what one request of a round did.
type answer struct {
	sent time.Time
	// pieces are when each piece of the answer came. A piece is one token,
	// or several when the model guesses ahead.
	pieces []time.Time
	// prompt and tokens are what the model counted.
	prompt, tokens int
	metrics        *pluginapi.GenerationMetrics
	// text is what it wrote, without its thinking.
	text string
	err  error
}

// wait is how long its first word took, in milliseconds.
func (a answer) wait() float64 { return a.pieces[0].Sub(a.sent).Seconds() * 1000 }

// speed is how many tokens a second it was written at, from its first word,
// or 0 when it was too short to tell.
func (a answer) speed() float64 {
	took := a.pieces[len(a.pieces)-1].Sub(a.pieces[0]).Seconds()
	if took <= 0 {
		return 0
	}
	perPiece := float64(a.tokens) / float64(len(a.pieces))
	return perPiece * float64(len(a.pieces)-1) / took
}

// round sends n requests together, each with a prompt the model hasn't seen,
// and waits for them all.
func (r *Runner) round(ctx context.Context, endpoint string, lines, n int) []answer {
	out := make([]answer, n)
	var wg sync.WaitGroup
	for i := range out {
		wg.Go(func() { out[i] = r.request(ctx, endpoint, lines) })
	}
	wg.Wait()
	return out
}

func (r *Runner) request(ctx context.Context, endpoint string, lines int) answer {
	return r.ask(ctx, endpoint, r.shipments(lines))
}

// shipments is a question about that many lines of a log, which the model
// hasn't seen.
func (r *Runner) shipments(lines int) []pluginapi.ChatMessage {
	n := r.prompts.Add(1)
	// The first line is new, so nothing after it comes from the model's
	// cache.
	text := fmt.Sprintf("Log %d of %s.\n", n, time.Now().Format(time.RFC3339Nano)) + shippingLines(lines) +
		"\nWrite a detailed report of at least 500 words about these shipments."
	return []pluginapi.ChatMessage{{Role: "user", Content: text}}
}

// ask sends a conversation and times the answer.
func (r *Runner) ask(ctx context.Context, endpoint string, messages []pluginapi.ChatMessage) answer {
	return r.send(ctx, pluginapi.ChatRequest{
		ModelEndpoint: endpoint,
		Messages:      messages,
		MaxTokens:     sweepAnswer,
		Temperature:   0.2,
	})
}

func (r *Runner) send(ctx context.Context, req pluginapi.ChatRequest) answer {
	return timed(ctx, r.Chat, req)
}

// timed sends a request with chat and times the answer.
func timed(ctx context.Context, chat ChatFunc, req pluginapi.ChatRequest) answer {
	req.Stream = true
	a := answer{sent: time.Now()}
	ch, err := chat(ctx, req)
	if err != nil {
		a.err = err
		return a
	}
	var text strings.Builder
	for chunk := range ch {
		text.WriteString(chunk.Content)
		if chunk.Error != "" && a.err == nil {
			a.err = fmt.Errorf("%s", chunk.Error)
		}
		if chunk.Content != "" || chunk.Reasoning != "" {
			a.pieces = append(a.pieces, time.Now())
		}
		if chunk.Metrics != nil {
			a.metrics = chunk.Metrics
		}
	}
	if a.err == nil && len(a.pieces) == 0 {
		a.err = fmt.Errorf("the model wrote nothing")
	}
	a.text = text.String()
	a.tokens = len(a.pieces)
	if m := a.metrics; m != nil {
		a.prompt = m.PromptTokens
		if m.CompletionTokens > 0 {
			a.tokens = m.CompletionTokens
		}
	}
	return a
}

// pointOf works out a point's speeds from its rounds. busy is how many
// requests the model answers at once in them. Speeds come only from the time
// when that many are being written: before that the model still reads
// prompts, and after it some have finished, which would make many requests
// look slower than they are.
func pointOf(rounds [][]answer, busy int) contracts.BenchmarkPoint {
	var p contracts.BenchmarkPoint
	var tokens, seconds float64
	var each, reads, waits, prompts []float64
	for _, round := range rounds {
		for _, a := range round {
			p.Requests++
			if a.err != nil {
				if p.Error == "" {
					p.Reason, p.Error = contracts.BenchmarkPointFailed, a.err.Error()
				}
				continue
			}
			waits = append(waits, a.wait())
			prompts = append(prompts, float64(a.prompt))
			if speed := a.speed(); speed > 0 {
				each = append(each, speed)
			}
		}
		if p.Reason != "" {
			continue
		}
		t, s := written(round, busy)
		tokens += t
		seconds += s
		if rate := readRate(round, busy); rate > 0 {
			reads = append(reads, rate)
		}
	}
	if p.Reason != "" {
		return p
	}
	p.MeasuredPromptTokens = int(median(prompts))
	p.WaitMs = median(waits)
	p.PromptTokPerSec = median(reads)
	if seconds <= 0 || len(each) == 0 {
		p.Reason = contracts.BenchmarkPointShort
		return p
	}
	p.TokPerSec = tokens / seconds
	p.UserTokPerSec = median(each)
	return p
}

// written is how many tokens a round wrote, and in how many seconds, while
// busy requests were being written at once.
func written(round []answer, busy int) (tokens, seconds float64) {
	type edge struct {
		at    time.Time
		delta int
	}
	var edges []edge
	for _, a := range round {
		edges = append(edges, edge{a.pieces[0], 1}, edge{a.pieces[len(a.pieces)-1], -1})
	}
	// One that ends as another starts doesn't overlap it.
	sort.Slice(edges, func(i, j int) bool {
		if !edges[i].at.Equal(edges[j].at) {
			return edges[i].at.Before(edges[j].at)
		}
		return edges[i].delta < edges[j].delta
	})
	writing := 0
	for i, e := range edges {
		writing += e.delta
		if writing < busy || i+1 == len(edges) {
			continue
		}
		from, to := e.at, edges[i+1].at
		if !to.After(from) {
			continue
		}
		seconds += to.Sub(from).Seconds()
		for _, a := range round {
			perPiece := float64(a.tokens) / float64(len(a.pieces))
			for _, at := range a.pieces[1:] {
				if at.After(from) && !at.After(to) {
					tokens += perPiece
				}
			}
		}
	}
	return tokens, seconds
}

// readRate is how fast a round's first busy prompts were read together: all
// their tokens, over the time until the last of them had its first word.
func readRate(round []answer, busy int) float64 {
	byFirst := slices.Clone(round)
	sort.Slice(byFirst, func(i, j int) bool { return byFirst[i].pieces[0].Before(byFirst[j].pieces[0]) })
	byFirst = byFirst[:min(busy, len(byFirst))]
	sent, tokens := byFirst[0].sent, 0
	for _, a := range byFirst {
		tokens += a.prompt
		if a.sent.Before(sent) {
			sent = a.sent
		}
	}
	if took := byFirst[len(byFirst)-1].pieces[0].Sub(sent).Seconds(); took > 0 {
		return float64(tokens) / took
	}
	return 0
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	if n := len(v); n%2 == 0 {
		return (v[n/2-1] + v[n/2]) / 2
	}
	return v[len(v)/2]
}

// fingerprint records the setup a model runs with in the job and returns
// its id, or "" when the runner can't tell.
func (r *Runner) fingerprint(ctx context.Context, jobID, modelID string, running pluginapi.RunningModel) string {
	if r.Fingerprint == nil {
		return ""
	}
	f := r.Fingerprint(ctx, modelID, running)
	f.ID = fingerprintID(f)
	r.patch(jobID, func(j *contracts.BenchmarkJob) {
		if j.Fingerprints == nil {
			j.Fingerprints = map[string]contracts.BenchmarkFingerprint{}
		}
		j.Fingerprints[f.ID] = f
	})
	return f.ID
}

// fingerprintID is the same for two setups only when every field is.
func fingerprintID(f contracts.BenchmarkFingerprint) string {
	f.ID = ""
	raw, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:6])
}

func (r *Runner) addPoint(jobID string, p contracts.BenchmarkPoint) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Points = append(j.Points, p) })
}

func (r *Runner) say(jobID, modelID, phase, message string) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) {
		j.Progress.CurrentModel, j.Progress.Phase, j.Progress.Message = modelID, phase, message
		j.Progress.CurrentWorkload, j.Progress.CurrentPrompt = "", ""
	})
}

// step counts n more steps as done.
func (r *Runner) step(jobID string, n int) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { advance(j, n) })
}

func advance(j *contracts.BenchmarkJob, n int) {
	j.Progress.CompletedSteps += n
	if j.Progress.TotalSteps > 0 {
		j.Progress.Percent = (j.Progress.CompletedSteps * 100) / j.Progress.TotalSteps
		if j.Progress.Percent > 99 && j.Status == contracts.BenchmarkRunning {
			j.Progress.Percent = 99
		}
	}
}

// stop unloads an instance, even when the job was cancelled.
func (r *Runner) stop(ctx context.Context, instanceID string) {
	if r.StopModel != nil {
		_ = r.StopModel(context.WithoutCancel(ctx), instanceID)
	}
}

// stopOthers unloads every model but keep, for the memory they hold.
func (r *Runner) stopOthers(ctx context.Context, keep string) {
	if r.ListRunning == nil || r.StopModel == nil {
		return
	}
	running, err := r.ListRunning(ctx)
	if err != nil {
		return
	}
	for _, m := range running {
		if keep == "" || m.ModelID != keep {
			_ = r.StopModel(ctx, m.ID)
		}
	}
}

// shippingLines is lines of the shipping log, without the question.
func shippingLines(lines int) string {
	text := shippingLog(lines)
	return text[strings.Index(text, "Shipment 1 "):strings.LastIndex(text, "\nIn two sentences")]
}
