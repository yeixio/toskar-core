package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/yeixio/toskar-core/internal/backup"
)

// speedsFile holds how fast each computer ran each model, for placement to
// predict from after a restart (#1707).
func (a *App) speedsFile() string {
	return filepath.Join(a.Config.Get().DataDir, backup.SpeedsFile)
}

func (a *App) loadSpeeds() {
	if err := a.speeds.Load(a.speedsFile()); err != nil {
		a.Logger.Warn("measured speeds could not be read", "error", err)
	}
}

func (a *App) saveSpeeds() {
	if err := a.speeds.Save(a.speedsFile()); err != nil {
		a.Logger.Warn("measured speeds could not be saved", "error", err)
	}
}

// speedsLoop saves new speeds every few minutes and once more at the end.
func (a *App) speedsLoop(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			a.saveSpeeds()
			return
		case <-tick.C:
			a.saveSpeeds()
		}
	}
}
