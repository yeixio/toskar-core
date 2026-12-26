// Package access keeps the access record (#232): who signed in, opened,
// changed, or deleted what, for workplaces that have to be able to tell. It
// holds names and IDs, never what a chat, file, or memory says.
package access

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// What a person did. Each has text in i18n/locales/*/settings.json.
const (
	SignedIn         = "signed_in"
	SignInFailed     = "sign_in_failed"
	SignedOut        = "signed_out"
	PasswordChanged  = "password_changed"
	ChatOpened       = "chat_opened"
	ChatDeleted      = "chat_deleted"
	ChatShared       = "chat_shared"
	FileOpened       = "file_opened"
	FileDeleted      = "file_deleted"
	KnowledgeOpened  = "knowledge_opened"
	KnowledgeChanged = "knowledge_changed"
	KnowledgeDeleted = "knowledge_deleted"
	MemoryChanged    = "memory_changed"
	MemoryDeleted    = "memory_deleted"
	Exported         = "exported"
	Backup           = "backup"
	SettingsChanged  = "settings_changed"
	NothingLeaves    = "nothing_leaves"
	PeopleChanged    = "people_changed"
	KeysChanged      = "keys_changed"
	ServicesChanged  = "services_changed"
	RecordsDeleted   = "records_deleted"
	RecordOpened     = "record_opened"
	RecordChanged    = "record_changed"
)

// Actions is every action, in the order a list to choose from shows them.
var Actions = []string{
	SignedIn, SignInFailed, SignedOut, PasswordChanged,
	ChatOpened, ChatDeleted, ChatShared, FileOpened, FileDeleted,
	KnowledgeOpened, KnowledgeChanged, KnowledgeDeleted, MemoryChanged, MemoryDeleted,
	Exported, Backup, SettingsChanged, NothingLeaves, PeopleChanged, KeysChanged, ServicesChanged,
	RecordsDeleted, RecordOpened, RecordChanged,
}

// Again is how long opening the same thing again isn't a new entry, since a
// page that's open asks for its chat over and over.
const Again = 15 * time.Minute

// opens are the actions Again is for.
var opens = map[string]bool{ChatOpened: true, FileOpened: true, KnowledgeOpened: true, RecordOpened: true}

// Entry is one thing a person did.
type Entry struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	PersonID string    `json:"person_id,omitempty"`
	// Person is their name then.
	Person string `json:"person,omitempty"`
	// Via is how Toskar knew them: session, api_key, or this_computer.
	Via     string `json:"via,omitempty"`
	Address string `json:"address,omitempty"`
	Action  string `json:"action"`
	// Target is what it was done to: an ID, a name, or the settings' keys.
	Target string `json:"target,omitempty"`
}

// maxTarget caps a target's length.
const maxTarget = 300

// Log is the access record in the database.
type Log struct {
	db     *sql.DB
	now    func() time.Time
	mu     sync.Mutex
	opened map[string]time.Time
}

// New is the access record in db.
func New(db *sql.DB) *Log {
	return &Log{db: db, now: time.Now, opened: map[string]time.Time{}}
}

// timeFormat sorts as text.
const timeFormat = "2006-01-02T15:04:05.000Z"

// Add adds e, now. Opening the same thing again within Again adds nothing.
func (l *Log) Add(ctx context.Context, e Entry) error {
	e.Target = strings.TrimSpace(e.Target)
	if utf8.RuneCountInString(e.Target) > maxTarget {
		e.Target = string([]rune(e.Target)[:maxTarget]) + "…"
	}
	now := l.now()
	key := ""
	if opens[e.Action] {
		key = strings.Join([]string{e.PersonID, e.Via, e.Address, e.Action, e.Target}, "\x00")
		if l.lately(key, now) {
			return nil
		}
	}
	// Kept even when the person closes the page right after.
	_, err := l.db.ExecContext(context.WithoutCancel(ctx),
		`INSERT INTO access_record (at, person_id, person, via, address, action, target) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now.UTC().Format(timeFormat), e.PersonID, e.Person, e.Via, e.Address, e.Action, e.Target)
	if err == nil && key != "" {
		l.mu.Lock()
		l.opened[key] = now
		l.mu.Unlock()
	}
	return err
}

func (l *Log) lately(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, at := range l.opened {
		if now.Sub(at) >= Again {
			delete(l.opened, k)
		}
	}
	_, ok := l.opened[key]
	return ok
}

// Filter narrows a list.
type Filter struct {
	PersonID string
	Action   string
	// Before lists only entries older than this ID; 0 starts at the newest.
	Before int64
	Limit  int
}

// MaxLimit is the most entries one list has.
const MaxLimit = 500

// List is the entries f asks for, newest first.
func (l *Log) List(ctx context.Context, f Filter) ([]Entry, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	f.Limit = min(f.Limit, MaxLimit)
	q, args := `SELECT id, at, person_id, person, via, address, action, target FROM access_record WHERE 1=1`, []any{}
	if f.PersonID != "" {
		q, args = q+` AND person_id = ?`, append(args, f.PersonID)
	}
	if f.Action != "" {
		q, args = q+` AND action = ?`, append(args, f.Action)
	}
	if f.Before > 0 {
		q, args = q+` AND id < ?`, append(args, f.Before)
	}
	rows, err := l.db.QueryContext(ctx, q+` ORDER BY id DESC LIMIT ?`, append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var at string
		if err := rows.Scan(&e.ID, &at, &e.PersonID, &e.Person, &e.Via, &e.Address, &e.Action, &e.Target); err != nil {
			return nil, err
		}
		if e.At, err = time.Parse(timeFormat, at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Sweep removes entries from before cutoff, and says how many.
func (l *Log) Sweep(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := l.db.ExecContext(ctx, `DELETE FROM access_record WHERE at < ?`, cutoff.UTC().Format(timeFormat))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
