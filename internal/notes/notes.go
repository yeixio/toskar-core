// Package notes keeps each person's notes: what they typed or recorded, and
// the transcript, summary, key points, and action items made from it on
// their own computers. They're apart from private items (#453), which no
// model reads.
package notes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const (
	MaxTitleRunes = 200
	MaxTextRunes  = 100_000
	MaxNotes      = 5000
	MaxItems      = 200
	MaxItemRunes  = 1000
	// previewRunes is how much of its text a list shows of a note.
	previewRunes = 200
)

var (
	ErrNotFound = contracts.NewError("NOTE_NOT_FOUND", nil, errors.New("there's no such note"))
	ErrTooLong  = contracts.Errorf("NOTE_TOO_LONG", map[string]any{"title": MaxTitleRunes, "text": MaxTextRunes}, "a note holds a title of up to %d characters and up to %d characters of text", MaxTitleRunes, MaxTextRunes)
	ErrFull     = contracts.Errorf("NOTE_FULL", map[string]any{"max": MaxNotes}, "there can be %d notes; delete some first", MaxNotes)
	ErrBusy     = contracts.NewError("NOTE_BUSY", nil, errors.New("this note is still being worked on"))
	ErrRecorded = contracts.NewError("NOTE_RECORDED", nil, errors.New("this note already has a recording; make another note"))
	ErrEmpty    = contracts.NewError("NOTE_EMPTY", nil, errors.New("there's nothing in this note to summarize yet"))
	ErrSilent   = contracts.NewError("NOTE_SILENT", nil, errors.New("no words were heard in the recording"))
	ErrNotAudio = contracts.NewError("NOTE_NOT_AUDIO", nil, errors.New("a note is recorded from an audio file"))
	ErrStopped  = contracts.NewError("NOTE_FAILED", nil, errors.New("the note couldn't be finished"))
)

// Store keeps notes in the daemon database. Every call is about the notes
// of the person asking, but for Next.
type Store struct {
	db  *sql.DB
	now func() time.Time
	// Label is what the speaker numbered n is called until the person names
	// them, in the App language.
	Label func(ctx context.Context, n int) string
}

// NewStore returns a store of notes.
func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

func (s *Store) stamp() string { return s.now().UTC().Format("2006-01-02T15:04:05.000000Z") }

// label is Label for the person in ctx.
func (s *Store) label(ctx context.Context) func(int) string {
	if s.Label == nil {
		return defaultLabel
	}
	return func(n int) string { return s.Label(ctx, n) }
}

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

const columns = `id, title, text, recording_id, seconds, language, transcript, heard_to, summary, key_points, action_items, status, error, created_at, updated_at, speakers`

// scan reads a note, and how far its recording is written out.
func scan(row interface{ Scan(...any) error }) (contracts.Note, float64, error) {
	var n contracts.Note
	var heard float64
	var transcript, points, items, failure, created, updated, speakers string
	if err := row.Scan(&n.ID, &n.Title, &n.Text, &n.RecordingID, &n.Seconds, &n.Language, &transcript, &heard,
		&n.Summary, &points, &items, &n.Status, &failure, &created, &updated, &speakers); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return contracts.Note{}, 0, err
	}
	_ = json.Unmarshal([]byte(transcript), &n.Transcript)
	_ = json.Unmarshal([]byte(points), &n.KeyPoints)
	_ = json.Unmarshal([]byte(items), &n.ActionItems)
	_ = json.Unmarshal([]byte(speakers), &n.Speakers)
	if n.KeyPoints == nil {
		n.KeyPoints = []string{}
	}
	if n.ActionItems == nil {
		n.ActionItems = []contracts.NoteActionItem{}
	}
	if failure != "" {
		n.Error = &contracts.ErrorBody{}
		_ = json.Unmarshal([]byte(failure), n.Error)
	}
	if n.Seconds > 0 && n.Status == contracts.NoteTranscribing {
		n.Progress = min(heard/n.Seconds, 1)
		if heard < 0 {
			n.Progress = 1
		}
	}
	n.CreatedAt, n.UpdatedAt = parseTime(created), parseTime(updated)
	return n, heard, nil
}

