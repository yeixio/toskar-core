// Package private keeps each person's private items (#453): notes,
// checklists, and tables, encrypted in the database with a key of their own. No one
// else on the same Toskar can read them, whatever their role.
//
// Without a passphrase, a person's key is sealed by a key file in secrets/,
// so a copy of the database alone, such as a backup, shows nothing. With
// one, it is sealed by the passphrase and by a recovery code only: Toskar
// itself can't read the items until the person unlocks them.
package private

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const (
	// These cap one item, and MaxItems how many a person keeps. MaxRows
	// counts a table's column names too.
	MaxTitleRunes = 120
	MaxTextRunes  = 50_000
	MaxEntries    = 500
	MaxEntryRunes = 500
	MaxTags       = 10
	MaxTagRunes   = 40
	MaxRows       = 200
	MaxColumns    = 12
	MaxCellRunes  = 200
	MaxItems      = 2000
	// MinPassphrase is the shortest passphrase.
	MinPassphrase = 10
	// IdleLock is how long unlocked items stay so without being used.
	IdleLock = 15 * time.Minute

	computerKey = "private-items.key"
)

var (
	ErrNotFound   = contracts.NewError("PRIVATE_NOT_FOUND", nil, errors.New("there's no such item"))
	ErrLocked     = contracts.NewError("PRIVATE_LOCKED", nil, errors.New("your private items are locked"))
	ErrWrong      = contracts.NewError("PRIVATE_WRONG_PASSPHRASE", nil, errors.New("that passphrase or recovery code doesn't open your items"))
	ErrTooMany    = contracts.NewError("PRIVATE_TOO_MANY_TRIES", nil, errors.New("too many wrong tries; wait 15 minutes"))
	ErrPassphrase = contracts.Errorf("PRIVATE_PASSPHRASE_SHORT", map[string]any{"min": MinPassphrase}, "a passphrase needs at least %d characters", MinPassphrase)
	ErrItem       = contracts.Errorf("PRIVATE_ITEM", map[string]any{"title": MaxTitleRunes, "text": MaxTextRunes, "entries": MaxEntries, "entry": MaxEntryRunes},
		"an item is a note or a checklist with a title of up to %d characters, %d characters of text, and %d entries of %d characters", MaxTitleRunes, MaxTextRunes, MaxEntries, MaxEntryRunes)
	ErrTags  = contracts.Errorf("PRIVATE_TAGS", map[string]any{"tags": MaxTags, "tag": MaxTagRunes}, "an item has up to %d tags of up to %d characters", MaxTags, MaxTagRunes)
	ErrTable = contracts.Errorf("PRIVATE_TABLE", map[string]any{"rows": MaxRows, "columns": MaxColumns, "cell": MaxCellRunes},
		"a table has up to %d rows and %d columns, with up to %d characters in each cell", MaxRows, MaxColumns, MaxCellRunes)
	ErrFull = contracts.Errorf("PRIVATE_FULL", map[string]any{"max": MaxItems}, "you can keep %d private items", MaxItems)
	// ErrNoOne is a request from no one person, who has no items.
	ErrNoOne = contracts.NewError("PRIVATE_NO_ONE", nil, errors.New("private items belong to a person who is signed in"))
)

// Secrets is where the computer's key file is kept.
type Secrets interface {
	Create(name, value string) (string, error)
	Read(name string) (string, error)
}

// Store keeps the items.
type Store struct {
	db      *sql.DB
	secrets Secrets
	now     func() time.Time
	tries   *auth.Limiter

	mu   sync.Mutex
	open map[string]*opened // unlocked keys, by person
}

// opened is a key a passphrase unlocked, until it goes unused for IdleLock.
type opened struct {
	key   []byte
	used  time.Time
	timer *time.Timer
}

// NewStore returns a store of private items.
func NewStore(db *sql.DB, secrets Secrets) *Store {
	return &Store{db: db, secrets: secrets, now: time.Now, tries: auth.NewLimiter(5, 15*time.Minute), open: map[string]*opened{}}
}

