package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/private"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// maxPrivateBody caps an item sent here; the store caps its parts.
const maxPrivateBody = 2 << 20

// BindPrivate attaches the private item routes (#453).
func (s *Server) BindPrivate(p *private.Store) { s.private = p }

// privateRoutes are a person's own encrypted items. Each request reaches
// only its person's, whatever their role.
func (s *Server) privateRoutes(api *mux.Router) {
	api.HandleFunc("/private", s.privateReady(s.handlePrivateStatus)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/private", s.privateReady(s.handlePrivateStartOver)).Methods(http.MethodDelete)
	api.HandleFunc("/private/passphrase", s.privateReady(s.handleSetPrivatePassphrase)).Methods(http.MethodPut, http.MethodOptions)
	api.HandleFunc("/private/passphrase", s.privateReady(s.handleRemovePrivatePassphrase)).Methods(http.MethodDelete)
	api.HandleFunc("/private/unlock", s.privateReady(s.handleUnlockPrivate)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/private/lock", s.privateReady(s.handleLockPrivate)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/private/items", s.privateReady(s.handlePrivateItems)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/private/items", s.privateReady(s.handleCreatePrivateItem)).Methods(http.MethodPost)
	api.HandleFunc("/private/items/delete", s.privateReady(s.handleDeletePrivateItems)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/private/items/{id}", s.privateReady(s.handlePrivateItem)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/private/items/{id}", s.privateReady(s.handleUpdatePrivateItem)).Methods(http.MethodPut)
	api.HandleFunc("/private/items/{id}", s.privateReady(s.handleDeletePrivateItem)).Methods(http.MethodDelete)
}

func (s *Server) privateReady(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.private == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Private items are not available.", nil)
			return
		}
		// Neither the browser nor anything between keeps a copy.
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

func writePrivateErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, private.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, private.ErrLocked):
		status = http.StatusLocked
	case errors.Is(err, private.ErrWrong), errors.Is(err, private.ErrNoOne):
		status = http.StatusForbidden
	case errors.Is(err, private.ErrTooMany):
		status = http.StatusTooManyRequests
	case errors.Is(err, private.ErrFull):
		status = http.StatusConflict
	case errors.Is(err, private.ErrItem), errors.Is(err, private.ErrTags), errors.Is(err, private.ErrTable), errors.Is(err, private.ErrPassphrase):
		status = http.StatusBadRequest
	}
	writeErrFrom(w, status, "INTERNAL_ERROR", err)
}

// readPrivate decodes a request's body, or answers why it can't.
func readPrivate(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPrivateBody)).Decode(into); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return false
	}
	return true
}

func (s *Server) writePrivateStatus(w http.ResponseWriter, r *http.Request, err error) {
	var out contracts.PrivateStatus
	if err == nil {
		out, err = s.private.Status(r.Context())
	}
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePrivateStatus(w http.ResponseWriter, r *http.Request) {
	s.writePrivateStatus(w, r, nil)
}

func (s *Server) handlePrivateStartOver(w http.ResponseWriter, r *http.Request) {
	s.writePrivateStatus(w, r, s.private.StartOver(r.Context()))
}

func (s *Server) handleSetPrivatePassphrase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Passphrase string `json:"passphrase"`
	}
	if !readPrivate(w, r, &in) {
		return
	}
	code, err := s.private.SetPassphrase(r.Context(), in.Passphrase)
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.PrivateRecovery{RecoveryCode: code})
}

func (s *Server) handleRemovePrivatePassphrase(w http.ResponseWriter, r *http.Request) {
	s.writePrivateStatus(w, r, s.private.RemovePassphrase(r.Context()))
}

func (s *Server) handleUnlockPrivate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Passphrase string `json:"passphrase"`
	}
	if !readPrivate(w, r, &in) {
		return
	}
	s.writePrivateStatus(w, r, s.private.Unlock(r.Context(), in.Passphrase))
}

func (s *Server) handleLockPrivate(w http.ResponseWriter, r *http.Request) {
	s.writePrivateStatus(w, r, s.private.Lock(r.Context()))
}

func (s *Server) handlePrivateItems(w http.ResponseWriter, r *http.Request) {
	items, err := s.private.List(r.Context(), "")
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePrivateItem(w http.ResponseWriter, r *http.Request) {
	item, err := s.private.Get(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleCreatePrivateItem(w http.ResponseWriter, r *http.Request) {
	var in contracts.PrivateItemInput
	if !readPrivate(w, r, &in) {
		return
	}
	item, err := s.private.Create(r.Context(), in)
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdatePrivateItem(w http.ResponseWriter, r *http.Request) {
	var in contracts.PrivateItemInput
	if !readPrivate(w, r, &in) {
		return
	}
	item, err := s.private.Update(r.Context(), mux.Vars(r)["id"], in)
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeletePrivateItem(w http.ResponseWriter, r *http.Request) {
	n, err := s.private.Delete(r.Context(), mux.Vars(r)["id"])
	if err == nil && n == 0 {
		err = private.ErrNotFound
	}
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeletePrivateItems(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !readPrivate(w, r, &in) {
		return
	}
	n, err := s.private.Delete(r.Context(), in.IDs...)
	if err != nil {
		writePrivateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.PrivateDeleted{Deleted: n})
}
