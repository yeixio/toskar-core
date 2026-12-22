package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Moving to a new computer (#1581): the new one stages the old one's data as
// it would a backup, and EditStaged fits it to its new home. The old one
// then sets its own data aside and starts fresh, so two computers never run
// as the same Toskar; TakeBack undoes that.

const (
	movedPrefix   = "moved-"
	moveAwayFile  = ".move-away.json" // asks for SetAsideMoved at the next start
	movedNoteFile = ".moved.json"     // says where this computer's data went
)

// keptBack reports a top-level entry that is data put aside or on its way,
// not this Toskar's own.
func keptBack(top string) bool {
	for _, p := range []string{"pre-restore-", ".restore-", movedPrefix} {
		if strings.HasPrefix(top, p) {
			return true
		}
	}
	return top == moveAwayFile || top == movedNoteFile
}

// Moved is where a computer's Toskar moved to, and the folder its data is
// kept in here.
type Moved struct {
	To     string    `json:"to"`
	At     time.Time `json:"at"`
	Folder string    `json:"folder,omitempty"`
}

// MoveAway asks for this computer's data to be set aside at the next start.
func MoveAway(dataDir string, m Moved) error {
	return writeJSON(filepath.Join(dataDir, moveAwayFile), m)
}

// SetAsideMoved sets this computer's data aside when MoveAway asked for it,
// before anything has it open. Models, runtimes and what else a backup
// leaves out stay where they are.
func SetAsideMoved(dataDir string) (bool, error) {
	var m Moved
	if ok, err := readJSON(filepath.Join(dataDir, moveAwayFile), &m); err != nil || !ok {
		return false, err
	}
	m.Folder = movedPrefix + m.At.UTC().Format("20060102-150405")
	aside := filepath.Join(dataDir, m.Folder)
	if err := os.MkdirAll(aside, 0o700); err != nil {
		return false, err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if skipped[e.Name()] || keptBack(e.Name()) {
			continue
		}
		if err := os.Rename(filepath.Join(dataDir, e.Name()), filepath.Join(aside, e.Name())); err != nil {
			return false, err
		}
	}
	if err := writeJSON(filepath.Join(dataDir, movedNoteFile), m); err != nil {
		return false, err
	}
	// Last: a start cut short above finishes the job at the next one.
	return true, os.Remove(filepath.Join(dataDir, moveAwayFile))
}

// MovedAway is where this computer's Toskar moved to, if it did.
func MovedAway(dataDir string) (Moved, bool) {
	var m Moved
	ok, err := readJSON(filepath.Join(dataDir, movedNoteFile), &m)
	return m, ok && err == nil
}

// TakeBack stages the data set aside when this computer's Toskar moved, to
// be this computer's again at the next start.
func TakeBack(dataDir string) error {
	m, ok := MovedAway(dataDir)
	if !ok || !strings.HasPrefix(m.Folder, movedPrefix) || filepath.Base(m.Folder) != m.Folder {
		return errors.New("nothing was moved from this computer")
	}
	aside := filepath.Join(dataDir, m.Folder)
	if _, err := os.Stat(aside); err != nil {
		return fmt.Errorf("the folder %s is gone", aside)
	}
	if err := writeJSON(filepath.Join(aside, stagedManifest), Manifest{Format: Format, CreatedAt: m.At}); err != nil {
		return err
	}
	if err := Unstage(dataDir); err != nil {
		return err
	}
	if err := os.Rename(aside, filepath.Join(dataDir, stagedDir)); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dataDir, movedNoteFile))
}

// StagedEdit fits staged data to the computer it moved to.
type StagedEdit struct {
	// ModelPaths are the models' files here, by model.
	ModelPaths map[string]string
	// ForgetNode is this computer as the old one knew it, a paired computer
	// it now takes the place of.
	ForgetNode string
	// Config replaces settings that belong to the computer, not to Toskar's
	// data, such as folders and ports.
	Config map[string]any
}

// EditStaged changes the staged backup before it's applied.
func EditStaged(ctx context.Context, dataDir string, e StagedEdit) error {
	staged := filepath.Join(dataDir, stagedDir)
	file := filepath.Join(staged, "config.json")
	cfg := map[string]any{}
	if _, err := readJSON(file, &cfg); err != nil {
		return err
	}
	for k, v := range e.Config {
		cfg[k] = v
	}
	if err := writeJSON(file, cfg); err != nil {
		return err
	}

	path := filepath.Join(staged, dbName)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("the other computer's database is missing: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+uriPath(path)+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for id, p := range e.ModelPaths {
		if _, err := tx.ExecContext(ctx, `UPDATE installed_models SET path = ? WHERE model_id = ?`, p, id); err != nil {
			return err
		}
	}
	for _, q := range []string{`DELETE FROM node_trust WHERE node_id = ?`, `DELETE FROM nodes WHERE id = ? AND is_local = 0`} {
		if _, err := tx.ExecContext(ctx, q, e.ForgetNode); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func readJSON(file string, v any) (bool, error) {
	body, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(body, v)
}

func writeJSON(file string, v any) error {
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, body, 0o600)
}