// me is whose items a request may reach: its own person's, never everyone's.
// A portal's guest has none, nor has an app's key or Toskar's own work, such
// as an automation, even when it runs as someone.
func me(ctx context.Context) (string, error) {
	who := auth.PrincipalFrom(ctx)
	if strings.HasPrefix(who.Via, auth.ViaSystem) || (who.Via == auth.ViaAPIKey && !who.Device) || who.Person.ID == "" || who.Person.PortalID != "" || !who.Person.Role.AtLeast(auth.RoleMember) {
		return "", ErrNoOne
	}
	return who.Person.ID, nil
}

// wrapped is a person's key as the database has it.
type wrapped struct {
	computer, salt, passphrase, recovery []byte
}

func (w wrapped) locks() bool { return len(w.passphrase) > 0 }

func (s *Store) wrapped(ctx context.Context, person string) (w wrapped, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT by_computer, salt, by_passphrase, by_recovery FROM private_keys WHERE person_id = ?`, person).
		Scan(&w.computer, &w.salt, &w.passphrase, &w.recovery)
	if errors.Is(err, sql.ErrNoRows) {
		return w, false, nil
	}
	return w, err == nil, err
}

// computer is this computer's key, made the first time.
func (s *Store) computer(create bool) ([]byte, error) {
	text, err := s.secrets.Read(computerKey)
	if err != nil && create {
		var fresh []byte
		if fresh, err = random(keyLen); err == nil {
			text, err = s.secrets.Create(computerKey, base64.StdEncoding.EncodeToString(fresh))
		}
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(text))
}

// key is the person's data key, made with their first item, or ErrLocked.
func (s *Store) key(ctx context.Context, person string) ([]byte, error) {
	w, found, err := s.wrapped(ctx, person)
	if err != nil {
		return nil, err
	}
	if !found {
		if err := s.makeKey(ctx, person); err != nil {
			return nil, err
		}
		// Read back, since another request may have made it first.
		if w, _, err = s.wrapped(ctx, person); err != nil {
			return nil, err
		}
	}
	if w.locks() {
		return s.unlocked(person)
	}
	computer, err := s.computer(false)
	if err != nil {
		return nil, err
	}
	return unseal(computer, w.computer, "key:"+person)
}

func (s *Store) makeKey(ctx context.Context, person string) error {
	computer, err := s.computer(true)
	if err != nil {
		return err
	}
	key, err := random(keyLen)
	if err != nil {
		return err
	}
	sealed, err := seal(computer, key, "key:"+person)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO private_keys (person_id, by_computer) VALUES (?, ?) ON CONFLICT DO NOTHING`, person, sealed)
	return err
}

func (s *Store) unlocked(person string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.open[person]
	if o == nil || s.now().Sub(o.used) >= IdleLock {
		s.forget(person)
		return nil, ErrLocked
	}
	o.used = s.now()
	o.timer.Reset(IdleLock)
	return slices.Clone(o.key), nil
}

// remember keeps an unlocked key in memory until it goes unused.
func (s *Store) remember(person string, key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget(person)
	o := &opened{key: slices.Clone(key), used: s.now()}
	o.timer = time.AfterFunc(IdleLock, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.open[person] == o {
			s.forget(person)
		}
	})
	s.open[person] = o
}

// forget drops an unlocked key; the caller holds mu.
func (s *Store) forget(person string) {
	if o := s.open[person]; o != nil {
		o.timer.Stop()
		clear(o.key)
		delete(s.open, person)
	}
}

// Close locks everyone's items.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for person := range s.open {
		s.forget(person)
	}
}

// Status says whether a passphrase locks the person's items, and whether
// they can be read now.
func (s *Store) Status(ctx context.Context) (contracts.PrivateStatus, error) {
	person, err := me(ctx)
	if err != nil {
		return contracts.PrivateStatus{}, err
	}
	w, _, err := s.wrapped(ctx, person)
	if err != nil {
		return contracts.PrivateStatus{}, err
	}
	out := contracts.PrivateStatus{Passphrase: w.locks()}
	if w.locks() {
		// Asking doesn't count as using them.
		s.mu.Lock()
		o := s.open[person]
		out.Locked = o == nil || s.now().Sub(o.used) >= IdleLock
		s.mu.Unlock()
	}
	return out, nil
}

