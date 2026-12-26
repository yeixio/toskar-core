package mcp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
)

// Which plugins may be added and run here (#587).
const (
	PluginsAny    = "any"
	PluginsListed = "listed"
	PluginsOff    = "off"
)

const maxAllowedPlugins = 200

// PluginRules say which plugins an organization, or a person, lets run on
// this computer. They bind Admins too.
type PluginRules struct {
	Mode string `json:"mode"`
	// Allowed are what may run while Mode is listed: the publishers of
	// signed plugins, by name, and files, by their SHA-256. A plugin's own
	// name isn't taken, since any file can call itself that.
	Allowed []string `json:"allowed"`
	// Fixed is set when the deployment decided it (TOSKAR_PLUGINS).
	Fixed bool `json:"fixed,omitempty"`
	// By is who changed it last, and At when.
	By string     `json:"by,omitempty"`
	At *time.Time `json:"at,omitempty"`
}

// ParsePluginRules reads the rules a deployment sets: off, or the list with
// semicolons between, since a publisher's name can have a comma in it. It
// reports false when it sets none.
func ParsePluginRules(s string) (PluginRules, bool) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", PluginsAny:
		return PluginRules{Mode: PluginsAny, Allowed: []string{}}, false
	case PluginsOff:
		return PluginRules{Mode: PluginsOff, Allowed: []string{}, Fixed: true}, true
	}
	return PluginRules{Mode: PluginsListed, Allowed: cleanAllowed(strings.Split(s, ";")), Fixed: true}, true
}

var fingerprintRe = regexp.MustCompile(`^(?i:sha256:)?([0-9a-fA-F]{64})$`)

func cleanAllowed(in []string) []string {
	out := []string{}
	for _, a := range in {
		a = strings.TrimSpace(a)
		if f := fingerprintRe.FindStringSubmatch(a); f != nil {
			a = strings.ToLower(f[1])
		}
		if a != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, a) }) {
			out = append(out, a)
		}
	}
	return out
}

// blocks says why a plugin may not run: PluginsOff, or PluginsListed for one
// that isn't on the list. It's empty for one that may.
func (r PluginRules) blocks(publisher, file string) string {
	switch r.Mode {
	case "", PluginsAny:
		return ""
	case PluginsListed:
		if slices.ContainsFunc(r.Allowed, func(a string) bool {
			return file != "" && a == file || publisher != "" && strings.EqualFold(a, publisher)
		}) {
			return ""
		}
		return PluginsListed
	}
	return PluginsOff
}

func (r PluginRules) err(publisher, file string) error {
	switch r.blocks(publisher, file) {
	case "":
		return nil
	case PluginsListed:
		return fmt.Errorf("that plugin isn't on the list of plugins allowed on this computer. Its file's fingerprint is %s", file)
	}
	return errors.New("plugins are turned off on this computer")
}

// pluginBlockedLocked is blocks for a source, empty for one that isn't a plugin.
func (m *Manager) pluginBlockedLocked(srv *server) string {
	if b := srv.spec.Bundle; b != nil {
		return m.rules.blocks(b.Publisher, b.File)
	}
	return ""
}

// PluginRules are the rules now.
func (m *Manager) PluginRules() PluginRules {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.rules
	if r.Mode == "" {
		r.Mode = PluginsAny
	}
	r.Allowed = append([]string{}, r.Allowed...)
	return r
}

// UsePluginRules puts rules in force: plugins they block stop, and their
// tools go.
func (m *Manager) UsePluginRules(r PluginRules) {
	m.mu.Lock()
	m.rules = r
	var stop []*Client
	for _, s := range m.servers {
		if s.spec.Bundle == nil {
			continue
		}
		if m.pluginBlockedLocked(s) == "" {
			if s.enabled {
				m.registerLocked(s)
			}
			continue
		}
		m.unregisterLocked(s)
		if s.client != nil {
			stop = append(stop, s.client)
			s.client = nil
			s.logs.add("info", "Stopped: it isn't allowed on this computer now.")
		}
	}
	m.mu.Unlock()
	for _, c := range stop {
		c.Close()
	}
}

// SetPluginRules changes the rules, and keeps who did.
func (m *Manager) SetPluginRules(ctx context.Context, mode string, allowed []string) (PluginRules, error) {
	now := m.PluginRules()
	if now.Fixed {
		return PluginRules{}, errors.New("this is set where Toskar is deployed (TOSKAR_PLUGINS), so it can't be changed here")
	}
	if !slices.Contains([]string{PluginsAny, PluginsListed, PluginsOff}, mode) {
		return PluginRules{}, errors.New("mode is any, listed, or off")
	}
	at := time.Now().UTC().Truncate(time.Second)
	next := PluginRules{Mode: mode, Allowed: cleanAllowed(allowed), By: auth.PrincipalFrom(ctx).Person.Name, At: &at}
	if len(next.Allowed) > maxAllowedPlugins {
		return PluginRules{}, fmt.Errorf("the list can have %d plugins at most", maxAllowedPlugins)
	}
	// Kept first, so what is in force is never lost at a restart.
	if m.SaveRules != nil {
		if err := m.SaveRules(ctx, next); err != nil {
			return PluginRules{}, err
		}
	}
	m.UsePluginRules(next)
	return next, nil
}
