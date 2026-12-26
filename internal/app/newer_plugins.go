package app

import (
	"context"
	"time"

	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/mcp"
)

// newerPluginsLoop looks for newer versions of installed plugins a minute
// after start, then daily, as for Toskar's own (#587).
func (a *App) newerPluginsLoop(ctx context.Context) {
	next := time.NewTimer(time.Minute)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-next.C:
			a.noticeNewerPlugins(ctx)
			next.Reset(24 * time.Hour)
		}
	}
}

// noticeNewerPlugins tells Admins once about each newer version of a plugin
// the directory has. Nothing is downloaded until one of them asks. With the
// notice turned off, toskar.ai isn't asked either.
func (a *App) noticeNewerPlugins(ctx context.Context) {
	if a.MCP == nil || a.Settings == nil {
		return
	}
	on, _ := a.Settings.GetBool(ctx, settingNotifyNewer, true)
	newer := a.MCP.NewerPlugins(ctx, on)
	if on && a.Notifications != nil {
		a.tellNewerPlugins(ctx, newer)
	}
}

func (a *App) tellNewerPlugins(ctx context.Context, newer []mcp.NewerPlugin) {
	for _, p := range newer {
		key := "plugins.newer_notified." + p.Name + "@" + p.Newer
		if _, done, _ := a.Settings.Get(ctx, key); done {
			continue
		}
		_, err := a.Notifications.Notify(context.WithoutCancel(ctx), gjallarhorn.Request{
			SourceType: "plugin",
			SourceID:   p.Name + "@" + p.Newer,
			Category:   gjallarhorn.CategorySystem,
			Severity:   gjallarhorn.SeverityInfo,
			Message:    notice("newerPlugin", map[string]any{"name": p.Title, "version": p.Newer}, "newerPluginBody", map[string]any{"installed": p.Installed}),
			Link:       "/settings/tools?tab=add",
			DedupeKey:  key,
		})
		if err == nil {
			_ = a.Settings.Set(ctx, key, "true")
		}
	}
}
