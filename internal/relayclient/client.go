// Package relayclient is this computer's side of a relay (#456,
// docs/remote-access.md): it gets a token by enrolling, keeps the sealed
// address record current on the rendezvous, and keeps a tunnel open so
// paired devices that can't reach the computer directly reach it through
// the relay. The relay protocol is toskar-relay's docs/protocol.md.
package relayclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/rendezvous"
)

// DefaultRelay is Toskar's relay. It's on port 4443 because it shares the
// website's load balancer, whose 443 ends TLS for the website (toskar-relay's
// deploy/README.md).
const DefaultRelay = "relay.toskar.ai:4443"

// Timing.
const (
	// RegisterEvery is how often the address record is sent; it lasts 30
	// minutes on the rendezvous.
	RegisterEvery = 5 * time.Minute
	// renewBefore is how long before a token runs out it's renewed.
	renewBefore = 7 * 24 * time.Hour
	// replacedWait is how long to stay off after another copy of this
	// computer took the route.
	replacedWait = time.Minute
	// renewWithin is how near its end a subscription token is renewed
	// from Toskar's relay (toskar-relay#65), and renewEvery how often at
	// most while it's that near; a renewal that failed is tried again
	// after renewRetry.
	renewWithin = 3 * 24 * time.Hour
	renewEvery  = 4 * time.Hour
	renewRetry  = 30 * time.Minute
)

// endedWait is how often a computer whose token ran out looks for a new
// one; a variable so tests can look sooner.
var endedWait = time.Minute

// Store keeps the token between runs.
type Store interface {
	Read(name string) (string, error)
	Write(name, value string) error
	Delete(name string) error
}

// TokenName is the token's name in the store.
const TokenName = "relay-token"

// DeviceTokenName is the device token's name in the store: the one paired
// devices are handed for looking this computer up through the relay. The
// computer's own token can open its tunnel and change its record, so it
// isn't handed out (#1258).
const DeviceTokenName = "relay-device-token"

// deviceRetry is how long after a failed device token request it's asked
// again; a relay without device tokens is asked again after deviceAbsent.
const (
	deviceRetry  = 10 * time.Minute
	deviceAbsent = 6 * time.Hour
)

// Client is one computer's connection to one relay.
type Client struct {
	// Relay is the relay's name, with a port when it isn't 443.
	Relay string
	// Secret is the route secret; the route ID and the record key come
	// from it.
	Secret []byte
	// EnrollSecret, when set, is traded for a token (a self-hosted relay).
	EnrollSecret string
	// Renew, for Toskar's relay, renews a subscription's token from the
	// relay while the subscription lasts (toskar-relay#65), so the computer
	// stays on when it renews though no device that bought it opened its
	// app.
	Renew bool
	// Renewed, when set, hears a renewed token that lasts longer than the
	// one before, after it's kept in Store.
	// Opened, when set, is told each time the tunnel to the relay opens,
	// for What left this computer (#1415).
	Opened  func()
	Renewed func(tok string)
	// Name is this computer's name, such as "linix-rig", sent when the
	// tunnel opens so the relay's operator can tell computers apart on its
	// dashboard (#602). It never reaches devices or the address record.
	Name func() string
	// Version is the Toskar version this computer runs, such as "1.9.1",
	// sent beside its name so the relay's operator sees it on the
	// dashboard (toskar-relay#47).
	Version string
	// Store keeps the token.
	Store Store
	// Certificate is the API certificate the record is signed with.
	Certificate func() (tls.Certificate, bool)
	// Addresses are the ways in that skip the relay, as host:port, best
	// first.
	Addresses func() []string
	// Deliver hands a relayed device's connection, with the device's
	// address, to the remote listener; false when it isn't listening.
	Deliver func(conn net.Conn) bool
	// RootCAs are the certificates the relay's is checked against; nil is
	// the system's.
	RootCAs *x509.CertPool
	// Dial connects to the relay; nil dials it directly.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	Log  *slog.Logger

	mu     sync.Mutex
	status Status
	// tokenMu lets one caller at a time read or renew the token, so
	// registration and the tunnel starting together enroll once.
	tokenMu sync.Mutex
	// nextRenew is when the token may next be renewed from the relay;
	// under tokenMu.
	nextRenew time.Time
	// nextDevice is when a device token may next be asked for; under
	// tokenMu.
	nextDevice time.Time
	// refused is a token the relay revoked or whose route it blocked, and
	// why: it isn't sent again, and the state is ended, until another
	// token takes its place (#1256). Under tokenMu.
	refused, refusedWhy string
	// registerNow asks registerLoop to send the record now, as when the
	// tunnel is back after the relay restarted and forgot it (#1255).
	registerNow chan struct{}
}

