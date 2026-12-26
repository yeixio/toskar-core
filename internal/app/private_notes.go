package app

import (
	"context"
	"errors"
	"strings"

	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/private"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// maxPrivateShown is how many private items one answer shows.
const maxPrivateShown = 10

// handlePrivateCommand does what a message asks of the person's private
// notes, such as "add milk to my private packing list" (#453). No model
// reads the message or the notes, and the chat keeps neither: only that
// there was a request, and which items to show while they're unlocked. It
// returns false for any other message.
func (a *App) handlePrivateCommand(ctx context.Context, conversationID, message string, attached bool) (<-chan pluginapi.ChatChunk, bool) {
	if a.Private == nil || attached || !lists.MentionsPrivate(message) {
		return nil, false
	}
	items, err := a.Private.List(ctx, "")
	if errors.Is(err, private.ErrNoOne) {
		return nil, false
	}
	titles := make([]string, 0, len(items))
	for _, it := range items {
		titles = append(titles, it.Title)
	}
	cmd := lists.ParsePrivate(message, titles)
	if cmd.Kind == lists.CommandNone {
		return nil, false
	}
	key, ref := "", contracts.PrivateRef{}
	if err == nil {
		key, ref, err = a.doPrivateCommand(ctx, cmd, items)
	}
	reply := ""
	var coded *contracts.CodedError
	switch {
	case errors.Is(err, private.ErrLocked):
		reply = locale.T(cmd.Language, "private:replies.locked", nil)
	case errors.As(err, &coded):
		reply = locale.T(cmd.Language, "errors:"+coded.Code, coded.Params)
	case err != nil:
		reply = locale.T(cmd.Language, "private:replies.failed", nil)
	default:
		if (key == "show" || key == "all" || key == "delete" || key == "table") && !showsPrivate(ctx) {
			key = "elsewhere"
		}
		reply = locale.T(cmd.Language, "private:replies."+key, nil)
	}
	a.untitle(ctx, conversationID, message, cmd.Language)
	return a.replyWithMeta(ctx, conversationID, locale.T(cmd.Language, "private:replies.asked", nil), &contracts.MessageMeta{Private: &contracts.PrivateRef{}},
		reply, &contracts.MessageMeta{Private: &ref}), true
}

// showsPrivate says the app asking has a card for private notes. The browser
// does; the phone app says so, since older ones don't, and the car, watch,
// and TV have none.
func showsPrivate(ctx context.Context) bool {
	switch runlog.OriginFrom(ctx).Client {
	case "", "web", "desktop":
		return true
	}
	return turnopts.PrivateCardsFrom(ctx)
}

// doPrivateCommand is the reply's key, and the items to show with it.
func (a *App) doPrivateCommand(ctx context.Context, cmd lists.Command, items []contracts.PrivateItem) (string, contracts.PrivateRef, error) {
	none := contracts.PrivateRef{}
	entries := func(texts []string) []contracts.PrivateEntry {
		out := make([]contracts.PrivateEntry, 0, len(texts))
		for _, t := range texts {
			out = append(out, contracts.PrivateEntry{Text: t})
		}
		return out
	}
	switch cmd.Kind {
	case lists.CommandNote, lists.CommandCreate:
		in, key := contracts.PrivateItemInput{Kind: contracts.PrivateNote, Text: cmd.Name}, "noteKept"
		if cmd.Kind == lists.CommandCreate {
			in, key = contracts.PrivateItemInput{Kind: contracts.PrivateChecklist, Title: cmd.Name, Entries: entries(cmd.Items)}, "created"
		}
		it, err := a.Private.Create(ctx, in)
		if err != nil {
			return "", none, err
		}
		return key, contracts.PrivateRef{IDs: []string{it.ID}}, nil
	case lists.CommandAll:
		if len(items) == 0 {
			return "none", none, nil
		}
		ref := contracts.PrivateRef{}
		for i := 0; i < len(items) && i < maxPrivateShown; i++ {
			ref.IDs = append(ref.IDs, items[i].ID)
		}
		return "all", ref, nil
	case lists.CommandMissing:
		return "missing", none, nil
	}
	at := -1
	for i, it := range items {
		if it.Title == cmd.List || (cmd.List == lists.ShoppingKey && lists.ShoppingTitle(it.Title)) {
			at = i
			break
		}
	}
	if at < 0 {
		return "missing", none, nil
	}
	it := items[at]
	ref := contracts.PrivateRef{IDs: []string{it.ID}}
	in := contracts.PrivateItemInput{Kind: it.Kind, Title: it.Title, Text: it.Text, Entries: it.Entries, Pinned: it.Pinned}
	key := ""
	switch cmd.Kind {
	case lists.CommandUnclear:
		return "unclear", none, nil
	case lists.CommandShow:
		return "show", ref, nil
	case lists.CommandDelete:
		// Only the person's own press deletes it.
		ref.Delete = true
		return "delete", ref, nil
	}
	if it.Kind == contracts.PrivateTable {
		// Which cell the words belong in isn't clear.
		return "table", ref, nil
	}
	switch cmd.Kind {
	case lists.CommandAdd:
		key = "added"
		if it.Kind == contracts.PrivateNote {
			in.Text = strings.TrimSpace(in.Text + "\n\n" + strings.Join(cmd.Items, "\n"))
		} else {
			in.Entries = append(in.Entries, entries(cmd.Items)...)
		}
	case lists.CommandClear:
		key = "cleared"
		for i := range in.Entries {
			in.Entries[i].Done = true
		}
	default:
		key = "done"
		for _, text := range cmd.Items {
			var open []int
			var texts []string
			for i, e := range in.Entries {
				if !e.Done {
					open, texts = append(open, i), append(texts, e.Text)
				}
			}
			found := lists.Match(texts, text)
			if found < 0 {
				// Nothing is changed when part of it isn't clear.
				return "notFound", ref, nil
			}
			in.Entries[open[found]].Done = true
		}
	}
	if _, err := a.Private.Update(ctx, it.ID, in); err != nil {
		return "", none, err
	}
	return key, ref, nil
}

// untitle renames a chat that an app named after its first message, when
// that message was about private notes.
func (a *App) untitle(ctx context.Context, conversationID, message, language string) {
	if conversationID == "" {
		return
	}
	c, err := a.Conversations.Get(ctx, conversationID)
	if err != nil {
		return
	}
	start := strings.TrimSpace(strings.TrimRight(c.Title, "…."))
	if start == "" || !strings.HasPrefix(strings.TrimSpace(message), start) {
		return
	}
	title := locale.T(language, "private:title", nil)
	_, _ = a.Conversations.Update(ctx, conversationID, repositories.ConversationPatch{Title: &title})
}
