package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/config"
)

// With Ollama's port held by another program, turning it on leaves it to
// that program and says why (#1396).
func TestOllamaPortInUse(t *testing.T) {
	mgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Config: mgr, API: api.NewServer(api.Dependencies{Config: mgr})}
	// Hold the port, unless something on this computer already does.
	if held, err := net.Listen("tcp", "127.0.0.1:11434"); err == nil {
		defer held.Close()
	}
	if err := a.applyOllamaPort(); err != nil || a.ollamaPortError() != "" {
		t.Fatalf("off: %v %q", err, a.ollamaPortError())
	}
	if err := mgr.Update(func(c *config.Config) { c.OllamaPort = true }); err != nil {
		t.Fatal(err)
	}
	if err := a.applyOllamaPort(); !errors.Is(err, api.ErrOllamaPortInUse) {
		t.Fatalf("held port: %v", err)
	}
	if a.ollamaPortError() != "in_use" || a.API.OllamaPortAddr() != "" {
		t.Fatalf("error %q, listening on %q", a.ollamaPortError(), a.API.OllamaPortAddr())
	}
	if err := mgr.Update(func(c *config.Config) { c.OllamaPort = false }); err != nil {
		t.Fatal(err)
	}
	if err := a.applyOllamaPort(); err != nil || a.ollamaPortError() != "" {
		t.Fatalf("off again: %v %q", err, a.ollamaPortError())
	}
}

// The port listens where the API does, and always on this computer (#1463).
func TestOllamaPortAddrs(t *testing.T) {
	for host, want := range map[string][]string{
		"":             {"127.0.0.1:11434"},
		"127.0.0.1":    {"127.0.0.1:11434"},
		"::1":          {"127.0.0.1:11434"},
		"0.0.0.0":      {"0.0.0.0:11434"},
		"::":           {"[::]:11434"},
		"192.168.1.20": {"127.0.0.1:11434", "192.168.1.20:11434"},
	} {
		if got := ollamaPortAddrs(host); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}
}

// The port follows Local network access: another device needs a key there,
// and can't reach it once network access is off (#1463).
func TestOllamaPortFollowsNetworkAccess(t *testing.T) {
	if c, err := net.DialTimeout("tcp", "127.0.0.1:11434", 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Skip("something on this computer has port 11434")
	}
	var other string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			other = "http://" + n.IP.String() + ":11434"
		}
	}
	if other == "" {
		t.Skip("no network address here")
	}
	a, _ := newTLSApp(t)
	ctx := context.Background()
	_, secret, err := a.APIKeys.Create(ctx, "Home Assistant")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.API.StopOllamaPort)
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	ask := func(base, key string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/api/tags", nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	set := func(host string) {
		t.Helper()
		if err := a.Config.Update(func(c *config.Config) { c.OllamaPort, c.APIHost, c.LANAPIEnabled = true, host, host == "0.0.0.0" }); err != nil {
			t.Fatal(err)
		}
		a.ollamaPortFollows()
		if msg := a.ollamaPortError(); msg != "" {
			t.Fatalf("on %s: %s", host, msg)
		}
	}

	const here = "http://127.0.0.1:11434"
	set("127.0.0.1")
	if code, body := ask(here, ""); code != http.StatusOK || !strings.Contains(body, `"name":"auto"`) {
		t.Fatalf("this computer: %d %s", code, body)
	}
	if code, _ := ask(other, secret); code != 0 {
		t.Fatalf("network access is off, but the port answers %d", code)
	}
	set("0.0.0.0")
	if code, body := ask(other, ""); code != http.StatusUnauthorized || !strings.HasPrefix(body, `{"error":"`) {
		t.Fatalf("without a key: %d %s", code, body)
	}
	if code, body := ask(other, "wrong"); code != http.StatusUnauthorized || !strings.HasPrefix(body, `{"error":"`) {
		t.Fatalf("with a wrong key: %d %s", code, body)
	}
	if code, body := ask(other, secret); code != http.StatusOK || !strings.Contains(body, `"name":"auto"`) {
		t.Fatalf("with a key: %d %s", code, body)
	}
	if code, _ := ask(here, ""); code != http.StatusOK {
		t.Fatalf("this computer, with network access on: %d", code)
	}
	set("127.0.0.1")
	if code, _ := ask(other, secret); code != 0 {
		t.Fatalf("network access is off again, but the port answers %d", code)
	}

	// A request from a device that got in before it went off needs a key.
	r := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	r.RemoteAddr = "192.168.1.30:5000"
	if a.authorizeControlRequest(r) == nil {
		t.Fatal("a device's request passed without a key")
	}
}
