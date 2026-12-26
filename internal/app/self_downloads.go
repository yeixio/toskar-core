package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/pyenv"
)

// What Toskar downloads and swaps in by itself is recorded in What left
// this computer, and the swaps a person didn't start are told in the app
// (#1209): a faster llama.cpp build at start, and stable-diffusion.cpp's
// new release after a Toskar update. Python and its packages are recorded;
// the person started the feature that needs them, and its setup shows
// each step.

// runtimeUpgraded records and tells that runtime id's better build, such
// as llama.cpp's GPU build, replaced the one installed.
func (a *App) runtimeUpgraded(ctx context.Context, id string) {
	name := runtimeName(id)
	a.recordDownload(ctx, "github.com", name+": a faster build for this computer's graphics, replacing the one installed")
	a.tellDownloaded(ctx, "runtime-build:"+id, "runtimeUpgraded", "runtimeUpgradedBody", map[string]any{"runtime": name}, "/settings/privacy")
}

// imagesUpdated records and tells that stable-diffusion.cpp's release for
// this Toskar replaced the earlier one.
func (a *App) imagesUpdated(ctx context.Context, archive string) {
	a.recordDownload(ctx, "github.com", "stable-diffusion.cpp "+imagegen.ActiveRelease()+" ("+archive+"), replacing the earlier release")
	a.tellDownloaded(ctx, "sdcpp:"+imagegen.ActiveRelease(), "imagesUpdated", "imagesUpdatedBody", map[string]any{"release": imagegen.ActiveRelease()}, "/settings/privacy")
}

// pythonInstalled records Python and spec's packages, set up for a
// feature's first use.
func (a *App) pythonInstalled(ctx context.Context, spec pyenv.Spec) {
	detail := fmt.Sprintf("Python %s and packages for %s: %s", pyenv.PythonVersion, spec.Name, strings.Join(spec.Requirements, ", "))
	a.recordDownload(ctx, "github.com, pypi.org", detail)
}

// runtimeName is how a runtime is named in a record.
func runtimeName(id string) string {
	if id == "llamacpp" {
		return "llama.cpp"
	}
	return id
}

// recordFetch records a file downloaded from url, for what, such as
// "model qwen3-8b"; the host is where it went (#1415).
func (a *App) recordFetch(ctx context.Context, raw, what string) {
	host, detail := raw, raw
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		host = u.Hostname()
		// The address without its query, which can carry a signature.
		u.RawQuery, u.Fragment = "", ""
		detail = u.String()
	}
	if what != "" {
		detail = what + ": " + detail
	}
	a.recordDownload(ctx, host, detail)
}

// recordModelSearch records asking Hugging Face Hub about models: a search
// or the model store's listings (#1415).
func (a *App) recordModelSearch(ctx context.Context, detail string) {
	if a.Egress != nil {
		a.Egress.Add(context.WithoutCancel(ctx), egress.Models, "Hugging Face Hub", detail)
	}
}

func (a *App) recordDownload(ctx context.Context, host, detail string) {
	if a.Egress != nil {
		a.Egress.Add(context.WithoutCancel(ctx), egress.Download, host, detail)
	}
}

func (a *App) tellDownloaded(ctx context.Context, key, title, body string, params map[string]any, link string) {
	if a.Notifications == nil {
		return
	}
	_, err := a.Notifications.Notify(context.WithoutCancel(ctx), gjallarhorn.Request{
		SourceType: "system",
		SourceID:   key,
		Category:   gjallarhorn.CategorySystem,
		Severity:   gjallarhorn.SeverityInfo,
		Message:    notice(title, params, body, params),
		Link:       link,
		DedupeKey:  "downloaded:" + key,
	})
	if err != nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "couldn't tell about a download", "what", key, "error", err)
	}
}
