package webtools

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// provider is an OAuth server and the API it guards: /token hands out
// tokens, /me answers only with one.
type provider struct {
	mu        sync.Mutex
	issued    int
	challenge string
	forms     []url.Values
}

func (p *provider) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			p.forms = append(p.forms, r.PostForm)
			if r.PostForm.Get("client_secret") != "s3cret" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
				return
			}
			if r.PostForm.Get("grant_type") == "authorization_code" {
				sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
				if r.PostForm.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
					return
				}
			}
			p.issued++
			w.Header().Set("Content-Type", "application/json")
			// Tokens run out at once, so each call refreshes.
			_, _ = w.Write([]byte(`{"access_token":"tok-` + strings.Repeat("x", p.issued) + `","refresh_token":"ref","expires_in":1}`))
		case "/me":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"name":"Acme"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOAuthClientCredentials(t *testing.T) {
	p := &provider{}
	srv := p.server(t)
	s, reg, sec := newStore(t)
	ctx := context.Background()
	in := Input{Name: "Acme", Request: &Operation{Summary: "Who am I", Path: srv.URL + "/me"}, LocalNetwork: true,
		OAuth: &OAuthInput{Grant: GrantClientCredentials, TokenURL: srv.URL + "/token", ClientID: "toskar", ClientSecret: "wrong"}}
	if _, err := s.Add(ctx, in); err == nil || !strings.Contains(err.Error(), "invalid_client") {
		t.Fatalf("a wrong secret shows when the API is added: %v", err)
	}
	if list, _ := s.List(ctx); len(list) != 0 || len(sec.m) != 0 {
		t.Fatalf("an API that couldn't sign in isn't kept: %+v %v", list, sec.m)
	}
	in.OAuth.ClientSecret = "s3cret"
	a, err := s.Add(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if !a.OAuth.Connected || a.OAuth.ClientID != "toskar" || strings.Contains(mustJSON(a), "s3cret") {
		t.Fatalf("connected, secret kept apart: %s", mustJSON(a))
	}
	out, err := reg.m["api.acme.who_am_i"].Execute(ctx, nil)
	if err != nil || out["status_code"] != 200 {
		t.Fatalf("call: %v %v", out, err)
	}
	if last := p.forms[len(p.forms)-1]; last.Get("grant_type") != "refresh_token" || last.Get("refresh_token") != "ref" {
		t.Fatalf("an expired token is refreshed: %v", last)
	}
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if len(sec.m) != 0 {
		t.Fatalf("secrets left: %v", sec.m)
	}
}

func TestOAuthAuthorizationCode(t *testing.T) {
	p := &provider{}
	srv := p.server(t)
	s, reg, _ := newStore(t)
	ctx := context.Background()
	a, err := s.Add(ctx, Input{Name: "Acme", Request: &Operation{Summary: "Who am I", Path: srv.URL + "/me"}, LocalNetwork: true,
		OAuth: &OAuthInput{Grant: GrantAuthorizationCode, AuthURL: srv.URL + "/authorize?prompt=consent", TokenURL: srv.URL + "/token",
			ClientID: "toskar", ClientSecret: "s3cret", Scopes: "read, profile"}})
	if err != nil {
		t.Fatal(err)
	}
	if a.OAuth.Connected {
		t.Fatal("connected before signing in")
	}
	if out, _ := reg.m["api.acme.who_am_i"].Execute(ctx, nil); !strings.Contains(out["error"].(string), "sign in again") {
		t.Fatalf("a call before signing in: %v", out)
	}
	redirect := "https://toskar.local/api/v1/web-apis/oauth/callback"
	addr, err := s.StartSignIn(ctx, a.ID, redirect)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(addr)
	q := u.Query()
	if q.Get("prompt") != "consent" || q.Get("redirect_uri") != redirect || q.Get("scope") != "read profile" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("sign-in address: %s", addr)
	}
	p.challenge = q.Get("code_challenge")
	if _, err := s.FinishSignIn(ctx, "not-the-state", "the-code"); err == nil {
		t.Fatal("an unknown state signed in")
	}
	got, err := s.FinishSignIn(ctx, q.Get("state"), "the-code")
	if err != nil {
		t.Fatal(err)
	}
	if !got.OAuth.Connected {
		t.Fatalf("connected: %+v", got.OAuth)
	}
	if _, err := s.FinishSignIn(ctx, q.Get("state"), "the-code"); err == nil {
		t.Fatal("a sign-in was used twice")
	}
	if out, err := reg.m["api.acme.who_am_i"].Execute(ctx, nil); err != nil || out["status_code"] != 200 {
		t.Fatalf("call after signing in: %v %v", out, err)
	}
	// Going back to a key drops OAuth and its secrets.
	off, err := s.Update(ctx, a.ID, Patch{NoOAuth: true})
	if err != nil || off.OAuth != nil {
		t.Fatalf("no OAuth: %+v %v", off, err)
	}
	if _, err := buildOAuth(&OAuthInput{Grant: GrantAuthorizationCode, TokenURL: "https://x/token", ClientID: "c"}, false); err == nil {
		t.Fatal("an authorization code grant needs its sign-in address")
	}
	if _, err := buildOAuth(&OAuthInput{Grant: GrantClientCredentials, TokenURL: "http://x/token", ClientID: "c"}, false); err == nil {
		t.Fatal("http is only for the local network")
	}
}