// SetPassphrase locks the items with a passphrase, or changes it, and
// returns a new recovery code, shown once. The items must be unlocked.
func (s *Store) SetPassphrase(ctx context.Context, passphrase string) (recovery string, err error) {
	person, err := me(ctx)
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(passphrase) < MinPassphrase {
		return "", ErrPassphrase
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return "", err
	}
	salt, err := random(16)
	if err != nil {
		return "", err
	}
	if recovery, err = newRecoveryCode(); err != nil {
		return "", err
	}
	byPassphrase, err := seal(stretch(passphrase, salt), key, "passphrase:"+person)
	if err != nil {
		return "", err
	}
	byRecovery, err := seal(stretch(tidyRecovery(recovery), salt), key, "recovery:"+person)
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE private_keys SET by_computer = '', salt = ?, by_passphrase = ?, by_recovery = ? WHERE person_id = ?`,
		salt, byPassphrase, byRecovery, person); err != nil {
		return "", err
	}
	s.remember(person, key)
	return recovery, nil
}

// Unlock opens the items with the passphrase or the recovery code.
func (s *Store) Unlock(ctx context.Context, secret string) error {
	person, err := me(ctx)
	if err != nil {
		return err
	}
	w, _, err := s.wrapped(ctx, person)
	if err != nil || !w.locks() {
		return err
	}
	if s.tries.Blocked(person) {
		return ErrTooMany
	}
	key, err := unseal(stretch(secret, w.salt), w.passphrase, "passphrase:"+person)
	if err != nil {
		key, err = unseal(stretch(tidyRecovery(secret), w.salt), w.recovery, "recovery:"+person)
	}
	if err != nil {
		s.tries.Fail(person)
		return ErrWrong
	}
	s.tries.Forget(person)
	s.remember(person, key)
	return nil
}

// Lock locks the items now, on every device.
func (s *Store) Lock(ctx context.Context) error {
	person, err := me(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget(person)
	return nil
}

// RemovePassphrase keeps the items without one again: this computer's key
// file opens them. The items must be unlocked.
func (s *Store) RemovePassphrase(ctx context.Context) error {
	person, err := me(ctx)
	if err != nil {
		return err
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return err
	}
	computer, err := s.computer(true)
	if err != nil {
		return err
	}
	sealed, err := seal(computer, key, "key:"+person)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE private_keys SET by_computer = ?, salt = '', by_passphrase = '', by_recovery = '' WHERE person_id = ?`, sealed, person); err != nil {
		return err
	}
	return s.Lock(ctx)
}

// StartOver deletes every item and the key, for someone who has lost both
// the passphrase and the recovery code. It needs neither.
func (s *Store) StartOver(ctx context.Context) error {
	person, err := me(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM private_items WHERE person_id = ?`, `DELETE FROM private_keys WHERE person_id = ?`} {
		if _, err := tx.ExecContext(ctx, q, person); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.Lock(ctx)
}

// body is what of an item is sealed.
type body struct {
	Kind    string                   `json:"kind"`
	Title   string                   `json:"title"`
	Text    string                   `json:"text,omitempty"`
	Entries []contracts.PrivateEntry `json:"entries,omitempty"`
	Pinned  bool                     `json:"pinned,omitempty"`
	Tags    []string                 `json:"tags,omitempty"`
	Rows    [][]string               `json:"rows,omitempty"`
}

func about(person, id string) string { return "item:" + person + ":" + id }

// List is the person's items, pinned first, then what changed last. With
// words, only those that have every one of them, in any part.
// The search happens in memory: no index of the items is on disk.
func (s *Store) List(ctx context.Context, words string) ([]contracts.PrivateItem, error) {
	person, err := me(ctx)
	if err != nil {
		return nil, err
	}
	out := []contracts.PrivateItem{}
	if _, found, err := s.wrapped(ctx, person); err != nil || !found {
		return out, err
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, sealed, created_at, updated_at FROM private_items WHERE person_id = ? ORDER BY updated_at DESC, id`, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	want := strings.Fields(strings.ToLower(words))
	for rows.Next() {
		item, err := read(rows, key, person)
		if err != nil {
			return nil, err
		}
		if has(item, want) {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b contracts.PrivateItem) int {
		switch {
		case a.Pinned == b.Pinned:
			return 0
		case a.Pinned:
			return -1
		}
		return 1
	})
	return out, rows.Err()
}

func has(item contracts.PrivateItem, want []string) bool {
	if len(want) == 0 {
		return true
	}
	text := append([]string{item.Title, item.Text}, item.Tags...)
	for _, e := range item.Entries {
		text = append(text, e.Text)
	}
	for _, row := range item.Rows {
		text = append(text, row...)
	}
	all := strings.ToLower(strings.Join(text, "\n"))
	return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(all, w) })
}

