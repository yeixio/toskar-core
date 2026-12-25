// Package usage counts how much Toskar is used each day (#344): requests by
// where they came from, and each model's tokens and speed. The counts hold no
// message, title, or search, so they stay after the run records they come
// from expire. Deleting the run records deletes them too.
package usage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/runlog"
)

// dayFormat is a day as it's stored.
const dayFormat = "2006-01-02"

// Store keeps the daily counts.
type Store struct {
	db  *sql.DB
	loc *time.Location
}

// New returns a store in db, whose days are this computer's.
func New(db *sql.DB) *Store { return &Store{db: db, loc: time.Local} }

// Day is one day's requests of one origin.
type Day struct {
	Day       string `json:"day"`
	Source    string `json:"source"`
	Client    string `json:"client,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	ProfileID string `json:"profile_id,omitempty"`
	Requests  int    `json:"requests"`
	Failed    int    `json:"failed,omitempty"`
	// Online are those that sent something off the person's own computers,
	// such as a web search.
	Online int `json:"online,omitempty"`
	// External are those a server outside Toskar answered, such as another
	// company's AI. They are online too.
	External int `json:"external,omitempty"`
}

// ModelDay is one model's day on one computer.
type ModelDay struct {
	Day              string  `json:"day"`
	ModelID          string  `json:"model_id"`
	Node             string  `json:"node,omitempty"`
	Requests         int     `json:"requests"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	SpeedSum         float64 `json:"-"`
	SpeedCount       int     `json:"-"`
	FirstMsSum       float64 `json:"-"`
	FirstMsCount     int     `json:"-"`
}

// Add counts a finished run. keyID is the API key that asked, or "".
func (s *Store) Add(ctx context.Context, r runlog.Run, keyID string) error {
	if s == nil || s.db == nil || r.ID == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.add(ctx, tx, r, keyID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) add(ctx context.Context, tx *sql.Tx, r runlog.Run, keyID string) error {
	online, external, err := wentOut(ctx, tx, r)
	if err != nil {
		return err
	}
	failed := 0
	if r.Status == runlog.StatusFailed {
		failed = 1
	}
	day := r.StartedAt.In(s.loc).Format(dayFormat)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO usage_days (day, source, client, key_id, profile_id, requests, failed, online, external) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)
		ON CONFLICT DO UPDATE SET requests = requests + 1, failed = failed + excluded.failed, online = online + excluded.online, external = external + excluded.external`,
		day, r.Source, r.Client, keyID, r.ProfileID, failed, online, external); err != nil {
		return err
	}
	// A model with two parts in a run, such as planning and answering, is
	// one request of it.
	type use struct{ model, node string }
	seen := map[use]bool{}
	for _, m := range r.Models {
		if m.Calls == 0 {
			continue // loaded, never asked
		}
		k, requests, speeds, firsts := use{m.ModelID, m.Node}, 0, 0, 0
		if !seen[k] {
			seen[k], requests = true, 1
		}
		if m.TokPerSec > 0 {
			speeds = 1
		}
		if m.FirstTokenMs > 0 {
			firsts = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO usage_models (day, model_id, node, requests, prompt_tokens, completion_tokens, speed_sum, speed_count, first_ms_sum, first_ms_count)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET requests = requests + excluded.requests, prompt_tokens = prompt_tokens + excluded.prompt_tokens,
				completion_tokens = completion_tokens + excluded.completion_tokens, speed_sum = speed_sum + excluded.speed_sum,
				speed_count = speed_count + excluded.speed_count, first_ms_sum = first_ms_sum + excluded.first_ms_sum,
				first_ms_count = first_ms_count + excluded.first_ms_count`,
			day, m.ModelID, m.Node, requests, m.PromptTokens, m.CompletionTokens, m.TokPerSec, speeds, m.FirstTokenMs, firsts); err != nil {
			return err
		}
	}
	return nil
}

// wentOut says, as 0 or 1, whether a run sent something off the person's own
// computers, and whether a server outside Toskar answered it. An automation's sends are recorded under the automation, not
// the run, so one that sent something while the run went on counts: a run
// is never called private when it may not have been.
func wentOut(ctx context.Context, tx *sql.Tx, r runlog.Run) (online, external int, err error) {
	end := time.Now()
	if r.CompletedAt != nil {
		end = *r.CompletedAt
	}
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) > 0, COALESCE(MAX(kind = ?), 0) FROM egress WHERE kind != ? AND (task_id = ?
			OR (? = ? AND task_id LIKE 'automation:%' AND julianday(at) BETWEEN julianday(?) AND julianday(?)))`,
		egress.ExternalServer, egress.PairedComputer, r.ID, r.Source, egress.SourceAutomation,
		r.StartedAt.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano)).Scan(&online, &external)
	return online, external, err
}

// Backfill counts the run records already here, the first time this version
// starts, so the first look at the counts isn't empty. It does nothing once
// there are counts.
func (s *Store) Backfill(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var any bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM usage_days)`).Scan(&any); err != nil || any {
		return err
	}
	// Read first, then write: there is one connection.
	rows, err := tx.QueryContext(ctx, `SELECT detail_json FROM runs WHERE completed_at IS NOT NULL`)
	if err != nil {
		return err
	}
	var runs []runlog.Run
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			_ = rows.Close()
			return err
		}
		var r runlog.Run
		if json.Unmarshal([]byte(raw), &r) == nil {
			runs = append(runs, r)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range runs {
		if err := s.add(ctx, tx, r, ""); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Between are the requests of the days from and to, both included, oldest
// first.
func (s *Store) Between(ctx context.Context, from, to time.Time) ([]Day, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT day, source, client, key_id, profile_id, requests, failed, online, external FROM usage_days
		WHERE day BETWEEN ? AND ? ORDER BY day, source, client, key_id, profile_id`, s.day(from), s.day(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Day{}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.Source, &d.Client, &d.KeyID, &d.ProfileID, &d.Requests, &d.Failed, &d.Online, &d.External); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ModelsBetween are the models' use on the days from and to, both included.
func (s *Store) ModelsBetween(ctx context.Context, from, to time.Time) ([]ModelDay, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT day, model_id, node, requests, prompt_tokens, completion_tokens, speed_sum, speed_count, first_ms_sum, first_ms_count
		FROM usage_models WHERE day BETWEEN ? AND ? ORDER BY day, model_id, node`, s.day(from), s.day(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelDay{}
	for rows.Next() {
		var m ModelDay
		if err := rows.Scan(&m.Day, &m.ModelID, &m.Node, &m.Requests, &m.PromptTokens, &m.CompletionTokens, &m.SpeedSum, &m.SpeedCount, &m.FirstMsSum, &m.FirstMsCount); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// First is the first day with a count, or the zero time without one.
func (s *Store) First(ctx context.Context) (time.Time, error) {
	var day sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(day) FROM usage_days`).Scan(&day); err != nil || !day.Valid {
		return time.Time{}, err
	}
	return time.ParseInLocation(dayFormat, day.String, s.loc)
}

func (s *Store) day(t time.Time) string { return t.In(s.loc).Format(dayFormat) }

// Clear deletes the counts.
func (s *Store) Clear(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM usage_days; DELETE FROM usage_models`)
	return err
}
