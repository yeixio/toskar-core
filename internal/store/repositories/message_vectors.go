package repositories

import (
	"context"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
)

// MessageText is one message waiting for a vector of its meaning (#1585).
type MessageText struct{ ID, Content string }

// UnembeddedMessages are the request's person's chat messages with no
// vector from model yet, newest first.
func (r *ConversationRepo) UnembeddedMessages(ctx context.Context, model string, limit int) ([]MessageText, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.id, m.content FROM messages m JOIN conversations c ON c.id = m.conversation_id
		LEFT JOIN message_vectors v ON v.message_id = m.id AND v.model_id = ?
		WHERE c.person_id = ? AND c.swarm_role = '' AND m.role IN ('user','assistant') AND m.content != '' AND v.message_id IS NULL
		ORDER BY m.created_at DESC LIMIT ?`, model, auth.PersonID(ctx), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageText
	for rows.Next() {
		var m MessageText
		if err := rows.Scan(&m.ID, &m.Content); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SaveMessageVector keeps a message's vector from model.
func (r *ConversationRepo) SaveMessageVector(ctx context.Context, messageID, model string, vector []byte) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO message_vectors (message_id, model_id, vector) VALUES (?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET model_id = excluded.model_id, vector = excluded.vector`, messageID, model, vector)
	return err
}

// MessageVector is a message with its vector, for a search by meaning.
type MessageVector struct {
	ConversationID, Title, MessageID, Role, Content string
	CreatedAt                                       time.Time
	Vector                                          []byte
}

// MessageVectors are the request's person's messages with a vector from
// model, newest first.
func (r *ConversationRepo) MessageVectors(ctx context.Context, model string) ([]MessageVector, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.id, COALESCE(c.title,''), m.id, m.role, m.content, m.created_at, v.vector
		FROM message_vectors v JOIN messages m ON m.id = v.message_id JOIN conversations c ON c.id = m.conversation_id
		WHERE v.model_id = ? AND c.person_id = ? AND c.swarm_role = ''
		ORDER BY m.created_at DESC`, model, auth.PersonID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageVector
	for rows.Next() {
		var m MessageVector
		var created string
		if err := rows.Scan(&m.ConversationID, &m.Title, &m.MessageID, &m.Role, &m.Content, &created, &m.Vector); err != nil {
			return nil, err
		}
		m.CreatedAt = parseTime(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// PruneMessageVectors drops the vectors of messages that are gone.
func (r *ConversationRepo) PruneMessageVectors(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM message_vectors WHERE message_id NOT IN (SELECT id FROM messages)`)
	return err
}
