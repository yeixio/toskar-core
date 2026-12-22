package projects

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Shared projects (#1364). The person who made a project chooses who else
// may open it: to view, or to view and chat. Everyone in it reads all its
// chats; each chat stays its person's to go on with, change, or delete, and
// the project stays its maker's to change. Shared is for Members and up: a
// Visitor given one while they were a Member loses it.

// ErrOwnerOnly is a change to a project by someone it's only shared with.
var ErrOwnerOnly = contracts.NewError("PROJECT_OWNER_ONLY", nil, errors.New("only the person who made the project can change it"))

// ErrViewOnly is a chat started in a project shared to view.
var ErrViewOnly = contracts.NewError("PROJECT_VIEW_ONLY", nil, errors.New("this project is shared with you to view, not to chat in"))

// ErrChatNotFound is a chat that isn't in the project.
var ErrChatNotFound = contracts.NewError("NOT_FOUND", map[string]any{"detail": "conversation not found"}, errors.New("conversation not found"))

// maySeeShared reports whether ctx's person may open what others share.
func maySeeShared(ctx context.Context) bool {
	return auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleMember)
}

const sharedColumns = columns + `, m.access, COALESCE((SELECT name FROM people WHERE id = p.person_id), '')`

// scanShared reads a project shared with the person. Its folder is on the
// maker's say alone, so it's left out.
func scanShared(row interface{ Scan(...any) error }) (contracts.Project, error) {
	var access, owner string
	p, err := scan(rowWith{row, []any{&access, &owner}})
	p.Access, p.OwnerName, p.Folder = access, owner, ""
	return p, err
}

// rowWith scans more columns after the ones asked for.
type rowWith struct {
	row  interface{ Scan(...any) error }
	more []any
}

func (r rowWith) Scan(dest ...any) error { return r.row.Scan(append(dest, r.more...)...) }

// Shared lists the projects other people share with the person.
func (s *Store) Shared(ctx context.Context) ([]contracts.Project, error) {
	out := []contracts.Project{}
	if !maySeeShared(ctx) {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+sharedColumns+` FROM projects p JOIN project_members m ON m.project_id = p.id
		WHERE m.person_id = ? AND p.person_id != m.person_id`, auth.PersonID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanShared(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Open returns a project the person may open: their own, or one shared
// with them, whose Access says how.
func (s *Store) Open(ctx context.Context, id string) (contracts.Project, error) {
	p, err := s.Get(ctx, id)
	if !errors.Is(err, ErrNotFound) || !maySeeShared(ctx) {
		return p, err
	}
	p, err = scanShared(s.db.QueryRowContext(ctx, `SELECT `+sharedColumns+` FROM projects p JOIN project_members m ON m.project_id = p.id
		WHERE p.id = ? AND m.person_id = ?`, id, auth.PersonID(ctx)))
	if errors.Is(err, sql.ErrNoRows) {
		return contracts.Project{}, ErrNotFound
	}
	return p, err
}

// own is the person's own project, or why they can't change it.
func (s *Store) own(ctx context.Context, id string) (contracts.Project, error) {
	p, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		if _, shared := s.Open(ctx, id); shared == nil {
			return contracts.Project{}, ErrOwnerOnly
		}
	}
	return p, err
}

// Members lists who a project is shared with, by name.
func (s *Store) Members(ctx context.Context, id string) ([]contracts.ProjectMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.person_id, p.name, m.access FROM project_members m JOIN people p ON p.id = m.person_id
		WHERE m.project_id = ? AND m.person_id != (SELECT person_id FROM projects WHERE id = m.project_id) ORDER BY p.name COLLATE NOCASE`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contracts.ProjectMember{}
	for rows.Next() {
		var m contracts.ProjectMember
		if err := rows.Scan(&m.PersonID, &m.Name, &m.Access); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetMembers replaces who the person's project is shared with. The chats of
// someone no longer in it move out, and stay theirs.
func (s *Store) SetMembers(ctx context.Context, id string, members []contracts.ProjectMember) error {
	if _, err := s.own(ctx, id); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_members WHERE project_id = ?`, id); err != nil {
		return err
	}
	keep := []any{id, auth.PersonID(ctx)}
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, `INSERT INTO project_members (project_id, person_id, access, created_at) VALUES (?, ?, ?, ?)`,
			id, m.PersonID, m.Access, ts(s.now())); err != nil {
			return err
		}
		keep = append(keep, m.PersonID)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET project_id = '' WHERE project_id = ? AND person_id NOT IN (?`+
		strings.Repeat(", ?", len(members))+`)`, keep...); err != nil {
		return err
	}
	return tx.Commit()
}

// Leave takes the person out of a project shared with them. Their chats
// move out of it.
func (s *Store) Leave(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	person := auth.PersonID(ctx)
	res, err := tx.ExecContext(ctx, `DELETE FROM project_members WHERE project_id = ? AND person_id = ?`, id, person)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET project_id = '' WHERE project_id = ? AND person_id = ?`, id, person); err != nil {
		return err
	}
	return tx.Commit()
}

// LeaveAll takes a person who is being removed out of every project shared
// with them.
func (s *Store) LeaveAll(ctx context.Context, personID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET project_id = '' WHERE person_id = ?
		AND project_id IN (SELECT project_id FROM project_members WHERE person_id = ?)`, personID, personID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_members WHERE person_id = ?`, personID); err != nil {
		return err
	}
	return tx.Commit()
}

