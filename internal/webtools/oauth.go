package webtools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// OAuth 2.0 for web APIs (#1593). The Admin registers Toskar as an app
// with the API's provider and gives its client ID and secret. With the
// client credentials grant Toskar gets its own token; with the
// authorization code grant (with PKCE) the Admin signs in once in the
// browser and Toskar keeps the refresh token. Tokens and the client secret
// are secrets, never in the API's definition.

// Grants.
const (
	GrantClientCredentials = "client_credentials"
	GrantAuthorizationCode = "authorization_code"
)

// OAuth is how an API's calls get their token.
type OAuth struct {
	Grant    string   `json:"grant"`
	AuthURL  string   `json:"auth_url,omitempty"`
	TokenURL string   `json:"token_url"`
	ClientID string   `json:"client_id"`
	Scopes   []string `json:"scopes,omitempty"`
	// Connected is true once a token was had: at once for client
	// credentials, after signing in for an authorization code.
	Connected   bool       `json:"connected"`
	ConnectedBy string     `json:"connected_by,omitempty"`
	ConnectedAt *time.Time `json:"connected_at,omitempty"`
}

// OAuthInput is what an Admin gives to set OAuth up.
type OAuthInput struct {
	Grant        string `json:"grant"`
	AuthURL      string `json:"auth_url,omitempty"`
	TokenURL     string `json:"token_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	// Scopes are separated by spaces or commas.
	Scopes string `json:"scopes,omitempty"`
}

// ErrNotConnected is an authorization code API nobody has signed in to yet,
// or whose sign-in ran out.
var ErrNotConnected = errors.New("sign in again in Tools › Web APIs")

func clientSecretName(id string) string { return "webapi-" + id + ".oauth-client" }
func tokenName(id string) string        { return "webapi-" + id + ".oauth-token" }

// buildOAuth checks an OAuthInput. local allows http addresses, for a
// company's own server.
func buildOAuth(in *OAuthInput, local bool) (*OAuth, error) {
	if in == nil {
		return nil, nil
	}
	o := &OAuth{Grant: strings.TrimSpace(in.Grant), AuthURL: strings.TrimSpace(in.AuthURL), TokenURL: strings.TrimSpace(in.TokenURL), ClientID: strings.TrimSpace(in.ClientID)}
	if o.Grant != GrantClientCredentials && o.Grant != GrantAuthorizationCode {
		return nil, errors.New("OAuth's grant is client_credentials or authorization_code")
	}
	address := func(raw, what string) error {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "https" && !(local && u.Scheme == "http")) {
			return fmt.Errorf("OAuth needs the %s address, starting with https://", what)
		}
		return nil
	}
	if err := address(o.TokenURL, "token"); err != nil {
		return nil, err
	}
	if o.Grant == GrantAuthorizationCode {
		if err := address(o.AuthURL, "sign-in"); err != nil {
			return nil, err
		}
	}
	if o.ClientID == "" {
		return nil, errors.New("OAuth needs the client ID from the app registered with the API's provider")
	}
	o.Scopes = strings.FieldsFunc(in.Scopes, func(r rune) bool { return r == ' ' || r == ',' })
	return o, nil
}

// token is a kept OAuth token.
type token struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh,omitempty"`
	Expires time.Time `json:"expires,omitempty"`
}

func (t token) fresh(now time.Time) bool {
	return t.Access != "" && (t.Expires.IsZero() || now.Add(30*time.Second).Before(t.Expires))
}

// setOAuth keeps the client secret and drops any token from before.
func (s *Store) setOAuth(a *API, in *OAuthInput) error {
	o, err := buildOAuth(in, a.LocalNetwork)
	if err != nil {
		return err
	}
	_ = s.secrets.Delete(tokenName(a.ID))
	if secret := strings.TrimSpace(in.ClientSecret); secret != "" {
		if err := s.secrets.Write(clientSecretName(a.ID), secret); err != nil {
			return err
		}
	}
	a.OAuth = o
	if a.AuthHeader == "" && a.AuthQuery == "" {
		a.AuthHeader = "Authorization"
	}
	return nil
}

// dropOAuth removes an API's OAuth secrets.
func (s *Store) dropOAuth(id string) {
	_ = s.secrets.Delete(clientSecretName(id))
	_ = s.secrets.Delete(tokenName(id))
}

// oauthToken is a token to call the API with: the kept one while it lasts,
// else a refreshed or, for client credentials, a new one.
func (s *Store) oauthToken(ctx context.Context, a API) (string, error) {
	var t token
	if raw, err := s.secrets.Read(tokenName(a.ID)); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &t)
	}
	if t.fresh(s.now()) {
		return t.Access, nil
	}
	form := url.Values{}
	switch {
	case t.Refresh != "":
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", t.Refresh)
	case a.OAuth.Grant == GrantClientCredentials:
		form.Set("grant_type", GrantClientCredentials)
		if len(a.OAuth.Scopes) > 0 {
			form.Set("scope", strings.Join(a.OAuth.Scopes, " "))
		}
	default:
		return "", ErrNotConnected
	}
	next, err := s.tokenRequest(ctx, a, form)
	if err != nil {
		if t.Refresh != "" && a.OAuth.Grant == GrantAuthorizationCode {
			return "", fmt.Errorf("%w (%v)", ErrNotConnected, err)
		}
		return "", err
	}
	if next.Refresh == "" {
		next.Refresh = t.Refresh
	}
	if err := s.keepToken(a.ID, next); err != nil {
		return "", err
	}
	return next.Access, nil
}

