package repositories

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ConversationRepo persists chat conversations.
type ConversationRepo struct {
	db *sql.DB
}

func NewConversationRepo(db *sql.DB) *ConversationRepo {
	return &ConversationRepo{db: db}
}

// ConversationPatch is a partial update for a conversation.
type ConversationPatch struct {
	Title     *string
	ProfileID *string
	ModelID   *string
	MemoryOff *bool
}

func (r *ConversationRepo) List(ctx context.Context) ([]contracts.Conversation, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(title,''), COALESCE(profile_id,''), COALESCE(model_id,''), memory_off, compact_off, project, project_id, swarm_id, swarm_role, imported_from, created_at, updated_at
		FROM conversations WHERE person_id = ? ORDER BY updated_at DESC`, auth.PersonID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contracts.Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if out == nil {
		out = []contracts.Conversation{}
	}
	return out, rows.Err()
}

func (r *ConversationRepo) Get(ctx context.Context, id string) (contracts.Conversation, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(title,''), COALESCE(profile_id,''), COALESCE(model_id,''), memory_off, compact_off, project, project_id, swarm_id, swarm_role, imported_from, created_at, updated_at
		FROM conversations WHERE id = ? AND person_id = ?`, id, auth.PersonID(ctx))
	c, err := scanConversation(row)
	if err == sql.ErrNoRows {
		// Coded, so the API answers 404 rather than 500 (#1264).
		return contracts.Conversation{}, contracts.NewError("NOT_FOUND", map[string]any{"detail": "conversation not found"}, fmt.Errorf("conversation %q not found", id))
	}
	return c, err
}

func (r *ConversationRepo) Create(ctx context.Context, title, profileID, modelID string) (contracts.Conversation, error) {
	if title == "" {
		title = "New chat"
	}
	now := time.Now().UTC()
	c := contracts.Conversation{
		ID:        uuid.NewString(),
		Title:     title,
		ProfileID: profileID,
		ModelID:   modelID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO conversations (id, title, profile_id, model_id, created_at, updated_at, person_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Title, nullIfEmpty(c.ProfileID), nullIfEmpty(c.ModelID),
		c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano), auth.PersonID(ctx))
	return c, err
}

func (r *ConversationRepo) Update(ctx context.Context, id string, patch ConversationPatch) (contracts.Conversation, error) {
	existing, err := r.Get(ctx, id)
	if err != nil {
		return contracts.Conversation{}, err
	}
	if patch.Title != nil {
		existing.Title = *patch.Title
		if existing.Title == "" {
			existing.Title = "New chat"
		}
	}
	if patch.ProfileID != nil {
		existing.ProfileID = *patch.ProfileID
	}
	if patch.ModelID != nil {
		existing.ModelID = *patch.ModelID
	}
	if patch.MemoryOff != nil {
		existing.MemoryOff = *patch.MemoryOff
	}
	memoryOff := 0
	if existing.MemoryOff {
		memoryOff = 1
	}
	existing.UpdatedAt = time.Now().UTC()
	_, err = r.db.ExecContext(ctx, `
		UPDATE conversations
		SET title = ?, profile_id = ?, model_id = ?, memory_off = ?, updated_at = ?
		WHERE id = ? AND person_id = ?`,
		existing.Title, nullIfEmpty(existing.ProfileID), nullIfEmpty(existing.ModelID), memoryOff,
		existing.UpdatedAt.Format(time.RFC3339Nano), id, auth.PersonID(ctx))
	if err != nil {
		return contracts.Conversation{}, err
	}
	return existing, nil
}

// SetProject sets the folder a conversation works in, "" for none (#1017).
func (r *ConversationRepo) SetProject(ctx context.Context, id, project string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE conversations SET project = ? WHERE id = ? AND person_id = ?`, project, id, auth.PersonID(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("conversation %q not found", id)
	}
	return nil
}

// SetProjectID puts a conversation in a project, or "" takes it out of one
// (#1136). The caller checks the project is the person's.
func (r *ConversationRepo) SetProjectID(ctx context.Context, id, projectID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE conversations SET project_id = ? WHERE id = ? AND person_id = ?`, projectID, id, auth.PersonID(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("conversation %q not found", id)
	}
	return nil
}

// SetSwarm marks a conversation as a swarm's (#1135): its coordinator's
// chat with role "", or an agent's with role agent:N.
func (r *ConversationRepo) SetSwarm(ctx context.Context, id, swarmID, role string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE conversations SET swarm_id = ?, swarm_role = ? WHERE id = ? AND person_id = ?`, swarmID, role, id, auth.PersonID(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("conversation %q not found", id)
	}
	return nil
}

// SetCompactOff keeps a conversation verbatim, or lets auto-compact
// summarize it again (#342).
func (r *ConversationRepo) SetCompactOff(ctx context.Context, id string, off bool) error {
	res, err := r.db.ExecContext(ctx, `UPDATE conversations SET compact_off = ? WHERE id = ? AND person_id = ?`, off, id, auth.PersonID(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("conversation %q not found", id)
	}
	return nil
}

func (r *ConversationRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM conversations WHERE id = ? AND person_id = ?`, id, auth.PersonID(ctx))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("conversation %q not found", id)
	}
	return nil
}

