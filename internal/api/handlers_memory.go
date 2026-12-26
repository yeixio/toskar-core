package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/muninn"
)

// BindMemory attaches the persistent memory routes.
func (s *Server) BindMemory(m *muninn.Store) { s.memory = m }

// Learning is the person's "Learn from conversations" switch (#1371).
type Learning interface {
	LearningOn(ctx context.Context) bool
	SetLearning(ctx context.Context, on bool) error
	// LearnedServices is which connected services the person uses for what (#192).
	LearnedServices(ctx context.Context) ([]muninn.ServiceWords, error)
}

// BindLearning wires the switch.
func (s *Server) BindLearning(l Learning) { s.learning = l }

func (s *Server) memoryRoutes(api *mux.Router) {
	api.HandleFunc("/memory", s.memoryHandler(s.handleListMemory)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/memory", s.memoryHandler(s.handleAddMemory)).Methods(http.MethodPost)
	api.HandleFunc("/memory/learning", s.memoryHandler(s.handleGetLearning)).Methods(http.MethodGet)
	api.HandleFunc("/memory/learning", s.memoryHandler(s.handlePutLearning)).Methods(http.MethodPut)
	api.HandleFunc("/memory/services", s.memoryHandler(s.handleLearnedServices)).Methods(http.MethodGet)
	api.HandleFunc("/memory/services", s.memoryHandler(s.handleForgetServices)).Methods(http.MethodDelete)
	api.HandleFunc("/memory/services/{service}", s.memoryHandler(s.handleForgetServices)).Methods(http.MethodDelete)
	api.HandleFunc("/memory/restore", s.memoryHandler(s.handleRestoreMemory)).Methods(http.MethodPost)
	api.HandleFunc("/memory/changes/{id}/undo", s.memoryHandler(s.handleUndoMemoryChange)).Methods(http.MethodPost)
	api.HandleFunc("/memory/changes/{id}/accept", s.memoryHandler(s.handleAcceptMemoryChange)).Methods(http.MethodPost)
	api.HandleFunc("/memory/changes/{id}/dismiss", s.memoryHandler(s.handleDismissMemoryChange)).Methods(http.MethodPost)
	api.HandleFunc("/memory/{id}", s.memoryHandler(s.handlePatchMemory)).Methods(http.MethodPatch)
	api.HandleFunc("/memory/{id}", s.memoryHandler(s.handleDeleteMemory)).Methods(http.MethodDelete)
}

func (s *Server) memoryHandler(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.memory == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Memory is not available.", nil)
			return
		}
		h(w, r)
	}
}

func writeMemoryErr(w http.ResponseWriter, err error) {
	if errors.Is(err, muninn.ErrNotFound) {
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
		return
	}
	writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
}