func (s *Store) keepToken(id string, t token) error {
	raw, _ := json.Marshal(t)
	return s.secrets.Write(tokenName(id), string(raw))
}

// tokenRequest asks the provider's token address for a token.
func (s *Store) tokenRequest(ctx context.Context, a API, form url.Values) (token, error) {
	form.Set("client_id", a.OAuth.ClientID)
	secret, _ := s.secrets.Read(clientSecretName(a.ID))
	if secret != "" {
		form.Set("client_secret", secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.OAuth.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Toskar")
	client := s.Client
	if a.LocalNetwork {
		client = s.Local
	}
	if s.Reached != nil {
		s.Reached(ctx, a.Name+" ("+req.URL.Hostname()+")", "OAuth token")
	}
	resp, err := client.Do(req)
	if err != nil {
		return token{}, errors.New(redact(err.Error(), secret))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var body struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int64  `json:"expires_in"`
		Error   string `json:"error"`
		Detail  string `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &body)
	if resp.StatusCode >= 400 || body.Access == "" {
		why := body.Error
		if body.Detail != "" {
			why += ": " + body.Detail
		}
		if why == "" {
			why = resp.Status
		}
		return token{}, fmt.Errorf("%s's sign-in was refused: %s", a.Name, redact(why, secret))
	}
	t := token{Access: body.Access, Refresh: body.Refresh}
	if body.Expires > 0 {
		t.Expires = s.now().Add(time.Duration(body.Expires) * time.Second)
	}
	return t, nil
}

// pendingSignIn is a browser sign-in under way.
type pendingSignIn struct {
	id, verifier, redirect string
	started                time.Time
}

// signInFor is how long a sign-in may take.
const signInFor = 10 * time.Minute

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// StartSignIn begins an authorization code sign-in: the address to send
// the Admin's browser to, which comes back to redirect.
func (s *Store) StartSignIn(ctx context.Context, id, redirect string) (string, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if a.OAuth == nil || a.OAuth.Grant != GrantAuthorizationCode {
		err := errors.New("this API doesn't sign in in the browser")
		return "", contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
	}
	state, verifier := randomString(24), randomString(48)
	sum := sha256.Sum256([]byte(verifier))
	s.mu.Lock()
	if s.signIns == nil {
		s.signIns = map[string]pendingSignIn{}
	}
	for k, p := range s.signIns {
		if s.now().Sub(p.started) > signInFor {
			delete(s.signIns, k)
		}
	}
	s.signIns[state] = pendingSignIn{id: id, verifier: verifier, redirect: redirect, started: s.now()}
	s.mu.Unlock()
	u, _ := url.Parse(a.OAuth.AuthURL)
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", a.OAuth.ClientID)
	q.Set("redirect_uri", redirect)
	q.Set("state", state)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	if len(a.OAuth.Scopes) > 0 {
		q.Set("scope", strings.Join(a.OAuth.Scopes, " "))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// FinishSignIn trades the provider's code for tokens and returns the API.
func (s *Store) FinishSignIn(ctx context.Context, state, code string) (API, error) {
	s.mu.Lock()
	p, ok := s.signIns[state]
	delete(s.signIns, state)
	s.mu.Unlock()
	if !ok || s.now().Sub(p.started) > signInFor {
		return API{}, errors.New("this sign-in ran out or was already used; start it again in Tools")
	}
	a, err := s.Get(ctx, p.id)
	if err != nil {
		return API{}, err
	}
	if a.OAuth == nil {
		return API{}, errors.New("this API no longer uses OAuth")
	}
	form := url.Values{}
	form.Set("grant_type", GrantAuthorizationCode)
	form.Set("code", code)
	form.Set("redirect_uri", p.redirect)
	form.Set("code_verifier", p.verifier)
	t, err := s.tokenRequest(ctx, a, form)
	if err != nil {
		return API{}, err
	}
	if err := s.keepToken(a.ID, t); err != nil {
		return API{}, err
	}
	return s.markConnected(ctx, a)
}

// markConnected records who connected the API, and when.
func (s *Store) markConnected(ctx context.Context, a API) (API, error) {
	now := s.now().UTC()
	a.OAuth.Connected, a.OAuth.ConnectedBy, a.OAuth.ConnectedAt = true, auth.PersonID(ctx), &now
	raw, _ := json.Marshal(a)
	if _, err := s.db.ExecContext(ctx, `UPDATE web_apis SET def_json = ? WHERE id = ?`, string(raw), a.ID); err != nil {
		return API{}, err
	}
	s.unregister(a.ID)
	s.register(a)
	return a, nil
}

// connectClient gets a client credentials token once, so a wrong secret
// shows when the API is added rather than at its first call.
func (s *Store) connectClient(ctx context.Context, a API) (API, error) {
	if _, err := s.oauthToken(ctx, a); err != nil {
		return a, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
	}
	return s.markConnected(ctx, a)
}
