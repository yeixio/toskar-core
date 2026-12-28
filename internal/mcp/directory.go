package mcp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/offline"
	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// The directory is the plugins of the Official MCP Registry (#587). The
// registry asks apps to read it through a list someone else keeps, so
// toskar.ai gathers its bundles once a day, and Toskar reads that when a
// person opens the directory. The files stay on their makers' GitHub
// releases, and one is taken only with the SHA-256 the list has.

// DirectoryURL is the list toskar.ai's plugin job writes.
const DirectoryURL = "https://toskar.ai/plugins.json"

const (
	directoryAge     = 12 * time.Hour
	directoryRetry   = 5 * time.Minute
	directoryTimeout = 30 * time.Second
	downloadTimeout  = 20 * time.Minute
	maxDirectory     = 16 << 20
	// DirectoryPage is how many plugins one answer has.
	DirectoryPage = 30
)

// DirectoryPlugin is a plugin of the list, as the app shows it.
type DirectoryPlugin struct {
	// Name is its name in the registry, such as io.github.ana/weather. The
	// registry checked that its maker owns the part before the slash.
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Published   string `json:"published,omitempty"`
	Website     string `json:"website,omitempty"`
	Repository  string `json:"repository,omitempty"`
	// Downloads is how often its newest files were downloaded, when known.
	Downloads int `json:"downloads,omitempty"`
	// Reviewed is set when Toskar's makers looked at this version.
	Reviewed bool `json:"reviewed,omitempty"`
	// Installed is set when this version's file is the one installed here.
	Installed bool `json:"installed,omitempty"`
}

// DirectoryView is one page of a search in the directory.
type DirectoryView struct {
	Plugins []DirectoryPlugin `json:"plugins"`
	// Total is how many match, and run on this kind of computer.
	Total int `json:"total"`
	// Updated is when toskar.ai last wrote the list.
	Updated string `json:"updated,omitempty"`
	// Stale is set when the list couldn't be read just now and the copy
	// kept from before is shown.
	Stale bool `json:"stale,omitempty"`
}

type listedFile struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
}

type listedPlugin struct {
	DirectoryPlugin
	Files []listedFile `json:"files"`
}

type pluginList struct {
	Version int            `json:"version"`
	Updated string         `json:"updated"`
	Plugins []listedPlugin `json:"plugins"`
}

type keptList struct {
	FetchedAt time.Time  `json:"fetched_at"`
	List      pluginList `json:"list"`
}

// directory keeps the list in memory and on disk.
type directory struct {
	mu     sync.Mutex
	kept   *keptList
	failed time.Time
}

// releaseFileRe is a bundle on GitHub's releases. Nothing else is fetched,
// whatever the list says.
var releaseFileRe = regexp.MustCompile(`(?i)^https://github\.com/[\w.-]+/[\w.-]+/releases/download/[^/?#\s]+/[^/?#\s]+\.(mcpb|dxt)$`)

// fileFor is the file for a kind of computer: the one made for it, or one
// that names none.
func (p listedPlugin) fileFor(goos, arch string) *listedFile {
	var best *listedFile
	score := -1
	for i, f := range p.Files {
		if f.OS != "" && f.OS != goos || f.Arch != "" && f.Arch != arch {
			continue
		}
		n := 0
		if f.OS != "" {
			n += 2
		}
		if f.Arch != "" {
			n++
		}
		if n > score {
			best, score = &p.Files[i], n
		}
	}
	return best
}

// Directory searches the list. Every word of query must be in a plugin's
// name, title, or description.
func (m *Manager) Directory(ctx context.Context, query string, offset int) (DirectoryView, error) {
	list, stale, err := m.pluginList(ctx)
	if err != nil {
		return DirectoryView{}, err
	}
	m.matchListed(ctx, list.Plugins)
	words := strings.Fields(strings.ToLower(query))
	type hit struct {
		p     DirectoryPlugin
		file  string
		title bool
	}
	hits := []hit{}
	for _, p := range list.Plugins {
		file := p.fileFor(runtime.GOOS, runtime.GOARCH)
		if file == nil {
			continue
		}
		title := strings.ToLower(p.Title + " " + p.Name)
		all := title + " " + strings.ToLower(p.Description)
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) }) {
			continue
		}
		hits = append(hits, hit{p.DirectoryPlugin, file.SHA256, !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(title, w) })})
	}
	first := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return -1
		}
		return 1
	}
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(first(a.title, b.title), first(a.p.Reviewed, b.p.Reviewed), cmp.Compare(b.p.Downloads, a.p.Downloads),
			strings.Compare(strings.ToLower(a.p.Title), strings.ToLower(b.p.Title)), strings.Compare(a.p.Name, b.p.Name))
	})
	out := DirectoryView{Plugins: []DirectoryPlugin{}, Total: len(hits), Updated: list.Updated, Stale: stale}
	offset = min(max(offset, 0), len(hits))
	installed := m.installedFiles()
	for _, h := range hits[offset:min(offset+DirectoryPage, len(hits))] {
		h.p.Installed = installed[h.file]
		out.Plugins = append(out.Plugins, h.p)
	}
	return out, nil
}

func (m *Manager) installedFiles() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for _, s := range m.servers {
		if b := s.spec.Bundle; b != nil && b.File != "" {
			out[b.File] = true
		}
	}
	return out
}