func read(row interface{ Scan(...any) error }, key []byte, person string) (contracts.PrivateItem, error) {
	var item contracts.PrivateItem
	var sealed []byte
	var created, updated string
	if err := row.Scan(&item.ID, &sealed, &created, &updated); err != nil {
		return item, err
	}
	plain, err := unseal(key, sealed, about(person, item.ID))
	if err != nil {
		return item, err
	}
	var b body
	if err := json.Unmarshal(plain, &b); err != nil {
		return item, err
	}
	item.Kind, item.Title, item.Text, item.Entries, item.Pinned, item.Rows = b.Kind, b.Title, b.Text, b.Entries, b.Pinned, b.Rows
	if item.Entries == nil {
		item.Entries = []contracts.PrivateEntry{}
	}
	if item.Tags = b.Tags; item.Tags == nil {
		item.Tags = []string{}
	}
	item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	item.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return item, nil
}

// Get is one item.
func (s *Store) Get(ctx context.Context, id string) (contracts.PrivateItem, error) {
	person, err := me(ctx)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	return s.get(ctx, key, person, id)
}

func (s *Store) get(ctx context.Context, key []byte, person, id string) (contracts.PrivateItem, error) {
	item, err := read(s.db.QueryRowContext(ctx, `SELECT id, sealed, created_at, updated_at FROM private_items WHERE id = ? AND person_id = ?`, id, person), key, person)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	return item, err
}

// tidyTags are tags without a leading #, extra spaces, or repeats.
func tidyTags(in []string) []string {
	var out []string
	for _, tag := range in {
		tag = strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(tag), "#")), " ")
		if tag != "" && !slices.ContainsFunc(out, func(have string) bool { return strings.EqualFold(have, tag) }) {
			out = append(out, tag)
		}
	}
	return out
}

// tidyRows are a table's rows without its empty rows and columns, each as
// long as the others. The first row names the columns, so it stays as long
// as any other does. It is false when there are too many, or a cell is too
// long.
func tidyRows(in [][]string) ([][]string, bool) {
	var rows [][]string
	var used []bool
	for i, from := range in {
		row, empty := make([]string, len(from)), true
		for at, cell := range from {
			row[at] = strings.Join(strings.Fields(cell), " ")
			for len(used) <= at {
				used = append(used, false)
			}
			if row[at] != "" {
				used[at], empty = true, false
			}
			if utf8.RuneCountInString(row[at]) > MaxCellRunes {
				return nil, false
			}
		}
		if !empty || i == 0 {
			rows = append(rows, row)
		}
	}
	columns := 0
	for _, has := range used {
		if has {
			columns++
		}
	}
	if columns == 0 {
		return nil, true
	}
	if len(rows) > MaxRows || columns > MaxColumns {
		return nil, false
	}
	for i, row := range rows {
		kept := make([]string, 0, columns)
		for at, has := range used {
			switch {
			case !has:
			case at < len(row):
				kept = append(kept, row[at])
			default:
				kept = append(kept, "")
			}
		}
		rows[i] = kept
	}
	return rows, true
}

