package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ErrNoShare is a share link that doesn't exist, was switched off, or whose
// time is up.
var ErrNoShare = contracts.NewError("NOT_FOUND", map[string]any{"detail": "shared chat not found"}, errors.New("shared chat not found"))

const shareTime = "2006-01-02 15:04:05"

// shareLive leaves out the links whose time is up (#1824).
const shareLive = `(s.expires_at IS NULL OR s.expires_at > datetime('now'))`

// Share makes the person's chat a read-only page (#1585), or returns the
// link it already has. With days, the link stops that many days from now,
// also one the chat already has, or lasts until it's switched off at 0; nil
// leaves a link's end as it is. A link whose time is up isn't used again:
// the chat gets a new one.
func (r *ConversationRepo) Share(ctx context.Context, conversationID string, days *int) (contracts.ChatShare, error) {
	if _, err := r.Get(ctx, conversationID); err != nil {
		return contracts.ChatShare{}, err
	}
	var expires any
	if days != nil && *days > 0 {
		expires = time.Now().UTC().AddDate(0, 0, *days).Format(shareTime)
	}
	person := auth.PersonID(ctx)
	if s, err := r.ShareOf(ctx, conversationID); err != nil {
		return contracts.ChatShare{}, err
	} else if s.Token != "" {
		if days == nil {
			return s, nil
		}
		if _, err := r.db.ExecContext(ctx, `UPDATE chat_shares SET expires_at = ? WHERE conversation_id = ? AND person_id = ?`, expires, conversationID, person); err != nil {
			return contracts.ChatShare{}, err
		}
		return r.ShareOf(ctx, conversationID)
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM chat_shares AS s WHERE s.conversation_id = ? AND NOT `+shareLive, conversationID); err != nil {
		return contracts.ChatShare{}, err
	}
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return contracts.ChatShare{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	if _, err := r.db.ExecContext(ctx, `INSERT INTO chat_shares (token, conversation_id, person_id, expires_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (conversation_id) DO NOTHING`, token, conversationID, person, expires); err != nil {
		return contracts.ChatShare{}, err
	}
	return r.ShareOf(ctx, conversationID)
}

// ShareOf is the person's chat's share link; an empty one when it has none.
func (r *ConversationRepo) ShareOf(ctx context.Context, conversationID string) (contracts.ChatShare, error) {
	var token, at string
	var expires sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT s.token, s.created_at, s.expires_at FROM chat_shares s WHERE s.conversation_id = ? AND s.person_id = ? AND `+shareLive,
		conversationID, auth.PersonID(ctx)).Scan(&token, &at, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return contracts.ChatShare{}, nil
	}
	if err != nil {
		return contracts.ChatShare{}, err
	}
	return chatShare(token, at, expires.String), nil
}

func chatShare(token, created, expires string) contracts.ChatShare {
	s := contracts.ChatShare{Token: token, Path: "/s/" + token}
	s.CreatedAt, _ = time.Parse(shareTime, created)
	s.ExpiresAt, _ = time.Parse(shareTime, expires)
	return s
}

// Shares are the person's chats that are shared now, newest first (#1824).
func (r *ConversationRepo) Shares(ctx context.Context) ([]contracts.SharedChatLink, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id, c.title, s.token, s.created_at, s.expires_at FROM chat_shares s
		JOIN conversations c ON c.id = s.conversation_id AND c.person_id = s.person_id
		WHERE s.person_id = ? AND `+shareLive+` ORDER BY s.created_at DESC, s.rowid DESC`, auth.PersonID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contracts.SharedChatLink{}
	for rows.Next() {
		var link contracts.SharedChatLink
		var token, at string
		var expires sql.NullString
		if err := rows.Scan(&link.ConversationID, &link.Title, &token, &at, &expires); err != nil {
			return nil, err
		}
		link.ChatShare = chatShare(token, at, expires.String)
		out = append(out, link)
	}
	return out, rows.Err()
}

// Unshare switches the person's chat's link off.
func (r *ConversationRepo) Unshare(ctx context.Context, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM chat_shares WHERE conversation_id = ? AND person_id = ?`, conversationID, auth.PersonID(ctx))
	return err
}

// SharedBy is whose chat a share link opens: the chat and its person.
func (r *ConversationRepo) SharedBy(ctx context.Context, token string) (conversationID, personID string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT s.conversation_id, s.person_id FROM chat_shares s
		JOIN conversations c ON c.id = s.conversation_id AND c.person_id = s.person_id WHERE s.token = ? AND `+shareLive, token).Scan(&conversationID, &personID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoShare
	}
	return conversationID, personID, err
}
