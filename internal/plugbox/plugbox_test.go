package plugbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/leakcheck"
	"github.com/yeixio/toskar-core/internal/outbound"
)

func TestMain(m *testing.M) {
	Bridge()
	leakcheck.Main(m)
}

func hostsOf(t *testing.T, typed bool, raw ...string) []Host {
	t.Helper()
	var out []Host
	for _, r := range raw {
		h, err := ParseHost(r, typed)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

func TestParseHost(t *testing.T) {
	for raw, want := range map[string]string{
		"API.Example.com":              "api.example.com",
		"https://station.local/x?y=1":  "station.local:443",
		"http://192.168.1.20:8123/api": "192.168.1.20:8123",
		"imap.example.com:993":         "imap.example.com:993",
		"[::1]:80":                     "[::1]:80",
		"*.example.com":                "*.example.com",
		"*":                            "*",
	} {
		if h, err := ParseHost(raw, false); err != nil || h.String() != want {
			t.Errorf("%s = %q, %v", raw, h, err)
		}
	}
	for _, raw := range []string{"", "*.com", "a*.example.com", "x.com:99999", "10.0.0.0/8", "two words", "**"} {
		if h, err := ParseHost(raw, true); err == nil {
			t.Errorf("%q was taken as %s", raw, h)
		}
	}
}

func TestReaches(t *testing.T) {
	asked := hostsOf(t, false, "api.example.com", "*.cdn.example.com", "192.168.1.20:8123", "nas.local")
	typed := hostsOf(t, true, "https://home.example.com:8443", "mail.example.com")
	hosts := append(asked, typed...)
	for _, c := range []struct {
		host string
		port int
		want reach
	}{
		{"api.example.com", 443, reachPublic}, {"api.example.com", 22, reachNone},
		{"evil-api.example.com", 443, reachNone}, {"example.com", 443, reachNone},
		{"a.cdn.example.com", 443, reachPublic}, {"cdn.example.com", 443, reachNone}, {"xcdn.example.com", 443, reachNone},
		{"192.168.1.20", 8123, reachThis}, {"192.168.1.20", 80, reachNone},
		{"nas.local", 443, reachNetwork},
		{"home.example.com", 8443, reachNetwork}, {"home.example.com", 443, reachNone},
		{"mail.example.com", 993, reachNetwork},
	} {
		if got := reaches(hosts, c.host, c.port); got != c.want {
			t.Errorf("%s:%d = %d, want %d", c.host, c.port, got, c.want)
		}
	}
	if got := reaches(hostsOf(t, true, "*"), "anything.example", 25); got != reachPublic {
		t.Errorf("any site = %d", got)
	}
	for addr, want := range map[string]reach{
		"127.0.0.1": reachThis, "::1": reachThis, "::ffff:127.0.0.1": reachThis, "0.0.0.0": reachThis, "::": reachThis, "0.1.2.3": reachThis,
		"169.254.169.254": reachThis, "fe80::1": reachThis,
		"192.168.1.1": reachNetwork, "10.1.1.1": reachNetwork, "fd00::1": reachNetwork, "100.100.1.1": reachNetwork, "64:ff9b::7f00:1": reachNetwork,
		"1.1.1.1": reachPublic, "2606:4700::1111": reachPublic,
	} {
		if got := needs(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s needs %d, want %d", addr, got, want)
		}
	}
}

// through is a client that goes by a proxy for these hosts, and what the
// proxy told.
func through(t *testing.T, hosts []Host, own ...int) (*http.Client, func() string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var told []string
	p := NewProxy(hosts, own, func(addr string, no bool) {
		mu.Lock()
		defer mu.Unlock()
		if no {
			addr = "no " + addr
		}
		told = append(told, addr)
	})
	go p.Serve(l)
	tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: l.Addr().String()})}
	t.Cleanup(func() { tr.CloseIdleConnections(); p.Close() })
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(told, ", ")
	}
}

