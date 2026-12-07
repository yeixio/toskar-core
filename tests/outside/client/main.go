// Command client is the paired device in the outside-network check
// (tests/outside): it tries each way to this computer in the app's order
// (home, then direct, then the relay; see the apps' anywhere.ts), pins the
// certificate it was paired with, and prints what each way did as JSON.
//
//	client -key <device key> -pin sha256:<hex> \
//	  -try home=10.77.0.10:7331 -try direct=11.0.0.2:7333 \
//	  -try relay=11.0.0.10:443,<route>.relay.toskar.test
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

// Try is one way in and what it did.
type Try struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	OK      bool   `json:"ok"`
	// Kind is why it failed: pin (another certificate answered), refused,
	// timeout, unreachable, tls, closed (the relay hung up: no tunnel), or
	// http.
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`
	// NodeName is the computer that answered, from its settings.
	NodeName string `json:"node_name,omitempty"`
	MS       int64  `json:"ms"`
}

// Result is every way tried; Reached is the first that worked, as the app
// would use. Suite is what the app does over that way, with -suite.
type Result struct {
	Reached string  `json:"reached,omitempty"`
	Tries   []Try   `json:"tries"`
	Suite   []Check `json:"suite,omitempty"`
}

// Check is one thing the app does over the way it reached (#1525): a chat
// answer streamed, the events stream, a large download, and speech.
type Check struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	MS    int64  `json:"ms"`
}

type tries []string

func (t *tries) String() string     { return strings.Join(*t, " ") }
func (t *tries) Set(v string) error { *t = append(*t, v); return nil }

var errPin = errors.New("the certificate isn't the one paired")

func main() {
	key := flag.String("key", "", "the device's key")
	pin := flag.String("pin", "", "the paired certificate, sha256:<hex>")
	timeout := flag.Duration("timeout", 8*time.Second, "how long each way gets")
	suite := flag.Bool("suite", false, "then chat, events, a download and speech over the way reached")
	var ways tries
	flag.Var(&ways, "try", "name=host:port[,server name], in the order to try; repeat")
	flag.Parse()
	var out Result
	for _, w := range ways {
		name, rest, _ := strings.Cut(w, "=")
		address, sni, _ := strings.Cut(rest, ",")
		t := try(name, address, sni, *key, *pin, *timeout)
		if t.OK && out.Reached == "" {
			out.Reached = t.Name
			if *suite {
				out.Suite = runSuite(address, sni, *key, *pin)
			}
		}
		out.Tries = append(out.Tries, t)
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

func try(name, address, sni, key, pin string, timeout time.Duration) (t Try) {
	t = Try{Name: name, Address: address}
	start := time.Now()
	defer func() { t.MS = time.Since(start).Milliseconds() }()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client := pinnedClient(sni, pin)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+address+"/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		t.Kind, t.Error = kind(err), err.Error()
		return t
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		t.Kind, t.Error = "http", fmt.Sprintf("%d %s", resp.StatusCode, strings.TrimSpace(string(body)))
		return t
	}
	var settings struct {
		NodeName string `json:"node_name"`
	}
	_ = json.Unmarshal(body, &settings)
	t.OK, t.NodeName = true, settings.NodeName
	return t
}

// pinnedClient trusts only the paired certificate, as the app does: a
// computer's certificate is its own, signed by no authority.
func pinnedClient(sni, pin string) *http.Client {
	cfg := &tls.Config{
		ServerName: sni,
		// The pin is the trust, as in the app: a computer's certificate is
		// its own, signed by no authority.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errPin
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if "sha256:"+hex.EncodeToString(sum[:]) != pin {
				return errPin
			}
			return nil
		},
	}
	return &http.Client{Transport: &http.Transport{
		DialContext:     (&net.Dialer{}).DialContext,
		TLSClientConfig: cfg,
	}}
}

// runSuite does what the app does over a way in (#1525): every request
// must get through the relay whole, streamed ones included.
func runSuite(address, sni, key, pin string) []Check {
	client := pinnedClient(sni, pin)
	base := "https://" + address
	do := func(name string, timeout time.Duration, f func(ctx context.Context) error) Check {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		c := Check{Name: name}
		if err := f(ctx); err != nil {
			c.Error = err.Error()
		} else {
			c.OK = true
		}
		c.MS = time.Since(start).Milliseconds()
		return c
	}
	request := func(ctx context.Context, method, path, body string) (*http.Response, error) {
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req, _ := http.NewRequestWithContext(ctx, method, base+path, r)
		req.Header.Set("Authorization", "Bearer "+key)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		return client.Do(req)
	}
	return []Check{
		// A chat answer streamed as server-sent events, to its done event.
		do("chat stream", 60*time.Second, func(ctx context.Context) error {
			resp, err := request(ctx, http.MethodPost, "/api/v1/chat", `{"message":"Say hello.","stream":true}`)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return fmt.Errorf("the stream broke: %w", err)
			}
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("%d %s", resp.StatusCode, strings.TrimSpace(string(body)))
			}
			if !strings.Contains(string(body), "event: token") || !strings.Contains(string(body), "event: done") {
				return fmt.Errorf("no tokens and done: %.300s", body)
			}
			return nil
		}),
		// The events stream stays open and sends its first bytes.
		do("events", 20*time.Second, func(ctx context.Context) error {
			resp, err := request(ctx, http.MethodGet, "/api/v1/events", "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
				return fmt.Errorf("%d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
			}
			buf := make([]byte, 1)
			if _, err := resp.Body.Read(buf); err != nil {
				return fmt.Errorf("nothing came: %w", err)
			}
			return nil
		}),
		// A large answer comes through whole: the models list, with the catalog.
		do("download", 30*time.Second, func(ctx context.Context) error {
			resp, err := request(ctx, http.MethodGet, "/api/v1/models", "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			n, err := io.Copy(io.Discard, resp.Body)
			if err != nil {
				return fmt.Errorf("broke after %d bytes: %w", n, err)
			}
			if resp.StatusCode != http.StatusOK || n < 10_000 {
				return fmt.Errorf("%d, %d bytes", resp.StatusCode, n)
			}
			return nil
		}),
		// Speech answers from Core itself, here that it isn't set up: what
		// matters is that the relay passes it on rather than failing.
		do("speech", 20*time.Second, func(ctx context.Context) error {
			resp, err := request(ctx, http.MethodPost, "/api/v1/speech/say", `{"text":"Hello."}`)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			if resp.StatusCode >= 500 && resp.StatusCode != http.StatusNotImplemented && resp.StatusCode != http.StatusServiceUnavailable {
				return fmt.Errorf("%d %s", resp.StatusCode, strings.TrimSpace(string(body)))
			}
			if !json.Valid(body) && resp.StatusCode != http.StatusOK {
				return fmt.Errorf("%d, not Core's answer: %.200s", resp.StatusCode, body)
			}
			return nil
		}),
	}
}

func kind(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, errPin):
		return "pin"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "unreachable"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET):
		return "closed"
	}
	var re *tls.RecordHeaderError
	if errors.As(err, &re) {
		return "tls"
	}
	return "other"
}
