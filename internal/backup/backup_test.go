package backup

import (
	"archive/tar"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeDB(t *testing.T, path, value string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{"CREATE TABLE IF NOT EXISTS memo (v TEXT)", "DELETE FROM memo", "INSERT INTO memo VALUES ('" + value + "')"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func readDB(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow("SELECT v FROM memo").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBackupLeavesOutModelsAndRestoresWithoutLosingAnything(t *testing.T) {
	data := t.TempDir()
	makeDB(t, filepath.Join(data, "toskar.db"), "remember the milk")
	writeFile(t, filepath.Join(data, "secrets", "key"), "s3cret")
	writeFile(t, filepath.Join(data, "knowledge", "notes.md"), "notes")
	writeFile(t, filepath.Join(data, "models", "big.gguf"), "weights")
	writeFile(t, filepath.Join(data, "logs", "toskar.log"), "log")
	writeFile(t, filepath.Join(data, SpeedsFile), "[]")
	writeFile(t, filepath.Join(data, "training", "hf-cache", "x"), "cache")
	writeFile(t, filepath.Join(data, "config.json"), `{"data_dir":"/old/computer","api_port":7331}`)
	folder := filepath.Join(data, "my-backups")

	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	info, err := Create(context.Background(), Options{DataDir: data, Folder: folder, Passphrase: "correct horse", Version: "1.17.0", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "toskar-20261212-090000"+Ext {
		t.Fatalf("name %q", info.Name)
	}

	if _, err := Check(info.Path, "wrong"); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	var names []string
	err = Open(info.Path, "correct horse", nil, func(rel string, _ *tar.Header, _ io.Reader) error { names = append(names, rel); return nil })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"config.json", "knowledge/notes.md", "secrets/key", "toskar.db"}
	if len(names) != len(want) {
		t.Fatalf("files %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("files %v, want %v", names, want)
		}
	}

	// A new computer that already has a fresh Toskar.
	fresh := t.TempDir()
	makeDB(t, filepath.Join(fresh, "toskar.db"), "fresh install")
	writeFile(t, filepath.Join(fresh, "models", "other.gguf"), "kept")
	m, aside, err := Restore(info.Path, "correct horse", fresh, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.17.0" || m.Files != 4 {
		t.Fatalf("manifest %+v", m)
	}
	if got := readDB(t, filepath.Join(fresh, "toskar.db")); got != "remember the milk" {
		t.Fatalf("restored db holds %q", got)
	}
	if got := readDB(t, filepath.Join(aside, "toskar.db")); got != "fresh install" {
		t.Fatalf("set-aside db holds %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(fresh, "models", "other.gguf")); string(b) != "kept" {
		t.Fatal("restore touched models")
	}
	var cfg map[string]any
	b, _ := os.ReadFile(filepath.Join(fresh, "config.json"))
	_ = json.Unmarshal(b, &cfg)
	if _, ok := cfg["data_dir"]; ok || cfg["api_port"] != float64(7331) {
		t.Fatalf("config %v", cfg)
	}
}

func TestPruneKeepsTheNewest(t *testing.T) {
	data := t.TempDir()
	writeFile(t, filepath.Join(data, "a.txt"), "a")
	folder := t.TempDir()
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		at := base.Add(time.Duration(i) * 24 * time.Hour)
		if _, err := Create(context.Background(), Options{DataDir: data, Folder: folder, Passphrase: "p", Now: func() time.Time { return at }}); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(folder, "not-ours.txt"), "x")
	gone, err := Prune(folder, 2)
	if err != nil || len(gone) != 2 {
		t.Fatalf("pruned %v, %v", gone, err)
	}
	list, _ := List(folder)
	if len(list) != 2 || list[0].CreatedAt != base.Add(72*time.Hour) {
		t.Fatalf("left %+v", list)
	}
	if _, err := os.Stat(filepath.Join(folder, "not-ours.txt")); err != nil {
		t.Fatal("prune removed a file that isn't a backup")
	}
}

func TestSafeRel(t *testing.T) {
	for _, bad := range []string{"", "../x", "a/../../x", "/etc/passwd", `a\b`, "a//b"} {
		if safeRel(bad) {
			t.Errorf("%q passed", bad)
		}
	}
	if !safeRel("secrets/key") {
		t.Error("secrets/key failed")
	}
}

// A restore asked for while Toskar runs waits, unpacked and checked, for
// its next start, and touches nothing until then (#1581).
func TestStagedRestoreWaitsForTheNextStart(t *testing.T) {
	data := t.TempDir()
	makeDB(t, filepath.Join(data, "toskar.db"), "from the backup")
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	info, err := Create(context.Background(), Options{DataDir: data, Folder: t.TempDir(), Passphrase: "pw", Version: "1.17.0", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	running := t.TempDir()
	makeDB(t, filepath.Join(running, "toskar.db"), "in use")
	if _, err := Stage(info.Path, "wrong", running); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, ok := Staged(running); ok {
		t.Fatal("a failed stage left a backup waiting")
	}
	if _, err := Stage(info.Path, "pw", running); err != nil {
		t.Fatal(err)
	}
	if m, ok := Staged(running); !ok || !m.CreatedAt.Equal(now) {
		t.Fatalf("staged %+v %v", m, ok)
	}
	if got := readDB(t, filepath.Join(running, "toskar.db")); got != "in use" {
		t.Fatalf("staging changed the running data: %q", got)
	}
	applied, aside, err := ApplyStaged(running, now.Add(time.Hour))
	if err != nil || !applied || aside == "" {
		t.Fatalf("apply: %v %q %v", applied, aside, err)
	}
	if got := readDB(t, filepath.Join(running, "toskar.db")); got != "from the backup" {
		t.Fatalf("after the start: %q", got)
	}
	if got := readDB(t, filepath.Join(aside, "toskar.db")); got != "in use" {
		t.Fatalf("set aside: %q", got)
	}
	if applied, _, _ := ApplyStaged(running, now.Add(2*time.Hour)); applied {
		t.Fatal("applied twice")
	}
	// Cancelling drops it.
	if _, err := Stage(info.Path, "pw", running); err != nil {
		t.Fatal(err)
	}
	if err := Unstage(running); err != nil {
		t.Fatal(err)
	}
	if _, ok := Staged(running); ok {
		t.Fatal("still staged after cancelling")
	}
}

// A backup of a database under another name, as from before the rename, is
// opened by a new install that already has a toskar.db (#1581).
func TestRestoreNamesTheDatabase(t *testing.T) {
	for _, name := range []string{"yggdrasil.db", "elsewhere.db"} {
		src, dst := t.TempDir(), t.TempDir()
		db, err := sql.Open("sqlite", filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE chats (title TEXT); INSERT INTO chats VALUES ('Boat plans')`); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		info, err := Create(context.Background(), Options{DataDir: src, Folder: filepath.Join(src, "backups"), Passphrase: "correct horse", DBPath: filepath.Join(src, name)})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "toskar.db"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Restore(info.Path, "correct horse", dst, time.Now()); err != nil {
			t.Fatal(err)
		}
		db, err = sql.Open("sqlite", filepath.Join(dst, "toskar.db"))
		if err != nil {
			t.Fatal(err)
		}
		var title string
		if err := db.QueryRow(`SELECT title FROM chats`).Scan(&title); err != nil || title != "Boat plans" {
			t.Errorf("%s: %q %v", name, title, err)
		}
		_ = db.Close()
	}
}
