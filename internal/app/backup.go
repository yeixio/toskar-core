package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/version"
)

// Backups (#1360): a folder, a schedule, how many to keep, and a passphrase
// in the secrets folder. The loop below runs scheduled backups and tells
// Admins when one fails or none has worked for a week.
const (
	settingBackupFolder     = "backup_folder"
	settingBackupSchedule   = "backup_schedule"
	settingBackupKeep       = "backup_keep"
	settingBackupLastOK     = "backup_last_success"
	settingBackupLastError  = "backup_last_error"
	settingBackupLastErrAt  = "backup_last_error_at"
	settingBackupStaleNoted = "backup_stale_noticed"
	backupPassphraseSecret  = "backup-passphrase"
	backupDefaultKeep       = 7
	backupStaleAfter        = 8 * 24 * time.Hour
)

var backupRun struct {
	sync.Mutex
	running bool
}

func (a *App) backupDefaultFolder() string {
	return filepath.Join(a.Config.Get().DataDir, "backups")
}

func (a *App) backupFolder(ctx context.Context) string {
	folder, _ := a.Settings.GetString(ctx, settingBackupFolder, "")
	if strings.TrimSpace(folder) == "" {
		return a.backupDefaultFolder()
	}
	return folder
}

func (a *App) backupSchedule(ctx context.Context) string {
	s, _ := a.Settings.GetString(ctx, settingBackupSchedule, "off")
	switch s {
	case "daily", "weekly":
		return s
	}
	return "off"
}

func backupEvery(schedule string) time.Duration {
	if schedule == "weekly" {
		return 7 * 24 * time.Hour
	}
	return 24 * time.Hour
}

func (a *App) settingTime(ctx context.Context, key string) *time.Time {
	v, _ := a.Settings.GetString(ctx, key, "")
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil
	}
	return &t
}

// Backup is the backup settings, the last result and the backups.
func (a *App) Backup(ctx context.Context) (api.BackupStatus, error) {
	keep, _ := a.Settings.GetInt(ctx, settingBackupKeep, backupDefaultKeep)
	pass, _ := a.secrets.Read(backupPassphraseSecret)
	out := api.BackupStatus{
		Folder:        a.backupFolder(ctx),
		DefaultFolder: a.backupDefaultFolder(),
		Schedule:      a.backupSchedule(ctx),
		Keep:          keep,
		HasPassphrase: pass != "",
		LastSuccessAt: a.settingTime(ctx, settingBackupLastOK),
		LastErrorAt:   a.settingTime(ctx, settingBackupLastErrAt),
		Backups:       []api.BackupFile{},
	}
	out.LastError, _ = a.Settings.GetString(ctx, settingBackupLastError, "")
	out.SameDisk, _ = backup.SameDisk(out.Folder, a.Config.Get().DataDir)
	backupRun.Lock()
	out.Running = backupRun.running
	backupRun.Unlock()
	if out.Schedule != "off" {
		next := time.Now()
		if out.LastSuccessAt != nil {
			if due := out.LastSuccessAt.Add(backupEvery(out.Schedule)); due.After(next) {
				next = due
			}
		}
		out.NextAt = &next
	}
	list, err := backup.List(out.Folder)
	if err != nil {
		return out, nil // a folder on a drive that isn't plugged in
	}
	for _, b := range list {
		out.Backups = append(out.Backups, api.BackupFile{Name: b.Name, Path: b.Path, Size: b.Size, CreatedAt: b.CreatedAt})
	}
	return out, nil
}

// SetBackup changes the backup settings.
func (a *App) SetBackup(ctx context.Context, in api.BackupInput) (api.BackupStatus, error) {
	folder := strings.TrimSpace(in.Folder)
	if folder != "" {
		if !filepath.IsAbs(folder) {
			return api.BackupStatus{}, errors.New("choose the backup folder by its full path")
		}
		folder = filepath.Clean(folder)
		if folder == filepath.Clean(a.Config.Get().DataDir) {
			return api.BackupStatus{}, errors.New("choose a folder other than Toskar's data folder")
		}
	}
	switch in.Schedule {
	case "off", "daily", "weekly":
	default:
		return api.BackupStatus{}, fmt.Errorf("schedule must be off, daily or weekly, not %q", in.Schedule)
	}
	keep := in.Keep
	if keep < 1 || keep > 365 {
		keep = backupDefaultKeep
	}
	if p := in.Passphrase; p != "" {
		if len([]rune(p)) < 8 {
			return api.BackupStatus{}, errors.New("use a passphrase of at least 8 characters")
		}
		if err := a.secrets.Write(backupPassphraseSecret, p); err != nil {
			return api.BackupStatus{}, err
		}
	}
	if in.Schedule != "off" {
		if pass, _ := a.secrets.Read(backupPassphraseSecret); pass == "" {
			return api.BackupStatus{}, errors.New("set a passphrase before scheduling backups")
		}
	}
	if err := a.Settings.Set(ctx, settingBackupFolder, folder); err != nil {
		return api.BackupStatus{}, err
	}
	if err := a.Settings.Set(ctx, settingBackupSchedule, in.Schedule); err != nil {
		return api.BackupStatus{}, err
	}
	if err := a.Settings.SetInt(ctx, settingBackupKeep, keep); err != nil {
		return api.BackupStatus{}, err
	}
	return a.Backup(ctx)
}

