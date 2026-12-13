package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/store/repositories"
)

func backupApp(t *testing.T) (*App, string) {
	t.Helper()
	data := t.TempDir()
	cfg, err := config.NewManager(data)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.Get().DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &App{Config: cfg, DB: db, Settings: repositories.NewSettingsRepo(db.SQL), secrets: auth.NewSecretStore(data)}, data
}

func TestBackupSettingsAndAScheduledBackup(t *testing.T) {
	a, _ := backupApp(t)
	ctx := context.Background()

	if _, err := a.SetBackup(ctx, api.BackupInput{Schedule: "daily", Keep: 3}); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("a schedule without a passphrase: %v", err)
	}
	if _, err := a.SetBackup(ctx, api.BackupInput{Schedule: "daily", Passphrase: "short"}); err == nil {
		t.Fatal("a 5-character passphrase was taken")
	}
	if _, err := a.SetBackup(ctx, api.BackupInput{Folder: "relative/dir", Schedule: "off"}); err == nil {
		t.Fatal("a relative folder was taken")
	}
	folder := filepath.Join(t.TempDir(), "external drive")
	st, err := a.SetBackup(ctx, api.BackupInput{Folder: folder, Schedule: "daily", Keep: 3, Passphrase: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if !st.HasPassphrase || st.Folder != folder || st.Keep != 3 || st.NextAt == nil {
		t.Fatalf("status %+v", st)
	}

	a.backupIfDue(ctx, time.Now())
	a.wg.Wait()
	st, _ = a.Backup(ctx)
	if st.LastSuccessAt == nil || len(st.Backups) != 1 || st.LastError != "" {
		t.Fatalf("after a due backup: %+v", st)
	}
	// Both temporary folders are on one disk: say a failed disk loses both (#1581).
	if !st.SameDisk {
		t.Errorf("a folder on the data folder's disk: %+v", st)
	}
	m, err := backup.Check(st.Backups[0].Path, "correct horse")
	if err != nil || m.Files == 0 {
		t.Fatalf("the backup doesn't open: %+v %v", m, err)
	}

	// Not due again within the day.
	a.backupIfDue(ctx, time.Now().Add(time.Hour))
	a.wg.Wait()
	if st, _ = a.Backup(ctx); len(st.Backups) != 1 {
		t.Fatalf("backed up again within the day: %d", len(st.Backups))
	}
}

// A backup restored while Toskar runs waits for the next start, an upload
// isn't kept once it's unpacked, and Restart now asks Start to start again
// (#1581).
func TestRestoreFromSettingsWaitsForAStart(t *testing.T) {
	a, data := backupApp(t)
	a.startDataDir = data
	a.restart = make(chan struct{}, 1)
	a.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	if _, err := a.SetBackup(ctx, api.BackupInput{Schedule: "off", Passphrase: "correct horse"}); err != nil {
		t.Fatal(err)
	}
	info, err := a.backupOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := a.UploadBackup(ctx, f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreBackup(ctx, api.RestoreInput{Path: uploaded, Passphrase: "wrong"}); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("wrong passphrase: %v", err)
	}
	st, err := a.RestoreBackup(ctx, api.RestoreInput{Path: uploaded, Passphrase: "correct horse", RestartNow: true})
	if err != nil || !st.Staged || !st.Restarting || st.CreatedAt == nil {
		t.Fatalf("restore: %+v %v", st, err)
	}
	if _, err := os.Stat(uploaded); !os.IsNotExist(err) {
		t.Fatalf("the upload was kept: %v", err)
	}
	select {
	case <-a.restart:
	case <-time.After(5 * time.Second):
		t.Fatal("no restart asked for")
	}
	if st, _ := a.CancelRestore(ctx); st.Staged {
		t.Fatal("still staged after cancelling")
	}
	if st, _ := a.RestoreStatus(ctx); st.Staged {
		t.Fatal("status says staged after cancelling")
	}
}
