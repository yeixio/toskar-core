package app

import (
	"context"
	"encoding/json"

	"github.com/yeixio/toskar-core/internal/imagegen"
)

// settingImagesRelease is the stable-diffusion.cpp release an update moved
// pictures to, as JSON with this computer's builds, or "" for the one this
// Toskar was built with (#1574).
const settingImagesRelease = "sdcpp_release"

// loadImagesRelease puts the saved stable-diffusion.cpp release in use.
func (a *App) loadImagesRelease(ctx context.Context) {
	if a.Settings == nil {
		return
	}
	raw, ok, err := a.Settings.Get(ctx, settingImagesRelease)
	if err != nil || !ok || raw == "" {
		return
	}
	var rel imagegen.NewRelease
	if json.Unmarshal([]byte(raw), &rel) != nil || !imagegen.Newer(rel.Name, imagegen.Release) || len(rel.Archives) == 0 {
		return
	}
	imagegen.SetRelease(rel.Name, rel.Archives)
}

// imagesUpdatable reports whether Toskar can update stable-diffusion.cpp by
// itself: pictures are set up here.
func (a *App) imagesUpdatable() bool {
	return a.Images != nil && a.imageEngine != nil && a.Images.CLI() != "" && a.Images.ActiveModel() != ""
}

// updateImages moves pictures to stable-diffusion.cpp's newest release when
// it renders a test picture, and says whether it did.
func (a *App) updateImages(ctx context.Context) (bool, error) {
	if !a.imagesUpdatable() {
		return false, nil
	}
	rel, err := imagegen.Latest(ctx, nil)
	if err != nil {
		return false, err
	}
	if !imagegen.Newer(rel.Name, imagegen.ActiveRelease()) {
		return false, nil
	}
	if err := a.imageEngine.UpdateTo(ctx, rel); err != nil {
		return false, err
	}
	if a.Settings != nil {
		raw, _ := json.Marshal(rel)
		if err := a.Settings.Set(context.WithoutCancel(ctx), settingImagesRelease, string(raw)); err != nil {
			return true, err
		}
	}
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "stable-diffusion.cpp updated", "release", rel.Name)
	}
	return true, nil
}
