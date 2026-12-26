// Package outbound is the one gate every connection Toskar opens to another
// computer goes through (#232). When a person turns on "Nothing leaves this
// computer", the gate refuses every address that isn't this computer or on
// the list they allowed, before its name is looked up, and closes the
// connections that are open.
//
// http.DefaultTransport is gated once Install has run, and so is each clone
// of it made after. Code that dials by itself wraps its dialer with Dialer,
// and a transport of its own with Transport. TestEveryDialIsGated in
// internal/qa fails for one that doesn't. A program Toskar starts, such as a
// terminal command, opens connections the gate can't see, so what starts
// one asks On first.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
)

// Code is the API error code for what the gate refused.
const Code = "NOTHING_LEAVES"

// ErrBlocked is behind every refusal.
var ErrBlocked = errors.New("nothing may leave this computer")

// BlockedError is a connection the gate refused.
type BlockedError struct{ Host string }

func (e *BlockedError) Error() string {
	if e.Host == "" {
		return "\"Nothing leaves this computer\" is on in Settings, so this can't go online."
	}
	return "\"Nothing leaves this computer\" is on in Settings, so Toskar didn't connect to " + e.Host + "."
}

func (e *BlockedError) Unwrap() error { return ErrBlocked }

// Is reports a refusal by the gate.
func Is(err error) bool { return errors.Is(err, ErrBlocked) }

type rules struct {
	hosts    map[string]bool
	prefixes []netip.Prefix
}

// closed holds the rules while the gate is closed, and nil while it's open.
var closed atomic.Pointer[rules]

// Open lets everything through, as Toskar does unless told otherwise.
func Open() { closed.Store(nil) }

// Close refuses every address but this computer and allowed, and ends the
// connections already open to the rest.
func Close(allowed []string) error {
	r := &rules{hosts: map[string]bool{}}
	for _, a := range allowed {
		host, err := Normalize(a)
		if err != nil {
			return err
		}
		if p, err := netip.ParsePrefix(host); err == nil {
			r.prefixes = append(r.prefixes, p)
		} else {
			r.hosts[host] = true
		}
	}
	closed.Store(r)
	live.closeRefused()
	return nil
}

// On reports whether the gate is closed.
func On() bool { return closed.Load() != nil }

// Normalize is an address as the list keeps it: a name, an IP address, or a
// range such as 192.168.1.0/24. A web address is taken for its host.
func Normalize(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	bad := fmt.Errorf("%q isn't an address: write a name such as nas.local, an IP address, or a range such as 192.168.1.0/24", raw)
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", bad
		}
		s = u.Hostname()
	} else if p, err := netip.ParsePrefix(s); err == nil {
		if p.Bits() == 0 {
			return "", fmt.Errorf("%q would allow every address", raw)
		}
		return p.Masked().String(), nil
	} else {
		s = hostOf(s)
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone("").String(), nil
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" || len(s) > 253 || strings.ContainsAny(s, " /\\@*?#%:[]") {
		return "", bad
	}
	return s, nil
}

// hostOf is addr without its port, brackets, or zone.
func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	addr = strings.TrimSuffix(strings.TrimPrefix(addr, "["), "]")
	return strings.ToLower(strings.TrimSuffix(addr, "."))
}

// Check refuses addr, a host with or without a port, when the gate is
// closed and doesn't allow it.
func Check(addr string) error {
	r := closed.Load()
	if r == nil || r.allows(hostOf(addr)) {
		return nil
	}
	return &BlockedError{Host: hostOf(addr)}
}

// CheckURL is Check for the host of a web address.
func CheckURL(raw string) error {
	if !On() {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return &BlockedError{Host: raw}
	}
	return Check(u.Host)
}

