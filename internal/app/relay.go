package app

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/portmap"
	"github.com/yeixio/toskar-core/internal/relayclient"
	"github.com/yeixio/toskar-core/internal/rendezvous"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// The relay (#456, docs/remote-access.md): when no direct path reaches this
// computer, paired devices come through a relay, Toskar's or the
// organization's own, over a tunnel this computer keeps open.

// relaySecretName is the enrollment secret's name in the secret store.
const relaySecretName = "relay-enroll-secret"

var (
	errRelayToken    = contracts.NewError("RELAY_TOKEN_INVALID", nil, errors.New("that isn't a current relay token for this computer"))
	errRelayTokenOwn = contracts.NewError("RELAY_TOKEN_NOT_NEEDED", nil, errors.New("this computer uses its organization's relay, which gives it its own token"))
	// errRelayTokenWorse is a token that ends before the one in use, which
	// still works (#1258).
	errRelayTokenWorse = contracts.NewError("RELAY_TOKEN_SHORTER", nil, errors.New("the computer already has a relay token that lasts longer"))
	errRelayName       = contracts.NewError("RELAY_INVALID", nil, errors.New("the relay is a host name, with a port when it isn't 443, such as relay.example.com"))
	errRelaySecret     = contracts.NewError("RELAY_SECRET_INVALID", nil, errors.New("that isn't an enrollment secret; copy it from the relay's enroll.secret file"))
)

// relayName is the relay this computer uses: its setting, then
// TOSKAR_RELAY_URL (for a developer's relay), then Toskar's.
func relayName(cfg config.Config) string {
	if cfg.RemoteAccess.Relay != "" {
		return cfg.RemoteAccess.Relay
	}
	if env := strings.TrimSpace(os.Getenv("TOSKAR_RELAY_URL")); env != "" {
		env = strings.TrimPrefix(strings.TrimPrefix(env, "https://"), "http://")
		return strings.TrimSuffix(env, "/")
	}
	return relayclient.DefaultRelay
}

// cleanRelayName checks a relay's name; "" is Toskar's.
func cleanRelayName(in string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(in))
	name = strings.TrimSuffix(strings.TrimPrefix(name, "https://"), "/")
	if name == "" {
		return "", nil
	}
	if strings.ContainsAny(name, " /?#@[]") || len(name) > 260 {
		return "", errRelayName
	}
	host := name
	if h, port, err := net.SplitHostPort(name); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errRelayName
		}
		host = h
	}
	if net.ParseIP(host) != nil || !validHostName(host) || !strings.Contains(host, ".") {
		return "", errRelayName
	}
	// Toskar's own relay typed by hand is Toskar's relay, on its own port,
	// with renewals and subscriptions, not an organization's (#1259).
	if defaultHost, _, _ := net.SplitHostPort(relayclient.DefaultRelay); host == defaultHost {
		return "", nil
	}
	return name, nil
}

// cleanRelaySecret checks an enrollment secret as pasted.
func cleanRelaySecret(in string) (string, error) {
	secret := strings.TrimSpace(in)
	if len(secret) < 22 || len(secret) > 200 || strings.ContainsAny(secret, " \t\r\n") {
		return "", errRelaySecret
	}
	return secret, nil
}

