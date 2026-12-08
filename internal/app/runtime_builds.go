package app

import (
	"context"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/config"
)

// runtimeUpdateEvery is how often Toskar looks for a newer llama.cpp. A
// model that needs one sooner gets it when it starts (llamacpp.StartModel).
const runtimeUpdateEvery = 7 * 24 * time.Hour

// upgradeRuntimeBuilds swaps in a better build of each runtime that has one
// once the daemon starts, such as llama.cpp's GPU build on a computer that
// got the CPU build before. Models are not running yet then, so no
// llama-server loses its files; one started meanwhile defers the upgrade to
// the next start.
func (a *App) upgradeRuntimeBuilds(ctx context.Context) {
	if a.Runtimes == nil {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		done, err := a.Runtimes.UpgradeBuilds(ctx)
		if err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.Warn("runtime build not upgraded", "error", err)
		}
		for _, id := range done {
			a.runtimeUpgraded(ctx, id)
		}
		if len(done) > 0 {
			a.invalidateCapabilities()
			if a.Logger != nil {
				a.Logger.Info("runtime build upgraded", "runtimes", done)
			}
		}
		a.keepRuntimesUpdated(ctx)
	}()
}

// keepRuntimesUpdated installs llama.cpp's newer releases now and then once
// a week, as Toskar's other dependencies are kept up to date, so a model
// released since works. TOSKAR_RUNTIME_UPDATES=off turns it off.
func (a *App) keepRuntimesUpdated(ctx context.Context) {
	switch strings.ToLower(strings.TrimSpace(config.Env("RUNTIME_UPDATES"))) {
	case "off", "0", "false", "no":
		return
	}
	if a.stubInference {
		return
	}
	for {
		done, err := a.Runtimes.UpdateReleases(ctx)
		if err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.Warn("runtime not updated", "error", err)
		}
		if len(done) > 0 {
			a.invalidateCapabilities()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(runtimeUpdateEvery):
		}
	}
}
