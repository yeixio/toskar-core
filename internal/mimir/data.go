package mimir

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
)

// Asking questions of data (#1372): a database source, or a spreadsheet or
// CSV source loaded into an in-memory SQLite, answers read-only SQL the
// model writes. Meanings people gave for words in a source are kept, so the
// next question uses them.

// Data limits.
const (
	dataMaxRows    = 200
	dataMaxTables  = 40
	dataSampleRows = 3
	dataTimeout    = 30 * time.Second
)

// DataTable is a table or view, its columns, and a few rows.
type DataTable struct {
	Name    string     `json:"name"`
	Columns []string   `json:"columns"`
	Types   []string   `json:"types,omitempty"`
	Sample  [][]string `json:"sample,omitempty"`
}

// DataResult is what a query returned.
type DataResult struct {
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
}

// Meaning is what a word means in a source.
type Meaning struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	Term      string    `json:"term"`
	Meaning   string    `json:"meaning"`
	CreatedAt time.Time `json:"created_at"`
}

// MeaningVersion is what a word meant before it was changed or forgotten
// (#1587).
type MeaningVersion struct {
	ID        string    `json:"id"`
	Term      string    `json:"term"`
	Meaning   string    `json:"meaning"`
	Forgotten bool      `json:"forgotten,omitempty"`
	ChangedAt time.Time `json:"changed_at"`
}

// maxMeaningVersions is how many earlier meanings a word keeps.
const maxMeaningVersions = 20

// DataConn is an open, read-only connection to one source's data.
type DataConn struct {
	Dialect string
	db      *sql.DB
	tx      *sql.Tx
	redact  func(error) error
}

// Queryable reports whether questions can be asked of a source with SQL:
// a database, or a file source with tables (spreadsheets, CSV).
func Queryable(src Source) bool {
	if src.Kind == KindDatabase {
		return src.Remote != nil
	}
	if src.Kind != KindPath && src.Kind != KindText {
		return false
	}
	name := strings.ToLower(src.Filename + " " + src.Path)
	for _, ext := range []string{".csv", ".tsv", ".xlsx"} {
		if strings.Contains(name, ext) {
			return true
		}
	}
	return false
}

// OpenData opens a source's data read-only. Close it when done.
func (s *Store) OpenData(ctx context.Context, id string) (*DataConn, error) {
	src, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !Queryable(src) {
		return nil, fmt.Errorf("%s has no tables to query", src.Name)
	}
	if src.Kind == KindDatabase {
		return s.openDatabase(ctx, src)
	}
	return openTables(ctx, src)
}

func (s *Store) openDatabase(ctx context.Context, src Source) (*DataConn, error) {
	sec, err := s.readSecret(src.ID)
	if err != nil {
		return nil, err
	}
	r := *src.Remote
	driver, dsn, readOnlyTx := "", "", true
	switch r.Driver {
	case DriverSQLite:
		driver, dsn, readOnlyTx = "sqlite", "file:"+store.FileURIPath(filepath.ToSlash(r.Database))+"?mode=ro", false
	case DriverPostgres:
		driver, dsn = "pgx", sec.ConnectionString
	case DriverMySQL:
		driver, dsn = "mysql", sec.ConnectionString
	default:
		return nil, fmt.Errorf("unknown driver %q", r.Driver)
	}
	if s.Reached != nil {
		if to := remoteDestination(src); to != "" {
			s.Reached(ctx, to, "asked a question of the data source "+src.Name)
		}
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, redact(err, sec)
	}
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnlyTx})
	if err != nil {
		db.Close()
		return nil, redact(fmt.Errorf("cannot connect: %w", err), sec)
	}
	return &DataConn{Dialect: r.Driver, db: db, tx: tx, redact: func(e error) error { return redact(e, sec) }}, nil
}

