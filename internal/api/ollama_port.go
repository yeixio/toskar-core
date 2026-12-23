package api

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// OllamaPort is Ollama's own port. Some apps that speak Ollama's API assume
// it and don't let you change it (#1396).
const OllamaPort = 11434

// ollamaPortListener is the optional listener on Ollama's port: off unless
// turned on, open to other devices only while the API is (#1463), and
// serving only Ollama's routes.
type ollamaPortListener struct {
	mu        sync.Mutex
	server    *http.Server
	listeners []net.Listener
	asked     []string // the addresses ServeOllamaPort was given

	connMu sync.Mutex
	conns  map[net.Conn]bool
}

// ollamaPath reports the routes the Ollama port answers: Ollama's API, which
// ollamaRoutes serves on the API's own address too.
func ollamaPath(p string) bool {
	return strings.HasPrefix(p, "/api/") && ollamaRoute[strings.TrimPrefix(p, "/api/")]
}

var ollamaRoute = map[string]bool{
	"tags": true, "ps": true, "version": true, "chat": true, "generate": true, "show": true,
	"embed": true, "embeddings": true, "pull": true, "push": true, "create": true, "copy": true, "delete": true,
}

// ollamaPortHandler answers Ollama's routes through the API's own router,
// so keys, Auto, and profiles work as they do on the API's address. The
// root answers as Ollama's does, since apps check it to see a server is
// there; anything else is Ollama's 404.
func (s *Server) ollamaPortHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte("Ollama is running"))
			}
		case ollamaPath(r.URL.Path):
			s.router.ServeHTTP(w, r)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"404 page not found"}`))
		}
	})
}

// ErrOllamaPortInUse is a listener that couldn't start because another
// program, usually Ollama itself, has the port.
var ErrOllamaPortInUse = errors.New("another program is using the port")

// ServeOllamaPort has the listener on addrs, moving it there when it's
// already on others. Answers under way go on, except to other devices once
// every address is this computer's own. It never takes the port from
// another program: if the port is in use it answers ErrOllamaPortInUse and
// listens on nothing.
func (s *Server) ServeOllamaPort(addrs ...string) error {
	p := &s.ollamaPort
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil && slices.Equal(p.asked, addrs) {
		return nil
	}
	// The old sockets go first: a wildcard and a loopback socket on one
	// port can't both be open on every system.
	p.closeListeners()
	var opened []net.Listener
	for _, addr := range addrs {
		ln, err := listenUnlessTaken(addr)
		if err != nil {
			for _, o := range opened {
				_ = o.Close()
			}
			p.stop()
			return err
		}
		opened = append(opened, ln)
	}
	if p.server == nil {
		p.conns = map[net.Conn]bool{}
		p.server = &http.Server{
			Handler:           s.ollamaPortHandler(),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			ConnState:         p.track,
		}
	}
	p.asked, p.listeners = slices.Clone(addrs), opened
	if !slices.ContainsFunc(addrs, func(a string) bool { return !loopbackAddr(a) }) {
		p.closeOtherDevices()
	}
	for _, ln := range opened {
		// HTTPS too, as on the API's own address.
		go func(srv *http.Server, ln net.Listener) {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) && s.deps.Logger != nil {
				s.deps.Logger.Warn("ollama port stopped", "error", err)
			}
		}(p.server, s.withTLS(ln))
	}
	return nil
}

// listenUnlessTaken listens on addr unless something already answers there.
// Ollama listening on every address keeps the port: on macOS a listener on
// 127.0.0.1 could otherwise be let in beside one on 0.0.0.0, and take its
// local calls, and the other way round.
func listenUnlessTaken(addr string) (net.Listener, error) {
	if host, port, _ := net.SplitHostPort(addr); port != "0" {
		if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
			host = "127.0.0.1"
		}
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 300*time.Millisecond); err == nil {
			_ = c.Close()
			return nil, ErrOllamaPortInUse
		}
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) || strings.Contains(strings.ToLower(err.Error()), "in use") ||
			strings.Contains(strings.ToLower(err.Error()), "only one usage") {
			return nil, ErrOllamaPortInUse
		}
		return nil, err
	}
	return ln, nil
}

// StopOllamaPort closes the listener and its connections.
func (s *Server) StopOllamaPort() {
	s.ollamaPort.mu.Lock()
	defer s.ollamaPort.mu.Unlock()
	s.ollamaPort.stop()
}

// OllamaPortAddr is the first address the listener is on, or "" when it's
// off.
func (s *Server) OllamaPortAddr() string {
	s.ollamaPort.mu.Lock()
	defer s.ollamaPort.mu.Unlock()
	if len(s.ollamaPort.listeners) == 0 {
		return ""
	}
	return s.ollamaPort.listeners[0].Addr().String()
}

func (p *ollamaPortListener) closeListeners() {
	for _, ln := range p.listeners {
		_ = ln.Close()
	}
	p.listeners, p.asked = nil, nil
}

func (p *ollamaPortListener) stop() {
	p.closeListeners()
	if p.server != nil {
		_ = p.server.Close()
		p.server = nil
	}
}

func (p *ollamaPortListener) closeOtherDevices() {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	for c := range p.conns {
		if !loopbackAddr(c.RemoteAddr().String()) {
			_ = c.Close()
		}
	}
}

func (p *ollamaPortListener) track(c net.Conn, state http.ConnState) {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	switch state {
	case http.StateNew:
		p.conns[c] = true
	case http.StateClosed, http.StateHijacked:
		delete(p.conns, c)
	}
}

// ollamaErrors has errors on Ollama's routes written in Ollama's shape,
// {"error": "message"}, wherever they come from: a request turned away
// before it reaches a handler too (#1463).
func ollamaErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ollamaPath(r.URL.Path) {
			w = ollamaErrorWriter{w}
		}
		next.ServeHTTP(w, r)
	})
}

// ollamaErrorWriter marks an answer whose errors writeErr shapes as
// Ollama's.
type ollamaErrorWriter struct{ http.ResponseWriter }

func (w ollamaErrorWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush sends what a stream has so far.
func (w ollamaErrorWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

func wantsOllamaErrors(w http.ResponseWriter) bool {
	for {
		if _, ok := w.(ollamaErrorWriter); ok {
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
}
