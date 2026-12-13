package api

import (
	"errors"
	"net/http"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// BindClientTools attaches the app's own tools in chat (#1593).
func (s *Server) BindClientTools(h *clienttools.Hub) { s.clientTools = h }

// checkClientTools refuses a request's client tools that can't be used,
// and says why.
func (s *Server) checkClientTools(w http.ResponseWriter, r *http.Request, list []contracts.ClientTool, stream bool) bool {
	bad := func(msg string) bool {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", msg, map[string]any{"detail": msg})
		return false
	}
	switch {
	case s.clientTools == nil:
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Client tools not available.", nil)
		return false
	case !stream:
		return bad("client_tools need stream: true, so the app hears each tool_call")
	}
	if _, ok, _ := s.portalOf(r); ok {
		return bad("a portal's chat doesn't take client_tools")
	}
	if err := clienttools.Check(list); err != nil {
		return bad(err.Error())
	}
	return true
}

// handleClientToolResult gives a running chat turn the result of one of the
// app's own tools (#1593).
func (s *Server) handleClientToolResult(w http.ResponseWriter, r *http.Request) {
	var res contracts.ClientToolResult
	if !decodeBody(w, r, &res) {
		return
	}
	if res.CallID == "" {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "call_id is needed", map[string]any{"detail": "call_id is needed"})
		return
	}
	if s.clientTools == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Client tools not available.", nil)
		return
	}
	if err := s.clientTools.Answer(auth.PersonID(r.Context()), res); err != nil {
		if errors.Is(err, clienttools.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil)
			return
		}
		writeErrFrom(w, http.StatusInternalServerError, "CHAT_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, clientToolAnswered{Received: true})
}

// clientToolAnswered says the turn has the result.
type clientToolAnswered struct {
	Received bool `json:"received"`
}
