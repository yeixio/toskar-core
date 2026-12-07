package app

import (
	"context"
	"strings"
	"testing"
)

func TestCleanAvatarSVG(t *testing.T) {
	in := `<?xml version="1.0"?>
<!DOCTYPE svg [<!ENTITY x "boom">]>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" viewBox="0 0 120 120" onload="alert(1)">
  <script>alert(1)</script>
  <style>@import url(https://example.com/x.css);</style>
  <foreignObject><div>hi</div></foreignObject>
  <defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/></linearGradient></defs>
  <g id="body" inkscape:label="Body" style="fill:url(#g);stroke:#000;behavior:url(x.htc)">
    <ellipse id="eye-left" cx="40" cy="50" rx="4" ry="5" onclick="x()"/>
    <ellipse id="eye-right" cx="80" cy="50" rx="4" ry="5" fill="url(https://example.com/a)"/>
    <path id="mouth" d="M50 80 Q60 90 70 80"/>
    <a href="https://example.com"><circle r="3"/></a>
    <image href="https://example.com/a.png"/>
    <image xlink:href="data:image/png;base64,iVBORw0KGgo="/>
    <use href="#mouth"/>
  </g>
</svg>`
	out, removed, err := cleanAvatarSVG([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, bad := range []string{"script", "onload", "onclick", "@import", "foreignObject", "<a", "https://", "inkscape", "behavior", "DOCTYPE", "boom"} {
		if strings.Contains(got, bad) {
			t.Errorf("kept %q: %s", bad, got)
		}
	}
	for _, good := range []string{`id="body"`, `id="eye-left"`, `id="eye-right"`, `id="mouth"`, `viewBox="0 0 120 120"`, "fill:url(#g);stroke:#000", "data:image/png;base64", `href="#mouth"`, "linearGradient"} {
		if !strings.Contains(got, good) {
			t.Errorf("lost %q: %s", good, got)
		}
	}
	if removed != 4 {
		t.Errorf("removed %d elements, want 4 (script, style, foreignObject, a)", removed)
	}
}

func TestCleanAvatarSVGRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"not svg":    `<html><body/></html>`,
		"broken":     `<svg viewBox="0 0 1 1"><g></svg>`,
		"no size":    `<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`,
		"too large":  `<svg viewBox="0 0 1 1">` + strings.Repeat(" ", 201<<10) + `</svg>`,
		"plain text": `hello`,
	} {
		if _, _, err := cleanAvatarSVG([]byte(in)); err == nil {
			t.Errorf("%s: kept", name)
		}
	}
	out, _, err := cleanAvatarSVG([]byte(`<svg width="64px" height="64"><circle r="1"/></svg>`))
	if err != nil || !strings.Contains(string(out), `viewBox="0 0 64 64"`) {
		t.Errorf("width and height didn't make a viewBox: %s, %v", out, err)
	}
}

// Keeping one shows it in voice chat; removing it goes back to Ratatoskr.
func TestOwnAvatar(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	if _, err := a.SetOwnAvatar(ctx, []byte(`<svg viewBox="0 0 10 10"><circle id="body" r="4"/></svg>`)); err != nil {
		t.Fatal(err)
	}
	if b, ok := a.OwnAvatar(ctx); !ok || !strings.Contains(string(b), `id="body"`) {
		t.Fatalf("not kept: %s", b)
	}
	v, err := a.settingsView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v.VoiceAvatar != OwnAvatarID || !v.OwnAvatar || !v.AvatarUploads {
		t.Fatalf("voice_avatar %q, own %v, uploads %v", v.VoiceAvatar, v.OwnAvatar, v.AvatarUploads)
	}
	if err := a.ForgetOwnAvatar(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := a.settingsView(ctx); v.VoiceAvatar != DefaultVoiceAvatar || v.OwnAvatar {
		t.Fatalf("after removing: voice_avatar %q, own %v", v.VoiceAvatar, v.OwnAvatar)
	}
}