// Chats lists every person's chats in a project the person may open, newest
// first. A swarm's agents' chats are left out, as history leaves them out.
func (s *Store) Chats(ctx context.Context, id string) ([]contracts.ProjectChat, error) {
	if _, err := s.Open(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, COALESCE(c.title, ''), c.person_id, COALESCE((SELECT name FROM people WHERE id = c.person_id), ''), c.updated_at
		FROM conversations c WHERE c.project_id = ? AND c.swarm_role = '' ORDER BY c.updated_at DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contracts.ProjectChat{}
	me := auth.PersonID(ctx)
	for rows.Next() {
		var c contracts.ProjectChat
		var person, updated string
		if err := rows.Scan(&c.ID, &c.Title, &person, &c.PersonName, &updated); err != nil {
			return nil, err
		}
		c.Mine, c.UpdatedAt = person == me, parseTS(updated)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChatPerson is whose chat it is, when it's in a project the person may
// open, and ErrChatNotFound otherwise.
func (s *Store) ChatPerson(ctx context.Context, id, chatID string) (auth.Person, error) {
	if _, err := s.Open(ctx, id); err != nil {
		return auth.Person{}, err
	}
	var p auth.Person
	err := s.db.QueryRowContext(ctx, `SELECT c.person_id, COALESCE((SELECT name FROM people WHERE id = c.person_id), '')
		FROM conversations c WHERE c.id = ? AND c.project_id = ? AND c.swarm_role = ''`, chatID, id).Scan(&p.ID, &p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Person{}, ErrChatNotFound
	}
	return p, err
}

// People is who a project can be shared with: auth.People.
type People interface {
	List(ctx context.Context) ([]auth.Person, error)
}

// ShareWith lists everyone the person's project can be shared with, each
// with the access they have now, "" for none.
func (s *Service) ShareWith(ctx context.Context, id string) ([]contracts.ProjectMember, error) {
	if _, err := s.Store.own(ctx, id); err != nil {
		return nil, err
	}
	members, err := s.Store.Members(ctx, id)
	if err != nil {
		return nil, err
	}
	access := map[string]string{}
	for _, m := range members {
		access[m.PersonID] = m.Access
	}
	out := []contracts.ProjectMember{}
	if s.People == nil {
		return out, nil
	}
	people, err := s.People.List(ctx)
	if err != nil {
		return nil, err
	}
	me := auth.PersonID(ctx)
	for _, p := range people {
		if p.ID != me && p.Disabled == nil && p.Role.AtLeast(auth.RoleMember) {
			out = append(out, contracts.ProjectMember{PersonID: p.ID, Name: p.Name, Access: access[p.ID]})
		}
	}
	return out, nil
}

// MemberChange is one person's access to a project changing, for the
// people activity log.
type MemberChange struct {
	Person auth.Person
	// Access is what they have now, "" for none.
	Access string
}

// Share replaces who the person's project is shared with, and says what
// changed.
func (s *Service) Share(ctx context.Context, id string, members []contracts.ProjectMember) ([]MemberChange, error) {
	// Everyone it can be shared with, and what they have now.
	can, err := s.ShareWith(ctx, id)
	if err != nil {
		return nil, err
	}
	known := map[string]contracts.ProjectMember{}
	for _, p := range can {
		known[p.PersonID] = p
	}
	want := map[string]string{}
	list := []contracts.ProjectMember{}
	for _, m := range members {
		if m.Access == "" {
			continue
		}
		if m.Access != contracts.ProjectView && m.Access != contracts.ProjectChatting {
			return nil, fmt.Errorf("access is %q or %q", contracts.ProjectView, contracts.ProjectChatting)
		}
		if _, ok := known[m.PersonID]; !ok || want[m.PersonID] != "" {
			return nil, contracts.Errorf("PERSON_NOT_FOUND", nil, "a project can't be shared with %q", m.PersonID)
		}
		want[m.PersonID] = m.Access
		list = append(list, m)
	}
	if err := s.Store.SetMembers(ctx, id, list); err != nil {
		return nil, err
	}
	var changes []MemberChange
	for _, p := range can {
		if want[p.PersonID] != p.Access {
			changes = append(changes, MemberChange{Person: auth.Person{ID: p.PersonID, Name: p.Name}, Access: want[p.PersonID]})
		}
	}
	return changes, nil
}

// Leave takes the person out of a project shared with them.
func (s *Service) Leave(ctx context.Context, id string) error { return s.Store.Leave(ctx, id) }

// CanChat returns a project the person may start chats in.
func (s *Service) CanChat(ctx context.Context, id string) (contracts.Project, error) {
	p, err := s.Store.Open(ctx, id)
	if err == nil && p.Access == contracts.ProjectView {
		return contracts.Project{}, ErrViewOnly
	}
	return p, err
}

// Chats lists every person's chats in a project the person may open.
func (s *Service) Chats(ctx context.Context, id string) ([]contracts.ProjectChat, error) {
	return s.Store.Chats(ctx, id)
}

// Chat is one chat in a project the person may open, to read: its title and
// what was said, without files or steps, as a share link shows.
func (s *Service) Chat(ctx context.Context, id, chatID string) (contracts.ProjectChatView, error) {
	person, err := s.Store.ChatPerson(ctx, id, chatID)
	if err != nil {
		return contracts.ProjectChatView{}, err
	}
	if s.ReadChat == nil {
		return contracts.ProjectChatView{}, ErrChatNotFound
	}
	chat, err := s.ReadChat(auth.WithPrincipal(ctx, auth.Principal{Person: auth.Person{ID: person.ID}}), chatID)
	if err != nil {
		return contracts.ProjectChatView{}, err
	}
	return contracts.ProjectChatView{Title: chat.Title, PersonName: person.Name, Mine: person.ID == auth.PersonID(ctx), Messages: chat.Messages}, nil
}