// DeleteMany removes the request's person's conversations among ids, with
// their messages, in one transaction (#452), and returns those it removed.
// An id that isn't one of theirs is left alone.
func (r *ConversationRepo) DeleteMany(ctx context.Context, ids []string) ([]string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	person := auth.PersonID(ctx)
	deleted := []string{}
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ? AND person_id = ?`, id, person)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted = append(deleted, id)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return deleted, nil
}

// UnusedSince is everyone's chats last used before cutoff, by person. A
// portal's visitors aren't in it, since each portal keeps chats its own time.
func (r *ConversationRepo) UnusedSince(ctx context.Context, cutoff time.Time) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT person_id, id FROM conversations WHERE updated_at < ?
		AND person_id NOT IN (SELECT id FROM people WHERE COALESCE(portal_id, '') <> '')`, cutoff.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var person, id string
		if err := rows.Scan(&person, &id); err != nil {
			return nil, err
		}
		out[person] = append(out[person], id)
	}
	return out, rows.Err()
}

// DeleteAll removes every conversation and message of the request's person.
func (r *ConversationRepo) DeleteAll(ctx context.Context) error {
	person := auth.PersonID(ctx)
	if _, err := r.db.ExecContext(ctx, `DELETE FROM messages WHERE conversation_id IN (SELECT id FROM conversations WHERE person_id = ?)`, person); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM message_shown WHERE conversation_id IN (SELECT id FROM conversations WHERE person_id = ?)`, person); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM conversations WHERE person_id = ?`, person)
	return err
}

type conversationScanner interface {
	Scan(dest ...any) error
}

func scanConversation(s conversationScanner) (contracts.Conversation, error) {
	var c contracts.Conversation
	var created, updated string
	var memoryOff, compactOff int
	if err := s.Scan(&c.ID, &c.Title, &c.ProfileID, &c.ModelID, &memoryOff, &compactOff, &c.Project, &c.ProjectID, &c.SwarmID, &c.SwarmRole, &c.ImportedFrom, &created, &updated); err != nil {
		return contracts.Conversation{}, err
	}
	c.MemoryOff, c.CompactOff = memoryOff != 0, compactOff != 0
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	return c, nil
}

func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Search finds the person's chats whose messages contain query, in any
// case: the newest matching message of each, newest chats first, at most
// limit (#1365). A swarm agent's own chats are left out, as history does.
func (r *ConversationRepo) Search(ctx context.Context, query string, limit int) ([]contracts.ChatMatch, error) {
	query = strings.TrimSpace(query)
	out := []contracts.ChatMatch{}
	if query == "" {
		return out, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	like := "%" + likeEscape.Replace(query) + "%"
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.id, COALESCE(c.title,''), m.id, m.role, m.content, m.created_at
		FROM messages m JOIN conversations c ON c.id = m.conversation_id
		WHERE c.person_id = ? AND c.swarm_role = '' AND m.role IN ('user','assistant')
		  AND m.content LIKE ? ESCAPE '\'
		ORDER BY m.created_at DESC LIMIT ?`, auth.PersonID(ctx), like, limit*8)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var m contracts.ChatMatch
		var content, created string
		if err := rows.Scan(&m.ConversationID, &m.Title, &m.MessageID, &m.Role, &content, &created); err != nil {
			return nil, err
		}
		if seen[m.ConversationID] || len(out) == limit {
			continue
		}
		seen[m.ConversationID] = true
		m.Snippet = snippetAround(content, query, 80)
		m.CreatedAt = parseTime(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// RecentQuestions are the person's latest messages in their other chats,
// newest first: what memory is checked against before a learned change is
// kept (#1589).
func (r *ConversationRepo) RecentQuestions(ctx context.Context, exceptConversation string, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.content FROM messages m JOIN conversations c ON c.id = m.conversation_id
		WHERE c.person_id = ? AND c.swarm_role = '' AND m.role = 'user' AND c.id <> ?
		ORDER BY m.created_at DESC LIMIT ?`, auth.PersonID(ctx), exceptConversation, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			return nil, err
		}
		if strings.TrimSpace(content) != "" {
			out = append(out, content)
		}
	}
	return out, rows.Err()
}

var likeEscape = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// snippetAround is the text around the first match of query, on one line,
// about radius characters each side.
func snippetAround(content, query string, radius int) string {
	runes := []rune(strings.Join(strings.Fields(content), " "))
	lower := []rune(strings.ToLower(string(runes)))
	q := []rune(strings.ToLower(query))
	at := 0
	if len(lower) == len(runes) {
		for i := 0; i+len(q) <= len(lower); i++ {
			if string(lower[i:i+len(q)]) == string(q) {
				at = i
				break
			}
		}
	}
	start, end := at-radius, at+len(q)+radius
	prefix, suffix := "…", "…"
	if start <= 0 {
		start, prefix = 0, ""
	}
	if end >= len(runes) {
		end, suffix = len(runes), ""
	}
	return prefix + string(runes[start:end]) + suffix
}
