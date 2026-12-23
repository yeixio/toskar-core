package app

import (
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/config"
)

// applyOllamaPort starts or stops the listener on Ollama's port to match
// its setting (#1396). It follows Local network access: while that's on,
// other devices reach it too, with a key, as they reach the API (#1463).
// It never takes the port from another program, such as Ollama itself.
func (a *App) applyOllamaPort() error {
	if a.API == nil || a.Config == nil {
		return nil
	}
	cfg := a.Config.Get()
	if !cfg.OllamaPort {
		a.API.StopOllamaPort()
		a.ollamaPortErr.Store("")
		return nil
	}
	err := a.API.ServeOllamaPort(ollamaPortAddrs(cfg.APIHost)...)
	switch {
	case err == nil:
		a.ollamaPortErr.Store("")
	case errors.Is(err, api.ErrOllamaPortInUse):
		a.ollamaPortErr.Store("in_use")
	default:
		a.ollamaPortErr.Store(err.Error())
	}
	return err
}

// ollamaPortAddrs is where the Ollama port listens for the API's host: every
// address when the API does, and otherwise this computer, with the one
// address the API was given.
func ollamaPortAddrs(apiHost string) []string {
	host := strings.Trim(strings.TrimSpace(apiHost), "[]")
	port := strconv.Itoa(api.OllamaPort)
	local := net.JoinHostPort("127.0.0.1", port)
	if !config.ListensBeyondLoopback(host) {
		return []string{local}
	}
	at := net.JoinHostPort(host, port)
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return []string{at}
	}
	return []string{local, at}
}

// ollamaPortFollows moves the Ollama port after local network access
// changed. One that can't listen there says why in Settings, and leaves
// network access as it was set.
func (a *App) ollamaPortFollows() {
	if err := a.applyOllamaPort(); err != nil && a.Logger != nil {
		a.Logger.Warn("the ollama port could not follow local network access", "port", api.OllamaPort, "error", err)
	}
}

// ollamaPortError is why the Ollama port isn't listening while it's on.
func (a *App) ollamaPortError() string {
	if s, ok := a.ollamaPortErr.Load().(string); ok && a.Config != nil && a.Config.Get().OllamaPort {
		return s
	}
	return ""
}
