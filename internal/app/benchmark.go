package app

import (
	"context"

	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// benchmarkFingerprint is the setup a benchmark measured a model with
// (#837). What this computer can't tell stays empty.
func (a *App) benchmarkFingerprint(ctx context.Context, modelID string, running pluginapi.RunningModel) contracts.BenchmarkFingerprint {
	f := contracts.BenchmarkFingerprint{
		ModelID:       modelID,
		ToskarVersion: version.Version,
		Runtime:       running.RuntimeID,
		Window:        running.Context,
		Slots:         running.Slots,
		Adapters:      running.Adapters,
	}
	if entry, ok := a.Models.Catalog().Get(modelID); ok {
		f.Quantization = entry.Variant
	}
	if sum, size, err := a.Models.InstalledFile(ctx, modelID); err == nil {
		f.ModelSHA256, f.ModelBytes = sum, size
	}
	if f.Runtime == "" {
		f.Runtime = "llamacpp"
	}
	if rt, err := a.Runtimes.Get(f.Runtime); err == nil {
		if det, err := rt.Detect(ctx); err == nil {
			f.RuntimeVersion = det.Version
		}
	}
	if acc := running.Acceleration; acc != nil {
		f.Backend, f.Devices = acc.Backend, acc.Devices
		f.LayersOffloaded, f.LayersTotal = acc.LayersOffloaded, acc.LayersTotal
	}
	switch running.Guesses {
	case "":
		f.Speculation = SpeculationOff
	case pluginapi.GuessChat:
		// Empty, as it was before there was anything else.
	default:
		f.Speculation = running.Guesses
	}
	if hw, ok := a.steadyHardware(ctx); ok {
		f.OS, f.Arch, f.Processor, f.MemoryBytes = hw.OS, hw.Arch, hw.CPU.Model, hw.Memory.TotalBytes
	}
	return f
}

// benchmarkTools is what a chat with the General profile tells a model about
// its tools (#1337), or "" when the model can't call any.
func (a *App) benchmarkTools(ctx context.Context, modelID string) string {
	profile, err := a.Profiles.Get(ctx, "general-assistant")
	if err != nil {
		return ""
	}
	profile = a.withModelTools(ctx, profile, modelID)
	if profile.ModelCallsNoTools {
		return ""
	}
	return tools.PromptFor(tools.WithConnected(profile))
}
