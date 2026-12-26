package app

import (
	"context"
	"encoding/json"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/mcp"
)

// pluginRulesKey is the setting for which plugins may run here (#587): an
// mcp.PluginRules as JSON.
const pluginRulesKey = "plugin_rules"

// usePluginRules puts the rules in force before any plugin's tools are
// offered: TOSKAR_PLUGINS, or what an Admin chose. When it can't tell, no
// plugin runs.
func (a *App) usePluginRules(ctx context.Context) {
	a.MCP.SaveRules = func(ctx context.Context, r mcp.PluginRules) error {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		return a.Settings.Set(ctx, pluginRulesKey, string(raw))
	}
	rules, fixed := mcp.ParsePluginRules(config.Env("PLUGINS"))
	if !fixed {
		raw, ok, err := a.Settings.Get(ctx, pluginRulesKey)
		if err == nil && ok && raw != "" {
			err = json.Unmarshal([]byte(raw), &rules)
		}
		if err != nil {
			a.Logger.Error("read which plugins may run, so none do", "err", err)
			rules = mcp.PluginRules{Mode: mcp.PluginsOff}
		}
	}
	a.MCP.UsePluginRules(rules)
}