// openTables loads a file source's tables into an in-memory SQLite, one
// table per sheet or file, numbers stored as numbers so sums work.
func openTables(ctx context.Context, src Source) (*DataConn, error) {
	docs, err := readSource(src.file, nil)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	used := map[string]bool{}
	tables := 0
	for _, d := range docs {
		if len(d.Header) == 0 || tables == dataMaxTables {
			continue
		}
		tables++
		name := uniqueName(sqlName(strings.TrimSuffix(filepath.Base(d.Name), filepath.Ext(d.Name))), used)
		cols := make([]string, len(d.Header))
		seen := map[string]bool{}
		for i, h := range d.Header {
			c := sqlName(h)
			if c == "" {
				c = fmt.Sprintf("column_%d", i+1)
			}
			cols[i] = uniqueName(c, seen)
		}
		quoted := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = `"` + c + `"`
		}
		if _, err := db.ExecContext(ctx, `CREATE TABLE "`+name+`" (`+strings.Join(quoted, ", ")+`)`); err != nil {
			db.Close()
			return nil, err
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
		ins, err := db.PrepareContext(ctx, `INSERT INTO "`+name+`" VALUES (`+marks+`)`)
		if err != nil {
			db.Close()
			return nil, err
		}
		for _, row := range d.Rows {
			vals := make([]any, len(cols))
			for i := range cols {
				if i < len(row) {
					vals[i] = cellValue(row[i])
				}
			}
			if _, err := ins.ExecContext(ctx, vals...); err != nil {
				ins.Close()
				db.Close()
				return nil, err
			}
		}
		ins.Close()
	}
	if tables == 0 {
		db.Close()
		return nil, fmt.Errorf("%s has no tables", src.Name)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		db.Close()
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &DataConn{Dialect: DriverSQLite, db: db, tx: tx, redact: func(e error) error { return e }}, nil
}

var nonName = regexp.MustCompile(`[^a-z0-9_]+`)

func sqlName(s string) string {
	n := strings.Trim(nonName.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "_"), "_")
	if n != "" && n[0] >= '0' && n[0] <= '9' {
		n = "t_" + n
	}
	return n
}

func uniqueName(n string, used map[string]bool) string {
	if n == "" {
		n = "data"
	}
	out := n
	for i := 2; used[out]; i++ {
		out = fmt.Sprintf("%s_%d", n, i)
	}
	used[out] = true
	return out
}

