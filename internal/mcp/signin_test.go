package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// ownAppService is a service like Google's: anyone may list its tools, only
// a signed-in person may use them, and no app can register itself.
func ownAppService(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/mcp", &streamableFake{t: t, f: &fake{}})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"resource": "http://" + r.Host + "/mcp", "authorization_servers": []string{"http://" + r.Host},
			"scopes_supported": []string{"everything"}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token"})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id, secret := r.Form.Get("client_id"), r.Form.Get("client_secret")
		if u, p, ok := r.BasicAuth(); ok {
			id, secret = u, p
		}
		if r.Form.Get("code") != "the-code" || id != "my-app" || secret != "my-app-secret" || r.Form.Get("redirect_uri") != "http://127.0.0.1:7331"+CallbackPath {
			t.Errorf("token request = %v, client %q", r.Form, id)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "good-token", "refresh_token": "r-1", "expires_in": 3600})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	before := gallery
	t.Cleanup(func() { gallery = before })
	for _, id := range []string{"own-mail", "own-files"} {
		p := googlePreset(id, id, "", "", "mail.read mail.send", nil)
		p.url, p.provider = srv.URL+"/mcp", "own"
		gallery = append(gallery[:len(gallery):len(gallery)], p)
	}
	return srv
}

func TestSignInWithOwnApp(t *testing.T) {
	ownAppService(t)
	h := newHarness(t)
	ctx := context.Background()

	if _, err := h.m.Add(ctx, AddRequest{Preset: "own-mail"}); err == nil {
		t.Fatal("added without the app the sign-in needs")
	}
	added, err := h.m.Add(ctx, AddRequest{Preset: "own-mail", RedirectBase: "http://192.168.1.20:7331",
		Values: map[string]string{"client_id": "my-app", "client_secret": "my-app-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	// Its tools can be listed without a sign-in, but that isn't ready.
	if added.Server.Status != StatusSignIn || added.SignInURL == "" {
		t.Fatalf("added = %+v", added)
	}
	if !added.PasteBack {
		t.Error("a browser on another computer needs to paste the address back")
	}
	link, _ := url.Parse(added.SignInURL)
	q := link.Query()
	for k, want := range map[string]string{
		"client_id":    "my-app",
		"redirect_uri": "http://127.0.0.1:7331" + CallbackPath,
		"scope":        "https://www.googleapis.com/auth/mail.read https://www.googleapis.com/auth/mail.send",
		"access_type":  "offline",
		"prompt":       "consent",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if strings.Contains(added.SignInURL, "my-app-secret") {
		t.Error("the secret is in the sign-in address")
	}

	for _, bad := range []string{"", "http://127.0.0.1:7331/", "http://127.0.0.1:7331" + CallbackPath + "?code=the-code"} {
		if _, err := h.m.FinishPasted(ctx, bad); err == nil {
			t.Errorf("%q finished a sign-in", bad)
		}
	}
	back := "http://127.0.0.1:7331" + CallbackPath + "?" + url.Values{"state": {q.Get("state")}, "code": {"the-code"}}.Encode()
	name, err := h.m.FinishPasted(ctx, " "+back+"\n")
	if err != nil || name != "own-mail" {
		t.Fatalf("finish = %q, %v", name, err)
	}
	if v, _ := h.m.Get("own-mail"); v.Status != StatusReady || !v.SignedIn {
		t.Fatalf("after sign-in = %+v", v)
	}
	var row string
	_ = h.db.SQL.QueryRow(`SELECT spec || COALESCE(info, '') FROM mcp_servers WHERE id = 'own-mail'`).Scan(&row)
	if strings.Contains(row, "my-app-secret") {
		t.Fatal("the app's secret is stored in SQLite")
	}

	// The provider's next entry uses the same app when it's left blank.
	for _, e := range h.m.GalleryView("https://toskar.example.com") {
		switch e.ID {
		case "own-files":
			if e.SharesApp != "own-mail" || !e.Fields[0].Optional || !e.Fields[1].Optional || e.RedirectURI != "https://toskar.example.com"+CallbackPath {
				t.Errorf("gallery entry = %+v", e)
			}
		case "gmail":
			if e.SharesApp != "" || e.Fields[0].Optional {
				t.Errorf("another provider's app is offered: %+v", e)
			}
		case "notion":
			if e.RedirectURI != "" {
				t.Errorf("notion has a redirect address: %+v", e)
			}
		}
	}
	added, err = h.m.Add(ctx, AddRequest{Preset: "own-files", RedirectBase: "http://localhost:7331"})
	if err != nil {
		t.Fatal(err)
	}
	link, _ = url.Parse(added.SignInURL)
	if link.Query().Get("client_id") != "my-app" || added.PasteBack {
		t.Fatalf("second entry = %+v", added)
	}
	if raw, _ := h.sec.Read(secretName("own-files")); !strings.Contains(raw, "my-app-secret") {
		t.Error("the second entry has no copy of the app's secret")
	}
}

func TestRegisteredRedirect(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:7331":      "",
		"http://localhost:7331":      "",
		"http://[::1]:7331":          "",
		"https://toskar.example.com": "",
		"http://toskar.example.com":  "http://127.0.0.1:7331",
		"http://192.168.1.20:7400":   "http://127.0.0.1:7400",
		"https://192.168.1.20:8443":  "http://127.0.0.1:7331",
		"https://rig.local":          "http://127.0.0.1:7331",
		"http://rig:7331":            "http://127.0.0.1:7331",
	} {
		got, moved := registeredRedirect(in + CallbackPath)
		wantMoved := want != ""
		if !wantMoved {
			want = in
		}
		if got != want+CallbackPath || moved != wantMoved {
			t.Errorf("%s: %s, moved %v", in, got, moved)
		}
	}
}

func TestSlackEntry(t *testing.T) {
	p, _ := presetByID("slack")
	s, err := p.Spec(map[string]string{"token": "xoxp-1"})
	if err != nil || !maps.Equal(s.Headers, map[string]string{"Authorization": "Bearer xoxp-1"}) {
		t.Fatalf("spec = %+v, %v", s, err)
	}
	link, err := url.Parse(p.Links[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		OAuth struct {
			Scopes struct {
				User []string `json:"user"`
			} `json:"scopes"`
		} `json:"oauth_config"`
		Settings struct {
			MCP bool `json:"is_mcp_enabled"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(link.Query().Get("manifest_json")), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.OAuth.Scopes.User) == 0 || !manifest.Settings.MCP {
		t.Fatalf("manifest = %+v", manifest)
	}
}
