package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// BindLists attaches the shared list routes (#1364).
func (s *Server) BindLists(l *lists.Store) { s.lists = l }

func (s *Server) listRoutes(api *mux.Router) {
	api.HandleFunc("/lists", s.listsReady(s.handleLists)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/lists", s.listsReady(s.handleCreateList)).Methods(http.MethodPost)
	api.HandleFunc("/lists/{id}", s.listsReady(s.handleDeleteList)).Methods(http.MethodDelete, http.MethodOptions)
	api.HandleFunc("/lists/{id}/items", s.listsReady(s.handleAddListItem)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/lists/{id}/items/{item}", s.listsReady(s.handleUpdateListItem)).Methods(http.MethodPatch, http.MethodOptions)
	api.HandleFunc("/lists/{id}/items/{item}", s.listsReady(s.handleRemoveListItem)).Methods(http.MethodDelete)
	api.HandleFunc("/lists/{id}/done", s.listsReady(s.handleRemoveDoneItems)).Methods(http.MethodDelete, http.MethodOptions)
}

func (s *Server) listsReady(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.lists == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Shared lists are not available.", nil)
			return
		}
		h(w, r)
	}
}

func writeListErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, lists.ErrNotFound), errors.Is(err, lists.ErrItemNotFound):
		status = http.StatusNotFound
	case errors.Is(err, lists.ErrNotYours):
		status = http.StatusForbidden
	case errors.Is(err, lists.ErrExists), errors.Is(err, lists.ErrBuiltin), errors.Is(err, lists.ErrFull):
		status = http.StatusConflict
	case errors.Is(err, lists.ErrText), errors.Is(err, lists.ErrName):
		status = http.StatusBadRequest
	}
	writeErrFrom(w, status, "INTERNAL_ERROR", err)
}

func (s *Server) handleLists(w http.ResponseWriter, r *http.Request) {
	all, err := s.lists.All(r.Context())
	if err != nil {
		writeListErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleCreateList(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	l, err := s.lists.Create(r.Context(), in.Name)
	if err != nil {
		writeListErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) handleDeleteList(w http.ResponseWriter, r *http.Request) {
	if err := s.lists.Delete(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeListErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAddListItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	it, added, err := s.lists.Add(r.Context(), mux.Vars(r)["id"], in.Text)
	if err != nil {
		writeListErr(w, err)
		return
	}
	status := http.StatusCreated
	if !added {
		status = http.StatusOK
	}
	writeJSON(w, status, it)
}

func (s *Server) handleUpdateListItem(w http.ResponseWriter, r *http.Request) {
	var in contracts.SharedListItemPatch
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	vars := mux.Vars(r)
	it, err := s.lists.Update(r.Context(), vars["id"], vars["item"], in)
	if err != nil {
		writeListErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) handleRemoveListItem(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	if err := s.lists.Remove(r.Context(), vars["id"], vars["item"]); err != nil {
		writeListErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRemoveDoneItems(w http.ResponseWriter, r *http.Request) {
	if err := s.lists.RemoveDone(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeListErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
