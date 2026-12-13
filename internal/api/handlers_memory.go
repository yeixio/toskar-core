package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/muninn"
)

// BindMemory attaches the persistent memory routes.
func (s *Server) BindMemory(m *muninn.Store) { s.memory = m }

// Learning is the person's "Learn from conversations" switch (#1371).
type Learning interface {
	LearningOn(ctx context.Context) bool
	SetLearning(ctx context.Context, on bool) error
}

// BindLearning wires the switch.
func (s *Server) BindLearning(l Learning) { s.learning = l }

func (s *Server) memoryRoutes(api *mux.Router) {
	api.HandleFunc("/memory", s.memoryHandler(s.handleListMemory)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/memory", s.memoryHandler(s.handleAddMemory)).Methods(http.MethodPost)
	api.HandleFunc("/memory/learning", s.memoryHandler(s.handleGetLearning)).Methods(http.MethodGet)
	api.HandleFunc("/memory/learning", s.memoryHandler(s.handlePutLearning)).Methods(http.MethodPut)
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
	writeJSON(w, http.StatusOK, memoryList{Memories: items, Categories: muninn.Categories})
}

func (s *Server) handleAddMemory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content  string `json:"content"`
		Category string `json:"category"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid memory", nil)
		return
	}
	m, created, err := s.memory.Add(r.Context(), in.Content, in.Category, muninn.SourceManual, "")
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

func (s *Server) handlePatchMemory(w http.ResponseWriter, r *http.Request) {
	var p muninn.Patch
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid memory", nil)
		return
	}
	m, err := s.memory.Update(r.Context(), mux.Vars(r)["id"], p)
	if err != nil {
		writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleDeleteMemory(w http.ResponseWriter, r *http.Request) {
	if err := s.memory.Delete(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeMemoryErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// memoryList is what the assistant remembers, and the categories there are.
type memoryList struct {
	Memories   []muninn.Memory `json:"memories"`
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
