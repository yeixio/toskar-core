package app

import (
	"context"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/muninn"
)

// Memory that learns from conversations (#1371). After a reply, once the
// computer is idle (#1589), the model that answered reads the person's last few messages and proposes small
// changes to their memory; muninn checks each before keeping it.

// settingMemoryLearn is "Learn from conversations", per person, on unless
// they turn it off.
const settingMemoryLearn = "memory_learn"

// settingMemoryLearnDefault is the Admin's default for people who haven't
// chosen (#1589): on unless turned off.
const settingMemoryLearnDefault = "memory_learn_default"

// learnMessages is how many of the person's latest messages one run reads.
const learnMessages = 4

func learnKey(ctx context.Context) string {
	return settingMemoryLearn + ":" + auth.PersonID(ctx)
}

// LearningOn reports whether the request's person has learning on.
func (a *App) LearningOn(ctx context.Context) bool {
	if a.Settings == nil {
		return false
	}
	def, _ := a.Settings.GetBool(ctx, settingMemoryLearnDefault, true)
	on, _ := a.Settings.GetBool(ctx, learnKey(ctx), def)
	return on
}

// SetLearning turns learning on or off for the request's person.
func (a *App) SetLearning(ctx context.Context, on bool) error {
	return a.Settings.SetBool(ctx, learnKey(ctx), on)
}

// learnIdleFor is how long no chat must be answering before a learning
// pass runs, and learnGiveUp how long a pass waits for that (#1589).
var (
	learnIdleFor = 15 * time.Second
	learnGiveUp  = 30 * time.Minute
	learnPoll    = 5 * time.Second
)

// learnJob is one conversation waiting for a learning pass.
type learnJob struct {
	turn               context.Context
	modelID, projectID string
	queued             time.Time
}

// learnQueue holds the conversations that wait for the computer to be idle,
// one pass each however many replies came in meanwhile.
type learnQueue struct {
	mu      sync.Mutex
	jobs    map[string]learnJob
	order   []string
	running bool
}

// learnLater queues a learning pass for after a reply, with the model that
// just answered. It runs once no chat is answering (#1589), so it never
// slows a reply or competes with one for the GPU.
func (a *App) learnLater(turn context.Context, conversationID, modelID, projectID, message string) {
	if a.Muninn == nil || a.stubInference || !usableForCompact(modelID) || !muninn.MayTeach(message) {
		return
	}
	if !mayReadOwnData(turn) || !a.memoryOn(turn, conversationID) || !a.LearningOn(turn) {
		return
	}
	q := &a.learning
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.jobs == nil {
		q.jobs = map[string]learnJob{}
	}
	if _, waiting := q.jobs[conversationID]; !waiting {
		q.order = append(q.order, conversationID)
	}
	q.jobs[conversationID] = learnJob{turn: context.WithoutCancel(turn), modelID: modelID, projectID: projectID, queued: time.Now()}
	if !q.running {
		q.running = true
		go a.learnWhenIdle()
	}
}

// next is the conversation that has waited longest, or false when none.
func (q *learnQueue) next() (string, learnJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		q.running = false
		return "", learnJob{}, false
	}
	id := q.order[0]
	q.order = q.order[1:]
	job := q.jobs[id]
	delete(q.jobs, id)
	return id, job, true
}

// busy reports whether any chat turn is answering.
func (a *App) busy() bool {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	for _, n := range a.workTokens {
		if n > 0 {
			return true
		}
	}
	return false
}

// learnWhenIdle runs the queued passes one at a time, each once nothing
// has been answering for learnIdleFor. A pass that waited past learnGiveUp
// is dropped: the next reply in that chat queues it again.
func (a *App) learnWhenIdle() {
	for {
		id, job, ok := a.learning.next()
		if !ok {
			return
		}
		quietSince := time.Now()
		for time.Since(quietSince) < learnIdleFor && time.Since(job.queued) < learnGiveUp {
			if a.busy() {
				quietSince = time.Now()
			}
			time.Sleep(min(learnPoll, learnIdleFor))
		}
		if time.Since(job.queued) >= learnGiveUp {
			continue
		}
		ctx, cancel := context.WithTimeout(job.turn, 3*time.Minute)
		if err := a.learn(ctx, id, job.modelID, job.projectID); err != nil {
			a.Logger.WarnContext(ctx, "learn from conversation", "conversation_id", id, "error", err)
		}
		cancel()
	}
}

func (a *App) learn(ctx context.Context, conversationID, modelID, projectID string) error {
	stored, err := a.Conversations.ListMessages(ctx, conversationID)
	if err != nil {
		return err
	}
	var said []string
	for i := len(stored) - 1; i >= 0 && len(said) < learnMessages; i-- {
		if stored[i].Role == "user" {
			said = append([]string{stored[i].Content}, said...)
		}
	}
	if len(said) == 0 {
		return nil
	}
	existing, err := a.Muninn.List(ctx)
	if err != nil {
		return err
	}
	text, err := a.generateOnce(ctx, modelID, "", a.localAdapters(ctx, modelID), muninn.LearnPrompt(existing, said))
	if err != nil {
		return err
	}
	proposals := muninn.ParseProposals(text)
	if len(proposals) == 0 {
		return nil
	}
	// Past questions from other chats, so a change that makes memory answer
	// them worse is left out. Without them the change is checked as before.
	past, err := a.Conversations.RecentQuestions(ctx, conversationID, muninn.PastQuestions)
	if err != nil {
		a.Logger.Debug("past questions for the recall check", "error", err)
		past = nil
	}
	changes, err := a.Muninn.LearnChecked(ctx, projectID, conversationID, said, past, proposals)
	if err != nil {
		return err
	}
	kept := 0
	for _, c := range changes {
		if c.Status == muninn.StatusKept {
			kept++
		} else {
			a.Logger.Debug("learned memory rejected", "conversation_id", conversationID, "action", c.Action, "reason", c.Reason)
		}
	}
	if kept > 0 {
		a.publish(ctx, events.New("memory.learned", map[string]any{"conversation_id": conversationID, "count": kept}))
	}
	return nil
}
