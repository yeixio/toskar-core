package mcp

import (
	"cmp"
	"context"
	"runtime"
	"slices"

	"github.com/yeixio/toskar-core/internal/updates"
)

// Listing is a plugin of the directory, and the version of it that is
// installed as the directory counts them.
type Listing struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// NewerPlugin is an installed plugin the directory has a later version of.
type NewerPlugin struct {
	// Title is what its card here is called, and Name what the directory
	// calls it.
	Title, Name      string
	Installed, Newer string
}

// NewerPlugins are the plugins turned on here that the directory has a later
// version of (#587). With ask set it reads the list from toskar.ai when the
// kept copy is old, but only for someone who has a plugin of the directory.
func (m *Manager) NewerPlugins(ctx context.Context, ask bool) []NewerPlugin {
	m.matchListed(ctx, m.keptPlugins())
	if ask && m.anyListed() {
		if list, _, err := m.pluginList(ctx); err == nil {
			m.matchListed(ctx, list.Plugins)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []NewerPlugin
	for _, s := range m.servers {
		if b := s.spec.Bundle; b != nil && b.Listed != nil && s.newer != "" && s.enabled {
			out = append(out, NewerPlugin{Title: s.spec.Name, Name: b.Listed.Name, Installed: b.Version, Newer: s.newer})
		}
	}
	slices.SortFunc(out, func(a, b NewerPlugin) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (m *Manager) anyListed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		if b := s.spec.Bundle; b != nil && b.Listed != nil {
			return true
		}
	}
	return false
}

// keptPlugins is the list as last read, however old. Nothing is fetched.
func (m *Manager) keptPlugins() []listedPlugin {
	d := &m.directory
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.kept == nil {
		d.kept = loadList(m.DirectoryCopy)
	}
	if d.kept == nil {
		return nil
	}
	return d.kept.List.Plugins
}

// matchListed finds the installed plugins in the list by their files, so one
// installed from a file counts too, and sees which are behind it.
func (m *Manager) matchListed(ctx context.Context, list []listedPlugin) {
	if len(list) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		b := s.spec.Bundle
		if b == nil {
			continue
		}
		s.newer = ""
		at := -1
		if b.Listed != nil {
			at = slices.IndexFunc(list, func(p listedPlugin) bool { return p.Name == b.Listed.Name })
		}
		if at < 0 || !list[at].has(b.File) {
			if same := slices.IndexFunc(list, func(p listedPlugin) bool { return p.has(b.File) }); same >= 0 {
				at = same
			}
		}
		if at < 0 {
			continue
		}
		p := list[at]
		if p.has(b.File) {
			if is := (Listing{Name: p.Name, Version: p.Version}); b.Listed == nil || *b.Listed != is {
				ref := *b
				ref.Listed = &is
				s.spec.Bundle = &ref
				if err := m.saveLocked(context.WithoutCancel(ctx), s); err != nil {
					s.logs.add("error", "What the directory calls it couldn't be saved: "+err.Error())
				}
			}
			continue
		}
		if p.fileFor(runtime.GOOS, runtime.GOARCH) != nil && updates.Newer(p.Version, b.Listed.Version) {
			s.newer = p.Version
		}
	}
}

func (p listedPlugin) has(file string) bool {
	return file != "" && slices.ContainsFunc(p.Files, func(f listedFile) bool { return f.SHA256 == file })
}
