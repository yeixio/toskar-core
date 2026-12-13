package app

import (
	"context"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/muninn"
)

// Memory that learns from conversations (#1371). After a reply, the model
// that answered reads the person's last few messages and proposes small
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

// learnLater runs a learning pass in the background after a reply, with
// the model that just answered. The reply is never delayed by it.
func (a *App) learnLater(turn context.Context, conversationID, modelID, projectID, message string) {
	if a.Muninn == nil || a.stubInference || !usableForCompact(modelID) || !muninn.MayTeach(message) {
		return
	}
	if !mayReadOwnData(turn) || !a.memoryOn(turn, conversationID) || !a.LearningOn(turn) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(turn), 3*time.Minute)
		defer cancel()
		if err := a.learn(ctx, conversationID, modelID, projectID); err != nil {
			a.Logger.Warn("learn from conversation", "conversation_id", conversationID, "error", err)
		}
	}()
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
	changes, err := a.Muninn.Learn(ctx, projectID, conversationID, said, proposals)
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
