package plugbox

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// refused is an address a plugin wasn't granted.
type refused struct{ addr string }

func (e refused) Error() string { return "this plugin may not reach " + e.addr }

// Proxy is a plugin's one way to the network: an HTTP proxy that tunnels
// HTTPS, and anything else asked for with CONNECT, without reading it.
type Proxy struct {
	hosts []Host
	// ownPorts are the ports Toskar itself listens on. Its API asks this
	// computer for no key, so a plugin never gets there.
	ownPorts []int
	// told is given each address once: reached, or refused.
	told func(addr string, refused bool)

	srv    *http.Server
	client *http.Transport

	mu   sync.Mutex
	seen map[string]bool
	// tunnels are the open ones, which the server no longer knows.
	tunnels map[net.Conn]struct{}
	closed  bool
}

// NewProxy is a proxy for a plugin that may reach hosts.
func NewProxy(hosts []Host, ownPorts []int, told func(addr string, refused bool)) *Proxy {
	p := &Proxy{hosts: hosts, ownPorts: ownPorts, told: told, seen: map[string]bool{}, tunnels: map[net.Conn]struct{}{}}
	p.client = &http.Transport{DialContext: p.dial, DisableCompression: true, IdleConnTimeout: time.Minute}
	p.srv = &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: time.Minute}
	return p
}

// Serve answers on l until Close.
func (p *Proxy) Serve(l net.Listener) { _ = p.srv.Serve(l) }

// Close ends the proxy, and what goes through it.
func (p *Proxy) Close() {
	_ = p.srv.Close()
	p.client.CloseIdleConnections()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for c := range p.tunnels {
		_ = c.Close()
	}
}

// keep remembers a tunnel's end until the function it returns is called.
func (p *Proxy) keep(c net.Conn) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		_ = c.Close()
	}
	p.tunnels[c] = struct{}{}
	return func() {
		_ = c.Close()
		p.mu.Lock()
		delete(p.tunnels, c)
		p.mu.Unlock()
	}
}

func (p *Proxy) tell(addr string, refused bool) {
	key := addr + strconv.FormatBool(refused)
	p.mu.Lock()
	first := !p.seen[key] && len(p.seen) < 1000
	if first {
		p.seen[key] = true
	}
	p.mu.Unlock()
	if first && p.told != nil {
		p.told(addr, refused)
	}
}

func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" {
		http.Error(w, "this is a proxy", http.StatusBadRequest)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Host = r.URL.Host
	for _, h := range []string{"Proxy-Authorization", "Proxy-Connection", "Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		out.Header.Del(h)
	}
	resp, err := p.client.RoundTrip(out)
	if err != nil {
		writeRefusal(w, err)
		return
	}
	defer resp.Body.Close()
	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.Header().Del("Connection")
	w.WriteHeader(resp.StatusCode)
	flush := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = flush.Flush()
		}
		if err != nil {
			return
		}
	}
}

func writeRefusal(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.As(err, &refused{}) || outbound.Is(err) {
		status = http.StatusForbidden
	}
	http.Error(w, err.Error(), status)
}

func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	far, err := p.dial(r.Context(), "tcp", r.Host)
	if err != nil {
		writeRefusal(w, err)
		return
	}
	defer p.keep(far)()
	near, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer p.keep(near)()
	if _, err := near.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	pipe(near, buf.Reader, far)
}

// pipe copies both ways until both are done. nearReader is near with what was
// already read from it.
func pipe(near net.Conn, nearReader io.Reader, far net.Conn) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(far, nearReader)
		endWrites(far)
	}()
	_, err := io.Copy(near, far)
	if endWrites(near); err != nil {
		_ = near.Close()
	}
	// The far end is done. Most clients close when they hear so; one that
	// doesn't isn't kept forever.
	_ = near.SetReadDeadline(time.Now().Add(time.Minute))
	<-done
}

func endWrites(c net.Conn) {
	if half, ok := c.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
		return
	}
	_ = c.Close()
}

// dial connects to an address the plugin was granted. The name is looked up
// here and once, and the address found is the one connected to, so a name
// can't lead anywhere it may not.
func (p *Proxy) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	name, portText, err := net.SplitHostPort(addr)
	port, perr := strconv.Atoi(portText)
	if err != nil || perr != nil {
		return nil, fmt.Errorf("%q isn't an address with a port", addr)
	}
	host, err := outbound.Normalize(name)
	if err != nil || strings.Contains(host, "/") {
		return nil, refused{addr}
	}
	shown := Host{Name: host, Port: port}.String()
	may := reaches(p.hosts, host, port)
	if may == reachNone {
		p.tell(shown, true)
		return nil, refused{shown}
	}
	conn, err := outbound.Dialer(func(ctx context.Context, network, _ string) (net.Conn, error) {
		return p.connect(ctx, network, host, port, may)
	})(ctx, network, net.JoinHostPort(host, portText))
	if err != nil {
		if errors.As(err, &refused{}) {
			p.tell(shown, true)
		}
		return nil, err
	}
	p.tell(shown, false)
	return conn, nil
}

func (p *Proxy) connect(ctx context.Context, network, host string, port int, may reach) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	target := net.JoinHostPort(host, strconv.Itoa(port))
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else {
		if via := upstream(target, port); via != nil && !homeName(host) {
			// The network's own proxy looks the name up and connects.
			return throughUpstream(ctx, via, target)
		}
		found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		addrs = found
	}
	var last error = refused{target}
	for _, a := range addrs {
		if n := needs(a); n > may || n == reachThis && p.own(port) {
			continue
		}
		conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, network, net.JoinHostPort(a.Unmap().String(), strconv.Itoa(port)))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

func (p *Proxy) own(port int) bool {
	for _, o := range p.ownPorts {
		if o == port {
			return true
		}
	}
	return false
}

// upstream is the proxy this computer goes online through, if any.
func upstream(target string, port int) *url.URL {
	scheme := "https"
	if port == 80 {
		scheme = "http"
	}
	via, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: scheme, Host: target}})
	if err != nil || via == nil || via.Scheme != "http" {
		return nil
	}
	return via
}

func throughUpstream(ctx context.Context, via *url.URL, target string) (net.Conn, error) {
	at := via.Host
	if via.Port() == "" {
		at = net.JoinHostPort(via.Hostname(), "80")
	}
	conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", at)
	if err != nil {
		return nil, err
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}, Host: target, Header: http.Header{}}
	if u := via.User; u != nil {
		pass, _ := u.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pass)))
	}
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	r := bufio.NewReader(conn)
	resp, err := (*http.Response)(nil), req.Write(conn)
	if err == nil {
		resp, err = http.ReadResponse(r, req)
	}
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("the network's proxy answered %s for %s", resp.Status, target)
	}
	if err == nil && r.Buffered() > 0 {
		err = errors.New("the network's proxy answered out of turn")
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}
