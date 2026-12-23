package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// browserWait is how long a watcher waits for a change before asking again:
// short enough for proxies between them.
const browserWait = 20 * time.Second

// maxBrowserInput is the most a person's clicks and keys sent at once hold.
const maxBrowserInput = 1 << 20

// handleBrowserView is what the chat's browser shows (#1370). With after,
// the version last seen, it answers once there's something newer.
func (s *Server) handleBrowserView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.deps.BrowserView == nil {
		writeJSON(w, http.StatusOK, contracts.BrowserView{})
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	view, err := s.deps.BrowserView(r.Context(), mux.Vars(r)["id"], after, browserWait)
	writeBrowserView(w, view, err)
}

func (s *Server) handleTakeOverBrowser(w http.ResponseWriter, r *http.Request) {
	if s.deps.TakeOverBrowser == nil {
		writeErr(w, http.StatusServiceUnavailable, "BROWSER_UNAVAILABLE", "the browser is not available", nil)
		return
	}
	view, err := s.deps.TakeOverBrowser(r.Context(), mux.Vars(r)["id"])
	writeBrowserView(w, view, err)
}

func (s *Server) handleHandBackBrowser(w http.ResponseWriter, r *http.Request) {
	if s.deps.HandBackBrowser == nil {
		writeErr(w, http.StatusServiceUnavailable, "BROWSER_UNAVAILABLE", "the browser is not available", nil)
		return
	}
	var req struct {
		// Done is false when the person didn't do what Toskar asked.
		Done *bool `json:"done"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil && err != io.EOF {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", nil)
		return
	}
	view, err := s.deps.HandBackBrowser(r.Context(), mux.Vars(r)["id"], req.Done == nil || *req.Done)
	writeBrowserView(w, view, err)
}

// handleBrowserInput does the person's clicks and keys on the page they took
// over. The body isn't logged: a password may be in it.
func (s *Server) handleBrowserInput(w http.ResponseWriter, r *http.Request) {
	if s.deps.BrowserInput == nil {
		writeErr(w, http.StatusServiceUnavailable, "BROWSER_UNAVAILABLE", "the browser is not available", nil)
		return
	}
	var req contracts.BrowserInputRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBrowserInput)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", nil)
		return
	}
	if err := s.deps.BrowserInput(r.Context(), mux.Vars(r)["id"], req.Events); err != nil {
		writeBrowserErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCloseBrowser is Stop: it ends the turn and closes the browser.
func (s *Server) handleCloseBrowser(w http.ResponseWriter, r *http.Request) {
	if s.deps.CloseBrowser != nil {
		if err := s.deps.CloseBrowser(r.Context(), mux.Vars(r)["id"]); err != nil {
			writeBrowserErr(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeBrowserView(w http.ResponseWriter, view contracts.BrowserView, err error) {
	if err != nil {
		writeBrowserErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func writeBrowserErr(w http.ResponseWriter, err error) {
	status := http.StatusNotFound
	switch code, _ := contracts.ErrorCode(err); code {
	case "BROWSER_NOT_OPEN", "BROWSER_NOT_TAKEN_OVER", "BROWSER_INPUT_FAILED":
		status = http.StatusConflict
	case "CAPABILITY_OFF":
		status = http.StatusForbidden
	}
	writeErrFrom(w, status, "NOT_FOUND", err)
}
