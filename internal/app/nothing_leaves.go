package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/tools"
)

// nothingLeavesKey is the setting for "Nothing leaves this computer" (#232):
// an api.NothingLeaves as JSON.
const nothingLeavesKey = "nothing_leaves"

// nothingLeavesFixed is the choice made where Toskar is deployed, which
// nobody can change in Settings: TOSKAR_NOTHING_LEAVES, and the addresses in
// TOSKAR_ALLOWED_ADDRESSES.
func nothingLeavesFixed() (api.NothingLeaves, bool) {
	if !config.EnvTruthy("NOTHING_LEAVES") {
		return api.NothingLeaves{}, false
	}
	out := api.NothingLeaves{On: true, Fixed: true, Allowed: []string{}}
	for _, a := range strings.Split(config.Env("ALLOWED_ADDRESSES"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			out.Allowed = append(out.Allowed, a)
		}
	}
	return out, true
}

// settingReader is what NothingLeaves is read from, before there's an App.
type settingReader interface {
	Get(ctx context.Context, key string) (string, bool, error)
}

func readNothingLeaves(ctx context.Context, s settingReader) (api.NothingLeaves, error) {
	if fixed, ok := nothingLeavesFixed(); ok {
		return fixed, nil
	}
	out := api.NothingLeaves{Allowed: []string{}}
	raw, ok, err := s.Get(ctx, nothingLeavesKey)
	if err != nil || !ok || raw == "" {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return api.NothingLeaves{}, err
	}
	if out.Allowed == nil {
		out.Allowed = []string{}
	}
	return out, nil
}

// restoreNothingLeaves closes the gate before anything can connect, as it
// was when Toskar stopped. Not being able to tell stops the start, rather
// than letting data out that was to stay.
func restoreNothingLeaves(ctx context.Context, s settingReader) error {
	outbound.Install()
	n, err := readNothingLeaves(ctx, s)
	if err != nil {
		return err
	}
	if !n.On {
		outbound.Open()
		return nil
	}
	return outbound.Close(n.Allowed)
}

// watchReached lists what an allowed address was reached for while the gate
// is closed. The usual records, made before a connection is tried, are off
// then (see egress.Log.Add), so the list has only what did leave.
func (a *App) watchReached() {
	outbound.OnReached(func(ctx context.Context, host string) {
		a.Egress.AddReached(ctx, host)
	})
}

// NothingLeaves is whether nothing may leave this computer.
func (a *App) NothingLeaves(ctx context.Context) (api.NothingLeaves, error) {
	return readNothingLeaves(ctx, a.Settings)
}

// SetNothingLeaves turns "Nothing leaves this computer" on or off, or
// changes the addresses still allowed, and keeps who did.
func (a *App) SetNothingLeaves(ctx context.Context, on bool, allowed []string) (api.NothingLeaves, error) {
	now, err := a.NothingLeaves(ctx)
	if err != nil {
		return api.NothingLeaves{}, err
	}
	if now.Fixed {
		return api.NothingLeaves{}, api.ErrNothingLeavesFixed
	}
	next := api.NothingLeaves{On: on, Allowed: []string{}, By: now.By, At: now.At}
	seen := map[string]bool{}
	for _, raw := range allowed {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		host, err := outbound.Normalize(raw)
		if err != nil {
			return api.NothingLeaves{}, err
		}
		if !seen[host] {
			seen[host] = true
			next.Allowed = append(next.Allowed, host)
		}
	}
	by := auth.PrincipalFrom(ctx).Person.Name
	if on != now.On || strings.Join(next.Allowed, " ") != strings.Join(now.Allowed, " ") {
		at := time.Now().UTC().Truncate(time.Second)
		next.By, next.At = by, &at
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return api.NothingLeaves{}, err
	}
	// Kept first: a gate that closed but wasn't kept would open again at the
	// next start.
	if err := a.Settings.Set(ctx, nothingLeavesKey, string(raw)); err != nil {
		return api.NothingLeaves{}, err
	}
	if on {
		err = a.closeGate(next.Allowed)
	} else {
		outbound.Open()
		err = a.applyRemoteAccess()
	}
	a.invalidateCapabilities()
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "nothing leaves this computer", "on", on, "allowed", len(next.Allowed), "by", by)
	}
	return next, err
}

// closeGate closes the gate, and stops what goes online without it.
func (a *App) closeGate(allowed []string) error {
	// The router is asked to close its port while it can still be reached.
	a.portKeeper.Stop()
	if err := outbound.Close(allowed); err != nil {
		return err
	}
	if a.browser != nil {
		a.browser.CloseAll()
	}
	if a.MCP != nil {
		a.MCP.StopPrograms()
	}
	connectors.StopReolinkGateway()
	return a.applyRemoteAccess()
}

// toolGoesOnline reports a tool that can't work while nothing may leave this
// computer, so it isn't offered: one that reads the web, or one that runs a
// program whose connections Toskar can't see.
func (a *App) toolGoesOnline(id string) bool {
	if !outbound.On() {
		return false
	}
	switch id {
	case "terminal", "git.push", "news.read":
		return true
	}
	for _, p := range []string{"internet.", "browser.", "places.", "maps."} {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	def, ok := tools.Lookup(id)
	if !ok {
		return false
	}
	if server, ok := strings.CutPrefix(def.Source, "mcp:"); ok && a.MCP != nil {
		return a.MCP.GoesOnline(server)
	}
	return false
}