// Status is how the relay connection is doing, for Settings.
type Status struct {
	// State is no_token (nothing to connect with yet), ended (the token
	// ran out with nothing to renew it, toskar-core#692), connecting,
	// connected, or error.
	State string `json:"state"`
	// Error is the last failure's code, such as TOKEN_EXPIRED, or a short
	// message.
	Error string `json:"error,omitempty"`
	// Registered is when the address record was last sent.
	Registered time.Time `json:"registered,omitzero"`
	// Expires is when the token runs out.
	Expires time.Time `json:"expires,omitzero"`
}

// Status is the connection's state now.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status
	if st.State == "" {
		// Started, and not yet heard from.
		st.State = "connecting"
	}
	return st
}

// RegisterNow sends the record again soon, as after the API's certificate,
// which signs it, is replaced.
func (c *Client) RegisterNow() {
	if c.registerNow == nil {
		return
	}
	select {
	case c.registerNow <- struct{}{}:
	default:
	}
}

func (c *Client) setState(state, errText string) {
	c.mu.Lock()
	c.status.State, c.status.Error = state, errText
	c.mu.Unlock()
}

// Route is the route ID.
func (c *Client) Route() string { return rendezvous.RouteID(c.Secret) }

// RouteAddress is how devices reach this computer through the relay.
func (c *Client) RouteAddress() string {
	host, port := splitRelay(c.Relay)
	return net.JoinHostPort(c.Route()+"."+host, port)
}

func splitRelay(relay string) (host, port string) {
	if h, p, err := net.SplitHostPort(relay); err == nil {
		return h, p
	}
	return relay, "443"
}

func (c *Client) logger() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Run keeps the record and the tunnel going until ctx ends.
func (c *Client) Run(ctx context.Context) {
	c.setState("connecting", "")
	c.registerNow = make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.registerLoop(ctx) }()
	go func() { defer wg.Done(); c.tunnelLoop(ctx) }()
	wg.Wait()
}

// apiError is the relay's error answer.
type apiError struct {
	Status int
	Code   string
}

func (e *apiError) Error() string { return fmt.Sprintf("relay answered %d %s", e.Status, e.Code) }

func errorCode(err error) string {
	var ae *apiError
	if errors.As(err, &ae) && ae.Code != "" {
		return ae.Code
	}
	return "RELAY_UNREACHABLE"
}

var errNoToken = errors.New("no relay token")

// errEnded is a token past its own expiry with no enrollment secret to
// renew it, such as a lapsed subscription's: the relay would only refuse
// it, so it isn't sent. A new token in the store takes over on the next
// look (#692).
var errEnded = errors.New("the relay token has run out")

