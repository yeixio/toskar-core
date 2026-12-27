package app

import (
	"context"
	"testing"

	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/mcp"
)

// Admins hear once of each newer version of a plugin (#587).
func TestTellNewerPlugins(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
	ctx := context.Background()
	for _, newer := range []string{"1.1.0", "1.1.0", "1.2.0"} {
		a.tellNewerPlugins(ctx, []mcp.NewerPlugin{{Title: "Weather station", Name: "io.github.ana/weather", Installed: "1.0.0", Newer: newer}})
	}
	list, _, err := a.Notifications.List(ctx, false, 0, gjallarhorn.CategorySystem)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, n := range list {
		if n.SourceType == "plugin" {
			titles = append(titles, n.Title)
			if n.Link != "/settings/tools?tab=add" {
				t.Errorf("leads to %q", n.Link)
			}
		}
	}
	if len(titles) != 2 || titles[0] != "Weather station 1.2.0 is out" || titles[1] != "Weather station 1.1.0 is out" {
		t.Errorf("told %q, want one for each version", titles)
	}
}
