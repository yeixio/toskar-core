package mcp

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/tools"
)

func TestParsePluginRules(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	for in, want := range map[string]string{
		"": "any||false", " any ": "any||false", "OFF": "off||true",
		"Acme, Inc.; sha256:" + strings.ToUpper(hash) + ";;acme, inc.": "listed|Acme, Inc.|" + hash + "|true",
	} {
		r, fixed := ParsePluginRules(in)
		if got := strings.Join(slices.Concat([]string{r.Mode}, append(r.Allowed, map[bool]string{true: "true", false: "false"}[fixed])), "|"); got != strings.Replace(want, "||", "|", 1) || r.Fixed != fixed {
			t.Errorf("%q = %s, want %s", in, got, want)
		}
	}
}

func TestPluginRules(t *testing.T) {
	h := bundleHarness(t)
	ctx := auth.AsPerson(context.Background(), auth.Person{ID: "ada", Name: "Ada", Role: auth.RoleOwner})
	root := newSigner(t, "Test Authority", nil, nil)
	h.m.signRoots = x509.NewCertPool()
	h.m.signRoots.AddCert(root.cert)
	var kept PluginRules
	h.m.SaveRules = func(_ context.Context, r PluginRules) error { kept = r; return nil }
	set := func(mode string, allowed ...string) {
		t.Helper()
		r, err := h.m.SetPluginRules(ctx, mode, allowed)
		if err != nil {
			t.Fatal(err)
		}
		if r.By != "Ada" || r.At == nil || kept.Mode != mode {
			t.Fatalf("rules = %+v, kept %+v", r, kept)
		}
	}
	plain := fakeBundle(t, nil).Bytes()
	signed := signBundle(t, plain, newSigner(t, "Ana Ltd", root, nil), nil).Bytes()

	set(PluginsOff)
	if _, err := h.m.ReadBundle(bytes.NewReader(plain), ""); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Errorf("read while off: %v", err)
	}

	// Its own name and author, which anyone can claim, don't count.
	set(PluginsListed, "ana ltd", "Weather station", "Weather-Station", "Ana")
	b, err := h.m.ReadBundle(bytes.NewReader(plain), "")
	if err != nil || b.Blocked != PluginsListed {
		t.Fatalf("unlisted: %+v, %v", b, err)
	}
	add := AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "x"}, Network: &[]string{}}
	if _, err := h.m.Add(ctx, add); err == nil || !strings.Contains(err.Error(), b.ID) {
		t.Errorf("added an unlisted one: %v", err)
	}
	if b, err := h.m.ReadBundle(bytes.NewReader(signed), ""); err != nil || b.Blocked != "" {
		t.Errorf("listed by its publisher: %+v, %v", b.Blocked, err)
	}
	set(PluginsListed, "sha256:"+b.ID)
	added, err := h.m.Add(ctx, add)
	if err != nil {
		t.Fatal(err)
	}
	id := added.Server.ID
	offered := func() bool {
		return slices.ContainsFunc(tools.ConnectedDefinitions(), func(d tools.Definition) bool { return d.Source == "mcp:"+id })
	}
	call := func() error {
		_, err := h.m.Call(ctx, id, "get_weather", map[string]any{"city": "Bergen"})
		return err
	}
	if err := call(); err != nil || !offered() {
		t.Fatalf("a listed one: %v, offered %v", err, offered())
	}

	// What's installed stops, and is there again when it's allowed.
	for _, mode := range []string{PluginsListed, PluginsOff} {
		set(mode)
		v, _ := h.m.Get(id)
		if v.Running || v.Plugin.Blocked != mode || offered() || call() == nil {
			t.Errorf("%s: running %v, blocked %q, offered %v", mode, v.Running, v.Plugin.Blocked, offered())
		}
		// Turning it on or off again doesn't get around it.
		for _, on := range []bool{false, true} {
			if _, err := h.m.Update(ctx, id, Update{Enabled: &on}); err != nil {
				t.Fatal(err)
			}
		}
		if offered() {
			t.Errorf("%s: offered after turning it on", mode)
		}
	}
	set(PluginsAny)
	if err := call(); err != nil || !offered() {
		t.Errorf("allowed again: %v, offered %v", err, offered())
	}

	// Rules that can't be kept don't start to count.
	h.m.SaveRules = func(context.Context, PluginRules) error { return errors.New("disk full") }
	if _, err := h.m.SetPluginRules(ctx, PluginsOff, nil); err == nil || h.m.PluginRules().Mode != PluginsAny {
		t.Errorf("unkept rules: %v, %+v", err, h.m.PluginRules())
	}
	h.m.UsePluginRules(PluginRules{Mode: PluginsListed, Fixed: true})
	if _, err := h.m.SetPluginRules(ctx, PluginsAny, nil); err == nil || !strings.Contains(err.Error(), "TOSKAR_PLUGINS") {
		t.Errorf("changed fixed rules: %v", err)
	}
}
