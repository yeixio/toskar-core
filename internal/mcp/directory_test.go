package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// online answers for toskar.ai and GitHub.
type online struct {
	pages map[string][]byte
	asked []string
}

func (o *online) RoundTrip(r *http.Request) (*http.Response, error) {
	o.asked = append(o.asked, r.URL.String())
	body, ok := o.pages[r.URL.String()]
	if !ok {
		return nil, errors.New("the connection was refused")
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

const weatherFile = "https://github.com/ana/weather/releases/download/v1/weather.mcpb"

func directoryHarness(t *testing.T) (*harness, *online, []byte) {
	t.Helper()
	h := bundleHarness(t)
	h.m.DirectoryCopy = filepath.Join(t.TempDir(), "plugins.json")
	file := fakeBundle(t, nil).Bytes()
	sum := sha256.Sum256(file)
	other := strings.Repeat("a", 64)
	entry := func(name, title, description string, more map[string]any, files ...map[string]any) map[string]any {
		out := map[string]any{"name": name, "title": title, "description": description, "version": "1.0.0", "files": files}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	list, err := json.Marshal(map[string]any{"version": 1, "updated": "2026-12-26T10:37:00Z", "plugins": []any{
		entry("io.github.bo/notes", "Notes", "Weather notes", map[string]any{"downloads": 900}, map[string]any{"url": "https://github.com/bo/notes/releases/download/v1/n.mcpb", "sha256": other}),
		entry("io.github.ana/weather", "Weather station", "Reads your own", map[string]any{"downloads": 5, "installed": true},
			map[string]any{"url": "https://github.com/ana/weather/releases/download/v1/other.mcpb", "sha256": other, "os": "plan9"},
			map[string]any{"url": weatherFile, "sha256": hex.EncodeToString(sum[:]), "os": runtime.GOOS}),
		entry("io.github.cy/far", "Far", "For another computer", nil, map[string]any{"url": weatherFile, "sha256": other, "os": "plan9"}),
		entry("io.github.eve/elsewhere", "Elsewhere", "Not on GitHub", nil, map[string]any{"url": "https://github.com.evil.example/a/b/releases/download/v1/x.mcpb", "sha256": other}),
		entry("io.github.eve/script", "Script", "A link that isn't one", map[string]any{"website": "javascript:alert(1)"}, map[string]any{"url": weatherFile, "sha256": other}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	net := &online{pages: map[string][]byte{DirectoryURL: list, weatherFile: file}}
	h.m.Online = &http.Client{Transport: net}
	return h, net, file
}

func directoryNames(v DirectoryView) string {
	var out []string
	for _, p := range v.Plugins {
		out = append(out, p.Title)
	}
	return strings.Join(out, ", ")
}

func TestDirectorySearch(t *testing.T) {
	h, net, _ := directoryHarness(t)
	ctx := context.Background()
	for query, want := range map[string]string{"": "Notes, Weather station", "weather": "Weather station, Notes", "WEATHER notes": "Notes", "ana/": "Weather station", "nothing here": ""} {
		v, err := h.m.Directory(ctx, query, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := directoryNames(v); got != want || v.Stale {
			t.Errorf("%q: %q (stale %v), want %q", query, got, v.Stale, want)
		}
		for _, p := range v.Plugins {
			if p.Installed {
				t.Errorf("%s is said to be installed", p.Title)
			}
		}
	}
	if v, err := h.m.Directory(ctx, "", 1); err != nil || v.Total != 2 || directoryNames(v) != "Weather station" {
		t.Errorf("the second page: %+v, %v", v, err)
	}
	if v, err := h.m.Directory(ctx, "", 99); err != nil || len(v.Plugins) != 0 {
		t.Errorf("past the end: %+v, %v", v, err)
	}
	if len(net.asked) != 1 {
		t.Errorf("toskar.ai was asked %d times", len(net.asked))
	}
}

func TestDirectoryWithoutTheInternet(t *testing.T) {
	h, net, _ := directoryHarness(t)
	ctx := context.Background()
	list := net.pages[DirectoryURL]
	delete(net.pages, DirectoryURL)
	_, err := h.m.Directory(ctx, "", 0)
	if code, _ := contracts.ErrorCode(err); code != "PLUGIN_LIST_UNAVAILABLE" {
		t.Fatalf("with no copy: %v", err)
	}
	net.pages[DirectoryURL] = list
	if _, err := h.m.Directory(ctx, "", 0); err != nil {
		t.Fatal(err)
	}
	delete(net.pages, DirectoryURL)
	// Started again a day later, it has the copy on disk.
	h.m.directory.kept = nil
	h.m.now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	net.asked = nil
	for range 3 {
		v, err := h.m.Directory(ctx, "", 0)
		if err != nil || !v.Stale || v.Total != 2 {
			t.Fatalf("the kept copy: %+v, %v", v, err)
		}
	}
	if len(net.asked) != 1 {
		t.Errorf("toskar.ai was asked %d times while it's away", len(net.asked))
	}
}

func TestDirectoryPluginInstalls(t *testing.T) {
	h, net, file := directoryHarness(t)
	ctx := context.Background()
	reached := []string{}
	h.m.Reached = func(_ context.Context, _ bool, to, detail string) { reached = append(reached, to+": "+detail) }

	if _, err := h.m.ReadListed(ctx, "io.github.ana/nothing", ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("one that isn't listed: %v", err)
	}
	for body, code := range map[string]string{"another file": "PLUGIN_FILE_CHANGED", "": "PLUGIN_DOWNLOAD_FAILED"} {
		net.pages[weatherFile] = []byte(body)
		if body == "" {
			delete(net.pages, weatherFile)
		}
		_, err := h.m.ReadListed(ctx, "io.github.ana/weather", "")
		if got, _ := contracts.ErrorCode(err); got != code {
			t.Errorf("%q: %v, want %s", body, err, code)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(h.m.PluginsDir, uploadDir, "*")); len(left) != 0 {
		t.Errorf("a file that isn't the listed one was kept: %v", left)
	}

	net.pages[weatherFile] = file
	b, err := h.m.ReadListed(ctx, "io.github.ana/weather", "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Weather station" {
		t.Errorf("read %+v", b)
	}
	if want := "toskar.ai: the plugin directory"; reached[0] != want {
		t.Errorf("recorded %v, want %q first", reached, want)
	}
	if want := "github.com: the plugin io.github.ana/weather"; reached[len(reached)-1] != want {
		t.Errorf("recorded %v, want %q last", reached, want)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "1234"}, Network: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	v, err := h.m.Directory(ctx, "station", 0)
	if err != nil || len(v.Plugins) != 1 || !v.Plugins[0].Installed {
		t.Errorf("once installed: %+v, %v", v, err)
	}
}

func TestDirectoryFollowsThePluginRules(t *testing.T) {
	h, net, _ := directoryHarness(t)
	h.m.UsePluginRules(PluginRules{Mode: PluginsOff})
	if _, err := h.m.Directory(context.Background(), "", 0); err == nil {
		t.Error("the directory opened with plugins turned off")
	}
	if len(net.asked) != 0 {
		t.Errorf("asked %v with plugins turned off", net.asked)
	}
}
