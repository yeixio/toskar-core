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

// ErrNoShare is a share link that doesn't exist, or was switched off.
var ErrNoShare = contracts.NewError("NOT_FOUND", map[string]any{"detail": "shared chat not found"}, errors.New("shared chat not found"))

// Share makes the person's chat a read-only page (#1585), or returns the
// link it already has.
func (r *ConversationRepo) Share(ctx context.Context, conversationID string) (contracts.ChatShare, error) {
	if _, err := r.Get(ctx, conversationID); err != nil {
		return contracts.ChatShare{}, err
	}
	if s, err := r.ShareOf(ctx, conversationID); err == nil && s.Token != "" {
		return s, nil
	}
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return contracts.ChatShare{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	if _, err := r.db.ExecContext(ctx, `INSERT INTO chat_shares (token, conversation_id, person_id) VALUES (?, ?, ?)
		ON CONFLICT (conversation_id) DO NOTHING`, token, conversationID, auth.PersonID(ctx)); err != nil {
		return contracts.ChatShare{}, err
	}
	return r.ShareOf(ctx, conversationID)
}

// ShareOf is the person's chat's share link; an empty one when it has none.
func (r *ConversationRepo) ShareOf(ctx context.Context, conversationID string) (contracts.ChatShare, error) {
	var s contracts.ChatShare
	var at string
	err := r.db.QueryRowContext(ctx, `SELECT token, created_at FROM chat_shares WHERE conversation_id = ? AND person_id = ?`,
		conversationID, auth.PersonID(ctx)).Scan(&s.Token, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return contracts.ChatShare{}, nil
	}
	if err != nil {
		return contracts.ChatShare{}, err
	}
	s.Path = "/s/" + s.Token
	s.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", at)
	return s, nil
}

// Unshare switches the person's chat's link off.
func (r *ConversationRepo) Unshare(ctx context.Context, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM chat_shares WHERE conversation_id = ? AND person_id = ?`, conversationID, auth.PersonID(ctx))
	return err
}

// SharedBy is whose chat a share link opens: the chat and its person.
func (r *ConversationRepo) SharedBy(ctx context.Context, token string) (conversationID, personID string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT s.conversation_id, s.person_id FROM chat_shares s
		JOIN conversations c ON c.id = s.conversation_id AND c.person_id = s.person_id WHERE s.token = ?`, token).Scan(&conversationID, &personID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoShare
	}
	return conversationID, personID, err
}
