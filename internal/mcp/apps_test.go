package mcp

import (
	"strings"
	"testing"
)

// A page reaches only encrypted addresses on the internet: it runs in the
// person's browser, on their home network (#587).
func TestPageDomain(t *testing.T) {
	for raw, want := range map[string]string{
		"https://tiles.example.com":           "https://tiles.example.com",
		"cdn.example.com":                     "https://cdn.example.com",
		"https://*.example.com":               "https://*.example.com",
		"wss://live.example.com:8443":         "wss://live.example.com:8443",
		"https://Tiles.Example.com/path?x=1":  "https://tiles.example.com",
		"http://tiles.example.com":            "",
		"https://192.168.1.20":                "",
		"https://127.0.0.1:7331":              "",
		"https://[::1]":                       "",
		"https://localhost":                   "",
		"https://nas.local":                   "",
		"https://router.lan":                  "",
		"https://nas":                         "",
		"*":                                   "",
		"https://*":                           "",
		"https:":                              "",
		"data:":                               "",
		"'self'":                              "",
		"https://a.com; script-src *":         "",
		"https://a.com 'self'":                "",
		"https://user:pw@example.com":         "",
		"https://example.com:99999":           "",
		"https://example.com\nx-other: value": "",
	} {
		if got, _, _, ok := pageDomain(raw); got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", raw, got, ok, want)
		}
	}
}

func TestPagePolicy(t *testing.T) {
	bare := pagePolicy(nil, nil, nil)
	for _, want := range []string{"sandbox allow-scripts allow-forms;", "default-src 'none'", "connect-src 'none'", "frame-src 'none'", "form-action 'none'", "frame-ancestors 'self'"} {
		if !strings.Contains(bare, want) {
			t.Errorf("%q isn't in %q", want, bare)
		}
	}
	if strings.Contains(bare, "allow-same-origin") || strings.Count(bare, "'self'") != 1 {
		t.Errorf("a page may reach Toskar: %q", bare)
	}
	if got := pagePolicy([]string{"https://a.example.com"}, []string{"https://b.example.com"}, nil); !strings.Contains(got, "connect-src https://a.example.com;") || !strings.Contains(got, "img-src blob: data: https://b.example.com;") {
		t.Errorf("policy = %q", got)
	}
}
