package mcp

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/plugbox"
	"github.com/yeixio/toskar-core/internal/tools"
)

// zipOf is a ZIP with these files, by name.
func zipOf(t *testing.T, files map[string]string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

// fakeBundle runs this test binary as the fake server.
func fakeBundle(t *testing.T, change func(m map[string]any)) *bytes.Buffer {
	t.Helper()
	m := map[string]any{
		"manifest_version": "0.3", "name": "Weather-Station", "display_name": "Weather station", "version": "1.0.0",
		"description": "Reads your own weather station.", "author": map[string]any{"name": "Ana"},
		"server": map[string]any{
			"type": "binary", "entry_point": "server/run",
			"mcp_config": map[string]any{
				"command": os.Args[0], "args": []string{"-test.run=^$", "--", "${__dirname}/server/run", "${user_config.folders}", "p=${user_config.pin}"},
				"env": map[string]string{"MCP_FAKE": "1", "STATION": "${user_config.pin}", "ROUND": "${user_config.round}", "LEFT_BLANK": "${user_config.note}", "HOW_MANY": "${user_config.count}"},
			},
		},
		"tools": []any{map[string]any{"name": "get_weather", "description": "The weather now"}},
		"user_config": json.RawMessage(`{
			"pin": {"type": "string", "title": "PIN", "sensitive": true, "required": true},
			"folders": {"type": "directory", "title": "Folders", "multiple": true, "default": ["${HOME}/a", "${HOME}/b"]},
			"round": {"type": "boolean", "title": "Round"},
			"count": {"type": "number", "title": "Readings", "default": 5, "max": 10},
			"note": {"type": "string"}
		}`),
		"compatibility": map[string]any{"toskar": ">=1.19.0"},
		"_meta":         map[string]any{"ai.toskar": map[string]any{"keywords": []string{"rain gauge"}}},
	}
	if change != nil {
		change(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return zipOf(t, map[string]string{"manifest.json": string(raw), "server/run": "#!/bin/sh\n"})
}

func bundleHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.m.PluginsDir = filepath.Join(t.TempDir(), "plugins")
	h.m.version = "1.19.0"
	return h
}

func TestBundleInstallsAndGoes(t *testing.T) {
	h := bundleHarness(t)
	ctx := context.Background()
	b, err := h.m.ReadBundle(fakeBundle(t, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Weather station" || b.Author != "Ana" || len(b.Tools) != 1 || b.Missing != "" || b.Installed != "" {
		t.Fatalf("bundle = %+v", b)
	}
	home, _ := os.UserHomeDir()
	var keys []string
	for _, f := range b.Fields {
		keys = append(keys, f.Key+":"+f.Kind)
	}
	if got := strings.Join(keys, " "); got != "pin: folders:folders round:switch count:number note:" {
		t.Fatalf("fields = %s", got)
	}
	if f := b.Fields; !f[0].Secret || f[0].Optional || f[1].Default != home+"/a\n"+home+"/b" || f[3].Default != "5" || f[4].Label != "note" {
		t.Fatalf("fields = %+v", b.Fields)
	}
	if n := len(h.m.List(ctx)); n != 0 {
		t.Fatalf("reading it added %d sources", n)
	}

	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID}); err == nil || !strings.Contains(err.Error(), "PIN") {
		t.Fatalf("without the PIN: %v", err)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "x", "count": "11"}}); err == nil || !strings.Contains(err.Error(), "10") {
		t.Fatalf("over the most allowed: %v", err)
	}
	const pin = "blue-horse-42"
	none := []string{}
	added, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Network: &none, Values: map[string]string{"pin": pin, "folders": "/x\n/y z\n", "round": "true", "count": "7"}})
	if err != nil {
		t.Fatal(err)
	}
	v := added.Server
	if v.ID != "weather-station" || v.Plugin == nil || v.Plugin.Version != "1.0.0" || v.Description == "" || v.Status != StatusReady {
		t.Fatalf("view = %+v", v)
	}
	// Its word on what only reads isn't taken.
	for _, tool := range v.Tools {
		if tool.Remote == "get_weather" && (tool.Policy != tools.PolicyAsk || tool.Risk != tools.RiskRead) {
			t.Fatalf("get_weather = %+v", tool)
		}
	}
	var stored string
	if err := h.db.SQL.QueryRow(`SELECT spec FROM mcp_servers`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	// The PIN looks like no secret, and the manifest says it is one.
	if shown, _ := json.Marshal(v); strings.Contains(stored, pin) || strings.Contains(string(shown), pin) {
		t.Fatalf("the PIN shows: %s", stored)
	}
	if !strings.Contains(stored, "${__dirname}/server/run") || strings.Contains(stored, h.m.PluginsDir) {
		t.Fatalf("the folder is fixed in place: %s", stored)
	}

	h.m.mu.Lock()
	srv := h.m.servers["weather-station"]
	h.m.mu.Unlock()
	sec, _ := h.m.readSecrets("weather-station")
	run := h.m.placed(join(srv.spec, sec))
	dir := filepath.Join(h.m.PluginsDir, "weather-station", "v1.0.0")
	if want := []string{"-test.run=^$", "--", dir + "/server/run", "/x", "/y z", "p=" + pin}; strings.Join(run.Args, "|") != strings.Join(want, "|") || run.Dir != dir {
		t.Fatalf("args = %q in %s", run.Args, run.Dir)
	}
	if _, blank := run.Env["LEFT_BLANK"]; blank || run.Env["STATION"] != pin || run.Env["ROUND"] != "true" || run.Env["HOW_MANY"] != "7" {
		t.Fatalf("env = %+v", run.Env)
	}

	// Changing it keeps the secret a secret, and it can't be pointed elsewhere.
	spec := srv.spec.clone()
	spec.Bundle = &BundleRef{Folder: "../.."}
	if _, err := h.m.Replace(ctx, v.ID, spec, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SQL.QueryRow(`SELECT spec FROM mcp_servers`).Scan(&stored); err != nil || strings.Contains(stored, pin) || strings.Contains(stored, "../..") {
		t.Fatalf("after a change: %v %s", err, stored)
	}

	again, err := h.m.ReadBundle(fakeBundle(t, func(m map[string]any) { m["version"] = "1.1.0" }), "")
	if err != nil || again.Installed != "1.0.0" {
		t.Fatalf("read again = %+v, %v", again, err)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: again.ID, Values: map[string]string{"pin": pin}}); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("installed twice: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "server", "run")); err != nil {
		t.Fatalf("the refused one took the first away: %v", err)
	}

	if err := h.m.Remove(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.m.PluginsDir, "weather-station")); !os.IsNotExist(err) {
		t.Fatalf("its folder stayed: %v", err)
	}
}

