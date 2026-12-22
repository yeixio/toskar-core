package app

import (
	"context"
	"fmt"

	"github.com/yeixio/toskar-core/internal/api/openai"
	"github.com/yeixio/toskar-core/internal/gguf"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// rawModel readies a model installed on this computer for a raw request
// (#843): one that drives the model directly, with its own tools, as coding
// agents do. The model runs with a window of at least need tokens where one
// fits, as the API's other requests get (#962). It returns the model's
// llama-server, the window it runs with, and a func that ends the request's
// share of the computer.
func (a *App) rawModel(ctx context.Context, modelID string, need int) (string, int, func(), error) {
	if a.Models == nil {
		return "", 0, nil, openai.ErrRawNotHere
	}
	if _, err := a.Models.Path(ctx, modelID); err != nil {
		return "", 0, nil, openai.ErrRawNotHere
	}
	if window := a.knownWindow(ctx, modelID); window > 0 && need > window {
		if a.growWindow(ctx, modelID, need) == 0 {
			return "", 0, nil, fmt.Errorf("%w: the request is about %d tokens, more than %s can hold on this computer (%d)", openai.ErrRawTooLong, need, modelID, window)
		}
	}
	// A raw request is someone waiting, as a chat is, so training waits.
	work, _ := a.enterWork(ctx, share.Interactive, "API", nil)
	done := func() { work.Done() }
	endpoint, err := a.ensureLocalModel(ctx, modelID)
	if err != nil {
		done()
		return "", 0, nil, err
	}
	a.markModelUsed(modelID)
	// The window it runs with, for how much of it the request's tools may
	// take (#843).
	return endpoint, a.knownWindow(ctx, modelID), done, nil
}

// rawModels are the chat models installed on this computer, the ones a raw
// request can drive.
func (a *App) rawModels(ctx context.Context) []string {
	if a.Models == nil {
		return nil
	}
	list, err := a.Models.List(ctx)
	if err != nil {
		return nil
	}
	var ids []string
	for _, m := range list {
		if m.Installed && contracts.SupportRoleOf(m) == "" {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// fillsIn reports whether a model installed here can fill in the middle,
// for an editor's autocomplete (#1119), from its file's vocabulary.
func (a *App) fillsIn(ctx context.Context, modelID string) bool {
	path, err := a.Models.Path(ctx, modelID)
	if err != nil || path == "" {
		return false
	}
	if v, ok := a.fills.Load(path); ok {
		return v.(bool)
	}
	// A folder, as MLX models are, isn't a GGUF file: no runtime of those
	// fills in the middle.
	can, _ := gguf.FillsInTheMiddle(path)
	a.fills.Store(path, can)
	return can
}