func TestProxy(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %s %s", r.Method, r.URL.Path, body, r.Header.Get("X-Keep"))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "secret") }))
	defer secure.Close()

	c, told := through(t, hostsOf(t, false, plain.URL, secure.URL))
	c.Transport.(*http.Transport).TLSClientConfig = secure.Client().Transport.(*http.Transport).TLSClientConfig
	req, _ := http.NewRequest(http.MethodPost, plain.URL+"/a", strings.NewReader("hi"))
	req.Header.Set("X-Keep", "yes")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "POST /a hi yes" {
		t.Errorf("plain = %q", body)
	}
	for range 2 {
		resp, err := c.Get(secure.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "secret" {
			t.Errorf("tunnelled = %q", body)
		}
	}
	host := func(s *httptest.Server) string {
		return strings.TrimPrefix(strings.TrimPrefix(s.URL, "https://"), "http://")
	}
	if got := told(); got != host(plain)+", "+host(secure) {
		t.Errorf("told %s", got)
	}

	// Something else on this computer, and Toskar itself.
	port, _ := strconv.Atoi(plain.URL[strings.LastIndex(plain.URL, ":")+1:])
	for name, c := range map[string]*http.Client{
		"another address": first(through(t, hostsOf(t, true, "api.example.com"))),
		"any site":        first(through(t, hostsOf(t, true, "*"))),
		"Toskar's port":   first(through(t, hostsOf(t, true, "127.0.0.1"), port)),
	} {
		resp, err := c.Get(plain.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "may not reach") {
			t.Errorf("%s: %d %s", name, resp.StatusCode, body)
		}
	}
}

func first(c *http.Client, _ func() string) *http.Client { return c }

// A name that leads home isn't followed, whoever asked for it.
func TestProxyChecksWhereNamesLead(t *testing.T) {
	p := NewProxy(nil, nil, nil)
	defer p.Close()
	for _, may := range []reach{reachPublic, reachNetwork} {
		if _, err := p.connect(context.Background(), "tcp", "localhost", 80, may); !errors.As(err, &refused{}) {
			t.Errorf("reach %d: %v", may, err)
		}
	}
}

func TestProxyWhileNothingMayLeave(t *testing.T) {
	if err := outbound.Close(nil); err != nil {
		t.Fatal(err)
	}
	defer outbound.Open()
	c, _ := through(t, hostsOf(t, true, "*"))
	resp, err := c.Get("http://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "Nothing leaves") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

func TestCheckFolder(t *testing.T) {
	home := t.TempDir()
	link := filepath.Join(home, "link")
	if err := os.Symlink("/", link); err != nil {
		t.Skip(err)
	}
	for _, p := range []string{"/", "//", "/proc", "/run/docker.sock", "/home/..", "docs", link} {
		if CheckFolder(p) == nil {
			t.Errorf("%s was taken", p)
		}
	}
	if err := CheckFolder(home); err != nil {
		t.Error(err)
	}
}

// TestBox runs shell commands in the sandbox and looks at what they could do.
func TestBox(t *testing.T) {
	if err := Available(); err != nil {
		t.Skip(err)
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("needs curl")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "from the site") }))
	defer site.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "from the other") }))
	defer other.Close()

	// Sockets go to a folder of this test's own: another package's tests, run
	// at the same time, make theirs in the shared one. It isn't t.TempDir,
	// whose path can be too long for a socket.
	sockets, err := os.MkdirTemp("", "box-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	home := t.TempDir()
	t.Setenv("TMPDIR", sockets)
	at := func(rel, body string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	code := at("toskar/plugins/x/v1/code.txt", "code")
	at("toskar/secrets/key.json", "KEY")
	at("private/diary.txt", "DIARY")
	at("docs/note.txt", "note")
	at("photos/a.txt", "photo")
	data := filepath.Join(home, "toskar/plugins/x/data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(b Box, script string) string {
		t.Helper()
		b.Dir, b.Data, b.Hidden = filepath.Dir(code), data, []string{filepath.Join(home, "toskar")}
		b.Program, b.Args, b.Env = "/bin/sh", []string{"-c", script}, append(b.Env, "PATH=/usr/bin:/bin", "HOME="+data)
		cmd, end, err := b.Command()
		if err != nil {
			t.Fatal(err)
		}
		defer end()
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(&out, "[%v]", err)
		}
		return strings.TrimSpace(out.String())
	}
	some := Box{Folders: []Folder{{Path: filepath.Join(home, "docs")}, {Path: filepath.Join(home, "photos"), Write: true}}}
	for _, c := range []struct {
		does, script, want string
		box                Box
	}{
		{"reads its code", "cat code.txt", "code", some},
		{"can't change its code", "echo x > code.txt || echo no", "no", some},
		{"keeps its data", "echo kept > $HOME/k && cat $HOME/k", "kept", some},
		{"reads a folder it was given", "cat " + home + "/docs/note.txt", "note", some},
		{"can't write there", "echo x > " + home + "/docs/note.txt || echo no", "no", some},
		{"writes where it may", "echo new > " + home + "/photos/b.txt && cat " + home + "/photos/b.txt", "new", some},
		{"sees nothing else", "cat " + home + "/private/diary.txt || echo no", "no", some},
		{"isn't shown Toskar's secrets", "cat " + home + "/toskar/secrets/key.json || echo no", "no", Box{Folders: []Folder{{Path: home, Write: true}}}},
		{"but its code, in the same folder", "cat code.txt", "code", Box{Folders: []Folder{{Path: home, Write: true}}}},
		{"has no network", "curl -sS " + site.URL + " || echo no", "no", some},
		{"reaches what it was granted", "curl -sS " + site.URL, "from the site", Box{Hosts: hostsOf(t, false, site.URL)}},
		{"and nothing else", "curl -sS " + other.URL, "may not reach", Box{Hosts: hostsOf(t, false, site.URL)}},
		{"also when it goes around the proxy", "curl -sS --noproxy '*' " + site.URL + " || echo no", "no", Box{Hosts: hostsOf(t, false, site.URL)}},
		{"its answer is passed on", "exit 7", "[exit status 7]", Box{Hosts: hostsOf(t, false, site.URL)}},
		{"sees only its own processes", "ls -d /proc/[0-9]* | wc -l | awk '{print ($1 < 9) ? \"few\" : \"many\"}'", "few", some},
	} {
		if got := run(c.box, c.script); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.does, got, c.want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(sockets, "toskar-plugin-*")); len(left) > 0 {
		t.Errorf("sockets stayed: %v", left)
	}
}
