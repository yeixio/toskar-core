// Package lists keeps the lists people share on one Toskar (#1364), such as
// the shopping list. Every Member may read and change every list.
package lists

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ShoppingKey is the built-in shopping list's key. Each language has its
// own name for it.
const ShoppingKey = "shopping"

const (
	// MaxItemRunes caps one item.
	MaxItemRunes = 200
	// MaxNameRunes caps a list's name.
	MaxNameRunes = 60
	// MaxLists and MaxItems cap how much there is.
	MaxLists = 50
	MaxItems = 500
)

var (
	ErrNotFound     = contracts.NewError("LIST_NOT_FOUND", nil, errors.New("there's no such list"))
	ErrItemNotFound = contracts.NewError("LIST_ITEM_NOT_FOUND", nil, errors.New("that isn't on the list"))
	ErrExists       = contracts.NewError("LIST_EXISTS", nil, errors.New("there's already a list with that name"))
	ErrText         = contracts.Errorf("LIST_TEXT", map[string]any{"max": MaxItemRunes}, "write something, up to %d characters", MaxItemRunes)
	ErrName         = contracts.Errorf("LIST_NAME", map[string]any{"max": MaxNameRunes}, "give the list a name, up to %d characters", MaxNameRunes)
	ErrFull         = contracts.Errorf("LIST_FULL", map[string]any{"items": MaxItems, "lists": MaxLists}, "that's too many: a list holds %d items, and there can be %d lists", MaxItems, MaxLists)
	ErrBuiltin      = contracts.NewError("LIST_BUILTIN", nil, errors.New("the shopping list is always there"))
	ErrNotYours     = contracts.NewError("LIST_NOT_YOURS", nil, errors.New("only the person who made a list, or an Admin, can delete it"))
)

// Store keeps the lists. Its caller checks that the person is a Member.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns a store of shared lists.
func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

func (s *Store) stamp() string { return s.now().UTC().Format("2006-01-02T15:04:05.000000Z") }

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

// tidy is text on one line, without the characters that make a link, a
// picture, or a tag, since chats show what other people wrote.
func tidy(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), strings.ContainsRune("[]<>`", r):
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// Key is a list's name as chat matches it: lowercase, without the word for
// a list in any language, so "Packing list" and "packing" are one.
func Key(name string) string {
	key := strings.ToLower(tidy(plain(name)))
	for _, w := range languages() {
		for _, shopping := range w.Shopping {
			if squash(key) == squash(shopping) {
				return ShoppingKey
			}
		}
	}
	for _, w := range languages() {
		space := ""
		if w.Spaced {
			space = " "
		}
		for _, l := range w.List {
			if rest, ok := strings.CutSuffix(key, space+l); ok && strings.TrimSpace(rest) != "" {
				return strings.TrimSpace(rest)
			}
			if rest, ok := strings.CutPrefix(key, l+space); ok && strings.TrimSpace(rest) != "" {
				return strings.TrimSpace(rest)
			}
		}
	}
	return key
}

// All is every list with its items, the shopping list first, then by name.
// Items still to do come first, in the order they were added, then what was
// checked off, newest first.
func (s *Store) All(ctx context.Context) ([]contracts.SharedList, error) {
	if err := s.ensureShopping(ctx); err != nil {
		return nil, err
	}
	me := auth.PrincipalFrom(ctx).Person
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, name_key, created_by, created_at FROM shared_lists
		ORDER BY name_key = ? DESC, name COLLATE NOCASE`, ShoppingKey)
	if err != nil {
		return nil, err
	}
	out := []contracts.SharedList{}
	index := map[string]int{}
	for rows.Next() {
		var l contracts.SharedList
		var key, by, created string
		if err := rows.Scan(&l.ID, &l.Name, &key, &by, &created); err != nil {
			_ = rows.Close()
			return nil, err
		}
		l.Shopping = key == ShoppingKey
		l.CanDelete = !l.Shopping && (by == me.ID || me.Role.AtLeast(auth.RoleAdmin))
		l.CreatedAt = parseTime(created)
		l.Items = []contracts.SharedListItem{}
		index[l.ID] = len(out)
		out = append(out, l)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `
		SELECT i.list_id, i.id, i.text, i.done, COALESCE(a.name, ''), COALESCE(d.name, ''), i.created_at, i.updated_at
		FROM shared_list_items i
		LEFT JOIN people a ON a.id = i.added_by
		LEFT JOIN people d ON d.id = i.done_by
		ORDER BY i.done, CASE WHEN i.done = 1 THEN i.updated_at END DESC, i.created_at, i.rowid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var it contracts.SharedListItem
		var list, created, updated string
		if err := rows.Scan(&list, &it.ID, &it.Text, &it.Done, &it.AddedBy, &it.DoneBy, &created, &updated); err != nil {
			return nil, err
		}
		it.CreatedAt, it.UpdatedAt = parseTime(created), parseTime(updated)
		if at, ok := index[list]; ok {
			out[at].Items = append(out[at].Items, it)
		}
	}
	return out, rows.Err()
}

