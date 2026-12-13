package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/auth"
)

// ToolAccess is who gets one connected source's tools (#1593): everyone,
// admins, or chosen (Admins and the people and profiles listed).
type ToolAccess struct {
	Who       string    `json:"who"`
	People    []string  `json:"people,omitempty"`
	Profiles  []string  `json:"profiles,omitempty"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt time.Time `json:"changed_at,omitempty"`
}

// ToolAccessList is every source with an access rule; one not listed is
// everyone's.
type ToolAccessList struct {
	Sources map[string]ToolAccess `json:"sources"`
}

// toolAccessInput sets one source's rule.
type toolAccessInput struct {
	Source string `json:"source"`
	ToolAccess
}

// ToolAccessService keeps who gets which connected tools.
type ToolAccessService interface {
	ToolAccess(ctx context.Context) (ToolAccessList, error)
	SetToolAccess(ctx context.Context, source string, in ToolAccess) (ToolAccessList, error)
}

// BindToolAccess attaches the tool access routes. Both are Admin routes.
func (s *Server) BindToolAccess(t ToolAccessService) { s.toolAccess = t }

func (s *Server) toolAccessRoutes(api *mux.Router) {
	h := func(f http.HandlerFunc) http.HandlerFunc {
		return s.atLeast(auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
			if s.toolAccess == nil {
				writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Tool access is not available.", nil)
				return
			}
			f(w, r)
		})
	}
	api.HandleFunc("/tools/access", h(s.handleGetToolAccess)).Methods(http.MethodGet)
	api.HandleFunc("/tools/access", h(s.handlePutToolAccess)).Methods(http.MethodPut)
}

func (s *Server) handleGetToolAccess(w http.ResponseWriter, r *http.Request) {
	out, err := s.toolAccess.ToolAccess(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutToolAccess(w http.ResponseWriter, r *http.Request) {
	var in toolAccessInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "The body must be {\"source\", \"who\", \"people\", \"profiles\"}.", nil)
		return
	}
	out, err := s.toolAccess.SetToolAccess(r.Context(), in.Source, ToolAccess{Who: in.Who, People: in.People, Profiles: in.Profiles})
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
