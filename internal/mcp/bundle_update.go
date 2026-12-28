package mcp

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/plugbox"
)

// installedManifest reads the manifest of an installed bundle, or an empty
// one when it can't be read, as if it had asked for nothing.
func (m *Manager) installedManifest(ref BundleRef) *bundleManifest {
	b := &bundleManifest{}
	raw, err := os.ReadFile(filepath.Join(m.PluginsDir, filepath.FromSlash(ref.Folder), "manifest.json"))
	if err != nil || json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), b) != nil {
		return &bundleManifest{}
	}
	return b
}

// compare says what a file changes about the version of it that is
// installed, and fills in the settings that one has.
func (m *Manager) compare(out *Bundle, b *bundleManifest, id string, ref BundleRef) {
	was := m.installedManifest(ref)
	out.Installed = ref.Version
	switch by := b.signed.Publisher; {
	case ref.Publisher != "" && !strings.EqualFold(ref.Publisher, by):
		out.InstalledPublisher = ref.Publisher
	case ref.Publisher == "" && ref.Author != b.Author.Name:
		out.InstalledAuthor = ref.Author
	}
	sec, _ := m.readSecrets(id)
	for i, f := range out.Fields {
		if f.Secret {
			out.Fields[i].Kept = sec.Settings[f.Key] != ""
		} else if v, ok := ref.Settings[f.Key]; ok {
			out.Fields[i].Default = v
		}
	}
	if !ref.Sandboxed {
		// It had everything, so nothing is new.
		return
	}
	if asks := b.asks(); asks != nil {
		before := was.asks()
		for i, n := range *asks {
			if before == nil || !slices.Contains(*before, n) {
				// As the person reads it, which has translated labels in it.
				out.NewNetwork = append(out.NewNetwork, (*out.Network)[i])
			}
		}
	} else {
		out.Reaches = []string{}
		for _, h := range ref.Hosts {
			if h.Typed {
				out.Reaches = append(out.Reaches, h.String())
			}
		}
	}
	i := 0
	for _, s := range b.UserConfig {
		if !s.path() {
			continue
		}
		had := slices.ContainsFunc(was.UserConfig, func(o bundleSetting) bool { return o.key == s.key && o.path() })
		out.Folders[i].New = !had || b.writes(s.key) && !was.writes(s.key)
		i++
	}
}

// updateBundle puts another version in place of an installed one, with its
// settings, permissions, and data. When the new one can't start, the old one
// stays.
func (m *Manager) updateBundle(ctx context.Context, srv *server, z *zip.Reader, b *bundleManifest, req AddRequest) error {
	srv.connMu.Lock()
	defer srv.connMu.Unlock()
	m.mu.Lock()
	was := srv.spec.clone()
	m.mu.Unlock()
	ref := *was.Bundle
	sandbox := plugbox.Available() == nil
	if ref.Sandboxed && !sandbox {
		return errors.New("it runs in a sandbox, which can't start on this computer now")
	}
	secrets, err := m.readSecrets(srv.id)
	if err != nil {
		return err
	}
	typed := map[string]string{}
	for _, s := range b.UserConfig {
		v, given := req.Values[s.key]
		if s.Sensitive && v == "" {
			v, given = secrets.Settings[s.key]
		} else if !given {
			v, given = ref.Settings[s.key]
		}
		if given {
			typed[s.key] = v
		}
	}
	network := req.Network
	if network == nil && ref.Sandboxed {
		var may []string
		for _, h := range ref.Hosts {
			if h.Typed {
				may = append(may, h.String())
			}
		}
		network = &may
	}
	spec, err := b.spec(typed, network, sandbox)
	if err != nil {
		return err
	}
	if ref.Listed != nil {
		spec.Bundle.Listed = &Listing{Name: ref.Listed.Name, Version: b.Version}
	}
	before := m.installedManifest(ref)
	// What the person changed on its card stays.
	if was.Name != before.title() {
		spec.Name = was.Name
	}
	if !slices.Equal(was.Keywords, cleanKeywords(before.Meta.Toskar.Keywords)) {
		spec.Keywords = was.Keywords
	}
	base := spec.Bundle.Folder
	for n := 2; ; n++ {
		if _, err := os.Lstat(m.unpacked(*spec.Bundle)); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		spec.Bundle.Folder = fmt.Sprintf("%s-%d", base, n)
	}
	if err := unpack(z, m.unpacked(*spec.Bundle)); err != nil {
		_ = os.RemoveAll(m.unpacked(*spec.Bundle))
		return err
	}
	stored, sec := split(spec)

	m.mu.Lock()
	c := srv.client
	srv.client = nil
	info := srv.info
	m.mu.Unlock()
	if c != nil {
		// Both have the same data folder, so they don't run together.
		c.Close()
	}
	swap := func(s Spec, sec Secrets, info serverInfo) error {
		err := m.writeSecrets(srv.id, sec)
		m.mu.Lock()
		srv.spec, srv.info = s, info
		m.mu.Unlock()
		return err
	}
	err = swap(stored, sec, serverInfo{})
	if err == nil {
		cctx, cancel := context.WithTimeout(ctx, m.ConnectTimeout)
		if c, err = m.dial(cctx, srv); err == nil {
			if err = m.adopt(cctx, srv, c); err != nil {
				c.Close()
			}
		}
		cancel()
	}
	if err != nil {
		err = m.explain(srv, err)
		_ = os.RemoveAll(m.unpacked(*spec.Bundle))
		if berr := swap(was, secrets, info); berr != nil {
			return errors.Join(err, berr)
		}
		srv.logs.add("error", fmt.Sprintf("Version %s didn't start, so version %s stays: %v", b.Version, ref.Version, err))
		return fmt.Errorf("version %s didn't start, so version %s stays: %w", b.Version, ref.Version, err)
	}
	m.mu.Lock()
	if m.servers[srv.id] != srv {
		srv.client = nil
		m.mu.Unlock()
		c.Close()
		_ = m.secrets.Delete(secretName(srv.id))
		_ = m.removeBundle(spec.Bundle)
		return fmt.Errorf("%w %q", ErrUnknown, srv.id)
	}
	if !srv.enabled {
		srv.client = nil
		go c.Close()
	}
	err = m.saveLocked(context.WithoutCancel(ctx), srv)
	if srv.enabled {
		m.registerLocked(srv)
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	srv.logs.add("info", fmt.Sprintf("Updated from version %s to %s.", ref.Version, b.Version))
	m.dropVersions(*spec.Bundle)
	return nil
}

func (m *Manager) unpacked(ref BundleRef) string {
	return filepath.Join(m.PluginsDir, filepath.FromSlash(ref.Folder))
}

// dropVersions deletes the other versions of a bundle, and keeps its data.
func (m *Manager) dropVersions(ref BundleRef) {
	slug, folder := path.Split(ref.Folder)
	if slug = strings.Trim(slug, "/"); slug == "" || !filepath.IsLocal(slug) {
		return
	}
	own := filepath.Join(m.PluginsDir, slug)
	entries, _ := os.ReadDir(own)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "v") && e.Name() != folder {
			_ = os.RemoveAll(filepath.Join(own, e.Name()))
		}
	}
}