func (s *Server) handleListMemory(w http.ResponseWriter, r *http.Request) {
	items, err := s.memory.List(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	everyone, err := s.memory.ListEveryone(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, memoryList{Memories: items, Everyone: everyone, Categories: muninn.Categories})
}

func (s *Server) handleAddMemory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content  string `json:"content"`
		Category string `json:"category"`
		Everyone bool   `json:"everyone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid memory", nil)
		return
	}
	ctx := r.Context()
	if in.Everyone {
		if !auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin) {
			writeEveryoneRefused(w)
			return
		}
		ctx = muninn.ForEveryone(ctx)
	}
	m, created, err := s.memory.Add(ctx, in.Content, in.Category, muninn.SourceManual, "")
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, m)
}

// memoryOwner is the context a change to a memory runs in: the person's own,
// or everyone's for an Admin changing a memory for everyone (#1364). It
// answers the request itself, and returns false, for anyone else's change
// to one.
func (s *Server) memoryOwner(w http.ResponseWriter, r *http.Request, id string) (context.Context, bool) {
	ctx := r.Context()
	shared := muninn.ForEveryone(ctx)
	if _, err := s.memory.Get(shared, id); err != nil {
		return ctx, true
	}
	if !auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin) {
		writeEveryoneRefused(w)
		return ctx, false
	}
	return shared, true
}

func writeEveryoneRefused(w http.ResponseWriter) {
	writeErr(w, http.StatusForbidden, "ROLE_REQUIRED", "Only an Admin can change what Toskar remembers for everyone.", map[string]any{"role": string(auth.RoleAdmin)})
}

func (s *Server) handlePatchMemory(w http.ResponseWriter, r *http.Request) {
	var p muninn.Patch
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid memory", nil)
		return
	}
	id := mux.Vars(r)["id"]
	ctx, ok := s.memoryOwner(w, r, id)
	if !ok {
		return
	}
	if p.Everyone != nil {
		if !auth.PrincipalFrom(r.Context()).Person.Role.AtLeast(auth.RoleAdmin) {
			writeEveryoneRefused(w)
			return
		}
		shared := ctx != r.Context()
		var moved muninn.Memory
		var err error
		switch {
		case *p.Everyone && !shared:
			moved, err = s.memory.Share(r.Context(), id)
			ctx = muninn.ForEveryone(r.Context())
		case !*p.Everyone && shared:
			moved, err = s.memory.Unshare(r.Context(), id)
			ctx = r.Context()
		default:
			moved.ID = id
		}
		if err != nil {
			writeMemoryErr(w, err)
			return
		}
		id = moved.ID
	}
	m, err := s.memory.Update(ctx, id, p)
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleDeleteMemory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	ctx, ok := s.memoryOwner(w, r, id)
	if !ok {
		return
	}
	if err := s.memory.Delete(ctx, id); err != nil {
		writeMemoryErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// memoryList is what the assistant remembers, and the categories there are.
type memoryList struct {
	Memories []muninn.Memory `json:"memories"`
	// Everyone is the memory for everyone, which only Admins change (#1364).
	Everyone   []muninn.Memory `json:"everyone"`
	Categories []string        `json:"categories"`
}

// learningState is the switch and what was learned, newest first.
type learningState struct {
	Enabled bool            `json:"enabled"`
	Changes []muninn.Change `json:"changes"`
}

func (s *Server) learningState(r *http.Request) (learningState, error) {
	changes, err := s.memory.Changes(r.Context(), 50, false)
	on := s.learning != nil && s.learning.LearningOn(r.Context())
	return learningState{Enabled: on, Changes: changes}, err
}

func (s *Server) handleGetLearning(w http.ResponseWriter, r *http.Request) {
	st, err := s.learningState(r)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePutLearning(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Enabled == nil || s.learning == nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "enabled is required", nil)
		return
	}
	if err := s.learning.SetLearning(r.Context(), *in.Enabled); err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	s.handleGetLearning(w, r)
}

// learnedServices is what Toskar learned about the services a person uses.
type learnedServices struct {
	Services []muninn.ServiceWords `json:"services"`
}

func (s *Server) handleLearnedServices(w http.ResponseWriter, r *http.Request) {
	if s.learning == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Learning is not available.", nil)
		return
	}
	list, err := s.learning.LearnedServices(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, learnedServices{Services: list})
}

// handleForgetServices forgets what was learned about one service, or all.
func (s *Server) handleForgetServices(w http.ResponseWriter, r *http.Request) {
	if err := s.memory.ForgetServices(r.Context(), mux.Vars(r)["service"]); err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUndoMemoryChange(w http.ResponseWriter, r *http.Request) {
	err := s.memory.Undo(r.Context(), mux.Vars(r)["id"])
	if errors.Is(err, muninn.ErrNotUndoable) {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleAcceptMemoryChange makes a suggested change to a memory the
// person saved (#1589).
func (s *Server) handleAcceptMemoryChange(w http.ResponseWriter, r *http.Request) {
	c, err := s.memory.Accept(r.Context(), mux.Vars(r)["id"])
	if errors.Is(err, muninn.ErrNotSuggested) {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// handleDismissMemoryChange turns a suggested change down.
func (s *Server) handleDismissMemoryChange(w http.ResponseWriter, r *http.Request) {
	err := s.memory.Dismiss(r.Context(), mux.Vars(r)["id"])
	if errors.Is(err, muninn.ErrNotSuggested) {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRestoreMemory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Before time.Time `json:"before"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Before.IsZero() {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "before is required", nil)
		return
	}
	n, err := s.memory.RestoreTo(r.Context(), in.Before)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"undone": n})
}
