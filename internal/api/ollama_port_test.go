package api

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/config"
)

// The Ollama port (#1396) answers Ollama's routes through the API's router,
// and the root as Ollama does, but nothing else of Toskar's; and it never
// takes a port another program has.
func TestOllamaPort(t *testing.T) {
	mgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{Config: mgr})
	if err := srv.ServeOllamaPort("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.StopOllamaPort)
	base := "http://" + srv.OllamaPortAddr()
	get := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := get("/"); code != http.StatusOK || body != "Ollama is running" {
		t.Fatalf("root: %d %q", code, body)
	}
	// Ollama's routes reach the API's handlers, from this computer with no
	// key, as on the API's own address: here, the router's answer without a
	// model handler.
	if code, body := get("/api/tags"); code != http.StatusNotImplemented || !strings.HasPrefix(body, `{"error":"Chat completions will be available`) {
		t.Fatalf("tags: %d %s", code, body)
	}
	// A path only another method has, and one turned away before a handler,
	// are in Ollama's shape too (#1463).
	if code, body := get("/api/chat"); code != http.StatusMethodNotAllowed || !strings.HasPrefix(body, `{"error":"`) {
		t.Fatalf("wrong method: %d %s", code, body)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/api/tags", nil)
	req.Host = "rebound.example"
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden || !strings.HasPrefix(string(body), `{"error":"This address is not`) {
			t.Fatalf("another name: %d %s", resp.StatusCode, body)
		}
	}
	// Toskar's own API and the OpenAI routes aren't on this port.
	for _, path := range []string{"/api/v1/health", "/v1/models", "/api/v1/settings", "/index.html"} {
		if code, body := get(path); code != http.StatusNotFound || body != `{"error":"404 page not found"}` {
			t.Fatalf("%s: %d %s", path, code, body)
		}
	}

	// Another program on the port: refused, and nothing listens.
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := srv.ServeOllamaPort(held.Addr().String()); !errors.Is(err, ErrOllamaPortInUse) {
		t.Fatalf("held port: %v", err)
	}
	if srv.OllamaPortAddr() != "" {
		t.Fatalf("listening on %s after a refused port", srv.OllamaPortAddr())
	}
}

// Moved from the network back to this computer, other devices' connections
// close and this computer's stay (#1463).
func TestOllamaPortOnTheNetwork(t *testing.T) {
	other := otherAddress(t)
	mgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Update(func(c *config.Config) { c.LANAPIEnabled, c.APIHost = true, "0.0.0.0" }); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{Config: mgr})
	port := freePort(t)
	if err := srv.ServeOllamaPort("0.0.0.0:" + port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.StopOllamaPort)

	dial := func(host string) net.Conn {
		t.Helper()
		c, err := net.Dial("tcp", net.JoinHostPort(host, port))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		return c
	}
	ask := func(c net.Conn) (int, string, error) {
		req, _ := http.NewRequest(http.MethodGet, "http://"+c.RemoteAddr().String()+"/api/tags", nil)
		if err := req.Write(c); err != nil {
			return 0, "", err
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(body)), nil
	}
	device, here := dial(other), dial("127.0.0.1")
	if code, _, err := ask(device); err != nil || code != http.StatusNotImplemented {
		t.Fatalf("a device: %d %v", code, err)
	}
	if code, _, err := ask(here); err != nil || code != http.StatusNotImplemented {
		t.Fatalf("this computer: %d %v", code, err)
	}

	if err := mgr.Update(func(c *config.Config) { c.LANAPIEnabled, c.APIHost = false, "127.0.0.1" }); err != nil {
		t.Fatal(err)
	}
	if err := srv.ServeOllamaPort("127.0.0.1:" + port); err != nil {
		t.Fatal(err)
	}
	if code, _, err := ask(device); err == nil {
		t.Fatalf("the device's connection still answers: %d", code)
	}
	if code, _, err := ask(here); err != nil || code != http.StatusNotImplemented {
		t.Fatalf("this computer's connection closed: %d %v", code, err)
	}
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(other, port), time.Second); err == nil {
		_ = c.Close()
		t.Fatal("still open to the network")
	}
}

// otherAddress is an address of this computer that isn't loopback.
func otherAddress(t *testing.T) string {
	t.Helper()
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("no network address here")
	return ""
}

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}