// cellValue stores a number as a number and anything else as text. A
// number written with a leading zero, such as a ZIP code, stays text.
func cellValue(s string) any {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	plain := strings.ReplaceAll(t, ",", "")
	digits := strings.TrimPrefix(plain, "-")
	if len(digits) > 1 && digits[0] == '0' && digits[1] != '.' {
		return s
	}
	if i, err := strconv.ParseInt(plain, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(plain, 64); err == nil {
		return f
	}
	return s
}

// Close ends the connection.
func (c *DataConn) Close() error {
	_ = c.tx.Rollback()
	return c.db.Close()
}

// Schema lists the tables and views, their columns, and a few rows each.
func (c *DataConn) Schema(ctx context.Context) ([]DataTable, error) {
	ctx, cancel := context.WithTimeout(ctx, dataTimeout)
	defer cancel()
	var q string
	switch c.Dialect {
	case DriverSQLite:
		q = `SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name`
	case DriverPostgres:
		q = `SELECT table_schema || '.' || table_name FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema') ORDER BY 1`
	case DriverMySQL:
		q = `SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY 1`
	}
	names, err := c.strings(ctx, q)
	if err != nil {
		return nil, c.redact(err)
	}
	if len(names) > dataMaxTables {
		names = names[:dataMaxTables]
	}
	out := make([]DataTable, 0, len(names))
	for _, n := range names {
		res, err := c.run(ctx, "SELECT * FROM "+c.quote(n)+" LIMIT "+strconv.Itoa(dataSampleRows), dataSampleRows)
		if err != nil {
			continue
		}
		out = append(out, DataTable{Name: n, Columns: res.Columns, Sample: res.Rows})
	}
	return out, nil
}

func (c *DataConn) quote(name string) string {
	q := `"`
	if c.Dialect == DriverMySQL {
		q = "`"
	}
	parts := strings.Split(name, ".")
	for i, p := range parts {
		parts[i] = q + strings.ReplaceAll(p, q, q+q) + q
	}
	return strings.Join(parts, ".")
}

func (c *DataConn) strings(ctx context.Context, q string) ([]string, error) {
	rows, err := c.tx.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Query runs one read-only SELECT and returns at most maxRows rows.
func (c *DataConn) Query(ctx context.Context, q string, maxRows int) (DataResult, error) {
	q = strings.TrimSpace(q)
	if err := checkReadOnlyQuery(q); err != nil {
		return DataResult{}, err
	}
	if maxRows <= 0 || maxRows > dataMaxRows {
		maxRows = dataMaxRows
	}
	ctx, cancel := context.WithTimeout(ctx, dataTimeout)
	defer cancel()
	res, err := c.run(ctx, strings.TrimRight(q, "; \n"), maxRows)
	return res, c.redact(err)
}

func (c *DataConn) run(ctx context.Context, q string, maxRows int) (DataResult, error) {
	rows, err := c.tx.QueryContext(ctx, q)
	if err != nil {
		return DataResult{}, fmt.Errorf("the query failed: %w", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return DataResult{}, err
	}
	out := DataResult{Columns: cols, Rows: [][]string{}}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(out.Rows) == maxRows {
			out.Truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return DataResult{}, err
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = cellText(v)
		}
		out.Rows = append(out.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return DataResult{}, fmt.Errorf("the query failed: %w", err)
	}
	return out, nil
}

// Meanings are what words mean in a source, oldest first.
func (s *Store) Meanings(ctx context.Context, sourceID string) ([]Meaning, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, source_id, term, meaning, created_at FROM data_meanings WHERE source_id = ? ORDER BY created_at, term`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Meaning{}
	for rows.Next() {
		var m Meaning
		var at string
		if err := rows.Scan(&m.ID, &m.SourceID, &m.Term, &m.Meaning, &at); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", at)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Remember keeps what a word means in a source, replacing what it meant.
func (s *Store) Remember(ctx context.Context, sourceID, term, meaning string) (Meaning, error) {
	term, meaning = strings.TrimSpace(term), strings.TrimSpace(meaning)
	if term == "" || meaning == "" {
		return Meaning{}, errors.New("give the word and what it means")
	}
	if len([]rune(term)) > 100 || len([]rune(meaning)) > 1000 {
		return Meaning{}, errors.New("keep the word under 100 characters and its meaning under 1000")
	}
	if _, err := s.Get(ctx, sourceID); err != nil {
		return Meaning{}, err
	}
	// What it meant before is kept as a version (#1587).
	if err := s.keepMeaningVersion(ctx, sourceID, term, meaning, false); err != nil {
		return Meaning{}, err
	}
	id := uuid.NewString()
	_, err := s.db.ExecContext(ctx, `INSERT INTO data_meanings (id, source_id, term, meaning, person_id) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (source_id, term) DO UPDATE SET meaning = excluded.meaning, person_id = excluded.person_id, created_at = datetime('now')`,
		id, sourceID, term, meaning, auth.PersonID(ctx))
	if err != nil {
		return Meaning{}, err
	}
	// A word saved before keeps its id, so read back what was stored.
	m := Meaning{SourceID: sourceID, Term: term, Meaning: meaning, CreatedAt: time.Now().UTC()}
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM data_meanings WHERE source_id = ? AND term = ?`, sourceID, term).Scan(&m.ID); err != nil {
		return Meaning{}, err
	}
	return m, nil
}

// Forget removes a meaning. What it meant is kept as a version, so saving
// the word again shows it.
func (s *Store) Forget(ctx context.Context, sourceID, id string) error {
	var term string
	err := s.db.QueryRowContext(ctx, `SELECT term FROM data_meanings WHERE source_id = ? AND id = ?`, sourceID, id).Scan(&term)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.keepMeaningVersion(ctx, sourceID, term, "", true); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM data_meanings WHERE source_id = ? AND id = ?`, sourceID, id)
	return err
}

// keepMeaningVersion keeps what term means now as a version, unless it
// isn't saved or already means next. Only the newest versions are kept.
func (s *Store) keepMeaningVersion(ctx context.Context, sourceID, term, next string, forgotten bool) error {
	var was, person string
	err := s.db.QueryRowContext(ctx, `SELECT meaning, person_id FROM data_meanings WHERE source_id = ? AND term = ?`, sourceID, term).Scan(&was, &person)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !forgotten && was == next) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO data_meaning_versions (id, source_id, term, meaning, person_id, forgotten) VALUES (?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), sourceID, term, was, person, forgotten); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM data_meaning_versions WHERE source_id = ? AND term = ? AND id NOT IN
		(SELECT id FROM data_meaning_versions WHERE source_id = ? AND term = ? ORDER BY changed_at DESC, rowid DESC LIMIT ?)`,
		sourceID, term, sourceID, term, maxMeaningVersions)
	return err
}

// MeaningVersions are what a word meant before, newest first.
func (s *Store) MeaningVersions(ctx context.Context, sourceID, term string) ([]MeaningVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, term, meaning, forgotten, changed_at FROM data_meaning_versions
		WHERE source_id = ? AND term = ? ORDER BY changed_at DESC, rowid DESC`, sourceID, strings.TrimSpace(term))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MeaningVersion{}
	for rows.Next() {
		var v MeaningVersion
		var at string
		if err := rows.Scan(&v.ID, &v.Term, &v.Meaning, &v.Forgotten, &at); err != nil {
			return nil, err
		}
		v.ChangedAt, _ = time.Parse("2006-01-02 15:04:05", at)
		out = append(out, v)
	}
	return out, rows.Err()
}
