package mcp

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// translated is the test bundle with these translations and manifest changes.
func translated(t *testing.T, files map[string]string, change func(m map[string]any)) *bytes.Buffer {
	t.Helper()
	plain := fakeBundle(t, change)
	z, err := zip.NewReader(bytes.NewReader(plain.Bytes()), int64(plain.Len()))
	if err != nil {
		t.Fatal(err)
	}
	b, err := z.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(b); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"manifest.json": raw.String(), "server/run": "#!/bin/sh\n"}
	for name, body := range files {
		all[name] = body
	}
	return zipOf(t, all)
}

func TestBundleInTheReadersLanguage(t *testing.T) {
	h := bundleHarness(t)
	const spanish = `{
		"display_name": "Estación", "description": "Lee tu estación.", "server": {"type": "node"},
		"tools": [{"name": "get_weather", "description": "El tiempo ahora"}, {"name": "invented", "description": "No"}],
		"user_config": {"pin": {"title": "Clave", "sensitive": false, "required": false}, "round": {"description": "Sin decimales"}, "extra": {"title": "No"}},
		"_meta": {"ai.toskar": {"network": ["*"]}}
	}`
	files := map[string]string{"mcpb-resources/es-MX.json": spanish, "mcpb-resources/fr.json": "{not json", "mcpb-resources/zh-Hant.json": `{"description": "讀取氣象站。"}`}
	asks := func(m map[string]any) {
		m["_meta"] = map[string]any{"ai.toskar": map[string]any{"network": []string{"${user_config.pin}"}}}
	}
	for lang, want := range map[string]string{
		"es": "Lee tu estación.", "es-UY": "Lee tu estación.", "zh-TW": "讀取氣象站。",
		"": "", "en": "", "de": "", "fr": "", "zh-Hans": "", "not a language": "",
	} {
		if want == "" {
			want = "Reads your own weather station."
		}
		if b, err := h.m.ReadBundle(translated(t, files, asks), lang); err != nil || b.Description != want {
			t.Errorf("%q: %q, %v", lang, b.Description, err)
		}
	}
	b, err := h.m.ReadBundle(translated(t, files, asks), "es")
	if err != nil {
		t.Fatal(err)
	}
	// Words change; what it is called, needs, and may reach don't.
	if b.Name != "Weather station" || len(b.Tools) != 1 || b.Tools[0].Description != "El tiempo ahora" || len(b.Fields) != 5 {
		t.Fatalf("bundle = %+v", b)
	}
	if f := b.Fields[0]; f.Label != "Clave" || !f.Secret || f.Optional {
		t.Errorf("pin = %+v", f)
	}
	if f := b.Fields[2]; f.Label != "Round" || f.Help != "Sin decimales" {
		t.Errorf("round = %+v", f)
	}
	if strings.Join(*b.Network, " ") != "{Clave}" {
		t.Errorf("network = %v", *b.Network)
	}

	// An update asks for nothing new because its words are translated.
	if _, err := h.m.Add(t.Context(), AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "x.example"}}); err != nil {
		t.Fatal(err)
	}
	next, err := h.m.ReadBundle(translated(t, files, func(m map[string]any) {
		m["version"] = "2.0.0"
		m["_meta"] = map[string]any{"ai.toskar": map[string]any{"network": []string{"new.example", "${user_config.pin}"}}}
	}), "es")
	if err != nil || strings.Join(next.NewNetwork, " ") != "new.example" {
		t.Fatalf("new = %v, %v", next.NewNetwork, err)
	}
}

// The tutorial's plugin has its Spanish words where its manifest says.
func TestTutorialPluginInSpanish(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "weather-plugin")
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var b bundleManifest
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	got := b.in(os.DirFS(dir), "es-MX")
	if got.Description == b.Description || got.Tools[0].Description == b.Tools[0].Description {
		t.Fatalf("not translated: %+v", got)
	}
	for i, s := range got.UserConfig {
		if s.Title == b.UserConfig[i].Title || s.Description == b.UserConfig[i].Description {
			t.Errorf("%s isn't translated", s.key)
		}
	}
}
