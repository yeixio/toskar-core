package app

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// handleListCommand does what a message asks of a shared list, such as "add
// milk to the shopping list" (#1364). Like the memory commands, it needs no
// model, so it works the same in chat, by voice, in the car, and on the TV.
// It returns false for any other message. Files or pictures sent with the
// message are for a model.
func (a *App) handleListCommand(ctx context.Context, conversationID, message string, attached bool) (<-chan pluginapi.ChatChunk, bool) {
	// Visitors and a portal's guests have no part in the lists.
	if a.Lists == nil || attached || !mayReadOwnData(ctx) {
		return nil, false
	}
	keys, err := a.Lists.Keys(ctx)
	if err != nil {
		return nil, false
	}
	cmd := lists.ParseCommand(message, keys)
	if cmd.Kind == lists.CommandNone || (cmd.List == lists.ShoppingKey && a.draftsShoppingList(ctx, conversationID, keys)) {
		return nil, false
	}
	return a.replyDirectly(ctx, conversationID, message, a.doListCommand(ctx, cmd), nil), true
}

func (a *App) doListCommand(ctx context.Context, cmd lists.Command) string {
	// Answered in the language it was asked in.
	say := func(key string, params map[string]any) string {
		return locale.T(cmd.Language, "lists:replies."+key, params)
	}
	failed := func(err error) string {
		var coded *contracts.CodedError
		if errors.As(err, &coded) {
			return locale.T(cmd.Language, "errors:"+coded.Code, coded.Params)
		}
		return say("failed", nil)
	}
	if cmd.Kind == lists.CommandCreate {
		l, err := a.Lists.Create(ctx, cmd.Name)
		if err != nil {
			return failed(err)
		}
		return say("created", map[string]any{"list": l.Name})
	}
	l, err := a.Lists.ByKey(ctx, cmd.List)
	if err != nil {
		return failed(err)
	}
	name := l.Name
	if l.Shopping {
		name = locale.T(cmd.Language, "lists:shopping", nil)
	}
	with := func(items []string) map[string]any {
		return map[string]any{"list": name, "items": strings.Join(items, ", ")}
	}
	var did, not []string
	switch cmd.Kind {
	case lists.CommandUnclear:
		return say("unclear", with(nil))
	case lists.CommandShow:
		for _, it := range l.Items {
			if !it.Done {
				did = append(did, "- "+it.Text)
			}
		}
		if len(did) == 0 {
			return say("empty", with(nil))
		}
		return say("show", with(nil)) + "\n\n" + strings.Join(did, "\n")
	case lists.CommandClear:
		n, err := a.Lists.CheckOffAll(ctx, l.ID)
		if err != nil {
			return failed(err)
		}
		if n == 0 {
			return say("empty", with(nil))
		}
		return say("cleared", with(nil))
	case lists.CommandAdd:
		for _, text := range cmd.Items {
			it, added, err := a.Lists.Add(ctx, l.ID, text)
			switch {
			case err != nil && len(did) > 0:
				return say("added", with(did)) + " " + failed(err)
			case err != nil:
				return failed(err)
			case added:
				did = append(did, it.Text)
			default:
				not = append(not, it.Text)
			}
		}
		return joinReplies(did, not, func(s []string) string { return say("added", with(s)) }, func(s []string) string { return say("already", with(s)) })
	default:
		for _, text := range cmd.Items {
			it, ok, err := a.Lists.CheckOff(ctx, l.ID, text)
			switch {
			case err != nil:
				return failed(err)
			case ok:
				did = append(did, it.Text)
			default:
				not = append(not, text)
			}
		}
		return joinReplies(did, not, func(s []string) string { return say("done", with(s)) }, func(s []string) string { return say("notFound", with(s)) })
	}
}

func joinReplies(did, not []string, saidDid, saidNot func([]string) string) string {
	var out []string
	if len(did) > 0 {
		out = append(out, saidDid(did))
	}
	if len(not) > 0 {
		out = append(out, saidNot(not))
	}
	return strings.Join(out, " ")
}

// listLine starts a line of a list in Markdown.
var listLine = regexp.MustCompile(`(?m)^\s*(?:[-*+•]|\d+[.)])\s+\S`)

// draftsShoppingList reports a chat in which a model wrote a shopping list,
// such as one for a recipe. There "add eggs to the shopping list" means
// that one, so the model answers.
func (a *App) draftsShoppingList(ctx context.Context, conversationID string, keys []string) bool {
	if conversationID == "" || a.Conversations == nil {
		return false
	}
	shown, err := a.Conversations.ListMessages(ctx, conversationID)
	if err != nil {
		return false
	}
	asked := ""
	for _, m := range shown {
		if m.Role == "user" {
			asked = m.Content
			continue
		}
		// Toskar's own answers read out the shared list.
		if lists.ParseCommand(asked, keys).Kind != lists.CommandNone {
			continue
		}
		if len(listLine.FindAllString(m.Content, 2)) == 2 && lists.MentionsShopping(asked+" "+m.Content) {
			return true
		}
	}
	return false
}
