package muninn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Memory that learns from conversations (#1371). After a reply, a model
// proposes small changes (add, edit, retire) from what the person said.
// Each one is checked before it is kept: it must be backed by the person's
// own words, must not repeat or contradict what they saved themselves, and
// must pass the rules every memory passes. Kept and rejected changes are
// both logged, and a kept one can be undone.

// SourceLearned is a memory Toskar picked up from a conversation on its own.
const SourceLearned = "learned"

// Change actions and statuses.
const (
	ActionAdd    = "add"
	ActionEdit   = "edit"
	ActionRetire = "retire"

	StatusKept     = "kept"
	StatusRejected = "rejected"
	StatusUndone   = "undone"
	// StatusSuggested is a change to a memory the person saved: shown to
	// them, applied only if they accept it (#1589).
	StatusSuggested = "suggested"
	// StatusDismissed is a suggestion the person turned down.
	StatusDismissed = "dismissed"
)

// MaxProposals is the most changes one conversation turn may make.
const MaxProposals = 3

// ErrNotUndoable is an undo of a change that wasn't kept, or was undone.
var ErrNotUndoable = errors.New("only a kept change can be undone")

// Proposal is one change a model suggests.
type Proposal struct {
	Action   string `json:"action"`
	ID       string `json:"id,omitempty"`
	Content  string `json:"content,omitempty"`
	Category string `json:"category,omitempty"`
	// Because quotes the person's words the change rests on.
	Because string `json:"because"`
}

// Change is a proposal as checked: kept with the memory it made, or
// rejected with a reason.
type Change struct {
	ID             string    `json:"id"`
	MemoryID       string    `json:"memory_id,omitempty"`
	Action         string    `json:"action"`
	Before         string    `json:"before,omitempty"`
	After          string    `json:"after,omitempty"`
	Category       string    `json:"category,omitempty"`
	ProjectID      string    `json:"project_id,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Evidence       string    `json:"evidence,omitempty"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// mayTeachRe finds a message that may tell something about the person:
// first-person words in the app's languages. Others aren't read, so most
// turns cost nothing.
var mayTeachRe = regexp.MustCompile(`(?i)(\b(i|i'm|im|i've|my|mine|we|we're|our|us|me|prefer|call me|ich|mein\w*|wir|unser\w*|je|j'|mon|ma|mes|nous|notre|yo|mi|mis|nosotros|nuestr\w*|io|eu|meu|minha|nós|nosso)\b|我|私|僕|저는|제|우리)`)

// MayTeach reports whether a message may hold something worth learning.
func MayTeach(message string) bool {
	return len(strings.TrimSpace(message)) >= 12 && mayTeachRe.MatchString(message)
}

// LearnPrompt asks a model for changes from the person's recent messages,
// given the memories they already have.
func LearnPrompt(existing []Memory, said []string) []pluginapi.ChatMessage {
	var mem strings.Builder
	for _, m := range existing {
		if !m.Enabled {
			continue
		}
		fmt.Fprintf(&mem, "- id=%s source=%s: %s\n", m.ID, m.SourceType, m.Content)
	}
	if mem.Len() == 0 {
		mem.WriteString("(none)\n")
	}
	var words strings.Builder
	for _, s := range said {
		fmt.Fprintf(&words, "- %s\n", strings.TrimSpace(s))
	}
	system := `You keep a short memory of lasting facts and preferences about the user, such as their role, team, location, tools, and how they like answers.
From the user's messages below, propose at most 3 changes as a JSON array, and nothing else:
[{"action":"add","content":"...","category":"identity|preferences|projects|technical|interests|people|other","because":"the user's exact words"},
 {"action":"edit","id":"<memory id>","content":"the corrected memory","because":"..."},
 {"action":"retire","id":"<memory id>","because":"..."}]
Only use what the user said about themselves, in their own words; never what the assistant said, guesses, one-off requests, or passing moods.
Write each memory as one short sentence about the user, in the language they wrote in. Edit or retire a memory only when the user said it changed or is wrong.
Never save passwords, keys, card numbers, health, or other private details. If nothing lasting was said, answer [].`
	user := "Current memories:\n" + mem.String() + "\nThe user's recent messages:\n" + words.String()
	return []pluginapi.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}
}

// ParseProposals reads a model's answer: a JSON array, possibly inside
// other text or a code block.
func ParseProposals(text string) []Proposal {
	start, end := strings.Index(text, "["), strings.LastIndex(text, "]")
	if start < 0 || end <= start {
		return nil
	}
	var out []Proposal
	if err := json.Unmarshal([]byte(text[start:end+1]), &out); err != nil {
		return nil
	}
	if len(out) > MaxProposals {
		out = out[:MaxProposals]
	}
	return out
}

// significant are a text's words that carry its meaning.
func significant(s string) []string {
	var out []string
	for _, w := range strings.Fields(normalize(s)) {
		if stop[w] || learnStop[w] || len([]rune(w)) < 3 {
			continue
		}
		out = append(out, w)
	}
	return out
}

// learnStop are words a memory adds around the person's own: "The user
// leads the Berlin team" from "I lead the Berlin team".
var learnStop = map[string]bool{"user": true, "users": true, "user's": true, "they": true, "their": true, "them": true, "has": true,
	"have": true, "was": true, "were": true, "now": true, "who": true, "likes": true, "like": true, "prefers": true, "prefer": true,
	"wants": true, "works": true, "work": true, "uses": true, "use": true, "lives": true, "from": true, "about": true, "not": true}

// stem trims an English ending so "leads" matches "lead".
func stem(w string) string {
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

// backedBy reports whether the content's words come from what the person
// said: two in three of its meaningful words appear there. In a script without
// spaces, its characters are compared instead.
func backedBy(content, said string) bool {
	words := significant(content)
	heard := map[string]bool{}
	for _, w := range strings.Fields(normalize(said)) {
		heard[stem(w)] = true
	}
	if len(words) == 0 {
		return strings.Contains(normalize(said), normalize(content))
	}
	found := 0
	for _, w := range words {
		if heard[stem(w)] || (len([]rune(w)) > 6 && strings.Contains(normalize(said), w)) {
			found++
		}
	}
	return found*3 >= len(words)*2
}

func overlap(a, b string) float64 {
	wa, wb := map[string]bool{}, map[string]bool{}
	for _, w := range significant(a) {
		wa[stem(w)] = true
	}
	for _, w := range significant(b) {
		wb[stem(w)] = true
	}
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	both := 0
	for w := range wa {
		if wb[w] {
			both++
		}
	}
	return float64(both) / float64(len(wa)+len(wb)-both)
}

// Learn checks each proposal against the person's words and memories,
// applies the ones that pass, and logs every one. projectID is where a new
// memory goes, as in AddIn.
func (s *Store) Learn(ctx context.Context, projectID, conversationID string, said []string, proposals []Proposal) ([]Change, error) {
	return s.LearnChecked(ctx, projectID, conversationID, said, nil, proposals)
}

// LearnChecked is Learn with the recall check: past are the person's recent
// questions from other chats, and a change that makes memory answer them
// worse is rejected (#1589).
func (s *Store) LearnChecked(ctx context.Context, projectID, conversationID string, said, past []string, proposals []Proposal) ([]Change, error) {
	heard := strings.Join(said, "\n")
	var out []Change
	for i, p := range proposals {
		if i >= MaxProposals {
			break
		}
		c := s.check(ctx, projectID, heard, past, p)
		c.ID, c.ConversationID, c.ProjectID, c.CreatedAt = uuid.NewString(), conversationID, projectID, s.now().UTC()
		if c.Status == StatusKept {
			if err := s.apply(ctx, &c); err != nil {
				c.Status, c.Reason = StatusRejected, err.Error()
			}
		}
		if err := s.logChange(ctx, c); err != nil {
			return out, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Suggest checks proposals as Learn does but changes nothing: it returns
// the new memories that pass, for the person to choose from (#1578). One
// the person already has, or close to one they saved, isn't suggested.
func (s *Store) Suggest(ctx context.Context, said []string, proposals []Proposal) []Change {
	heard := strings.Join(said, "\n")
	var out []Change
	for i, p := range proposals {
		if i >= MaxProposals {
			break
		}
		if strings.ToLower(strings.TrimSpace(p.Action)) != ActionAdd {
			continue
		}
		c := s.check(ctx, "", heard, nil, p)
		if c.Status == StatusKept && c.Action == ActionAdd {
			out = append(out, c)
		}
	}
	return out
}

// check decides one proposal. It doesn't change anything.
func (s *Store) check(ctx context.Context, projectID, heard string, past []string, p Proposal) Change {
	c := Change{Action: strings.ToLower(strings.TrimSpace(p.Action)), MemoryID: p.ID, Evidence: strings.TrimSpace(p.Because), Status: StatusRejected}
	reject := func(reason string) Change { c.Reason = reason; return c }
	if c.Action != ActionAdd && c.Action != ActionEdit && c.Action != ActionRetire {
		return reject("unknown action")
	}
	if c.Evidence == "" || !backedBy(c.Evidence, heard) {
		return reject("not backed by the person's own words")
	}
	all, err := s.List(ctx)
	if err != nil {
		return reject(err.Error())
	}
	if c.Action != ActionRetire {
		content, err := clean(p.Content)
		if err != nil {
			return reject(err.Error())
		}
		if !backedBy(content, heard) {
			return reject("not what the person said")
		}
		c.After = content
		c.Category = p.Category
		if !validCategory(c.Category) {
			c.Category = InferCategory(content)
		}
	}
	// A change to a memory the person saved is never made on its own: it is
	// suggested, when it holds up as well as a learned one would (#1589).
	suggest := func(t Memory) Change {
		if c.Action == ActionAdd {
			c.Action = ActionEdit
		}
		c.MemoryID, c.Before = t.ID, t.Content
		if c.Category == "" {
			c.Category = t.Category
		}
		if c.Action == ActionEdit && normalize(c.After) == normalize(t.Content) {
			return reject("already remembered")
		}
		if !recallHolds(c, all, projectID, past) {
			return reject("past questions would be answered worse")
		}
		c.Status, c.Reason = StatusSuggested, "the person saved this memory, so the change is only suggested"
		return c
	}
	var target *Memory
	if c.Action != ActionAdd {
		for i := range all {
			if all[i].ID == p.ID && recalledIn(all[i], projectID) {
				target = &all[i]
			}
		}
		if target == nil {
			return reject("no such memory")
		}
	}
	if c.Action == ActionAdd {
		// A new memory close to one already kept is a change to it, or,
		// when the person saved that one, a conflict to leave alone.
		best, bestScore := -1, 0.0
		for i, m := range all {
			if !recalledIn(m, projectID) {
				continue
			}
			if normalize(m.Content) == normalize(c.After) {
				return reject("already remembered")
			}
			sc := overlap(m.Content, c.After)
			// Close to one the person saved: it may contradict it, and
			// theirs is never changed on its own.
			if m.SourceType != SourceLearned && sc >= 0.3 {
				return suggest(m)
			}
			if sc > bestScore {
				best, bestScore = i, sc
			}
		}
		if best >= 0 && bestScore >= 0.5 {
			target = &all[best]
			c.Action, c.MemoryID = ActionEdit, target.ID
		} else if same := s.sameInMeaning(ctx, c.After, projectID, all); same != nil {
			// The same memory in other words, or in another language.
			if same.SourceType != SourceLearned {
				return suggest(*same)
			}
			target = same
			c.Action, c.MemoryID = ActionEdit, same.ID
		}
	}
	if target != nil {
		if target.SourceType != SourceLearned {
			return suggest(*target)
		}
		c.Before = target.Content
		if c.Category == "" {
			c.Category = target.Category
		}
	}
	if !recallHolds(c, all, projectID, past) {
		return reject("past questions would be answered worse")
	}
	c.Status = StatusKept
	return c
}

// apply makes a kept change.
func (s *Store) apply(ctx context.Context, c *Change) error {
	switch c.Action {
	case ActionAdd:
		m, created, err := s.AddIn(ctx, c.ProjectID, c.After, c.Category, SourceLearned, c.ConversationID)
		if err != nil {
			return err
		}
		if !created {
			return errors.New("already remembered")
		}
		c.MemoryID = m.ID
	case ActionEdit:
		content := c.After
		if _, err := s.Update(ctx, c.MemoryID, Patch{Content: &content}); err != nil {
			return err
		}
		_, err := s.db.ExecContext(ctx, `UPDATE memories SET source_ref = ? WHERE id = ? AND person_id = ?`, c.ConversationID, c.MemoryID, auth.PersonID(ctx))
		return err
	case ActionRetire:
		return s.Delete(ctx, c.MemoryID)
	}
	return nil
}

func (s *Store) logChange(ctx context.Context, c Change) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO memory_changes (id, person_id, memory_id, action, before_content, after_content, category, project_id, conversation_id, evidence, status, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.ID, auth.PersonID(ctx), c.MemoryID, c.Action, c.Before, c.After, c.Category, c.ProjectID, c.ConversationID, c.Evidence, c.Status, c.Reason, ts(c.CreatedAt))
	return err
}

// Changes lists the person's learned changes, newest first. With
// rejected false, only the kept and undone ones.
func (s *Store) Changes(ctx context.Context, limit int, rejected bool) ([]Change, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT id, memory_id, action, before_content, after_content, category, project_id, conversation_id, evidence, status, reason, created_at
		FROM memory_changes WHERE person_id = ?`
	if !rejected {
		q += ` AND status != 'rejected'`
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at DESC LIMIT ?`, auth.PersonID(ctx), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		var c Change
		var created string
		if err := rows.Scan(&c.ID, &c.MemoryID, &c.Action, &c.Before, &c.After, &c.Category, &c.ProjectID, &c.ConversationID, &c.Evidence, &c.Status, &c.Reason, &created); err != nil {
			return nil, err
		}
		c.CreatedAt = parseTS(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) change(ctx context.Context, id string) (Change, error) {
	all, err := s.Changes(ctx, 500, false)
	if err != nil {
		return Change{}, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, nil
		}
	}
	return Change{}, ErrNotFound
}

// Undo takes back a kept change: a learned memory is removed, an edit put
// back as it was, and a retired memory brought back.
func (s *Store) Undo(ctx context.Context, id string) error {
	c, err := s.change(ctx, id)
	if err != nil {
		return err
	}
	if c.Status != StatusKept {
		return ErrNotUndoable
	}
	switch c.Action {
	case ActionAdd:
		if err := s.Delete(ctx, c.MemoryID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	case ActionEdit:
		before := c.Before
		if _, err := s.Update(ctx, c.MemoryID, Patch{Content: &before}); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	case ActionRetire:
		if err := s.restore(ctx, c); err != nil {
			return err
		}
	}
	_, err = s.db.ExecContext(ctx, `UPDATE memory_changes SET status = ? WHERE id = ? AND person_id = ?`, StatusUndone, id, auth.PersonID(ctx))
	return err
}

// ErrNotSuggested is an accept or dismiss of a change that isn't waiting
// for the person.
var ErrNotSuggested = errors.New("this change isn't a suggestion waiting for you")

// Accept makes a suggested change to a memory the person saved. It is then
// kept, and can be undone like a learned one.
func (s *Store) Accept(ctx context.Context, id string) (Change, error) {
	c, err := s.change(ctx, id)
	if err != nil {
		return Change{}, err
	}
	if c.Status != StatusSuggested {
		return Change{}, ErrNotSuggested
	}
	if err := s.apply(ctx, &c); err != nil {
		return Change{}, err
	}
	c.Status = StatusKept
	_, err = s.db.ExecContext(ctx, `UPDATE memory_changes SET status = ? WHERE id = ? AND person_id = ?`, StatusKept, id, auth.PersonID(ctx))
	return c, err
}

// Dismiss turns a suggested change down.
func (s *Store) Dismiss(ctx context.Context, id string) error {
	c, err := s.change(ctx, id)
	if err != nil {
		return err
	}
	if c.Status != StatusSuggested {
		return ErrNotSuggested
	}
	_, err = s.db.ExecContext(ctx, `UPDATE memory_changes SET status = ? WHERE id = ? AND person_id = ?`, StatusDismissed, id, auth.PersonID(ctx))
	return err
}

// restore puts a retired memory back with its id.
func (s *Store) restore(ctx context.Context, c Change) error {
	if _, err := s.Get(ctx, c.MemoryID); err == nil {
		return nil
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO memories (id, content, category, source_type, source_ref, enabled, language, created_at, updated_at, person_id, project_id)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?)`, c.MemoryID, c.Before, c.Category, SourceLearned, nullable(c.ConversationID), nullable(languageOf(c.Before)), ts(now), ts(now), auth.PersonID(ctx), c.ProjectID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memories_fts (content, memory_id) VALUES (?, ?)`, c.Before, c.MemoryID); err != nil {
		return err
	}
	return tx.Commit()
}

// RestoreTo takes the memory back to how it was at t: every change kept
// since then is undone, newest first. It returns how many were.
func (s *Store) RestoreTo(ctx context.Context, t time.Time) (int, error) {
	all, err := s.Changes(ctx, 500, false)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range all {
		if c.Status != StatusKept || !c.CreatedAt.After(t) {
			continue
		}
		if err := s.Undo(ctx, c.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
