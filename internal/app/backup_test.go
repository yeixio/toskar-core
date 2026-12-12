package app

import (
	"context"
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
