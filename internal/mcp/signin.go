package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// CallbackPath is where a sign-in comes back to, on Yggdrasil's own
// address. It is outside /api/v1 because the browser arrives there from
// the service, without an API key; the state value is what proves it.
const CallbackPath = "/mcp/oauth/callback"

// tokenMu serializes refreshing, so two calls do not both spend the
// refresh token.
var tokenMu sync.Mutex

// SignInStart is a sign-in under way: the address to open in the browser.
type SignInStart struct {
	URL string `json:"url"`
	// PasteBack means the service sends the browser to an address only
	// this computer's own browser can open. Anyone else pastes the address
	// it ended on (FinishPasted).
	PasteBack bool `json:"paste_back,omitempty"`
}

// SignIn starts signing in to a source's service.
func (m *Manager) SignIn(ctx context.Context, id, redirectBase string) (SignInStart, error) {
	m.mu.Lock()
	srv, ok := m.servers[id]
	m.mu.Unlock()
	if !ok {
		return SignInStart{}, fmt.Errorf("%w %q", ErrUnknown, id)
	}
	if !srv.spec.Remote() {
		return SignInStart{}, errors.New("only tool sources on the web have a sign-in")
	}
	return m.startSignIn(ctx, srv, redirectBase, nil)
}

func (m *Manager) startSignIn(ctx context.Context, srv *server, redirectBase string, hint *AuthRequiredError) (SignInStart, error) {
	redirect, err := redirectURI(redirectBase)
	if err != nil {
		return SignInStart{}, err
	}
	preset, _ := presetByID(srv.spec.Preset)
	pasteBack := false
	if preset.ownApp() {
		redirect, pasteBack = registeredRedirect(redirect)
	}
	m.reached(ctx, srv.spec, "sign-in: asked where to sign in")
	o, registration, err := discover(ctx, m.http, srv.spec.URL, hint)
	if err != nil {
		return SignInStart{}, fmt.Errorf("could not find where to sign in: %w", err)
	}
	o.RedirectURI = redirect
	if preset.scopes != "" {
		o.Scope = preset.scopes
	}
	sec, _ := m.readSecrets(srv.id)
	// Keep an earlier registration for the same address, so the service
	// does not list Yggdrasil as a new app each time.
	if prev := sec.OAuth; srv.spec.ClientID == "" && prev != nil && prev.ClientID != "" && prev.RedirectURI == redirect && prev.TokenURL == o.TokenURL {
		o.ClientID, o.ClientSecret = prev.ClientID, prev.ClientSecret
	} else if err := register(ctx, m.http, o, registration, srv.spec.ClientID, sec.ClientSecret); err != nil {
		return SignInStart{}, err
	}
	state := randomString(32)
	link, verifier := o.authorizeURL(state, preset.authParams)
	m.mu.Lock()
	for k, p := range m.signins {
		if m.now().After(p.expires) {
			delete(m.signins, k)
		}
	}
	m.signins[state] = &pendingSignIn{serverID: srv.id, verifier: verifier, oauth: *o, expires: m.now().Add(15 * time.Minute)}
	srv.logs.add("info", "Waiting for you to sign in.")
	m.mu.Unlock()
	return SignInStart{URL: link, PasteBack: pasteBack}, nil
}

// redirectURI is the callback on the address the browser uses.
func redirectURI(base string) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:7331"
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q is not Toskar's address", base)
	}
	return u.Scheme + "://" + u.Host + CallbackPath, nil
}

// registeredRedirect is the callback for a service that takes only the
// addresses its app was registered with, and of those only https ones with
// a public name, or this computer's own: Toskar's address when it is one,
// else 127.0.0.1. moved says the browser may not reach it from where it is.
func registeredRedirect(redirect string) (address string, moved bool) {
	u, err := url.Parse(redirect)
	if err != nil {
		return redirect, false
	}
	host := u.Hostname()
	if host == "localhost" || net.ParseIP(host).IsLoopback() {
		return redirect, false
	}
	if u.Scheme == "https" && publicName(host) {
		return redirect, false
	}
	port := u.Port()
	if port == "" || u.Scheme == "https" {
		port = "7331"
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port) + CallbackPath, true
}

