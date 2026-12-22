package muninn

import (
	"context"

	"github.com/yeixio/toskar-core/internal/auth"
)

// Memory for everyone (#1364): facts about the household or team, such as
// "The bins go out on Tuesday". Admins write it, and every Member's chats
// recall it beside their own. It is kept as the memory of a person who
// doesn't exist, so a list of one person's memories never holds it.

// everyoneID is whose memory for everyone is. People's IDs are UUIDs, or
// "owner", so it is nobody's.
const everyoneID = "everyone"

// ForEveryone is ctx reading and writing the memory for everyone. The
// caller checks that the person is an Admin.
func ForEveryone(ctx context.Context) context.Context {
	return auth.AsPerson(ctx, auth.Person{ID: everyoneID, Role: auth.RoleMember})
}

// sharedWith is whose memory for everyone ctx recalls: everyoneID, or ""
// for a Visitor, such as a portal's guest, who gets none of it.
func sharedWith(ctx context.Context) string {
	p := auth.PrincipalFrom(ctx)
	if p.Person.ID == everyoneID || !p.Person.Role.AtLeast(auth.RoleMember) {
		return ""
	}
	return everyoneID
}

// ListEveryone returns the memory for everyone, newest first, or none for a
// person it isn't for.
func (s *Store) ListEveryone(ctx context.Context) ([]Memory, error) {
	if sharedWith(ctx) == "" {
		return []Memory{}, nil
	}
	return s.List(ForEveryone(ctx))
}

// Share moves one of the person's memories to everyone's. One everyone
// already has is kept instead of a copy, and returned.
func (s *Store) Share(ctx context.Context, id string) (Memory, error) {
	return s.move(ctx, ForEveryone(ctx), id)
}

// Unshare moves a memory for everyone to the person's own.
func (s *Store) Unshare(ctx context.Context, id string) (Memory, error) {
	return s.move(ForEveryone(ctx), ctx, id)
}

func (s *Store) move(from, to context.Context, id string) (Memory, error) {
	m, err := s.Get(from, id)
	if err != nil {
		return Memory{}, err
	}
	if dup, ok := s.duplicate(to, "", m.Content); ok {
		if err := s.Delete(from, id); err != nil {
			return Memory{}, err
		}
		return dup, nil
	}
	if _, err := s.db.ExecContext(from, `UPDATE memories SET person_id = ?, project_id = '', updated_at = ? WHERE id = ? AND person_id = ?`,
		auth.PersonID(to), ts(s.now()), id, auth.PersonID(from)); err != nil {
		return Memory{}, err
	}
	return s.Get(to, id)
}
