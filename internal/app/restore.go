package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/backup"
)

// uploadsForRestore is where a backup sent from the browser waits, in the
// data folder, until it's staged (#1581).
const uploadsForRestore = "restore-uploads"

// restartDelay lets the answer that asked for a restart reach the browser.
const restartDelay = 2 * time.Second

// RestoreStatus is the backup waiting for Toskar's next start.
func (a *App) RestoreStatus(ctx context.Context) (api.RestoreStatus, error) {
	m, ok := backup.Staged(a.startDataDir)
	if !ok {
		return api.RestoreStatus{}, nil
	}
	created := m.CreatedAt
	return api.RestoreStatus{Staged: true, CreatedAt: &created, Version: m.Version, Files: m.Files}, nil
}

// RestoreBackup unpacks and checks a backup, to take this computer's data's
// place when Toskar starts again: now, with RestartNow. What it replaces is
// kept in a pre-restore folder.
func (a *App) RestoreBackup(ctx context.Context, in api.RestoreInput) (api.RestoreStatus, error) {
	file := filepath.Clean(in.Path)
	if st, err := os.Stat(file); err != nil || st.IsDir() {
		return api.RestoreStatus{}, fmt.Errorf("there's no backup file at %s", in.Path)
	}
	if _, err := backup.Stage(file, in.Passphrase, a.startDataDir); err != nil {
		if errors.Is(err, backup.ErrPassphrase) {
			return api.RestoreStatus{}, errors.New("that passphrase doesn't open this backup")
		}
		return api.RestoreStatus{}, err
	}
	// An uploaded copy isn't needed once it's unpacked.
	if uploads := filepath.Join(a.startDataDir, uploadsForRestore); strings.HasPrefix(file, uploads+string(filepath.Separator)) {
		_ = os.Remove(file)
	}
	a.Logger.InfoContext(ctx, "a backup is ready to restore", "restart_now", in.RestartNow)
	out, err := a.RestoreStatus(ctx)
	if err != nil {
		return out, err
	}
	if in.RestartNow {
		out.Restarting = true
		time.AfterFunc(restartDelay, a.Restart)
	}
	return out, nil
}

// CancelRestore drops the backup waiting for the next start.
func (a *App) CancelRestore(ctx context.Context) (api.RestoreStatus, error) {
	if err := backup.Unstage(a.startDataDir); err != nil {
		return api.RestoreStatus{}, err
	}
	return api.RestoreStatus{}, nil
}

// UploadBackup keeps a backup sent from the browser in the data folder,
// replacing one sent before.
func (a *App) UploadBackup(ctx context.Context, r io.Reader) (string, error) {
	dir := filepath.Join(a.startDataDir, uploadsForRestore)
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "upload"+backup.Ext)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(path)
		return "", fmt.Errorf("the backup didn't arrive whole: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, nil
}

// Restart stops Toskar and starts it again.
func (a *App) Restart() {
	select {
	case a.restart <- struct{}{}:
	default:
	}
}