// likeEscaper makes text match itself in LIKE … ESCAPE '\'.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// List is the person's notes, newest change first, without transcripts and
// with only the start of their text. With query, only those with every word
// of it.
func (s *Store) List(ctx context.Context, query string) ([]contracts.Note, error) {
	where, args := `person_id = ?`, []any{auth.PersonID(ctx)}
	for _, word := range strings.Fields(query) {
		where += ` AND (title || ' ' || text || ' ' || summary || ' ' || key_points || ' ' || action_items || ' ' || transcript || ' ' || speakers) LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscaper.Replace(word)+"%")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE `+where+` ORDER BY updated_at DESC, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, label := []contracts.Note{}, s.label(ctx)
	for rows.Next() {
		n, _, err := scan(rows)
		if err != nil {
			return nil, err
		}
		eachText(&n, func(text string) string { return withNames(text, n.Speakers, label) })
		n.Transcript = nil
		if utf8.RuneCountInString(n.Text) > previewRunes {
			n.Text = string([]rune(n.Text)[:previewRunes]) + "…"
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Get is one of the person's notes.
func (s *Store) Get(ctx context.Context, id string) (contracts.Note, error) {
	n, _, err := s.read(ctx, id)
	return n, err
}

func (s *Store) read(ctx context.Context, id string) (contracts.Note, float64, error) {
	n, heard, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM notes WHERE id = ? AND person_id = ?`, id, auth.PersonID(ctx)))
	label := s.label(ctx)
	eachText(&n, func(text string) string { return withNames(text, n.Speakers, label) })
	return n, heard, err
}

func check(title, text string) error {
	if utf8.RuneCountInString(title) > MaxTitleRunes || utf8.RuneCountInString(text) > MaxTextRunes {
		return ErrTooLong
	}
	return nil
}

// oneLine is text on one line.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// Create makes a note. It can be empty, to record into.
func (s *Store) Create(ctx context.Context, title, text string) (contracts.Note, error) {
	title = oneLine(title)
	if err := check(title, text); err != nil {
		return contracts.Note{}, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes WHERE person_id = ?`, auth.PersonID(ctx)).Scan(&count); err != nil {
		return contracts.Note{}, err
	}
	if count >= MaxNotes {
		return contracts.Note{}, ErrFull
	}
	id, at := uuid.NewString(), s.stamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO notes (id, person_id, title, text, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, auth.PersonID(ctx), title, text, at, at); err != nil {
		return contracts.Note{}, err
	}
	return s.Get(ctx, id)
}

// set changes columns of one note, when where, if any, holds too. It
// reports ErrNotFound when no note was changed.
func (s *Store) set(ctx context.Context, id, columns, where string, args ...any) error {
	query := `UPDATE notes SET ` + columns + ` WHERE id = ? AND person_id = ?`
	if where != "" {
		query += ` AND ` + where
	}
	res, err := s.db.ExecContext(ctx, query, append(args, id, auth.PersonID(ctx))...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Update changes what patch gives.
func (s *Store) Update(ctx context.Context, id string, patch contracts.NotePatch) (contracts.Note, error) {
	columns, args := []string{}, []any{}
	n, err := s.Get(ctx, id)
	if err != nil {
		return contracts.Note{}, err
	}
	if patch.Speakers != nil {
		names := make([]string, len(n.Speakers))
		for i := range min(len(names), len(*patch.Speakers)) {
			names[i] = oneLine((*patch.Speakers)[i])
			if utf8.RuneCountInString(names[i]) > MaxNameRunes {
				return contracts.Note{}, ErrTooLong
			}
		}
		columns, args = append(columns, `speakers = ?`), append(args, asJSON(names))
	}
	if patch.Title != nil {
		title := oneLine(*patch.Title)
		if err := check(title, ""); err != nil {
			return contracts.Note{}, err
		}
		columns, args = append(columns, `title = ?`), append(args, title)
	}
	if patch.Text != nil {
		if err := check("", *patch.Text); err != nil {
			return contracts.Note{}, err
		}
		columns, args = append(columns, `text = ?`), append(args, *patch.Text)
	}
	if patch.ActionItems != nil {
		items := []contracts.NoteActionItem{}
		for _, it := range *patch.ActionItems {
			if it.Text = oneLine(it.Text); it.Text == "" {
				continue
			}
			if utf8.RuneCountInString(it.Text) > MaxItemRunes || len(items) == MaxItems {
				return contracts.Note{}, ErrTooLong
			}
			items = append(items, it)
		}
		for i := range items {
			items[i].Text = withMarks(items[i].Text, n.Speakers, s.label(ctx))
		}
		columns, args = append(columns, `action_items = ?`), append(args, asJSON(items))
	}
	if len(columns) > 0 {
		columns, args = append(columns, `updated_at = ?`), append(args, s.stamp())
		if err := s.set(ctx, id, strings.Join(columns, ", "), "", args...); err != nil {
			return contracts.Note{}, err
		}
	}
	return s.Get(ctx, id)
}

// turns is who speaks when in a note's recording, and whether that was
// looked for.
func (s *Store) turns(ctx context.Context, id string) ([]Turn, bool, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT turns FROM notes WHERE id = ? AND person_id = ?`, id, auth.PersonID(ctx)).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return nil, false, err
	}
	var out []Turn
	_ = json.Unmarshal([]byte(raw), &out)
	return out, raw != "", nil
}

