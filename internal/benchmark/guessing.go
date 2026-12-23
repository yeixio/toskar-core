package benchmark

import (
	"context"
	"fmt"
	"slices"

	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Guessing ahead (speculative decoding, #835) helps most where an answer
// repeats what's in the chat, and little where it's new. This test writes
// the same answers with it on and off (#1337).

const (
	// guessingAnswer is how long an answer may be: a whole corrected letter,
	// as the guesses only start once a stretch of it was copied.
	guessingAnswer = 384
	guessingWindow = 2048
	// maxGuessingRuns is how many texts each task has. A text isn't used
	// twice with one start: the model would guess its own earlier answer.
	maxGuessingRuns = 3
)

// guessingTask is one kind of writing, with a prompt for each run.
type guessingTask struct {
	id      string
	prompts [maxGuessingRuns]string
}

func guessingRuns(runs int) int { return min(runs, maxGuessingRuns) }

// guessingSteps is, for on and for off, a warm-up and every run of each task.
func guessingSteps(on bool, runs int) int {
	if !on {
		return 0
	}
	return 2 * guessingWaySteps(runs)
}

func guessingWaySteps(runs int) int { return 1 + len(guessingTasks)*guessingRuns(runs) }

// guessingModel measures a model with guessing ahead on, then off. A chat of
// the person's goes first, and the way it interrupted is measured again.
func (r *Runner) guessingModel(ctx context.Context, job *contracts.BenchmarkJob, modelID, path string, turn *Turn) error {
	perWay := guessingWaySteps(job.Request.Runs)
	window := guessingWindow
	if r.ModelWindow != nil {
		if own := r.ModelWindow(ctx, modelID); own > 0 && own < window {
			r.addGuess(job.ID, contracts.BenchmarkGuess{ModelID: modelID, Guessing: true, Reason: contracts.BenchmarkPointWindow})
			r.step(job.ID, 2*perWay)
			return nil
		}
	}
	for _, guess := range []bool{true, false} {
		for {
			if err := r.again(ctx, job, modelID, turn); err != nil {
				return err
			}
			r.say(job.ID, modelID, "loading", "Loading "+modelID)
			r.stopOthers(ctx, "")
			running, err := r.StartGuessing(ctx, modelID, path, window, guess)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if turn.overtaken() {
					continue
				}
				r.addGuess(job.ID, contracts.BenchmarkGuess{ModelID: modelID, Guessing: guess, Reason: contracts.BenchmarkPointLoad, Error: err.Error()})
				r.step(job.ID, perWay)
				break
			}
			if guess && running.Guesses == "" {
				r.stop(ctx, running.ID)
				r.addGuess(job.ID, contracts.BenchmarkGuess{ModelID: modelID, Guessing: true, Reason: contracts.BenchmarkPointNoGuessing})
				r.step(job.ID, 2*perWay)
				return nil
			}
			steps, err := r.guessing(ctx, job, modelID, running, turn)
			if err == nil && turn.overtaken() && steps < perWay {
				// The chat may be using the model, so it isn't stopped here.
				r.step(job.ID, -steps)
				r.patch(job.ID, func(j *contracts.BenchmarkJob) {
					j.Guesses = slices.DeleteFunc(j.Guesses, func(g contracts.BenchmarkGuess) bool {
						return g.ModelID == modelID && g.Guessing == guess
					})
				})
				continue
			}
			r.stop(ctx, running.ID)
			if err != nil {
				return err
			}
			break
		}
	}
	return nil
}

// guessing runs every task on a model that is running, and returns how many
// steps it counted. It ends early, without an error, when a chat overtakes it.
func (r *Runner) guessing(ctx context.Context, job *contracts.BenchmarkJob, modelID string, running pluginapi.RunningModel, turn *Turn) (int, error) {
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
	step := func() {
		r.step(job.ID, 1)
		steps++
	}
	fingerprint := r.fingerprint(ctx, job.ID, modelID, running)
	how := "guessing ahead off"
	if running.Guesses != "" {
		how = "guessing ahead on"
	}
	r.say(job.ID, modelID, "warmup", fmt.Sprintf("Warm-up %s / %s", modelID, how))
	_ = r.request(reqCtx, running.Endpoint, sessionLines)
	if err := ctx.Err(); err != nil {
		return steps, err
	}
	if turn.overtaken() {
		return steps, nil
	}
	step()

	runs := guessingRuns(job.Request.Runs)
	for _, task := range guessingTasks {
		var answers []answer
		for i, prompt := range task.prompts[:runs] {
			r.say(job.ID, modelID, "measuring", fmt.Sprintf("Measuring %s / %s, %s (run %d/%d)", modelID, task.id, how, i+1, runs))
			// Its likeliest words, without thinking, so that both ways write
			// the same answer.
			a := r.send(reqCtx, pluginapi.ChatRequest{
				ModelEndpoint: running.Endpoint,
				Messages:      []pluginapi.ChatMessage{{Role: "user", Content: prompt}},
				MaxTokens:     guessingAnswer,
				Temperature:   pluginapi.GreedyTemperature,
				NoThinking:    true,
			})
			if err := ctx.Err(); err != nil {
				return steps, err
			}
			if turn.overtaken() {
				return steps, nil
			}
			answers = append(answers, a)
			step()
		}
		g := guessOf(answers)
		g.ModelID, g.Fingerprint, g.Task = modelID, fingerprint, task.id
		g.Guessing, g.With = running.Guesses != "", running.Guesses
		r.addGuess(job.ID, g)
	}
	return steps, nil
}

// guessOf works out one task's speed from its answers.
func guessOf(answers []answer) contracts.BenchmarkGuess {
	var g contracts.BenchmarkGuess
	var speeds []float64
	for _, a := range answers {
		if a.err != nil {
			return contracts.BenchmarkGuess{Reason: contracts.BenchmarkPointFailed, Error: a.err.Error()}
		}
		speed := a.speed()
		if m := a.metrics; m != nil {
			g.DraftTokens += m.DraftTokens
			g.DraftAccepted += m.DraftAccepted
			// The runtime's own count is exact, where several guessed tokens
			// arrive as one piece.
			if m.EvalTokPerSec > 0 {
				speed = m.EvalTokPerSec
			}
		}
		if speed > 0 && a.tokens >= 16 {
			speeds = append(speeds, speed)
		}
	}
	if len(speeds) == 0 {
		g.Reason = contracts.BenchmarkPointShort
		return g
	}
	g.TokPerSec = median(speeds)
	return g
}

func (r *Runner) addGuess(jobID string, g contracts.BenchmarkGuess) {
	r.patch(jobID, func(j *contracts.BenchmarkJob) { j.Guesses = append(j.Guesses, g) })
}

const (
	correctLetter = "Correct the spelling mistakes in this letter. Write the whole letter again, and change nothing else.\n\n"
	changeCode    = " Write the whole code again, and change nothing else.\n\n"
)

// guessingTasks are what each way writes. Every prompt of a task has a text
// of its own.
var guessingTasks = []guessingTask{
	{id: contracts.BenchmarkGuessNew, prompts: [maxGuessingRuns]string{
		"Write a story of about 250 words about a lighthouse keeper who finds a bottle with a map in it.",
		"Explain in about 250 words how bread rises, for someone who has never baked.",
		"Write a speech of about 250 words for a friend who is retiring after thirty years as a nurse.",
	}},
	{id: contracts.BenchmarkGuessEdit, prompts: [maxGuessingRuns]string{
		correctLetter + `Dear Ms. Alvarez,

Thank you for visiting our workshop last Thursday. We were very pleased to show you the new benches, and we hope the smell of varnish did not follow you home. As we discused, the first twelve tables will be ready on the ninth of March, and the remaining eight will follow two weeks later.

You asked whether the tops could be made from reclaimed oak. They can, although each board has to be checked for old nails, which adds about three days to the work. The price stays the same, because we have enough oak in our store from the barn we took down in autum.

Please let us know by Friday which finish you prefer. The matte oil hides scratches better, while the satin laquer is easier to wipe clean after a busy lunch.

With kind regards,
Tomasz Bielak`,
		correctLetter + `Dear neighbours,

On Saturday the fourteenth we will repair the roof of the bicycle shed behind the house. Work begins at nine in the morning and should be finished by four in the afternoon, unless the rain returns. Until then nobody will be able to reach the shed, so please move your bicycle to the front garden by Friday evning.

The new roof has two clear panels, so it will finally be possible to find a key in there without a torch. We have also ordered six more hooks for the wall, and a small pump that everybody may borrow.

If you have old tyres or broken locks that you no longer want, leave them beside the gate with a note. The builders have kindly agreed to take them to the recyling yard with the old roof.

Thank you for your pateince,
The house committee`,
		correctLetter + `Dear Professor Lindqvist,

I am writing to ask whether I may hand in my field report one week later than planned. The boat that takes us to the northern islands could not sail between Monday and Thursday because of the wind, and so I counted the seabirds on only three of the seven beaches in my plan.

The weather service expects calm days from next Tusday. The skipper has promised me the first free place, and I could finish the remaining four beaches in two days if I start at sunrise. The analysis itself is already prepared, and I have tested it with the numbers from last year.

If a delay is not possible, I will hand in the report with the three beaches and explain clearly what is missing. I would be greatful for a short answer before the weekend.

Yours sincerely,
Maren Holt`,
	}},
	{id: contracts.BenchmarkGuessCode, prompts: [maxGuessingRuns]string{
		"Rename the function `total` to `basket_total`." + changeCode + "```python" + `
class Basket:
    def __init__(self, currency="EUR"):
        self.currency = currency
        self.lines = []

    def add(self, name, price, count=1):
        if count < 1:
            raise ValueError("count must be at least 1")
        for line in self.lines:
            if line["name"] == name and line["price"] == price:
                line["count"] += count
                return line
        line = {"name": name, "price": price, "count": count}
        self.lines.append(line)
        return line

    def remove(self, name):
        self.lines = [line for line in self.lines if line["name"] != name]

    def total(self, discount=0):
        amount = sum(line["price"] * line["count"] for line in self.lines)
        return round(amount * (1 - discount), 2)
` + "```",
		"Make `retries` default to 5 instead of 3." + changeCode + "```javascript" + `
export async function fetchForecast(city, { retries = 3, timeout = 4000 } = {}) {
  const url = new URL('/v2/forecast', process.env.WEATHER_HOST)
  url.searchParams.set('city', city)
  url.searchParams.set('units', 'metric')
  for (let attempt = 0; attempt <= retries; attempt++) {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), timeout)
    try {
      const response = await fetch(url, { signal: controller.signal })
      if (response.status === 404) return null
      if (!response.ok) throw new Error('forecast failed: ' + response.status)
      const { days } = await response.json()
      return days.map((day) => ({
        date: new Date(day.date),
        high: day.temperature.max,
        low: day.temperature.min,
        rain: day.precipitation?.amount ?? 0,
      }))
    } catch (error) {
      if (attempt === retries) throw error
      await new Promise((resolve) => setTimeout(resolve, 250 * 2 ** attempt))
    } finally {
      clearTimeout(timer)
    }
  }
}
` + "```",
		"Order the result by `last_visit`, newest first, instead of by `visits`." + changeCode + "```sql" + `
WITH recent AS (
    SELECT patient_id,
           COUNT(*)        AS visits,
           MAX(visited_on) AS last_visit,
           SUM(minutes)    AS minutes_total
    FROM appointments
    WHERE visited_on >= DATE '2026-01-01'
      AND status = 'attended'
    GROUP BY patient_id
), unpaid AS (
    SELECT patient_id,
           SUM(amount - paid) AS open_amount
    FROM invoices
    WHERE amount > paid
    GROUP BY patient_id
)
SELECT p.id,
       p.family_name,
       p.given_name,
       r.visits,
       r.last_visit,
       r.minutes_total,
       COALESCE(u.open_amount, 0) AS open_amount
FROM patients AS p
JOIN recent AS r ON r.patient_id = p.id
LEFT JOIN unpaid AS u ON u.patient_id = p.id
WHERE p.archived = FALSE
ORDER BY r.visits DESC
LIMIT 100;
` + "```",
	}},
}