// RunBackup starts a backup now and returns at once; Backup reports when
// it is done.
func (a *App) RunBackup(ctx context.Context) (api.BackupStatus, error) {
	if pass, _ := a.secrets.Read(backupPassphraseSecret); pass == "" {
		return api.BackupStatus{}, errors.New("set a passphrase before backing up")
	}
	a.startBackup(false) // one already running answers the same
	return a.Backup(ctx)
}

// startBackup runs one backup in the background, unless one is running.
func (a *App) startBackup(scheduled bool) bool {
	backupRun.Lock()
	if backupRun.running {
		backupRun.Unlock()
		return false
	}
	backupRun.running = true
	backupRun.Unlock()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			backupRun.Lock()
			backupRun.running = false
			backupRun.Unlock()
		}()
		ctx := context.Background()
		_, err := a.backupOnce(ctx)
		if err != nil && scheduled {
			a.backupNotice(ctx, "Backup failed", err.Error())
		}
	}()
	return true
}

func (a *App) backupOnce(ctx context.Context) (backup.Info, error) {
	cfg := a.Config.Get()
	pass, err := a.secrets.Read(backupPassphraseSecret)
	if err != nil || pass == "" {
		return backup.Info{}, errors.New("no backup passphrase is set")
	}
	folder := a.backupFolder(ctx)
	keep, _ := a.Settings.GetInt(ctx, settingBackupKeep, backupDefaultKeep)
	info, err := backup.Create(ctx, backup.Options{
		DataDir: cfg.DataDir, Folder: folder, Passphrase: pass,
		Version: version.Version, Node: cfg.NodeName, DBPath: cfg.DBPath,
		Exclude: []string{cfg.ModelsDir, cfg.RuntimesDir, cfg.LogsDir},
	})
	now := time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		_ = a.Settings.Set(ctx, settingBackupLastError, err.Error())
		_ = a.Settings.Set(ctx, settingBackupLastErrAt, now)
		if a.Logger != nil {
			a.Logger.WarnContext(ctx, "backup failed", "folder", folder, "error", err)
		}
		return info, err
	}
	_ = a.Settings.Set(ctx, settingBackupLastOK, now)
	_ = a.Settings.Set(ctx, settingBackupLastError, "")
	_ = a.Settings.Set(ctx, settingBackupStaleNoted, "")
	if _, err := backup.Prune(folder, keep); err != nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "old backups not removed", "folder", folder, "error", err)
	}
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "backup written", "file", info.Path, "bytes", info.Size)
	}
	return info, nil
}

func (a *App) backupNotice(ctx context.Context, title, body string) {
	if a.Notifications == nil {
		return
	}
	_, _ = a.Notifications.Notify(ctx, gjallarhorn.Request{
		SourceType: "backup",
		Category:   gjallarhorn.CategorySystem,
		Severity:   gjallarhorn.SeverityError,
		Title:      title,
		Body:       body,
		Link:       "/settings/history",
		Channels:   []string{"desktop"},
	})
}

// keepBackingUp checks every hour whether a scheduled backup is due.
func (a *App) keepBackingUp(ctx context.Context) {
	if a.Settings == nil || a.secrets == nil {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		wait := 2 * time.Minute // let Toskar finish starting first
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = time.Hour
			a.backupIfDue(ctx, time.Now())
		}
	}()
}

func (a *App) backupIfDue(ctx context.Context, now time.Time) {
	schedule := a.backupSchedule(ctx)
	if schedule == "off" {
		return
	}
	last := a.settingTime(ctx, settingBackupLastOK)
	if last != nil && now.Sub(*last) > backupStaleAfter {
		if noted := a.settingTime(ctx, settingBackupStaleNoted); noted == nil {
			_ = a.Settings.Set(ctx, settingBackupStaleNoted, now.UTC().Format(time.RFC3339))
			a.backupNotice(ctx, "No backup for over a week", "Toskar hasn't backed up since "+last.Local().Format("Jan 2")+". Check Settings › History › Backup.")
		}
	}
	if last == nil || now.Sub(*last) >= backupEvery(schedule) {
		if errAt := a.settingTime(ctx, settingBackupLastErrAt); errAt != nil && now.Sub(*errAt) < 6*time.Hour {
			return // retry a failed one a few times a day, not every hour
		}
		a.startBackup(true)
	}
}