// Get is one list.
func (s *Store) Get(ctx context.Context, id string) (contracts.SharedList, error) {
	all, err := s.All(ctx)
	if err != nil {
		return contracts.SharedList{}, err
	}
	for _, l := range all {
		if l.ID == id {
			return l, nil
		}
	}
	return contracts.SharedList{}, ErrNotFound
}

// ByKey is the list chat calls key.
func (s *Store) ByKey(ctx context.Context, key string) (contracts.SharedList, error) {
	if key == ShoppingKey {
		if err := s.ensureShopping(ctx); err != nil {
			return contracts.SharedList{}, err
		}
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM shared_lists WHERE name_key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return contracts.SharedList{}, ErrNotFound
	}
	if err != nil {
		return contracts.SharedList{}, err
	}
	return s.Get(ctx, id)
}

// Keys is what chat calls the lists there are.
func (s *Store) Keys(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name_key FROM shared_lists ORDER BY name_key`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) ensureShopping(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO shared_lists (id, name, name_key, created_at) VALUES (?, 'Shopping', ?, ?) ON CONFLICT (name_key) DO NOTHING`,
		uuid.NewString(), ShoppingKey, s.stamp())
	return err
}

// Create makes a list.
func (s *Store) Create(ctx context.Context, name string) (contracts.SharedList, error) {
	name = tidy(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameRunes {
		return contracts.SharedList{}, ErrName
	}
	if err := s.ensureShopping(ctx); err != nil {
		return contracts.SharedList{}, err
	}
	keys, err := s.Keys(ctx)
	if err != nil {
		return contracts.SharedList{}, err
	}
	if len(keys) >= MaxLists {
		return contracts.SharedList{}, ErrFull
	}
	id := uuid.NewString()
	res, err := s.db.ExecContext(ctx, `INSERT INTO shared_lists (id, name, name_key, created_by, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (name_key) DO NOTHING`,
		id, sentence(name), Key(name), auth.PersonID(ctx), s.stamp())
	if err != nil {
		return contracts.SharedList{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return contracts.SharedList{}, ErrExists
	}
	return s.Get(ctx, id)
}

// Delete removes a list and what's on it. The person who made it may, and
// an Admin.
func (s *Store) Delete(ctx context.Context, id string) error {
	l, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if l.Shopping {
		return ErrBuiltin
	}
	if !l.CanDelete {
		return ErrNotYours
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM shared_list_items WHERE list_id = ?`, id); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM shared_lists WHERE id = ?`, id)
	return err
}

// Add puts text on a list, and reports false when it's already there. One
// that was checked off is put back.
func (s *Store) Add(ctx context.Context, listID, text string) (contracts.SharedListItem, bool, error) {
	text = tidy(text)
	if text == "" || utf8.RuneCountInString(text) > MaxItemRunes {
		return contracts.SharedListItem{}, false, ErrText
	}
	l, err := s.Get(ctx, listID)
	if err != nil {
		return contracts.SharedListItem{}, false, err
	}
	for _, it := range l.Items {
		if squash(it.Text) != squash(text) {
			continue
		}
		if !it.Done {
			return it, false, nil
		}
		// Whoever puts it back is who it's from now.
		if _, err := s.db.ExecContext(ctx, `UPDATE shared_list_items SET done = 0, done_by = '', added_by = ?, created_at = ?, updated_at = ? WHERE id = ?`,
			auth.PersonID(ctx), s.stamp(), s.stamp(), it.ID); err != nil {
			return contracts.SharedListItem{}, false, err
		}
		it, err = s.item(ctx, listID, it.ID)
		return it, true, err
	}
	if len(l.Items) >= MaxItems {
		return contracts.SharedListItem{}, false, ErrFull
	}
	id, now := uuid.NewString(), s.stamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO shared_list_items (id, list_id, text, added_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, listID, text, auth.PersonID(ctx), now, now); err != nil {
		return contracts.SharedListItem{}, false, err
	}
	it, err := s.item(ctx, listID, id)
	return it, true, err
}

func (s *Store) item(ctx context.Context, listID, id string) (contracts.SharedListItem, error) {
	l, err := s.Get(ctx, listID)
	if err != nil {
		return contracts.SharedListItem{}, err
	}
	for _, it := range l.Items {
		if it.ID == id {
			return it, nil
		}
	}
	return contracts.SharedListItem{}, ErrItemNotFound
}

// Update rewords an item, or checks it off or puts it back.
func (s *Store) Update(ctx context.Context, listID, id string, p contracts.SharedListItemPatch) (contracts.SharedListItem, error) {
	it, err := s.item(ctx, listID, id)
	if err != nil {
		return it, err
	}
	if p.Text != nil {
		text := tidy(*p.Text)
		if text == "" || utf8.RuneCountInString(text) > MaxItemRunes {
			return it, ErrText
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE shared_list_items SET text = ?, updated_at = ? WHERE id = ?`, text, s.stamp(), id); err != nil {
			return it, err
		}
	}
	if p.Done != nil && *p.Done != it.Done {
		by := ""
		if *p.Done {
			by = auth.PersonID(ctx)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE shared_list_items SET done = ?, done_by = ?, updated_at = ? WHERE id = ?`, *p.Done, by, s.stamp(), id); err != nil {
			return it, err
		}
	}
	return s.item(ctx, listID, id)
}

// Remove takes an item off the list for good.
func (s *Store) Remove(ctx context.Context, listID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shared_list_items WHERE id = ? AND list_id = ?`, id, listID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrItemNotFound
	}
	return nil
}

// RemoveDone removes everything that was checked off.
func (s *Store) RemoveDone(ctx context.Context, listID string) error {
	if _, err := s.Get(ctx, listID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM shared_list_items WHERE list_id = ? AND done = 1`, listID)
	return err
}

// CheckOff checks off the item text names: the same words, or the one item
// that contains them, so "milk" is "2% milk". It reports false for none, or
// for more than one.
func (s *Store) CheckOff(ctx context.Context, listID, text string) (contracts.SharedListItem, bool, error) {
	l, err := s.Get(ctx, listID)
	if err != nil {
		return contracts.SharedListItem{}, false, err
	}
	var open []contracts.SharedListItem
	var texts []string
	for _, it := range l.Items {
		if !it.Done {
			open, texts = append(open, it), append(texts, it.Text)
		}
	}
	at := Match(texts, text)
	if at < 0 {
		return contracts.SharedListItem{}, false, nil
	}
	done := true
	it, err := s.Update(ctx, listID, open[at].ID, contracts.SharedListItemPatch{Done: &done})
	return it, err == nil, err
}

// Match is which of an open list's items a person means by text: the one
// written so, give or take a plural, or the only one with those words. It is
// -1 when there's none, or more than one.
func Match(items []string, text string) int {
	want := squash(tidy(text))
	if want == "" {
		return -1
	}
	at, found := -1, 0
	for i, item := range items {
		have := squash(item)
		if have == want || have+"s" == want || have == want+"s" {
			return i
		}
		if hasWords(item, text) {
			at, found = i, found+1
		}
	}
	if found != 1 {
		return -1
	}
	return at
}

// hasWords reports whether text holds the words of part, in order: whole
// words, or anywhere for a language without spaces.
func hasWords(text, part string) bool {
	part = strings.ToLower(tidy(part))
	if r, _ := utf8.DecodeRuneInString(part); unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
		return strings.Contains(squash(text), squash(part))
	}
	return strings.Contains(" "+strings.ToLower(text)+" ", " "+part+" ")
}

// CheckOffAll checks off everything on a list, and says how many there were.
func (s *Store) CheckOffAll(ctx context.Context, listID string) (int, error) {
	if _, err := s.Get(ctx, listID); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE shared_list_items SET done = 1, done_by = ?, updated_at = ? WHERE list_id = ? AND done = 0`,
		auth.PersonID(ctx), s.stamp(), listID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