func TestBundleThatCannotStartLeavesNothing(t *testing.T) {
	h := bundleHarness(t)
	b, err := h.m.ReadBundle(fakeBundle(t, func(m map[string]any) {
		m["server"] = map[string]any{"type": "binary", "entry_point": "server/gone"}
		delete(m, "user_config")
	}), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Add(context.Background(), AddRequest{Bundle: b.ID, Network: &[]string{}}); err == nil || strings.Contains(err.Error(), "Choose what") {
		t.Fatal("it started")
	}
	if _, err := os.Stat(filepath.Join(h.m.PluginsDir, "weather-station")); !os.IsNotExist(err) || len(h.sec.m) != 0 {
		t.Fatalf("something stayed: %v, %d secrets", err, len(h.sec.m))
	}
	// The file waits for another try, for an hour.
	h.m.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	h.m.dropUploads(h.m.now().Add(-uploadKept))
	if _, err := h.m.Add(context.Background(), AddRequest{Bundle: b.ID}); err == nil || !strings.Contains(err.Error(), "choose the file again") {
		t.Fatalf("after two hours: %v", err)
	}
}

func TestBundleRefused(t *testing.T) {
	h := bundleHarness(t)
	manifest := `{"manifest_version":"0.3","name":"x","version":"1","server":{"type":"node","entry_point":"a.js"}}`
	link := func() *bytes.Buffer {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, _ := z.Create("manifest.json")
		_, _ = w.Write([]byte(manifest))
		hdr := &zip.FileHeader{Name: "etc"}
		hdr.SetMode(0o777 | fs.ModeSymlink)
		w, _ = z.CreateHeader(hdr)
		_, _ = w.Write([]byte("/etc"))
		_ = z.Close()
		return &buf
	}
	with := func(change func(m map[string]any)) *bytes.Buffer { return fakeBundle(t, change) }
	for name, c := range map[string]struct {
		file *bytes.Buffer
		says string
	}{
		"not a zip":     {bytes.NewBufferString("hello"), "can't be opened"},
		"no manifest":   {zipOf(t, map[string]string{"a.js": ""}), "no manifest.json"},
		"broken":        {zipOf(t, map[string]string{"manifest.json": "{"}), "isn't right"},
		"up and out":    {zipOf(t, map[string]string{"manifest.json": manifest, "../../evil": ""}), "leave its folder"},
		"from the root": {zipOf(t, map[string]string{"manifest.json": manifest, "/etc/evil": ""}), "leave its folder"},
		"backslashes":   {zipOf(t, map[string]string{"manifest.json": manifest, `..\evil`: ""}), "leave its folder"},
		"a link":        {link(), "is a link"},
		"no name":       {with(func(m map[string]any) { m["name"] = "../" }), "no name"},
		"other server":  {with(func(m map[string]any) { m["server"] = map[string]any{"type": "wasm"} }), "wasm"},
		"other system": {with(func(m map[string]any) {
			m["compatibility"] = map[string]any{"platforms": []string{"plan9"}}
		}), "operating system"},
		"newer Toskar": {with(func(m map[string]any) { m["compatibility"] = map[string]any{"toskar": ">=99.0.0"} }), "99.0.0"},
	} {
		if _, err := h.m.ReadBundle(c.file, ""); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, id := range []string{"../../etc/passwd", strings.Repeat("a", 64)} {
		if _, err := h.m.Add(context.Background(), AddRequest{Bundle: id}); err == nil || !strings.Contains(err.Error(), "choose the file again") {
			t.Errorf("id %q: %v", id, err)
		}
	}
	// A source from settings can't claim to be a bundle, whose folder is
	// deleted with it.
	spec := fakeStdioSpec("Sly", nil)
	spec.Bundle = &BundleRef{Folder: "x/v1"}
	added, err := h.m.Add(context.Background(), AddRequest{Spec: &spec})
	if err != nil || added.Server.Plugin != nil {
		t.Fatalf("added = %+v, %v", added.Server, err)
	}
	h.m.BundlesOff = "not here"
	if _, err := h.m.ReadBundle(with(nil), ""); err == nil || err.Error() != "not here" {
		t.Fatalf("where bundles are off: %v", err)
	}
}

func TestBundleStartsWithoutConfig(t *testing.T) {
	for kind, want := range map[string]string{
		"node":   "node ${__dirname}/src/main",
		"python": "python ${__dirname}/src/main",
		"uv":     "uv run --directory ${__dirname} src/main",
		"binary": "${__dirname}/src/main",
	} {
		var m bundleManifest
		m.Server.Type, m.Server.EntryPoint = kind, "src/main"
		c := m.config()
		if got := strings.Join(append([]string{c.Command}, c.Args...), " "); got != want {
			t.Errorf("%s: %s", kind, got)
		}
	}
	var m bundleManifest
	m.Server.Config = &bundleConfig{Command: "a", Args: []string{"1"}, Env: map[string]string{"K": "all"},
		Overrides: map[string]bundleConfig{bundlePlatform(): {Command: "b", Env: map[string]string{"K": "here"}}}}
	if c := m.config(); c.Command != "b" || c.Args[0] != "1" || c.Env["K"] != "here" {
		t.Errorf("for this system: %+v", c)
	}
}

// A plugin in its sandbox: what the page asks, what it's given, and that it
// still answers.
func TestBundleInSandbox(t *testing.T) {
	if err := plugbox.Available(); err != nil {
		t.Skip(err)
	}
	h := bundleHarness(t)
	ctx := context.Background()
	docs := t.TempDir()
	says := func(m map[string]any) {
		m["_meta"] = map[string]any{"ai.toskar": map[string]any{
			"network": []string{"${user_config.address}", "api.weather.example"},
			"folders": []any{map[string]any{"setting": "out", "write": true}},
		}}
		m["user_config"] = json.RawMessage(`{
			"address": {"type": "string", "title": "Station address", "required": true},
			"in": {"type": "directory", "title": "Reads"},
			"out": {"type": "directory", "title": "Writes"}
		}`)
	}
	b, err := h.m.ReadBundle(fakeBundle(t, says), "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Sandbox != "on" || b.Network == nil || strings.Join(*b.Network, " ") != "{Station address} api.weather.example" {
		t.Fatalf("bundle = %+v", b)
	}
	if len(b.Folders) != 2 || b.Folders[0].Write || !b.Folders[1].Write {
		t.Fatalf("folders = %+v", b.Folders)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"address": "x", "in": "/"}}); err == nil || !strings.Contains(err.Error(), "can't be given") {
		t.Fatalf("the whole disk: %v", err)
	}
	added, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"address": "http://192.168.1.20:8080/api", "out": docs}})
	if err != nil {
		t.Fatal(err)
	}
	p := added.Server.Plugin
	if !p.Sandboxed || strings.Join(p.Network, " ") != "192.168.1.20:8080 api.weather.example" || len(added.Server.Tools) == 0 {
		t.Fatalf("added = %+v", added.Server)
	}
	h.m.mu.Lock()
	ref := h.m.servers[added.Server.ID].spec.Bundle
	h.m.mu.Unlock()
	if len(ref.Folders) != 1 || ref.Folders[0].Path != docs || !ref.Folders[0].Write || !ref.Hosts[0].Typed || ref.Hosts[1].Typed {
		t.Fatalf("ref = %+v", ref)
	}
	got, err := h.m.Call(ctx, added.Server.ID, "get_weather", map[string]any{"city": "Oslo"})
	if err != nil {
		t.Fatalf("call = %v, %v", got, err)
	}

	// A list that changes keeps what the plugin asked for as its own.
	list := []string{"api.weather.example", "nas.local", " "}
	v, err := h.m.Update(ctx, added.Server.ID, Update{Network: &list})
	if err != nil || strings.Join(v.Plugin.Network, " ") != "api.weather.example nas.local" || v.Running {
		t.Fatalf("changed = %+v, %v", v, err)
	}
	h.m.mu.Lock()
	ref = h.m.servers[added.Server.ID].spec.Bundle
	h.m.mu.Unlock()
	if ref.Hosts[0].Typed || !ref.Hosts[1].Typed {
		t.Fatalf("hosts = %+v", ref.Hosts)
	}
	if h.m.GoesOnline(added.Server.ID) != false {
		t.Fatal("it counts as something Toskar can't see")
	}

	// One that says nothing gets nothing until a person chooses.
	silent, err := h.m.ReadBundle(fakeBundle(t, func(m map[string]any) { m["name"] = "other"; delete(m, "_meta"); delete(m, "user_config") }), "")
	if err != nil || silent.Network != nil {
		t.Fatalf("silent = %+v, %v", silent, err)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: silent.ID}); err == nil || !strings.Contains(err.Error(), "Choose what it may") {
		t.Fatalf("not chosen: %v", err)
	}
	plain := fakeStdioSpec("Plain", nil)
	other, err := h.m.Add(ctx, AddRequest{Spec: &plain})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Update(ctx, other.Server.ID, Update{Network: &list}); err == nil {
		t.Fatal("a source with no sandbox took a list")
	}
}