// checked is an item's body, tidied, or ErrItem, ErrTags, or ErrTable.
func checked(in contracts.PrivateItemInput) (body, error) {
	b := body{Kind: in.Kind, Title: strings.TrimSpace(in.Title), Text: strings.TrimSpace(in.Text), Pinned: in.Pinned, Tags: tidyTags(in.Tags)}
	if len(b.Tags) > MaxTags || slices.ContainsFunc(b.Tags, func(tag string) bool { return utf8.RuneCountInString(tag) > MaxTagRunes }) {
		return b, ErrTags
	}
	var ok bool
	if b.Rows, ok = tidyRows(in.Rows); !ok {
		return b, ErrTable
	}
	for _, e := range in.Entries {
		if e.Text = strings.TrimSpace(e.Text); e.Text != "" {
			b.Entries = append(b.Entries, e)
		}
	}
	switch {
	case b.Kind != contracts.PrivateNote && b.Kind != contracts.PrivateChecklist && b.Kind != contracts.PrivateTable,
		b.Kind != contracts.PrivateChecklist && len(b.Entries) > 0,
		b.Kind != contracts.PrivateTable && len(b.Rows) > 0,
		b.Title == "" && b.Text == "" && len(b.Entries) == 0 && len(b.Rows) == 0,
		utf8.RuneCountInString(b.Title) > MaxTitleRunes,
		utf8.RuneCountInString(b.Text) > MaxTextRunes,
		len(b.Entries) > MaxEntries,
		slices.ContainsFunc(b.Entries, func(e contracts.PrivateEntry) bool { return utf8.RuneCountInString(e.Text) > MaxEntryRunes }):
		return b, ErrItem
	}
	return b, nil
}

func (s *Store) stamp() string { return s.now().UTC().Format("2006-01-02T15:04:05.000000Z") }

// Create keeps a new item.
func (s *Store) Create(ctx context.Context, in contracts.PrivateItemInput) (contracts.PrivateItem, error) {
	person, err := me(ctx)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	b, err := checked(in)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	id := uuid.NewString()
	sealed, err := sealBody(key, b, person, id)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	now := s.stamp()
	res, err := s.db.ExecContext(ctx, `INSERT INTO private_items (id, person_id, sealed, created_at, updated_at)
		SELECT ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM private_items WHERE person_id = ?) < ?`, id, person, sealed, now, now, person, MaxItems)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return contracts.PrivateItem{}, ErrFull
	}
	return s.get(ctx, key, person, id)
}

func sealBody(key []byte, b body, person, id string) ([]byte, error) {
	plain, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	return seal(key, plain, about(person, id))
}

// Update replaces an item's contents. Without tags, or a table's rows, it
// keeps those it has.
func (s *Store) Update(ctx context.Context, id string, in contracts.PrivateItemInput) (contracts.PrivateItem, error) {
	person, err := me(ctx)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	key, err := s.key(ctx, person)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	noRows := in.Kind == contracts.PrivateTable && in.Rows == nil
	if in.Tags == nil || noRows {
		old, err := s.get(ctx, key, person, id)
		if err != nil {
			return contracts.PrivateItem{}, err
		}
		if in.Tags == nil {
			in.Tags = old.Tags
		}
		if noRows {
			in.Rows = old.Rows
		}
	}
	b, err := checked(in)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	sealed, err := sealBody(key, b, person, id)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE private_items SET sealed = ?, updated_at = ? WHERE id = ? AND person_id = ?`, sealed, s.stamp(), id, person)
	if err != nil {
		return contracts.PrivateItem{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return contracts.PrivateItem{}, ErrNotFound
	}
	return s.get(ctx, key, person, id)
}

// Delete removes items for good, and returns how many there were. Like
// reading them, it needs them unlocked.
func (s *Store) Delete(ctx context.Context, ids ...string) (int, error) {
	person, err := me(ctx)
	if err != nil {
		return 0, err
	}
	if _, err := s.key(ctx, person); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	gone := 0
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `DELETE FROM private_items WHERE id = ? AND person_id = ?`, id, person)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		gone += int(n)
	}
	return gone, tx.Commit()
}
