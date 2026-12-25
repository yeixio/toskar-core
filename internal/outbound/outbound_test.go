package outbound

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func closeGate(t *testing.T, allowed ...string) {
	t.Helper()
	if err := Close(allowed); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Open)
}

func TestCheck(t *testing.T) {
	if err := Check("example.com:443"); err != nil {
		t.Fatalf("an open gate refused: %v", err)
	}
	closeGate(t, "https://NAS.local:5001/x", "192.168.1.0/24", "10.0.0.7:8123")
	for addr, allowed := range map[string]bool{
		"127.0.0.1:80": true, "[::1]:80": true, "localhost:7331": true, "0.0.0.0:80": true,
		"nas.local:443": true, "nas.local.": true, "192.168.1.9:80": true, "10.0.0.7": true,
		"[::ffff:192.168.1.9]:80": true,
		"192.168.2.9:80":          false, "10.0.0.8:80": false, "example.com:443": false,
		"evil-nas.local": false, "nas.local.example.com": false, "8.8.8.8": false, "": false,
		"[2001:db8::1]:443": false,
	} {
		if err := Check(addr); (err == nil) != allowed {
			t.Errorf("Check(%q) = %v, want allowed %v", addr, err, allowed)
		}
	}
	if err := Check("example.com:443"); !Is(err) {
		t.Errorf("a refusal isn't ErrBlocked: %v", err)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		" Nas.Local ": "nas.local", "http://10.0.0.7:8123/": "10.0.0.7", "10.0.0.7:8123": "10.0.0.7",
		"192.168.1.44/24": "192.168.1.0/24", "[fe80::1]:80": "fe80::1", "mail.example.com:993": "mail.example.com",
	} {
		if got, err := Normalize(in); err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "*", "*.example.com", "a b", "me@example.com", "0.0.0.0/0", "::/0", "https://", "a/b"} {
		if got, err := Normalize(in); err == nil {
			t.Errorf("Normalize(%q) = %q, want an error", in, got)
		}
	}
}

// A refused name is never looked up or dialed.
func TestDialerRefusesBeforeDialing(t *testing.T) {
	dialed := 0
	dial := Dialer(func(context.Context, string, string) (net.Conn, error) {
		dialed++
		return nil, errors.New("dialed")
	})
	closeGate(t)
	if _, err := dial(context.Background(), "tcp", "example.com:443"); !Is(err) {
		t.Fatalf("got %v", err)
	}
	if dialed != 0 {
		t.Fatal("a refused address was dialed")
	}
}

// Closing the gate ends the connections open to refused addresses, and
// leaves the others.
func TestCloseEndsOpenConnections(t *testing.T) {
	t.Cleanup(Open)
	var far []net.Conn
	dial := Dialer(func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		far = append(far, b)
		return a, nil
	})
	refused, err := dial(context.Background(), "tcp", "example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := dial(context.Background(), "tcp", "nas.local:443")
	if err != nil {
		t.Fatal(err)
	}
	defer kept.Close()
	closeGate(t, "nas.local")
	if _, err := far[0].Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the refused connection is open: %v", err)
	}
	go func() { _, _ = kept.Write([]byte("x")) }()
	if _, err := far[1].Read(make([]byte, 1)); err != nil {
		t.Errorf("the allowed connection ended: %v", err)
	}
	_ = refused.Close()
}

// A request through a proxy is checked for where it goes, not for where
// the proxy is.
func TestTransportChecksBehindAProxy(t *testing.T) {
	asked := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer proxy.Close()
	via, _ := url.Parse(proxy.URL)
	tr := Transport(&http.Transport{Proxy: http.ProxyURL(via)})
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr}
	get := func() error {
		res, err := c.Get("http://example.com/")
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	if err := get(); err != nil || asked != 1 {
		t.Fatalf("open: %v, asked %d", err, asked)
	}
	closeGate(t)
	if err := get(); !Is(err) || asked != 1 {
		t.Fatalf("closed: %v, asked %d", err, asked)
	}

	// An allowed address is told by its own name, not the proxy's.
	var hosts []string
	OnReached(func(_ context.Context, host string) { hosts = append(hosts, host) })
	defer reached.Store(nil)
	if err := Close([]string{"example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := get(); err != nil || len(hosts) != 1 || hosts[0] != "example.com" {
		t.Fatalf("allowed: %v, told %v", err, hosts)
	}
}
