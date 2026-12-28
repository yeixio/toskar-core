package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/plugbox"
	"github.com/yeixio/toskar-core/internal/tools"
)

// Another version of a plugin takes the place of the one that's installed,
// with its settings, what the person allowed, and its data. One that can't
// start changes nothing.
func TestUpdateBundle(t *testing.T) {
	h := bundleHarness(t)
	ctx := context.Background()
	read := func(change func(m map[string]any)) Bundle {
		t.Helper()
		b, err := h.m.ReadBundle(fakeBundle(t, change), "")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const pin = "blue-horse-42"
	reach := []string{"nas.local:8123"}
	folder := t.TempDir()
	first := read(nil)
	if _, err := h.m.Add(ctx, AddRequest{Bundle: first.ID, Network: &reach, Values: map[string]string{"pin": pin, "folders": folder, "round": "true", "count": "7"}}); err != nil {
		t.Fatal(err)
	}
	name, id := "Roof station", "weather-station"
	if _, err := h.m.Update(ctx, id, Update{Name: &name, Policies: map[string]string{"get_weather": tools.PolicyAllow}}); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(h.m.PluginsDir, id)
	if err := os.WriteFile(filepath.Join(own, "data", "log"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func() Spec {
		sec, _ := h.m.readSecrets(id)
		return h.m.placed(join(h.m.servers[id].spec, sec))
	}

	next := func(m map[string]any) { m["version"], m["author"] = "1.1.0", map[string]any{"name": "Bo"} }
	b := read(next)
	sandboxed := plugbox.Available() == nil
	if b.Installed != "1.0.0" || b.InstalledAuthor != "Ana" || !b.Fields[0].Kept || b.Fields[0].Default != "" || b.Fields[1].Default != folder || b.Fields[3].Default != "7" || sandboxed != slices.Equal(b.Reaches, reach) {
		t.Fatalf("read = %+v", b)
	}

	// One that can't start leaves the old one as it was.
	broken := read(func(m map[string]any) {
		m["version"] = "1.0.5"
		m["server"].(map[string]any)["mcp_config"].(map[string]any)["command"] = "${__dirname}/server/gone"
	})
	if _, err := h.m.Add(ctx, AddRequest{Bundle: broken.ID, Update: true}); err == nil || !strings.Contains(err.Error(), "version 1.0.0 stays") {
		t.Fatal(err)
	}
	if v, _ := h.m.Get(id); v.Plugin.Version != "1.0.0" || v.Status != StatusReady {
		t.Fatalf("after a failed update: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(own, "v1.0.5")); !os.IsNotExist(err) {
		t.Fatal("the version that didn't start is still there")
	}
	if out, err := h.m.Call(ctx, id, "get_weather", map[string]any{"city": "Bergen"}); err != nil || out["text"] != "Sunny in Bergen" {
		t.Fatalf("the old one: %v, %v", out, err)
	}

	added, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Update: true, Values: map[string]string{"pin": "", "count": "9"}})
	if err != nil {
		t.Fatal(err)
	}
	v := added.Server
	if v.ID != id || v.Name != name || v.Plugin.Version != "1.1.0" || v.Plugin.Author != "Bo" || v.Plugin.Sandboxed != sandboxed || sandboxed && !slices.Equal(v.Plugin.Network, reach) || len(h.m.List(ctx)) != 1 {
		t.Fatalf("view = %+v", v)
	}
	if i := slices.IndexFunc(v.Tools, func(t ToolView) bool { return t.Remote == "get_weather" }); i < 0 || v.Tools[i].Policy != tools.PolicyAllow {
		t.Fatalf("tools = %+v", v.Tools)
	}
	r := run()
	if r.Env["STATION"] != pin || r.Env["HOW_MANY"] != "9" || r.Env["ROUND"] != "true" || !slices.Contains(r.Args, folder) || !strings.HasSuffix(r.Dir, "v1.1.0") {
		t.Fatalf("runs %+v", r)
	}
	if raw, err := os.ReadFile(filepath.Join(own, "data", "log")); err != nil || string(raw) != "kept" {
		t.Fatalf("its data: %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(own, "v1.0.0")); !os.IsNotExist(err) {
		t.Fatal("the old version is still there")
	}
	var stored string
	if err := h.db.SQL.QueryRow(`SELECT spec FROM mcp_servers`).Scan(&stored); err != nil || strings.Contains(stored, pin) {
		t.Fatalf("stored %s, %v", stored, err)
	}

	// The same version again, as while someone writes one.
	if _, err := h.m.Add(ctx, AddRequest{Bundle: read(next).ID, Update: true}); err != nil {
		t.Fatal(err)
	}
	if dir := run().Dir; !strings.HasSuffix(dir, "v1.1.0-2") {
		t.Fatalf("runs in %s", dir)
	}
	// Turned off, it stays off.
	off := false
	if _, err := h.m.Update(ctx, id, Update{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	added, err = h.m.Add(ctx, AddRequest{Bundle: read(nil).ID, Update: true})
	if err != nil || added.Server.Enabled || added.Server.Running || added.Server.Plugin.Version != "1.0.0" {
		t.Fatalf("turned off: %+v, %v", added, err)
	}
}

// What a new version asks for beyond the installed one stands out.
func TestUpdateSaysWhatIsNew(t *testing.T) {
	h := bundleHarness(t)
	asks := func(version string, network []string, write bool) func(m map[string]any) {
		return func(m map[string]any) {
			m["version"] = version
			m["_meta"] = map[string]any{"ai.toskar": map[string]any{"network": network, "folders": []any{map[string]any{"setting": "folders", "write": write}}}}
		}
	}
	b, err := h.m.ReadBundle(fakeBundle(t, asks("1.0.0", []string{"a.example"}, false)), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Add(context.Background(), AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "x", "folders": t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	b, err = h.m.ReadBundle(fakeBundle(t, asks("2.0.0", []string{"a.example", "b.example"}, true)), "")
	if err != nil {
		t.Fatal(err)
	}
	sandboxed := plugbox.Available() == nil
	if b.InstalledAuthor != "" || sandboxed != slices.Equal(b.NewNetwork, []string{"b.example"}) || sandboxed != b.Folders[0].New {
		t.Fatalf("read = %+v", b)
	}
}