// Delete removes a note and answers what it was, so its recording can go
// too.
func (s *Store) Delete(ctx context.Context, id string) (contracts.Note, error) {
	n, err := s.Get(ctx, id)
	if err != nil {
		return contracts.Note{}, err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM notes WHERE id = ? AND person_id = ?`, id, auth.PersonID(ctx))
	return n, err
}

// DeleteAll removes the person's notes. Their recordings are files, which
// go with the person's other files.
func (s *Store) DeleteAll(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM notes WHERE person_id = ?`, auth.PersonID(ctx))
	return err
}

const idle = `status IN ('', 'failed')`

// Record gives a note its recording, and queues it.
func (s *Store) Record(ctx context.Context, id, recordingID string) error {
	n, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if n.RecordingID != "" || len(n.Transcript) > 0 {
		return ErrRecorded
	}
	at := s.stamp()
	err = s.set(ctx, id, `recording_id = ?, status = ?, error = '', queued_at = ?, updated_at = ?`, idle+` AND recording_id = ''`,
		recordingID, contracts.NoteWaiting, at, at)
	if errors.Is(err, ErrNotFound) {
		return ErrBusy
	}
	return err
}

// Forget takes the recording off a note, keeping what was made from it,
// and answers its file.
func (s *Store) Forget(ctx context.Context, id string) (string, error) {
	n, err := s.Get(ctx, id)
	if err != nil || n.RecordingID == "" {
		return "", err
	}
	err = s.set(ctx, id, `recording_id = '', updated_at = ?`, idle, s.stamp())
	if errors.Is(err, ErrNotFound) {
		return "", ErrBusy
	}
	return n.RecordingID, err
}

// Queue asks for a note's summary, and first for the rest of its transcript
// when that isn't finished.
func (s *Store) Queue(ctx context.Context, id string) error {
	n, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if n.RecordingID == "" && len(n.Transcript) == 0 && strings.TrimSpace(n.Text) == "" {
		return ErrEmpty
	}
	err = s.set(ctx, id, `status = ?, error = '', queued_at = ?`, idle, contracts.NoteWaiting, s.stamp())
	if errors.Is(err, ErrNotFound) {
		return ErrBusy
	}
	return err
}

// Next is the note that has waited longest, whoever's it is, and that
// person's id. One being worked on when Toskar stopped is still in line.
func (s *Store) Next(ctx context.Context) (id, personID string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id, person_id FROM notes WHERE status IN ('waiting', 'transcribing', 'summarizing') ORDER BY queued_at, id LIMIT 1`).Scan(&id, &personID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return id, personID, err == nil, err
}

// Drop marks a note failed whoever's it is, for one whose person is gone.
func (s *Store) Drop(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE notes SET status = 'failed' WHERE id = ?`, id)
	return err
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
