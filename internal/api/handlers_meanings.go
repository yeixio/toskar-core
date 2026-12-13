package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/mimir"
)

// MeaningsService keeps what words mean in a data source: the meanings
// Toskar saves when someone explains a column or a code (toskar-core#1587).
type MeaningsService interface {
	Meanings(ctx context.Context, sourceID string) ([]mimir.Meaning, error)
	Remember(ctx context.Context, sourceID, term, meaning string) (mimir.Meaning, error)
	Forget(ctx context.Context, sourceID, id string) error
	MeaningVersions(ctx context.Context, sourceID, term string) ([]mimir.MeaningVersion, error)
}

type meaningInput struct {
	Term    string `json:"term"`
	Meaning string `json:"meaning"`
}

func (s *Server) meaningsRoutes(api *mux.Router) {
	api.HandleFunc("/knowledge/sources/{id}/meanings", s.handleListMeanings).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/knowledge/sources/{id}/meanings", s.handlePutMeaning).Methods(http.MethodPut)
	api.HandleFunc("/knowledge/sources/{id}/meanings/versions", s.handleMeaningVersions).Methods(http.MethodGet)
	api.HandleFunc("/knowledge/sources/{id}/meanings/{mid}", s.handleDeleteMeaning).Methods(http.MethodDelete, http.MethodOptions)
}

// meanings is the knowledge service's meanings, after checking the source.
func (s *Server) meanings(w http.ResponseWriter, r *http.Request) (MeaningsService, string, bool) {
	if !s.knowledgeReady(w) {
		return nil, "", false
	}
	m, ok := s.knowledge.(MeaningsService)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Saved meanings are not available.", nil)
		return nil, "", false
	}
	id := mux.Vars(r)["id"]
	if _, err := s.knowledge.Get(r.Context(), id); err != nil {
		writeKnowledgeErr(w, err)
		return nil, "", false
	}
	return m, id, true
}

func (s *Server) handleListMeanings(w http.ResponseWriter, r *http.Request) {
	m, id, ok := s.meanings(w, r)
	if !ok {
		return
	}
	items, err := m.Meanings(r.Context(), id)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	if items == nil {
		items = []mimir.Meaning{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePutMeaning(w http.ResponseWriter, r *http.Request) {
	m, id, ok := s.meanings(w, r)
	if !ok {
		return
	}
	var in meaningInput
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid meaning", nil)
		return
	}
	saved, err := m.Remember(r.Context(), id, in.Term, in.Meaning)
	if err != nil {
		writeKnowledgeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteMeaning(w http.ResponseWriter, r *http.Request) {
	m, id, ok := s.meanings(w, r)
	if !ok {
		return
	}
	if err := m.Forget(r.Context(), id, mux.Vars(r)["mid"]); err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleMeaningVersions lists what a word meant before, newest first
// (#1587). Saving one of them again brings it back.
func (s *Server) handleMeaningVersions(w http.ResponseWriter, r *http.Request) {
	m, id, ok := s.meanings(w, r)
	if !ok {
		return
	}
	term := r.URL.Query().Get("term")
	if term == "" {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "give the word", nil)
		return
	}
	items, err := m.MeaningVersions(r.Context(), id, term)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}
