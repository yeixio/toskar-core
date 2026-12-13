package api

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// The programs Toskar installs for features, their versions, and Update now
// (#1564). Admins only, since updating installs.

func (s *Server) dependencyRoutes(api *mux.Router) {
	api.HandleFunc("/dependencies", s.atLeast(auth.RoleAdmin, s.handleDependencies)).Methods(http.MethodGet)
	api.HandleFunc("/dependencies/{id}/update", s.atLeast(auth.RoleAdmin, s.handleUpdateDependency)).Methods(http.MethodPost)
	api.HandleFunc("/dependencies/{id}", s.atLeast(auth.RoleAdmin, s.handleSetDependencyUpdates)).Methods(http.MethodPatch)
}

func (s *Server) handleDependencies(w http.ResponseWriter, r *http.Request) {
	if s.deps.Dependencies == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Dependencies aren't available.", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.deps.Dependencies(r.Context()))
}

// handleUpdateDependency starts updating one dependency and answers with
// it, in state updating while it runs.
func (s *Server) handleUpdateDependency(w http.ResponseWriter, r *http.Request) {
	if s.deps.UpdateDependency == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Dependencies aren't available.", nil)
		return
	}
	id := mux.Vars(r)["id"]
	d, err := s.deps.UpdateDependency(r.Context(), id)
	if err != nil {
		if code, _ := contracts.ErrorCode(err); code == "DEPENDENCY_UNKNOWN" {
			writeErr(w, http.StatusNotFound, code, err.Error(), map[string]any{"id": id})
			return
		}
		writeErr(w, http.StatusConflict, "DEPENDENCY_NOT_UPDATABLE", err.Error(), map[string]any{"id": id})
		return
	}
	writeJSON(w, http.StatusAccepted, d)
}

// handleSetDependencyUpdates turns automatic updates on or off for one
// dependency (#1574): {"updates": "automatic" | "off"}.
func (s *Server) handleSetDependencyUpdates(w http.ResponseWriter, r *http.Request) {
	if s.deps.SetDependencyUpdates == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Dependencies aren't available.", nil)
		return
	}
	var body contracts.DependencyPatch
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "The body is {\"updates\": \"automatic\"} or {\"updates\": \"off\"}.", nil)
		return
	}
	id := mux.Vars(r)["id"]
	d, err := s.deps.SetDependencyUpdates(r.Context(), id, body.Updates)
	if err != nil {
		switch code, _ := contracts.ErrorCode(err); code {
		case "DEPENDENCY_UNKNOWN":
			writeErr(w, http.StatusNotFound, code, err.Error(), map[string]any{"id": id})
		case "DEPENDENCY_UPDATES_INVALID":
			writeErr(w, http.StatusBadRequest, code, err.Error(), map[string]any{"id": id})
		case "DEPENDENCY_NOT_UPDATABLE":
			writeErr(w, http.StatusConflict, code, err.Error(), map[string]any{"id": id})
		default:
			writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		}
		return
	}
	writeJSON(w, http.StatusOK, d)
}