// publicName reports a name on the internet, not one of a home or office
// network.
func publicName(host string) bool {
	if net.ParseIP(host) != nil {
		return false
	}
	i := strings.LastIndex(host, ".")
	if i < 0 {
		return false
	}
	switch strings.ToLower(host[i+1:]) {
	case "local", "lan", "home", "internal", "intranet", "corp", "private", "localdomain", "localhost", "test", "arpa":
		return false
	}
	return true
}

// FinishPasted completes a sign-in with the address the browser ended on,
// for a browser that couldn't open it.
func (m *Manager) FinishPasted(ctx context.Context, address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Path != CallbackPath || u.Query().Get("state") == "" {
		return "", errors.New("paste the whole address of the page the sign-in ended on. It has " + CallbackPath + " in it")
	}
	q := u.Query()
	return m.FinishSignIn(ctx, q.Get("state"), q.Get("code"), q.Get("error"), q.Get("error_description"))
}

// FinishSignIn completes a sign-in when the browser comes back with a
// code, then connects and lists the tools. It returns the source's name.
func (m *Manager) FinishSignIn(ctx context.Context, state, code, errCode, errDescription string) (string, error) {
	m.mu.Lock()
	p, ok := m.signins[state]
	delete(m.signins, state)
	m.mu.Unlock()
	if !ok || m.now().After(p.expires) {
		return "", errors.New("this sign-in link expired. Start again from Tools")
	}
	m.mu.Lock()
	srv, ok := m.servers[p.serverID]
	m.mu.Unlock()
	if !ok {
		return "", errors.New("that tool source was removed")
	}
	if errCode != "" {
		if errCode == "access_denied" {
			return srv.spec.Name, errors.New("sign-in was cancelled")
		}
		return srv.spec.Name, fmt.Errorf("sign-in failed: %s", firstNonEmpty(errDescription, errCode))
	}
	o := p.oauth
	if err := o.exchange(ctx, m.http, code, p.verifier); err != nil {
		return srv.spec.Name, err
	}
	sec, _ := m.readSecrets(srv.id)
	sec.OAuth = &o
	if err := m.writeSecrets(srv.id, sec); err != nil {
		return srv.spec.Name, err
	}
	srv.logs.add("info", "Signed in.")
	v, err := m.Check(ctx, srv.id)
	if err != nil {
		return srv.spec.Name, err
	}
	if v.Status != StatusReady {
		return srv.spec.Name, errors.New(firstNonEmpty(v.Error, "signed in, but the tool source did not connect"))
	}
	return srv.spec.Name, nil
}

// SignOut forgets a source's sign-in.
func (m *Manager) SignOut(ctx context.Context, id string) (View, error) {
	m.mu.Lock()
	srv, ok := m.servers[id]
	m.mu.Unlock()
	if !ok {
		return View{}, fmt.Errorf("%w %q", ErrUnknown, id)
	}
	sec, _ := m.readSecrets(id)
	if sec.OAuth != nil {
		sec.OAuth.AccessToken, sec.OAuth.RefreshToken = "", ""
	}
	if err := m.writeSecrets(id, sec); err != nil {
		return View{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if srv.client != nil {
		go srv.client.Close()
		srv.client = nil
	}
	srv.status = StatusSignIn
	if err := m.saveLocked(ctx, srv); err != nil {
		return View{}, err
	}
	return m.viewLocked(srv), nil
}

// token returns a source's access token, refreshing it first when it is
// about to expire.
func (m *Manager) token(ctx context.Context, id string) (string, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	sec, err := m.readSecrets(id)
	if err != nil || !sec.OAuth.SignedIn() {
		return "", nil
	}
	if sec.OAuth.expiring() {
		if err := sec.OAuth.refresh(ctx, m.http); err != nil {
			return "", &AuthRequiredError{}
		}
		if err := m.writeSecrets(id, sec); err != nil {
			return "", err
		}
	}
	return sec.OAuth.AccessToken, nil
}

// refreshNow refreshes a source's access token whatever its expiry.
func (m *Manager) refreshNow(ctx context.Context, id string) error {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	sec, err := m.readSecrets(id)
	if err != nil || sec.OAuth == nil {
		return errors.New("not signed in")
	}
	if err := sec.OAuth.refresh(ctx, m.http); err != nil {
		return err
	}
	return m.writeSecrets(id, sec)
}
