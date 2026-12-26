package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/personal"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// memoryOn reports whether persistent memory feeds this conversation: the
// global setting, unless the conversation turned it off.
func (a *App) memoryOn(ctx context.Context, conversationID string) bool {
	if a.Muninn == nil {
		return false
	}
	if on, _ := a.Settings.GetBool(ctx, "memory_enabled", true); !on {
		return false
	}
	if conversationID == "" {
		return true
	}
	conv, err := a.Conversations.Get(ctx, conversationID)
	return err != nil || !conv.MemoryOff
}

// handleMemoryCommand answers "Remember that …", "Forget that …", and "What
// do you remember about me?" without a model, so they work the same with any
// model and even when none is installed. It returns false for any other
// message. In a chat in a project with its memory on, projectID is the
// project, whose memory a new one goes to (#1136).
func (a *App) handleMemoryCommand(ctx context.Context, conversationID, message, projectID string) (<-chan pluginapi.ChatChunk, bool) {
	if a.Muninn == nil {
		return nil, false
	}
	cmd := muninn.ParseCommand(message)
	if cmd.Kind == muninn.CommandNone {
		return nil, false
	}
	on := a.memoryOn(ctx, conversationID)
	if !on {
		// With the chat's Memory off, it's the person's own, as before.
		projectID = ""
	}
	var reply string
	var step *contracts.ActivityStep
	switch cmd.Kind {
	case muninn.CommandRemember:
		m, created, err := a.Muninn.AddIn(ctx, projectID, cmd.Text, "", muninn.SourceExplicit, conversationID)
		switch {
		case errors.Is(err, muninn.ErrSensitive):
			reply = "I didn't save that because it looks like a password, key, or card number. A password manager is the safer place for those."
		case errors.Is(err, personal.ErrPermission):
			reply = "I didn't save that, because a memory can't give me permission to do things. What tools may do without asking is set in Settings › Tool permissions or in a profile, so it never changes by accident. I'm happy to remember a preference, like which tools you use most."
		case err != nil:
			reply = "I couldn't save that: " + err.Error() + "."
		case !created:
			reply = fmt.Sprintf("I already remember that: “%s”.", m.Content)
		case projectID != "":
			reply = fmt.Sprintf("Got it. I'll remember it in this project: “%s”.", m.Content)
			step = &contracts.ActivityStep{Kind: "memory", Text: "Saved to the project's memory: " + m.Content}
			a.publish(ctx, events.New("memory.saved", map[string]any{"memory": m, "conversation_id": conversationID}))
		default:
			reply = fmt.Sprintf("Got it. I'll remember: “%s”.", m.Content)
			step = &contracts.ActivityStep{Kind: "memory", Text: "Saved to memory: " + m.Content}
			a.publish(ctx, events.New("memory.saved", map[string]any{"memory": m, "conversation_id": conversationID}))
		}
		if err == nil && !on {
			reply += " Memory is off for this chat, so I'll use it in your other chats."
		}
	case muninn.CommandForget:
		m, ok, err := a.Muninn.Find(ctx, cmd.Text, projectID)
		switch {
		case err != nil:
			reply = "I couldn't look through my memories: " + err.Error() + "."
		case !ok && a.everyoneRemembers(ctx, cmd.Text):
			reply = "That one is remembered for everyone. An Admin can remove it on the Memory page."
		case !ok:
			reply = "I couldn't find a memory like that. The Memory page lists everything I remember."
		default:
			if err := a.Muninn.Delete(ctx, m.ID); err != nil {
				reply = "I couldn't remove that memory: " + err.Error() + "."
			} else {
				reply = fmt.Sprintf("Done. I forgot: “%s”.", m.Content)
				step = &contracts.ActivityStep{Kind: "memory", Text: "Removed from memory: " + m.Content}
				a.publish(ctx, events.New("memory.deleted", map[string]any{"id": m.ID, "conversation_id": conversationID}))
			}
		}
	case muninn.CommandList:
		reply = a.describeMemories(ctx, on, projectID)
	}

	var meta *contracts.MessageMeta
	if step != nil {
		meta = &contracts.MessageMeta{Steps: []contracts.ActivityStep{*step}}
	}
	return a.replyDirectly(ctx, conversationID, message, reply, meta), true
}

// replyDirectly answers without a model: it saves the turn, tells every
// client, and returns the reply as a finished stream.
func (a *App) replyDirectly(ctx context.Context, conversationID, message, reply string, meta *contracts.MessageMeta) <-chan pluginapi.ChatChunk {
	return a.replyWithMeta(ctx, conversationID, message, nil, reply, meta)
}

