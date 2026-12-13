package repositories

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
)

// ImportedMessage is one turn of an imported chat.
type ImportedMessage struct {
	Role, Content string
	CreatedAt     time.Time
}

// ImportChat saves a chat from another assistant's export (#1359) for the
// request's person, with its own dates, marked with where it came from, in
// projectID ("" for none). It's one transaction: a chat is saved whole or
// not at all.
func (r *ConversationRepo) ImportChat(ctx context.Context, source, title, projectID string, created, updated time.Time, messages []ImportedMessage) (string, error) {
	if created.IsZero() {
		created = time.Now().UTC()
	}
	if updated.Before(created) {
		updated = created
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	id := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO conversations (id, title, created_at, updated_at, person_id, project_id, imported_from)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, title, created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano), auth.PersonID(ctx), projectID, source); err != nil {
		return "", err
	}
	parent := ""
	at := created
	for _, m := range messages {
		// A turn without a time, or out of order, follows the one before.
		if m.CreatedAt.After(at) {
			at = m.CreatedAt
		} else {
			at = at.Add(time.Millisecond)
		}
		mid := uuid.NewString()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO messages (id, conversation_id, role, content, created_at, parent_id)
			VALUES (?, ?, ?, ?, ?, ?)`,
			mid, id, m.Role, m.Content, at.UTC().Format(time.RFC3339Nano), parent); err != nil {
			return "", err
		}
		parent = mid
	}
	return id, tx.Commit()
}

// DeleteImported removes the request's person's chats imported from source,
// or from anywhere when source is "", and says how many.
func (r *ConversationRepo) DeleteImported(ctx context.Context, source string) (int, error) {
	var res sql.Result
	var err error
	if source == "" {
		res, err = r.db.ExecContext(ctx, `DELETE FROM conversations WHERE person_id = ? AND imported_from != ''`, auth.PersonID(ctx))
	} else {
		res, err = r.db.ExecContext(ctx, `DELETE FROM conversations WHERE person_id = ? AND imported_from = ?`, auth.PersonID(ctx), source)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ImportedCount is how many of the request's person's chats were imported.
func (r *ConversationRepo) ImportedCount(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE person_id = ? AND imported_from != ''`, auth.PersonID(ctx)).Scan(&n)
	return n, err
}

// ImportedChat is one imported chat's id and title.
type ImportedChat struct{ ID, Title string }

// ImportedChats are the request's person's imported chats, newest first.
func (r *ConversationRepo) ImportedChats(ctx context.Context, limit int) ([]ImportedChat, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, COALESCE(title, '') FROM conversations WHERE person_id = ? AND imported_from != '' ORDER BY updated_at DESC LIMIT ?`,
		auth.PersonID(ctx), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImportedChat
	for rows.Next() {
		var c ImportedChat
		if err := rows.Scan(&c.ID, &c.Title); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
