package app

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Sharing a chat (#1585): a read-only page at /s/<token> that anyone on the
// home network with the link can open, until it's switched off or its time
// is up (#1824). Members
// and Visitors share only when an Admin allows it (share_chats), and each
// opening from another computer is recorded in what left this computer.

// ShareChat gives the person's chat a share link, or the one it has; days,
// when given, is how long it lasts from now, 0 until it's switched off.
func (a *App) ShareChat(ctx context.Context, conversationID string, days *int) (contracts.ChatShare, error) {
	if !a.personCapabilities(ctx).Allows(auth.CapShareChats) {
		return contracts.ChatShare{}, a.capabilityOff(ctx, auth.CapShareChats)
	}
	return a.Conversations.Share(ctx, conversationID, days)
}

// ChatShareOf is the person's chat's share link, empty when it isn't shared.
func (a *App) ChatShareOf(ctx context.Context, conversationID string) (contracts.ChatShare, error) {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return contracts.ChatShare{}, err
	}
	return a.Conversations.ShareOf(ctx, conversationID)
}

// SharedChats are the person's chats that are shared now.
func (a *App) SharedChats(ctx context.Context) ([]contracts.SharedChatLink, error) {
	return a.Conversations.Shares(ctx)
}

// StopSharingChat switches the person's chat's link off.
func (a *App) StopSharingChat(ctx context.Context, conversationID string) error {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return err
	}
	return a.Conversations.Unshare(ctx, conversationID)
}

// SharedChat is the page a share link opens: the chat's title and its
// messages as shown. r is the request opening it, recorded when it comes
// from another computer.
func (a *App) SharedChat(ctx context.Context, token string, r *http.Request) (contracts.SharedChat, error) {
	// Nobody signs in to open one, so none leaves (#232).
	if viewer := sharedChatViewer(r); viewer != "" {
		if err := outbound.Check(viewer); err != nil {
			return contracts.SharedChat{}, err
		}
	}
	conversationID, personID, err := a.Conversations.SharedBy(ctx, token)
	if err != nil {
		return contracts.SharedChat{}, err
	}
	// Read as the person who shared it; nothing else of theirs is shown.
	as := auth.WithPrincipal(ctx, auth.Principal{Person: auth.Person{ID: personID}})
	// An Admin who turned sharing off for them closed their links too.
	if !a.personCapabilities(as).Allows(auth.CapShareChats) {
		return contracts.SharedChat{}, repositories.ErrNoShare
	}
	out, err := a.readChat(as, conversationID)
	if err != nil {
		return contracts.SharedChat{}, err
	}
	if viewer := sharedChatViewer(r); viewer != "" {
		run := egress.WithRun(as, egress.Run{Source: egress.SourceChat, ConversationID: conversationID})
		a.Egress.Add(run, egress.SharedChat, viewer, "the shared chat "+out.Title)
	}
	return out, nil
}

// readChat is the chat of ctx's person as others are shown it: its title and
// what was said, without files, steps, or anything else.
func (a *App) readChat(ctx context.Context, conversationID string) (contracts.SharedChat, error) {
	conv, err := a.Conversations.Get(ctx, conversationID)
	if err != nil {
		return contracts.SharedChat{}, err
	}
	msgs, err := a.Conversations.ListMessages(ctx, conversationID)
	if err != nil {
		return contracts.SharedChat{}, err
	}
	out := contracts.SharedChat{Title: conv.Title, Messages: []contracts.SharedMessage{}}
	for _, m := range msgs {
		if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" {
			continue
		}
		out.Messages = append(out.Messages, contracts.SharedMessage{Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt})
	}
	return out, nil
}

// sharedChatViewer is the address of another computer opening a shared
// chat, or "" for this computer.
func sharedChatViewer(r *http.Request) string {
	if r == nil || auth.FromThisComputer(r) {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return ""
	}
	return host
}