// replyWithMeta is replyDirectly with metadata for the question too.
func (a *App) replyWithMeta(ctx context.Context, conversationID, message string, asked *contracts.MessageMeta, reply string, meta *contracts.MessageMeta) <-chan pluginapi.ChatChunk {
	if conversationID != "" {
		if save, _ := a.Settings.GetBool(ctx, "save_chat_history", true); save {
			_, _ = a.Conversations.AddMessageWithMeta(ctx, conversationID, "user", message, asked)
			_, _ = a.Conversations.AddMessageWithMeta(ctx, conversationID, "assistant", reply, meta)
		}
	}
	a.publish(ctx, events.New(events.ChatToken, map[string]any{"conversation_id": conversationID, "content": reply}))
	complete := map[string]any{"conversation_id": conversationID}
	if meta != nil {
		complete["meta"] = meta
	}
	a.publish(ctx, events.New(events.ChatComplete, complete))

	ch := make(chan pluginapi.ChatChunk, 2)
	ch <- pluginapi.ChatChunk{Content: reply}
	ch <- pluginapi.ChatChunk{Done: true}
	close(ch)
	return ch
}

// everyoneRemembers reports whether text names a memory for everyone, which
// "Forget that …" doesn't remove (#1364).
func (a *App) everyoneRemembers(ctx context.Context, text string) bool {
	if list, err := a.Muninn.ListEveryone(ctx); err != nil || len(list) == 0 {
		return false
	}
	_, ok, err := a.Muninn.Find(muninn.ForEveryone(ctx), text, "")
	return err == nil && ok
}

func (a *App) describeMemories(ctx context.Context, on bool, projectID string) string {
	all, err := a.Muninn.List(ctx)
	if err != nil {
		return "I couldn't read my memories: " + err.Error() + "."
	}
	var enabled []muninn.Memory
	for _, m := range all {
		// A project's memories are told in its own chats.
		if m.Enabled && (m.ProjectID == "" || m.ProjectID == projectID) {
			enabled = append(enabled, m)
		}
	}
	var everyones []muninn.Memory
	if list, err := a.Muninn.ListEveryone(ctx); err == nil {
		for _, m := range list {
			if m.Enabled {
				everyones = append(everyones, m)
			}
		}
	}
	if len(enabled) == 0 && len(everyones) == 0 {
		return "I don't remember anything yet. Say “Remember that …” and I'll keep it for future chats."
	}
	var b strings.Builder
	if len(enabled) > 0 {
		b.WriteString("Here's what I remember:\n\n")
	}
	for i, m := range enabled {
		if i == 15 {
			fmt.Fprintf(&b, "\n…and %d more on the Memory page.", len(enabled)-15)
			break
		}
		b.WriteString("- " + m.Content + "\n")
	}
	if len(everyones) > 0 {
		if len(enabled) > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Here's what I remember for everyone:\n\n")
		for i, m := range everyones {
			if i == 15 {
				fmt.Fprintf(&b, "\n…and %d more on the Memory page.\n", len(everyones)-15)
				break
			}
			b.WriteString("- " + m.Content + "\n")
		}
	}
	if !on {
		b.WriteString("\nMemory is off for this chat, so I'm not using these here.")
	}
	if len(everyones) > 0 {
		b.WriteString("\nYou can edit or remove your own on the Memory page. Admins can change what's for everyone.")
	} else {
		b.WriteString("\nYou can edit or remove any of these on the Memory page.")
	}
	return b.String()
}

// summarizeLater checks, after a reply, whether a long conversation needs a
// new summary, and writes one in the background with the model that just
// answered. The reply is never delayed by it.
func (a *App) summarizeLater(turn context.Context, conversationID, modelID string, windowTokens int) {
	if a.Muninn == nil || a.summarizer == nil || a.stubInference || modelID == "" || strings.HasPrefix(modelID, "sai:") {
		return
	}
	go func() {
		// As the chat's person, whose conversation and memories these are
		// (#206), past the end of the turn.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(turn), 5*time.Minute)
		defer cancel()
		// A chat kept verbatim isn't compacted (#342).
		if a.compactOff(ctx, conversationID) {
			return
		}
		stored, err := a.Conversations.ListMessages(ctx, conversationID)
		if err != nil {
			return
		}
		ran, err := a.summarizer.RunWith(ctx, a.compactJob(ctx, modelID, false), conversationID, stored, windowTokens)
		switch {
		case err != nil:
			a.Logger.WarnContext(ctx, "summarize conversation", "conversation_id", conversationID, "error", err)
		case ran:
			a.publish(ctx, events.New("chat.summarized", map[string]any{"conversation_id": conversationID}))
		}
	}()
}