// applyRelay starts the relay client while access from anywhere is on and
// its listener is up, or stops it. A change of relay or secret restarts it.
func (a *App) applyRelay() {
	a.relayMu.Lock()
	defer a.relayMu.Unlock()
	old := a.relay
	if a.relayStop != nil {
		a.relayStop()
		a.relayStop, a.relay = nil, nil
	}
	if a.API == nil || a.Config == nil {
		return
	}
	cfg := a.Config.Get()
	if !cfg.RemoteAccess.Enabled || a.API.RemoteListening().Listening == "" {
		// Turned off: take the address record back, so devices stop
		// trying the old ways in at once rather than for its 30 minutes
		// (#1259).
		if old != nil && !cfg.RemoteAccess.Enabled {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := old.Withdraw(ctx); err != nil {
					a.Logger.InfoContext(ctx, "relay: couldn't withdraw the address record", "error", err)
				}
			}()
		}
		return
	}
	secrets := auth.NewSecretStore(cfg.DataDir)
	routeSecret, err := rendezvous.RouteSecret(secrets)
	if err != nil {
		a.Logger.Warn("relay off: no route secret", "error", err)
		return
	}
	// Toskar's relay renews a subscription's token itself
	// (toskar-relay#65); an organization's relay enrolls instead.
	c := &relayclient.Client{
		Relay:        relayName(cfg),
		Secret:       routeSecret,
		EnrollSecret: enrollSecret(cfg, secrets),
		Renew:        cfg.RemoteAccess.Relay == "",
		Renewed:      a.relayRenewed,
		Name:         func() string { return a.Config.Get().NodeName },
		Version:      strings.TrimPrefix(version.CurrentOffer().Version, "v"),
		Store:        secrets,
		Certificate:  a.API.TLSCertificate,
		Addresses:    a.directAddresses,
		Deliver:      a.API.ServeRelayed,
		RootCAs:      relayRoots(a),
		Log:          a.Logger,
		Opened: func() {
			a.recordRelay(context.Background(), relayName(cfg), "the tunnel opened: the relay passes paired devices' requests to this computer, and its name and version")
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.relay, a.relayStop = c, cancel
	go c.Run(ctx)
	// A new relay connection, or new ways in: check from outside once it's up.
	a.reachSoon()
}

// enrollSecret is the enrollment secret to use: only with an
// organization's own relay. Toskar's relay never gets it; its tokens come
// with a subscription.
func enrollSecret(cfg config.Config, secrets *auth.SecretStore) string {
	if relayName(cfg) == relayclient.DefaultRelay {
		return ""
	}
	secret, _ := secrets.Read(relaySecretName)
	return strings.TrimSpace(secret)
}

// relayEnrolled reports an enrollment secret kept for the relay.
func (a *App) relayEnrolled(cfg config.Config) bool {
	secret, err := auth.NewSecretStore(cfg.DataDir).Read(relaySecretName)
	return err == nil && strings.TrimSpace(secret) != ""
}

// stopRelay stops the relay client.
func (a *App) stopRelay() {
	a.relayMu.Lock()
	defer a.relayMu.Unlock()
	if a.relayStop != nil {
		a.relayStop()
		a.relayStop, a.relay = nil, nil
	}
}

// relayStatus is the relay client's state, or nil when it isn't running.
func (a *App) relayStatus() (string, *relayclient.Status) {
	a.relayMu.Lock()
	defer a.relayMu.Unlock()
	if a.relay == nil {
		return "", nil
	}
	st := a.relay.Status()
	return a.relay.Relay, &st
}

// relayRoots trusts the system's certificates, plus TOSKAR_RELAY_CA (a PEM
// file) for a relay whose certificate an organization's own CA issued.
func relayRoots(a *App) *x509.CertPool {
	path := strings.TrimSpace(os.Getenv("TOSKAR_RELAY_CA"))
	if path == "" {
		return nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	pem, err := os.ReadFile(path)
	if err != nil || !pool.AppendCertsFromPEM(pem) {
		a.Logger.Warn("TOSKAR_RELAY_CA not used", "path", path, "error", err)
		return nil
	}
	return pool
}

// directAddresses are the ways in that skip the relay, best first: a
// forwarded address, the router's port, then IPv6.
func (a *App) directAddresses() []string {
	cfg := a.Config.Get()
	port := strconv.Itoa(cfg.RemotePort())
	var out []string
	if addr := cfg.RemoteAccess.Address; addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(strings.Trim(addr, "[]"), port)
		}
		out = append(out, addr)
	}
	if m, _ := a.portKeeper.Status(); m.Method != "" && portmap.Public(m.External.Addr()) {
		out = append(out, m.External.String())
	}
	for _, ip := range portmap.PublicIPv6() {
		out = append(out, net.JoinHostPort(ip.String(), port))
	}
	return out
}

// relayToken is this computer's current token for Toskar's relay, from a
// subscription or a grant, for its paired devices (#456). "" when it uses
// its organization's relay, which gives each device its own way in, or
// has no token, or one that has run out.
func (a *App) relayToken() string {
	cfg := a.Config.Get()
	if cfg.RemoteAccess.Relay != "" {
		return ""
	}
	tok, err := auth.NewSecretStore(cfg.DataDir).Read(relayclient.TokenName)
	if err != nil {
		return ""
	}
	tok = strings.TrimSpace(tok)
	if _, exp, ok := relayclient.ParseToken(tok); !ok || !time.Now().Before(exp) {
		return ""
	}
	return tok
}

