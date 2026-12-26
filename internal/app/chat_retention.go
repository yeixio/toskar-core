package app

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const (
	// settingChatKeep is how many days a chat is kept after its last use
	// (#232); 0 keeps chats until someone deletes them.
	settingChatKeep = "chat_keep_days"
	// chatKeepFromKey is when deleting begins.
	chatKeepFromKey = "chat_keep_from"
	// chatKeepNotice is how long after the setting deletes more than it did
	// that begins, so a wrong choice can be taken back.
	chatKeepNotice = 24 * time.Hour
)

// chatRetention is how long chats are kept, and when deleting begins or
// began; from is nil while they're kept.
func (a *App) chatRetention(ctx context.Context) (days int, from *time.Time) {
	days, _ = a.Settings.GetInt(ctx, settingChatKeep, 0)
	if days <= 0 {
		return 0, nil
	}
	raw, _, _ := a.Settings.Get(ctx, chatKeepFromKey)
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		// Without a time nothing is deleted.
		return days, nil
	}
	return days, &at
}

func (a *App) setChatKeepDays(ctx context.Context, v any) error {
	n, ok := v.(float64)
	if !ok || n != math.Trunc(n) || (n != 0 && (n < 7 || n > 3650)) {
		return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingChatKeep, "value": v}, "chat_keep_days is 7 to 3650, or 0 to keep chats")
	}
	days := int(n)
	before, _ := a.chatRetention(ctx)
	if days == before {
		return nil
	}
	// The time first: with the days alone, chats could go too early.
	if days > 0 && (before == 0 || days < before) {
		if err := a.Settings.Set(ctx, chatKeepFromKey, time.Now().UTC().Add(chatKeepNotice).Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return a.Settings.SetInt(ctx, settingChatKeep, days)
}

// sweepOldChats deletes everyone's chats, with their files and share links,
// that weren't used for as long as chats are kept. A portal's chats have a
// time of their own (portals.Store.Prune).
func (a *App) sweepOldChats(ctx context.Context, now time.Time) error {
	days, from := a.chatRetention(ctx)
	if from == nil || now.Before(*from) {
		return nil
	}
	stale, err := a.Conversations.UnusedSince(ctx, now.AddDate(0, 0, -days))
	if err != nil {
		return err
	}
	total := 0
	for person, ids := range stale {
		out, err := a.deleteConversations(auth.AsPerson(ctx, auth.Person{ID: person}), ids)
		if err != nil {
			return err
		}
		total += len(out.Deleted)
	}
	if total > 0 && a.Recording() {
		a.AddAccess(ctx, access.Entry{Person: "Toskar", Via: auth.ViaSystem, Action: access.ChatDeleted, Target: fmt.Sprintf("%d, chat_keep_days %d", total, days)})
	}
	return nil
}

// chatRetentionLoop sweeps old chats once an hour until ctx ends.
func (a *App) chatRetentionLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := a.sweepOldChats(ctx, time.Now()); err != nil && ctx.Err() == nil {
			a.Logger.WarnContext(ctx, "chat retention", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
