package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/cache"
	"github.com/yeixio/toskar-core/internal/diskcrypt"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/retention"
	"github.com/yeixio/toskar-core/internal/runlog"
)

// retentionKey is the setting for how long run records are kept, in days.
const retentionKey = "run_retention_days"

// EgressRecords lists what left this computer (§63).
func (a *App) EgressRecords(ctx context.Context, f egress.Filter) ([]egress.Record, error) {
	return a.Egress.List(ctx, f)
}

func (a *App) runRetentionDays(ctx context.Context) int {
	if a.Settings == nil {
		return retention.DefaultDays
	}
	days, err := a.Settings.GetInt(ctx, retentionKey, retention.DefaultDays)
	if err != nil {
		return retention.DefaultDays
	}
	return days
}

// PrivacyOverview summarizes what left this computer and the retention.
func (a *App) PrivacyOverview(ctx context.Context) (api.PrivacyOverview, error) {
	counts, err := a.Egress.Summary(ctx, time.Now().Add(-30*24*time.Hour))
	if err != nil {
		return api.PrivacyOverview{}, err
	}
	disk := diskcrypt.Detect(ctx, a.Config.Get().DataDir)
	leaves, err := a.NothingLeaves(ctx)
	if err != nil {
		return api.PrivacyOverview{}, err
	}
	return api.PrivacyOverview{NothingLeaves: leaves, RetentionDays: a.runRetentionDays(ctx), Last30Days: counts, DiskEncryption: &disk}, nil
}

// SetRunRetention sets how long run records are kept; 0 keeps them.
func (a *App) SetRunRetention(ctx context.Context, days int) error {
	if days < 0 || days > 3650 {
		return fmt.Errorf("retention must be between 0 (keep) and 3650 days")
	}
	if err := a.Settings.SetInt(ctx, retentionKey, days); err != nil {
		return err
	}
	a.sweepRunRecords(ctx)
	return nil
}

// DeleteRunRecords deletes run records now.
func (a *App) DeleteRunRecords(ctx context.Context) (retention.Counts, error) {
	c, err := retention.All(ctx, a.DB.SQL)
	if err == nil {
		err = a.Usage.Clear(ctx)
	}
	// Personal caches, such as recent web searches, go with run records.
	if a.Caches != nil {
		a.Caches.ClearPrivacy(cache.Personal)
	}
	if err == nil && a.Logger != nil {
		a.Logger.InfoContext(ctx, "run records deleted", "tasks", c.Tasks, "runs", c.Runs, "automation_runs", c.AutomationRuns, "egress", c.Egress)
	}
	return c, err
}

// saveRun keeps a finished run's trace and counts it in its day.
func (a *App) saveRun(ctx context.Context, r runlog.Run) error {
	if err := a.RunLog.Save(ctx, r); err != nil {
		return err
	}
	return a.Usage.Add(ctx, r, auth.PrincipalFrom(ctx).KeyID)
}

// sweepRunRecords removes run records older than the retention period.
func (a *App) sweepRunRecords(ctx context.Context) {
	days := a.runRetentionDays(ctx)
	if days <= 0 || a.DB == nil {
		return
	}
	c, err := retention.Before(ctx, a.DB.SQL, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if a.Logger == nil {
		return
	}
	if err != nil {
		a.Logger.WarnContext(ctx, "run record retention failed", "error", err)
		return
	}
	if c.Tasks+c.Runs+c.AutomationRuns+c.Egress > 0 {
		a.Logger.InfoContext(ctx, "old run records removed", "days", days, "tasks", c.Tasks, "runs", c.Runs, "automation_runs", c.AutomationRuns, "egress", c.Egress)
	}
}

// sweepExpiredFiles removes files that belong to no chat once their time
// is up (#191), whatever the run record setting.
func (a *App) sweepExpiredFiles(ctx context.Context) {
	if a.Artifacts == nil {
		return
	}
	n, err := a.Artifacts.RemoveExpired(ctx)
	if a.Logger == nil {
		return
	}
	if err != nil {
		a.Logger.WarnContext(ctx, "expired file removal failed", "error", err)
	} else if n > 0 {
		a.Logger.InfoContext(ctx, "expired files removed", "files", n)
	}
}

// keepRunRecordsTidy sweeps now and then once a day until ctx ends: old run
// records, and files whose time is up.
func (a *App) keepRunRecordsTidy(ctx context.Context) {
	go func() {
		// Before old run records go, so their days are counted (#344).
		if err := a.Usage.Backfill(ctx); err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "count past usage", "error", err)
		}
		a.sweepRunRecords(ctx)
		a.sweepAccessRecord(ctx)
		a.sweepExpiredFiles(ctx)
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.sweepRunRecords(ctx)
				a.sweepAccessRecord(ctx)
				a.sweepExpiredFiles(ctx)
			}
		}
	}()
}

// keepAutomationFiles keeps the files an automation's runs made as long as
// the runs themselves, rather than the week other unfiled files get (#1209).
func (a *App) keepAutomationFiles(ctx context.Context, source string) (time.Duration, bool) {
	if !strings.HasPrefix(source, "automation:") {
		return 0, false
	}
	days := a.runRetentionDays(ctx)
	if days <= 0 {
		return 0, true
	}
	return time.Duration(days) * 24 * time.Hour, true
}
