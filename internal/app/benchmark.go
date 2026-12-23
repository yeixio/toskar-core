package app

import (
	"context"
	"fmt"

	"github.com/yeixio/toskar-core/internal/benchmark"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/nodes"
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

// benchmarkOthers is the most paired computers a benchmark uses.
const benchmarkOthers = 5

// benchmarkComputers are this computer and the paired ones that are on, have
// the model, and have room for it (#1337). One that trains a model or steps
// aside for its person is left alone.
func (a *App) benchmarkComputers(ctx context.Context, modelID string) []benchmark.Computer {
	cfg := a.Config.Get()
	out := []benchmark.Computer{{ID: cfg.NodeID, Name: cfg.NodeName}}
	if a.Nodes == nil {
		return out
	}
	a.Nodes.RefreshPairedLivenessIfStale(ctx)
	list, err := a.Nodes.List(ctx)
	if err != nil {
		return out
	}
	_, fit := a.spreadInstalled(ctx, list, []string{modelID})
	training, aside := a.Nodes.TrainingNodes(), a.Nodes.AsideNodes()
	for _, n := range list {
		if n.IsLocal || n.ID == cfg.NodeID || !fit[laneKey{n.ID, modelID}] || training[n.ID] || aside[n.ID] || len(out) > benchmarkOthers {
			continue
		}
		out = append(out, benchmark.Computer{ID: n.ID, Name: nodeDisplayName(n), Chat: a.benchmarkChat(n, modelID)})
	}
	return out
}

// benchmarkChat asks a paired computer's model a benchmark's question.
func (a *App) benchmarkChat(n contracts.Node, modelID string) benchmark.ChatFunc {
	return func(ctx context.Context, req pluginapi.ChatRequest) (<-chan pluginapi.ChatChunk, error) {
		cfg := a.Config.Get()
		a.Egress.Add(ctx, egress.PairedComputer, nodeDisplayName(n), fmt.Sprintf("a benchmark's test question for %s", modelID))
		ch, err := a.peerClient(n).Chat(ctx, nodes.RemoteChatRequest{
			ModelID: modelID, Messages: req.Messages, Temperature: req.Temperature, MaxTokens: req.MaxTokens,
			RequesterNodeID: cfg.NodeID, RequesterNodeName: cfg.NodeName,
		})
		if err != nil {
			return nil, remoteUnreachableErr(n, err)
		}
		return countWork(ctx, wrapRemoteChat(ch, n), a.beginWorkOf(n.ID, 0)), nil
	}
}