func (r *rules) allows(host string) bool {
	if r.hosts[host] || Local(host) {
		return true
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	if r.hosts[a.String()] {
		return true
	}
	for _, p := range r.prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Local reports whether addr, a host with or without a port, is this
// computer.
func Local(addr string) bool {
	host := hostOf(addr)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	return a.IsLoopback() || a.IsUnspecified() || ownAddress(a)
}

// ownAddress reports one of this computer's own addresses on its networks.
func ownAddress(a netip.Addr) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, own := range addrs {
		if n, ok := own.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok && ip.Unmap() == a {
				return true
			}
		}
	}
	return false
}

// DialFunc is a dialer's DialContext.
type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// Dialer gates dial. It checks the address as it was asked for, before its
// name is looked up, so not even the name leaves.
func Dialer(dial DialFunc) DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(network, "unix") {
			return dial(ctx, network, addr)
		}
		if err := Check(addr); err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		g := &gatedConn{Conn: conn, addr: addr}
		live.add(g)
		// The gate may have closed while this was connecting.
		if err := Check(addr); err != nil {
			_ = g.Close()
			return nil, err
		}
		tellReached(ctx, addr)
		return g, nil
	}
}

// Transport gates t and returns it. A request is checked too, not only its
// connection, since behind a proxy the connection goes to the proxy.
func Transport(t *http.Transport) *http.Transport {
	dial := t.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	t.DialContext = Dialer(dial)
	proxy := t.Proxy
	t.Proxy = func(req *http.Request) (*url.URL, error) {
		if err := Check(req.URL.Host); err != nil {
			return nil, err
		}
		if proxy == nil {
			return nil, nil
		}
		via, err := proxy(req)
		// The connection will be to the proxy, so what's reached through it
		// is told here.
		if err == nil && via != nil {
			tellReached(req.Context(), req.URL.Host)
		}
		return via, err
	}
	return t
}

var installed sync.Once

// Install gates http.DefaultTransport, which clients use unless they have
// their own.
func Install() {
	installed.Do(func() {
		if t, ok := http.DefaultTransport.(*http.Transport); ok {
			Transport(t)
		}
	})
}

// gatedConn is a connection the gate can end.
type gatedConn struct {
	net.Conn
	addr string
}

func (c *gatedConn) Close() error {
	live.remove(c)
	return c.Conn.Close()
}

// CloseWrite says this end is done, where the connection can.
func (c *gatedConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return c.Close()
}

type connections struct {
	mu   sync.Mutex
	open map[*gatedConn]struct{}
}

var live = &connections{open: map[*gatedConn]struct{}{}}

func (l *connections) add(c *gatedConn) {
	l.mu.Lock()
	l.open[c] = struct{}{}
	l.mu.Unlock()
}

func (l *connections) remove(c *gatedConn) {
	l.mu.Lock()
	delete(l.open, c)
	l.mu.Unlock()
}

func (l *connections) closeRefused() {
	l.mu.Lock()
	var end []*gatedConn
	for c := range l.open {
		if Check(c.addr) != nil {
			end = append(end, c)
		}
	}
	l.mu.Unlock()
	for _, c := range end {
		_ = c.Close()
	}
}

// Env is what a program Toskar starts needs in its environment for the
// libraries that would download on their own not to while the gate is
// closed.
func Env() []string {
	if !On() {
		return nil
	}
	return []string{"HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "UV_OFFLINE=1"}
}

// Program refuses a program that would go online by itself, named by what
// it does, while the gate is closed.
func Program() error {
	if On() {
		return &BlockedError{}
	}
	return nil
}

var reached atomic.Pointer[func(ctx context.Context, host string)]

// tellReached tells OnReached's fn about addr, unless it's this computer or
// the gate is open.
func tellReached(ctx context.Context, addr string) {
	if fn := reached.Load(); fn != nil && On() && !Local(addr) {
		(*fn)(ctx, hostOf(addr))
	}
}

// OnReached has fn told each time a connection opens to another computer, or
// a request goes to one through a proxy, while the gate is closed. Only an
// allowed address can be reached then.
func OnReached(fn func(ctx context.Context, host string)) { reached.Store(&fn) }
