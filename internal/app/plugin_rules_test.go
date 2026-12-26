package app

import (
	"context"
	"log/slog"
	"testing"

	"github.com/yeixio/toskar-core/internal/mcp"
)

func TestPluginRulesStay(t *testing.T) {
	a, _ := memoryApp(t)
	a.Logger = slog.New(slog.DiscardHandler)
	ctx := context.Background()
	start := func() mcp.PluginRules {
		a.MCP = mcp.NewManager(a.DB.SQL, nil, nil, "", nil)
		a.usePluginRules(ctx)
		return a.MCP.PluginRules()
	}
	if r := start(); r.Mode != mcp.PluginsAny {
		t.Fatalf("to begin with: %+v", r)
	}
	if _, err := a.MCP.SetPluginRules(ctx, mcp.PluginsListed, []string{"Acme, Inc."}); err != nil {
		t.Fatal(err)
	}
	if r := start(); r.Mode != mcp.PluginsListed || len(r.Allowed) != 1 || r.Fixed {
		t.Fatalf("after a restart: %+v", r)
	}
	t.Setenv("TOSKAR_PLUGINS", "off")
	if r := start(); r.Mode != mcp.PluginsOff || !r.Fixed {
		t.Fatalf("where it's deployed: %+v", r)
	}
	t.Setenv("TOSKAR_PLUGINS", "")
	// Not being able to tell allows none.
	if err := a.Settings.Set(ctx, pluginRulesKey, "{"); err != nil {
		t.Fatal(err)
	}
	if r := start(); r.Mode != mcp.PluginsOff {
		t.Fatalf("unreadable: %+v", r)
	}
}
