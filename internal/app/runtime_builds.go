package app

import (
	"context"
	"time"

	"github.com/yeixio/toskar-core/internal/connectors"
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
			a.Logger.WarnContext(ctx, "runtime build not upgraded", "error", err)
		}
		for _, id := range done {
			a.runtimeUpgraded(ctx, id)
		}
		if len(done) > 0 {
			a.invalidateCapabilities()
			if a.Logger != nil {
				a.Logger.InfoContext(ctx, "runtime build upgraded", "runtimes", done)
			}
		}
		a.keepRuntimesUpdated(ctx)
	}()
}

// keepRuntimesUpdated installs llama.cpp's newer releases, and the
// reolink-cli this Toskar was built with, as Toskar starts and then once a
// week, so a model released since works (#1564). The dependency_updates
// setting, or TOSKAR_RUNTIME_UPDATES=off, turns it off.
func (a *App) keepRuntimesUpdated(ctx context.Context) {
	for {
		if a.automaticDependencyUpdates(ctx) {
			a.updateDependenciesOnce(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(runtimeUpdateEvery):
		}
	}
}

func (a *App) updateDependenciesOnce(ctx context.Context) {
	if v, _ := connectors.ReolinkCLIInstalled(); v != "" && a.dependencyUpdatesOn(ctx, "reolink-cli") {
		was := v
		connectors.UpdateReolinkCLI(ctx)
		now, _ := connectors.ReolinkCLIInstalled()
		a.noteDependency(ctx, "reolink-cli", true, now != was, nil)
	}
	if a.pythonInstalledHere() && a.dependencyUpdatesOn(ctx, "python") && a.depState.begin("python") {
		did, err := a.updatePython(ctx)
		a.depState.end("python")
		if err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "python packages not updated", "error", err)
		}
		a.noteDependency(ctx, "python", true, did, err)
	}
	if a.imagesUpdatable() && a.dependencyUpdatesOn(ctx, "sdcpp") && a.depState.begin("sdcpp") {
		did, err := a.updateImages(ctx)
		a.depState.end("sdcpp")
		if err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "stable-diffusion.cpp not updated", "error", err)
		}
		a.noteDependency(ctx, "sdcpp", true, did, err)
	}
	if a.kittenUpdatable() && a.dependencyUpdatesOn(ctx, "kitten") && a.depState.begin("kitten") {
		did, err := a.updateKitten(ctx)
		a.depState.end("kitten")
		if err != nil && ctx.Err() == nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "kitten not updated", "error", err)
		}
		a.noteDependency(ctx, "kitten", true, did, err)
	}
	if a.stubInference || !a.dependencyUpdatesOn(ctx, "llamacpp") || !a.depState.begin("llamacpp") {
		return
	}
	defer a.depState.end("llamacpp")
	done, err := a.Runtimes.UpdateReleases(ctx)
	if err != nil && ctx.Err() == nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "runtime not updated", "error", err)
	}
	a.noteDependency(ctx, "llamacpp", true, len(done) > 0, err)
	if len(done) > 0 {
		a.invalidateCapabilities()
	}
}
