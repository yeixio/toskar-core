package mcp

import (
	"context"
	"fmt"
	"sort"

	"github.com/yeixio/toskar-core/internal/tools"
)

// SharedSource is a tool source this computer shares with the paired
// computers (#1593): they offer its tools, and the calls run here.
type SharedSource struct {
	ID    string             `json:"id"`
	Name  string             `json:"name"`
	Tools []tools.Definition `json:"tools"`
}

// Shared lists the turned-on sources an Admin shares with the paired
// computers, with their tools. A tool turned off here isn't shared.
func (m *Manager) Shared() []SharedSource {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SharedSource{}
	for _, srv := range m.servers {
		if !srv.enabled || !srv.shared {
			continue
		}
		src := SharedSource{ID: srv.id, Name: srv.spec.Name, Tools: []tools.Definition{}}
		for _, def := range m.definitionsLocked(srv) {
			if m.registry != nil && m.registry.IsDisabled(def.ID) {
				continue
			}
			src.Tools = append(src.Tools, def)
		}
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// CallShared runs one of a shared source's tools for a paired computer.
// The computer that asked keeps the approval; this one only runs it.
func (m *Manager) CallShared(ctx context.Context, id string, args map[string]any) (map[string]any, error) {
	m.mu.Lock()
	var found *sourceTool
	for _, srv := range m.servers {
		if !srv.enabled || !srv.shared {
			continue
		}
		names := map[string]string{}
		for _, t := range srv.tools {
			names[toolID(srv.id, t.Name)] = t.Name
		}
		for _, def := range m.definitionsLocked(srv) {
			if def.ID == id && (m.registry == nil || !m.registry.IsDisabled(def.ID)) {
				found = &sourceTool{m: m, serverID: srv.id, name: names[def.ID], def: def}
			}
		}
	}
	m.mu.Unlock()
	if found == nil {
		return nil, fmt.Errorf("%w %q: it isn't shared from this computer", ErrUnknown, id)
	}
	return found.Execute(ctx, args)
}
