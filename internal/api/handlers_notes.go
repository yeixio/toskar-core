package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/notes"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// NoteService is the notes of the person asking. *app.App provides it.
type NoteService interface {
	List(ctx context.Context, query string) ([]contracts.Note, error)
	Get(ctx context.Context, id string) (contracts.Note, error)
	Create(ctx context.Context, title, text string) (contracts.Note, error)
	Update(ctx context.Context, id string, patch contracts.NotePatch) (contracts.Note, error)
	Delete(ctx context.Context, id string) error
	// Record gives a note its recording, an uploaded audio file, and starts
	// writing it out and summarizing it.
	Record(ctx context.Context, id, artifactID string) (contracts.Note, error)
	// DeleteRecording deletes the recording and keeps the rest.
	DeleteRecording(ctx context.Context, id string) (contracts.Note, error)
	// Summarize goes on with what's left to do, or summarizes again.
	Summarize(ctx context.Context, id string) (contracts.Note, error)
	// Chat starts a chat about a note.
	Chat(ctx context.Context, id string) (contracts.Conversation, error)
}

// BindNotes attaches the note routes.
func (s *Server) BindNotes(n NoteService) { s.notes = n }

func (s *Server) noteRoutes(api *mux.Router) {
	api.HandleFunc("/notes", s.notesReady(s.handleNotes)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/notes", s.notesReady(s.handleCreateNote)).Methods(http.MethodPost)
	api.HandleFunc("/notes/{id}", s.notesReady(s.handleNote)).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/notes/{id}", s.notesReady(s.handleUpdateNote)).Methods(http.MethodPatch)
	api.HandleFunc("/notes/{id}", s.notesReady(s.handleDeleteNote)).Methods(http.MethodDelete)
	api.HandleFunc("/notes/{id}/recording", s.notesReady(s.handleRecordNote)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/notes/{id}/recording", s.notesReady(s.handleDeleteNoteRecording)).Methods(http.MethodDelete)
	api.HandleFunc("/notes/{id}/summarize", s.notesReady(s.handleSummarizeNote)).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/notes/{id}/chat", s.notesReady(s.handleNoteChat)).Methods(http.MethodPost, http.MethodOptions)
}

func (s *Server) notesReady(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.notes == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Notes are not available.", nil)
			return
		}
		h(w, r)
	}
}

// writeNote answers a note, or why there's none.
func writeNote(w http.ResponseWriter, status int, n contracts.Note, err error) {
	if err != nil {
		writeNoteErr(w, err)
		return
	}
	writeJSON(w, status, n)
}

func writeNoteErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, notes.ErrNotFound), errors.Is(err, artifacts.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, notes.ErrBusy), errors.Is(err, notes.ErrRecorded), errors.Is(err, notes.ErrFull):
		status = http.StatusConflict
	case errors.Is(err, notes.ErrTooLong), errors.Is(err, notes.ErrEmpty), errors.Is(err, notes.ErrNotAudio):
		status = http.StatusBadRequest
	}
	writeErrFrom(w, status, "INTERNAL_ERROR", err)
}

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	list, err := s.notes.List(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeNoteErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleNote(w http.ResponseWriter, r *http.Request) {
	n, err := s.notes.Get(r.Context(), mux.Vars(r)["id"])
	writeNote(w, http.StatusOK, n, err)
}

func (s *Server) handleCreateNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	n, err := s.notes.Create(r.Context(), in.Title, in.Text)
	writeNote(w, http.StatusCreated, n, err)
}

func (s *Server) handleUpdateNote(w http.ResponseWriter, r *http.Request) {
	var in contracts.NotePatch
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	n, err := s.notes.Update(r.Context(), mux.Vars(r)["id"], in)
	writeNote(w, http.StatusOK, n, err)
}

func (s *Server) handleDeleteNote(w http.ResponseWriter, r *http.Request) {
	if err := s.notes.Delete(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeNoteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRecordNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// ArtifactID is the recording, added with POST /artifacts.
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ArtifactID == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "artifact_id is required", nil)
		return
	}
	n, err := s.notes.Record(r.Context(), mux.Vars(r)["id"], in.ArtifactID)
	writeNote(w, http.StatusAccepted, n, err)
}

func (s *Server) handleDeleteNoteRecording(w http.ResponseWriter, r *http.Request) {
	n, err := s.notes.DeleteRecording(r.Context(), mux.Vars(r)["id"])
	writeNote(w, http.StatusOK, n, err)
}

func (s *Server) handleSummarizeNote(w http.ResponseWriter, r *http.Request) {
	n, err := s.notes.Summarize(r.Context(), mux.Vars(r)["id"])
	writeNote(w, http.StatusAccepted, n, err)
}

func (s *Server) handleNoteChat(w http.ResponseWriter, r *http.Request) {
	c, err := s.notes.Chat(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeNoteErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}