// deviceRelayToken is the token paired devices get for finding this
// computer through Toskar's relay: a device token the relay made for them,
// never the computer's own, which could open its tunnel (#1258). "" with
// an organization's relay, or until the relay has given one.
func (a *App) deviceRelayToken() string {
	cfg := a.Config.Get()
	if cfg.RemoteAccess.Relay != "" {
		return ""
	}
	route, err := a.routeID()
	if err != nil {
		return ""
	}
	return relayclient.DeviceToken(auth.NewSecretStore(cfg.DataDir), route)
}

// expiredRelayToken is when this computer's token for Toskar's relay ran
// out, when it has one that has; zero otherwise (#692).
func (a *App) expiredRelayToken() time.Time {
	cfg := a.Config.Get()
	if cfg.RemoteAccess.Relay != "" {
		return time.Time{}
	}
	tok, err := auth.NewSecretStore(cfg.DataDir).Read(relayclient.TokenName)
	if err != nil {
		return time.Time{}
	}
	if _, exp, ok := relayclient.ParseToken(tok); ok && !time.Now().Before(exp) {
		return exp
	}
	return time.Time{}
}

// relayRenewed keeps a token the relay renewed for this computer
// (toskar-relay#65) as one from the app is kept, and reconnects with it.
func (a *App) relayRenewed(tok string) {
	if _, err := a.setRelayToken(context.Background(), tok, false); err != nil {
		a.Logger.Warn("couldn't use the renewed relay token", "error", err)
	}
}

// setRelayToken keeps the route token the app got for this computer from a
// store subscription (#456), for Toskar's relay, and starts using it; with
// enable it turns access from anywhere on too (the caller is an Admin).
func (a *App) setRelayToken(ctx context.Context, tok string, enable bool) (string, error) {
	cfg := a.Config.Get()
	if cfg.RemoteAccess.Relay != "" {
		return "", errRelayTokenOwn
	}
	secrets := auth.NewSecretStore(cfg.DataDir)
	routeSecret, err := rendezvous.RouteSecret(secrets)
	if err != nil {
		return "", err
	}
	route, exp, ok := relayclient.ParseToken(tok)
	if !ok || route != rendezvous.RouteID(routeSecret) || !time.Now().Before(exp) {
		return "", errRelayToken
	}
	// A token that ends before the one in use doesn't replace it while
	// that one still works at the relay: a device's person can't knock the
	// computer off with an older or shorter token (#1258).
	if kept := a.relayToken(); kept != "" {
		keptExp := tokenEnd(kept)
		switch {
		case strings.TrimSpace(kept) == strings.TrimSpace(tok):
		case exp.Before(keptExp) && a.relayTakes(ctx, route, kept):
			return "", errRelayTokenWorse
		}
	}
	if err := secrets.Write(relayclient.TokenName, strings.TrimSpace(tok)); err != nil {
		return "", err
	}
	if enable && !cfg.RemoteAccess.Enabled {
		if err := a.applySettingsPatch(ctx, map[string]any{"remote_access_enabled": true}); err != nil {
			return "", err
		}
	} else {
		a.applyRelay()
	}
	if _, st := a.relayStatus(); st != nil {
		return st.State, nil
	}
	return "off", nil
}

func tokenEnd(tok string) time.Time {
	_, exp, _ := relayclient.ParseToken(tok)
	return exp
}

// relayTakes reports whether the relay still takes tok for route; false
// only when the relay refused it, as when it was revoked: when the relay
// can't be asked, the token is assumed to work.
func (a *App) relayTakes(ctx context.Context, route, tok string) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := a.relayAPI().CheckToken(ctx, route, tok)
	return err == nil || !relayclient.Refused(err)
}

// setRelayTokenFromDevice is setRelayToken for a token a paired device
// hands over: it's kept only once the relay has taken it, so a device
// can't replace the computer's token with one the relay didn't sign
// (#1258).
func (a *App) setRelayTokenFromDevice(ctx context.Context, tok string, enable bool) (string, error) {
	route, _, ok := relayclient.ParseToken(tok)
	if !ok {
		return "", errRelayToken
	}
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := a.relayAPI().CheckToken(check, route, tok); err != nil {
		if relayclient.Refused(err) {
			return "", errRelayToken
		}
		return "", contracts.NewError("RELAY_UNREACHABLE", nil, errors.New("the relay couldn't be asked about the token; try again"))
	}
	return a.setRelayToken(ctx, tok, enable)
}