// token is the token to use: the one kept, renewed by enrolling when it's
// near its end and an enrollment secret is set, or from Toskar's relay
// with Renew, when it's run out or near its end. renew asks for a new one
// now, as when the relay refused the one kept.
func (c *Client) token(ctx context.Context, renew bool) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	tok, _ := c.Store.Read(TokenName)
	tok = strings.TrimSpace(tok)
	if tok != "" && tok == c.refused {
		return "", errEnded
	}
	exp := tokenExpiry(tok)
	if c.EnrollSecret != "" && (renew || tok == "" || time.Until(exp) < renewBefore) {
		fresh, err := c.enroll(ctx)
		if err == nil {
			tok, exp = fresh, tokenExpiry(fresh)
		} else if tok == "" || !time.Now().Before(exp) {
			return "", err
		}
	}
	if tok == "" {
		return "", errNoToken
	}
	if c.EnrollSecret == "" && c.Renew && !exp.IsZero() && (renew || time.Until(exp) < renewWithin) && !time.Now().Before(c.nextRenew) {
		if fresh, freshExp, ok := c.renewToken(ctx, tok, exp); ok {
			tok, exp = fresh, freshExp
		}
	}
	c.mu.Lock()
	c.status.Expires = exp
	c.mu.Unlock()
	if c.EnrollSecret == "" && !exp.IsZero() && !time.Now().Before(exp) {
		return "", errEnded
	}
	return tok, nil
}

// setEnded says the token ran out, or the relay revoked it, logging it
// once rather than each look. Error is TOKEN_REVOKED or ROUTE_BLOCKED for
// one the relay refused, "" for one that ran out.
func (c *Client) setEnded() {
	c.tokenMu.Lock()
	why := c.refusedWhy
	c.tokenMu.Unlock()
	c.mu.Lock()
	was, exp := c.status.State, c.status.Expires
	c.status.State, c.status.Error = "ended", why
	c.mu.Unlock()
	if was != "ended" {
		c.logger().Info("the relay token has stopped working; waiting for a new one", "relay", c.Relay, "expired", exp, "why", why)
	}
}

