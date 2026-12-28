package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

// listWeather puts another version of the weather plugin in the list.
func (o *online) listWeather(t *testing.T, version string, file []byte) {
	t.Helper()
	sum := sha256.Sum256(file)
	list, err := json.Marshal(pluginList{Version: 1, Plugins: []listedPlugin{{
		DirectoryPlugin: DirectoryPlugin{Name: "io.github.ana/weather", Title: "Weather station", Version: version},
		Files:           []listedFile{{URL: weatherFile, SHA256: hex.EncodeToString(sum[:])}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	o.pages[DirectoryURL], o.pages[weatherFile] = list, file
}

func TestNewerPluginIsFoundAndUpdated(t *testing.T) {
	h, net, file := directoryHarness(t)
	ctx := context.Background()
	now := time.Now()
	h.m.now = func() time.Time { return now }

	// It came from a file, and nobody opened the directory: toskar.ai isn't asked.
	b, err := h.m.ReadBundle(bytes.NewReader(file), "")
	if err != nil {
		t.Fatal(err)
	}
	added, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "1234"}, Network: &[]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.m.NewerPlugins(ctx, true); len(got) != 0 || len(net.asked) != 0 {
		t.Fatalf("a plugin of no directory: %+v, asked %v", got, net.asked)
	}

	// Opening it shows the file is a listed one.
	if _, err := h.m.Directory(ctx, "", 0); err != nil {
		t.Fatal(err)
	}
	plugin := func() PluginView {
		v, _ := h.m.Get(added.Server.ID)
		return *v.Plugin
	}
	if p := plugin(); p.Listed != "io.github.ana/weather" || p.Newer != "" {
		t.Fatalf("matched as %+v", p)
	}

	next := fakeBundle(t, func(m map[string]any) { m["version"] = "1.1.0" }).Bytes()
	net.listWeather(t, "1.1.0", next)
	asked := len(net.asked)
	if got := h.m.NewerPlugins(ctx, true); len(got) != 0 || len(net.asked) != asked {
		t.Errorf("with a list just read: %+v, asked %v", got, net.asked[asked:])
	}
	now = now.Add(directoryAge)
	if got := h.m.NewerPlugins(ctx, false); len(got) != 0 || len(net.asked) != asked {
		t.Errorf("without asking: %+v, asked %v", got, net.asked[asked:])
	}
	got := h.m.NewerPlugins(ctx, true)
	if want := (NewerPlugin{Title: "Weather station", Name: "io.github.ana/weather", Installed: "1.0.0", Newer: "1.1.0"}); len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if p := plugin(); p.Newer != "1.1.0" {
		t.Errorf("its card: %+v", p)
	}

	if b, err = h.m.ReadListed(ctx, "io.github.ana/weather", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Update: true}); err != nil {
		t.Fatal(err)
	}
	if p := plugin(); p.Version != "1.1.0" || p.Listed == "" || p.Newer != "" {
		t.Errorf("once updated: %+v", p)
	}

	// Ahead of the list, with a file the list doesn't have yet.
	later := fakeBundle(t, func(m map[string]any) { m["version"] = "1.3.0" }).Bytes()
	if b, err = h.m.ReadBundle(bytes.NewReader(later), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Update: true}); err != nil {
		t.Fatal(err)
	}
	net.listWeather(t, "1.2.0", next)
	now = now.Add(directoryAge)
	if got := h.m.NewerPlugins(ctx, true); len(got) != 0 {
		t.Errorf("an older version is offered: %+v", got)
	}

	// Taken off the list.
	net.pages[DirectoryURL] = []byte(`{"version": 1, "plugins": []}`)
	now = now.Add(directoryAge)
	if got := h.m.NewerPlugins(ctx, true); len(got) != 0 {
		t.Errorf("off the list: %+v", got)
	}
}