// ReadListed downloads a plugin of the list and reads it, as ReadBundle does
// a file the person chose. Nothing of it runs.
func (m *Manager) ReadListed(ctx context.Context, name, lang string) (Bundle, error) {
	list, _, err := m.pluginList(ctx)
	if err != nil {
		return Bundle{}, err
	}
	i := slices.IndexFunc(list.Plugins, func(p listedPlugin) bool { return p.Name == name })
	if i < 0 {
		return Bundle{}, fmt.Errorf("%w: the directory has no plugin %q", ErrUnknown, name)
	}
	file := list.Plugins[i].fileFor(runtime.GOOS, runtime.GOARCH)
	if file == nil {
		return Bundle{}, errors.New("that plugin has no file for this kind of computer")
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	if m.Reached != nil {
		m.Reached(ctx, true, "github.com", "the plugin "+name)
	}
	body, err := m.getOnline(ctx, file.URL)
	if err != nil {
		return Bundle{}, notReached(err, contracts.Errorf("PLUGIN_DOWNLOAD_FAILED", nil, "the plugin's file couldn't be downloaded from GitHub: %w", err))
	}
	defer body.Close()
	in := &checkedReader{r: io.LimitReader(body, MaxBundle+1), sum: sha256.New(), want: file.SHA256}
	got, err := m.ReadBundle(in, lang)
	if in.err != nil {
		return Bundle{}, notReached(in.err, contracts.Errorf("PLUGIN_DOWNLOAD_FAILED", nil, "the plugin's file couldn't be downloaded from GitHub: %w", in.err))
	}
	return got, err
}

// checkedReader fails at the end when what it read isn't the file wanted.
type checkedReader struct {
	r    io.Reader
	sum  hash.Hash
	want string
	n    int64
	err  error
}

func (c *checkedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.sum.Write(p[:n])
	c.n += int64(n)
	switch {
	case c.n > MaxBundle:
		err = errors.New("the plugin's file is too big")
	case errors.Is(err, io.EOF) && hex.EncodeToString(c.sum.Sum(nil)) != c.want:
		err = contracts.Errorf("PLUGIN_FILE_CHANGED", nil, "the file on GitHub isn't the one the MCP Registry lists, so it wasn't kept")
	}
	if err != nil && !errors.Is(err, io.EOF) {
		c.err = err
	}
	return n, err
}

// notReached is coded, unless err has a code of its own already, or says that
// the internet, or leave to use it, is what's missing.
func notReached(err, coded error) error {
	if own, _ := contracts.ErrorCode(err); own != "" || outbound.Is(err) || offline.Is(err) {
		return err
	}
	return coded
}

func (m *Manager) getOnline(ctx context.Context, target string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "toskar-daemon")
	client := m.Online
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return resp.Body, nil
}

// pluginList is the list: the kept copy when it's recent, else read from
// toskar.ai now. When that fails the kept copy is given as stale. Nothing is
// read where plugins can't be added.
func (m *Manager) pluginList(ctx context.Context) (pluginList, bool, error) {
	if m.BundlesOff != "" {
		return pluginList{}, false, errors.New(m.BundlesOff)
	}
	if m.PluginsDir == "" {
		return pluginList{}, false, errors.New("this Toskar has no folder for plugins")
	}
	if rules := m.PluginRules(); rules.Mode == PluginsOff {
		return pluginList{}, false, rules.err("", "")
	}
	d := &m.directory
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.kept == nil {
		d.kept = loadList(m.DirectoryCopy)
	}
	now := m.now()
	if d.kept != nil {
		if now.Sub(d.kept.FetchedAt) < directoryAge {
			return d.kept.List, false, nil
		}
		// Typing in the search box asks again and again.
		if now.Sub(d.failed) < directoryRetry {
			return d.kept.List, true, nil
		}
	}
	list, err := m.fetchList(ctx)
	if err != nil {
		if d.kept != nil {
			d.failed = now
			return d.kept.List, true, nil
		}
		return pluginList{}, false, notReached(err, contracts.Errorf("PLUGIN_LIST_UNAVAILABLE", nil, "the plugin directory couldn't be read from toskar.ai: %w", err))
	}
	d.kept = &keptList{FetchedAt: now.UTC(), List: list}
	saveList(m.DirectoryCopy, d.kept)
	return list, false, nil
}

func (m *Manager) fetchList(ctx context.Context) (pluginList, error) {
	target := cmp.Or(m.DirectoryURL, DirectoryURL)
	// The next letter typed in the search box ends this request, not the
	// reading of the list.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), directoryTimeout)
	defer cancel()
	if u, err := url.Parse(target); err == nil && m.Reached != nil {
		m.Reached(ctx, true, u.Host, "the plugin directory")
	}
	body, err := m.getOnline(ctx, target)
	if err != nil {
		return pluginList{}, err
	}
	defer body.Close()
	var list pluginList
	if err := json.NewDecoder(io.LimitReader(body, maxDirectory)).Decode(&list); err != nil {
		return pluginList{}, err
	}
	if list.Version != 1 {
		return pluginList{}, fmt.Errorf("version %d, which this Toskar doesn't read", list.Version)
	}
	list.Plugins = slices.DeleteFunc(list.Plugins, func(p listedPlugin) bool { return !p.usable() })
	for i := range list.Plugins {
		// Toskar's own to say, not the list's.
		list.Plugins[i].Installed = false
	}
	return list, nil
}

func (p listedPlugin) usable() bool {
	for _, link := range []string{p.Website, p.Repository} {
		if link != "" && !strings.HasPrefix(link, "https://") {
			return false
		}
	}
	return p.Name != "" && p.Title != "" && len(p.Files) > 0 && !slices.ContainsFunc(p.Files, func(f listedFile) bool {
		return !releaseFileRe.MatchString(f.URL) || !bundleIDRe.MatchString(f.SHA256)
	})
}

func loadList(file string) *keptList {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var k keptList
	if json.Unmarshal(b, &k) != nil || k.FetchedAt.IsZero() {
		return nil
	}
	return &k
}

func saveList(file string, k *keptList) {
	if file == "" {
		return
	}
	b, err := json.Marshal(k)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return
	}
	tmp := file + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, file)
	}
}