// refusedFor marks tok as one the relay won't take again, when err says
// it revoked it or blocked its route, and answers errEnded then; other
// errors are answered as they are. A token the relay still renews isn't
// marked: the renewal takes its place first.
func (c *Client) refusedFor(tok string, err error) error {
	code := errorCode(err)
	if code != "TOKEN_REVOKED" && code != "ROUTE_BLOCKED" {
		return err
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if kept, _ := c.Store.Read(TokenName); strings.TrimSpace(kept) != tok {
		// Another token came meanwhile: try that one.
		return err
	}
	c.refused, c.refusedWhy = tok, code
	return errEnded
}

// tokenExpiry reads a token's expiry without checking it; only the relay
// can check its own signature.
func tokenExpiry(tok string) time.Time {
	_, exp, _ := ParseToken(tok)
	return exp
}

// ParseToken reads a route token's route and expiry, without checking its
// signature: only the relay that signed it can. ok is false for anything
// that isn't a route token.
func ParseToken(tok string) (route string, exp time.Time, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(tok), "rt1.")
	if !found {
		return "", time.Time{}, false
	}
	payload, sig, found := strings.Cut(rest, ".")
	if !found || sig == "" {
		return "", time.Time{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", time.Time{}, false
	}
	var c struct {
		Route string `json:"route"`
		Exp   int64  `json:"exp"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Exp == 0 || c.Route == "" {
		return "", time.Time{}, false
	}
	return c.Route, time.Unix(c.Exp, 0), true
}

// TokenEnv reads a route token's env, such as prod, sandbox, or grant,
// without checking its signature; "" for anything else.
func TokenEnv(tok string) string {
	rest, found := strings.CutPrefix(strings.TrimSpace(tok), "rt1.")
	if !found {
		return ""
	}
	payload, _, _ := strings.Cut(rest, ".")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return ""
	}
	var c struct {
		Env string `json:"env"`
	}
	_ = json.Unmarshal(raw, &c)
	return c.Env
}

// errRenewUnavailable is a relay without POST /v1/routes/{route}/renew,
// as Toskar's was before toskar-relay#65: not an error, tried again later.
var errRenewUnavailable = errors.New("the relay doesn't renew tokens")

// renewToken asks the relay for a new token for the one kept, which may
// have run out, and keeps it. ok is false when there's none: the relay
// doesn't renew yet, the subscription ended (SUBSCRIPTION_ENDED), or the
// relay couldn't be asked; the token kept stays, and it's tried again
// after renewRetry. Under tokenMu.
func (c *Client) renewToken(ctx context.Context, tok string, exp time.Time) (string, time.Time, bool) {
	fresh, err := c.renew(ctx, tok)
	freshExp := tokenExpiry(fresh)
	if err == nil && freshExp.IsZero() {
		err = errors.New("the relay's renewal answer had no token")
	}
	if err == nil {
		err = c.Store.Write(TokenName, fresh)
	}
	if err != nil {
		c.nextRenew = time.Now().Add(renewRetry)
		switch code := errorCode(err); {
		case errors.Is(err, errRenewUnavailable):
		case code == "SUBSCRIPTION_ENDED":
			c.logger().Info("the relay didn't renew the token: the subscription has ended", "relay", c.Relay, "expires", exp)
		default:
			c.logger().Warn("couldn't renew the relay token", "relay", c.Relay, "err", err)
		}
		return "", time.Time{}, false
	}
	c.nextRenew = time.Now().Add(renewEvery)
	c.logger().Info("renewed the relay token", "relay", c.Relay, "expires", freshExp)
	if freshExp.After(exp) && c.Renewed != nil {
		go c.Renewed(fresh)
	}
	return fresh, freshExp, true
}

// renew is POST /v1/routes/{route}/renew, with the token kept.
func (c *Client) renew(ctx context.Context, tok string) (string, error) {
	resp, err := c.do(ctx, http.MethodPost, "/v1/routes/"+c.Route()+"/renew", tok, nil)
	var ae *apiError
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return "", errRenewUnavailable
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&out); err != nil {
		return "", err
	}
	return out.Token, nil
}

func (c *Client) enroll(ctx context.Context) (string, error) {
	body, _ := json.Marshal(map[string]string{"route": c.Route()})
	resp, err := c.do(ctx, http.MethodPost, "/v1/enroll", c.EnrollSecret, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&out); err != nil || out.Token == "" {
		return "", errors.New("the relay's enrollment answer had no token")
	}
	if err := c.Store.Write(TokenName, out.Token); err != nil {
		return "", err
	}
	c.logger().Info("enrolled with the relay", "relay", c.Relay)
	return out.Token, nil
}

func (c *Client) httpClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:   c.tlsConfig(),
			DialContext:       c.dialer(),
			ForceAttemptHTTP2: false,
		},
	}
}

func (c *Client) tlsConfig() *tls.Config {
	host, _ := splitRelay(c.Relay)
	return &tls.Config{ServerName: host, RootCAs: c.RootCAs, MinVersion: tls.VersionTLS12}
}

func (c *Client) dialer() func(ctx context.Context, network, addr string) (net.Conn, error) {
	if c.Dial != nil {
		return c.Dial
	}
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return outbound.Dialer(d.DialContext)
}

// do sends one API request and turns an error answer into an apiError.
func (c *Client) do(ctx context.Context, method, path, bearer string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "https://"+c.Relay+path, body)
	if err != nil {
		return nil, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&e)
		return nil, &apiError{Status: resp.StatusCode, Code: e.Error.Code}
	}
	return resp, nil
}

// register sends the sealed address record once.
func (c *Client) register(ctx context.Context) error {
	cert, ok := c.Certificate()
	if !ok {
		return errors.New("the API has no certificate")
	}
	tok, err := c.token(ctx, false)
	if err != nil {
		return err
	}
	addrs := append(c.Addresses(), c.RouteAddress())
	blob, err := rendezvous.Seal(c.Secret, cert, addrs, time.Now())
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodPut, "/v1/routes/"+c.Route()+"/record", tok, bytes.NewReader(blob))
	if isExpired(err) && (c.EnrollSecret != "" || c.Renew) {
		if tok, err = c.token(ctx, true); err == nil {
			resp, err = c.do(ctx, http.MethodPut, "/v1/routes/"+c.Route()+"/record", tok, bytes.NewReader(blob))
		}
	}
	if err != nil {
		return c.refusedFor(tok, err)
	}
	resp.Body.Close()
	c.mu.Lock()
	c.status.Registered = time.Now()
	c.mu.Unlock()
	c.refreshDeviceToken(ctx, tok)
	return nil
}

// Withdraw takes the address record back from the relay, as when access
// from anywhere is turned off (#1259).
func (c *Client) Withdraw(ctx context.Context) error {
	tok, err := c.token(ctx, false)
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodDelete, "/v1/routes/"+c.Route()+"/record", tok, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// DeviceToken is the token for paired devices, when one is kept for this
// route and hasn't run out; "" otherwise.
func DeviceToken(store Store, route string) string {
	tok, err := store.Read(DeviceTokenName)
	if err != nil {
		return ""
	}
	tok = strings.TrimSpace(tok)
	if r, exp, ok := ParseToken(tok); !ok || r != route || !time.Now().Before(exp) {
		return ""
	}
	return tok
}

// refreshDeviceToken asks the relay for a device token when the one kept
// is missing, for another route, or ends before tok does, as after the
// computer's token renewed.
func (c *Client) refreshDeviceToken(ctx context.Context, tok string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if time.Now().Before(c.nextDevice) {
		return
	}
	kept := DeviceToken(c.Store, c.Route())
	if kept != "" && !tokenExpiry(kept).Before(tokenExpiry(tok)) {
		return
	}
	resp, err := c.do(ctx, http.MethodPost, "/v1/routes/"+c.Route()+"/device-token", tok, nil)
	var ae *apiError
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		c.nextDevice = time.Now().Add(deviceAbsent)
		return
	}
	if err != nil {
		c.nextDevice = time.Now().Add(deviceRetry)
		c.logger().Warn("couldn't get a device token from the relay", "relay", c.Relay, "err", err)
		return
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&out); err != nil {
		c.nextDevice = time.Now().Add(deviceRetry)
		return
	}
	if r, _, ok := ParseToken(out.Token); !ok || r != c.Route() {
		c.nextDevice = time.Now().Add(deviceRetry)
		return
	}
	if err := c.Store.Write(DeviceTokenName, out.Token); err != nil {
		c.nextDevice = time.Now().Add(deviceRetry)
		return
	}
	c.logger().Info("got a device token from the relay", "relay", c.Relay, "expires", tokenExpiry(out.Token))
}

func isExpired(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && (ae.Code == "TOKEN_EXPIRED" || ae.Code == "TOKEN_REVOKED" || ae.Code == "TOKEN_INVALID")
}

func (c *Client) registerLoop(ctx context.Context) {
	for {
		wait := RegisterEvery
		if err := c.register(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, errNoToken) {
				c.setState("no_token", "")
			} else if errors.Is(err, errEnded) {
				c.setEnded()
				wait = endedWait
			} else {
				c.logger().Warn("couldn't register with the relay", "relay", c.Relay, "err", err)
				wait = time.Minute
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-c.registerNow:
		case <-time.After(wait):
		}
	}
}

// event is a line on the tunnel's control stream.
type event struct {
	Type   string `json:"type"`
	Stream string `json:"stream"`
	Client string `json:"client"`
	Reason string `json:"reason"`
}

func (c *Client) tunnelLoop(ctx context.Context) {
	backoff := 2 * time.Second
	for {
		started := time.Now()
		reason, err := c.tunnel(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := backoff
		switch {
		case errors.Is(err, errNoToken):
			c.setState("no_token", "")
			wait = time.Minute
		case errors.Is(err, errEnded):
			c.setEnded()
			wait = endedWait
		case err != nil:
			c.setState("error", errorCode(err))
			c.logger().Warn("relay tunnel failed", "relay", c.Relay, "err", err)
		case reason == "REPLACED":
			c.setState("error", reason)
			wait = replacedWait
		default:
			c.setState("connecting", reason)
		}
		// A tunnel that stayed up a while starts the backoff over.
		if time.Since(started) > time.Minute {
			backoff = 2 * time.Second
		} else {
			backoff = min(backoff*2, 5*time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// tunnel holds the control stream until it ends, answering each "open" by
// dialing back.
func (c *Client) tunnel(ctx context.Context) (string, error) {
	tok, err := c.token(ctx, false)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+c.Relay+"/v1/tunnel", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if c.Name != nil {
		if name := strings.TrimSpace(c.Name()); name != "" {
			req.Header.Set("Toskar-Computer-Name", url.QueryEscape(name))
		}
	}
	if c.Version != "" {
		req.Header.Set("Toskar-Version", c.Version)
	}
	hc := c.httpClient()
	hc.Timeout = 0 // the stream stays open
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&e)
		err := &apiError{Status: resp.StatusCode, Code: e.Error.Code}
		if isExpired(err) && (c.EnrollSecret != "" || c.Renew) {
			if fresh, ferr := c.token(ctx, true); ferr == nil && fresh != tok {
				return "", err
			}
		}
		return "", c.refusedFor(tok, err)
	}
	if c.Opened != nil {
		c.Opened()
	}
	// No line for three pings' time means the stream is gone.
	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			select {
			case lines <- append([]byte(nil), sc.Bytes()...):
			case <-ctx.Done():
				return
			}
		}
		scanErr <- sc.Err()
	}()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case err := <-scanErr:
			if err == nil {
				err = io.EOF
			}
			return "", err
		case <-time.After(90 * time.Second):
			return "", errors.New("the relay stopped answering")
		case line := <-lines:
			var ev event
			if json.Unmarshal(line, &ev) != nil {
				continue
			}
			switch ev.Type {
			case "hello":
				c.setState("connected", "")
				c.logger().Info("relay tunnel open", "relay", c.Relay)
				// The relay may have restarted, which forgets every
				// record: send it again now rather than at the next
				// registration (#1255).
				if c.registerNow != nil {
					select {
					case c.registerNow <- struct{}{}:
					default:
					}
				}
			case "open":
				go c.dialBack(ctx, tok, ev.Stream, ev.Client)
			case "end":
				if isExpired(&apiError{Code: ev.Reason}) && (c.EnrollSecret != "" || c.Renew) {
					if fresh, err := c.token(ctx, true); err == nil && fresh != tok {
						return ev.Reason, nil
					}
				}
				if err := c.refusedFor(tok, &apiError{Code: ev.Reason}); errors.Is(err, errEnded) {
					return "", err
				}
				return ev.Reason, nil
			}
		}
	}
}

// dialBack opens the stream the relay asked for and hands it to the remote
// listener as the device's connection.
func (c *Client) dialBack(ctx context.Context, tok, stream, client string) {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host, port := splitRelay(c.Relay)
	raw, err := c.dialer()(dctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return
	}
	conn := tls.Client(raw, c.tlsConfig())
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := conn.HandshakeContext(dctx); err != nil {
		raw.Close()
		return
	}
	head := "POST /v1/tunnel/streams/" + stream + " HTTP/1.1\r\nHost: " + host +
		"\r\nAuthorization: Bearer " + tok +
		"\r\nConnection: Upgrade\r\nUpgrade: toskar-stream\r\nContent-Length: 0\r\n\r\n"
	if _, err := io.WriteString(conn, head); err != nil {
		conn.Close()
		return
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
	if !c.Deliver(&relayedConn{Conn: conn, r: br, remote: clientAddr(client)}) {
		conn.Close()
	}
}

// relayedConn is a device's connection through the relay: its bytes come
// from the stream, and its address is the device's, so the remote
// listener's limits count the device, not the relay.
type relayedConn struct {
	net.Conn
	r      *bufio.Reader
	remote net.Addr
}

func (c *relayedConn) Read(p []byte) (int, error) { return c.r.Read(p) }
func (c *relayedConn) RemoteAddr() net.Addr       { return c.remote }

func clientAddr(ip string) net.Addr {
	if a := net.ParseIP(ip); a != nil {
		return &net.TCPAddr{IP: a}
	}
	return &net.TCPAddr{IP: net.IPv4zero}
}
