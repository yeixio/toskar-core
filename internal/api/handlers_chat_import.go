package api

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// maxChatExport is the largest export accepted: ChatGPT's zip holds every
// picture too.
const maxChatExport = 4 << 30

// Bring your history (#1359): an export from ChatGPT, Claude, or Open WebUI,
// read on this computer. Each person imports into their own chats.
func (s *Server) chatImportRoutes(api *mux.Router) {
	api.HandleFunc("/imports/chats", s.handleChatImports).Methods(http.MethodGet)
	api.HandleFunc("/imports/chats", s.handleImportChats).Methods(http.MethodPost)
	api.HandleFunc("/imports/chats", s.handleRemoveImportedChats).Methods(http.MethodDelete)
	api.HandleFunc("/imports/chats/suggestions", s.handleImportSuggestions).Methods(http.MethodGet)
	api.HandleFunc("/imports/chats/suggestions", s.handleStartImportSuggestions).Methods(http.MethodPost)
}

func (s *Server) handleChatImports(w http.ResponseWriter, r *http.Request) {
	if s.deps.ChatImports == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Importing chats isn't available.", nil)
		return
	}
	got, err := s.deps.ChatImports(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// handleImportChats takes the export file as the body. With preview=true it
// says what's in it and saves nothing; otherwise it saves the chats named
// in chats (indices from the preview, comma-separated; all when empty) in
// project_id; with projects=true the export's projects become the
// caller's (#1578).
func (s *Server) handleImportChats(w http.ResponseWriter, r *http.Request) {
	if s.deps.ImportChats == nil || s.deps.PreviewChatImport == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Importing chats isn't available.", nil)
		return
	}
	q := r.URL.Query()
	var indices []int
	for _, part := range strings.Split(q.Get("chats"), ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "chats is a comma-separated list of numbers from the preview.", nil)
			return
		}
		indices = append(indices, n)
	}
	f, err := os.CreateTemp("", "toskar-chat-import-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}
	defer func() {
		f.Close()
		os.Remove(f.Name())
	}()
	size, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxChatExport))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "TOO_LARGE", "The export couldn't be read: "+err.Error(), map[string]any{"detail": err.Error()})
		return
	}
	if q.Get("preview") == "true" {
		got, err := s.deps.PreviewChatImport(r.Context(), f, size)
		if err != nil {
			writeImportErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, got)
		return
	}
	got, err := s.deps.ImportChats(r.Context(), f, size, indices, q.Get("project_id"), q.Get("projects") == "true")
	if err != nil {
		writeImportErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func writeImportErr(w http.ResponseWriter, err error) {
	if code, _ := contracts.ErrorCode(err); code != "" {
		writeErrFrom(w, http.StatusBadRequest, code, err)
		return
	}
	writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
}

// handleRemoveImportedChats deletes the caller's imported chats: those from
// source (chatgpt, claude, openwebui), or all of them.
func (s *Server) handleRemoveImportedChats(w http.ResponseWriter, r *http.Request) {
	if s.deps.RemoveImportedChats == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Importing chats isn't available.", nil)
		return
	}
	got, err := s.deps.RemoveImportedChats(r.Context(), r.URL.Query().Get("source"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// handleImportSuggestions is the person's latest look through imported
// chats for things to remember (#1578).
func (s *Server) handleImportSuggestions(w http.ResponseWriter, r *http.Request) {
	if s.deps.ImportSuggestions == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Suggesting memories isn't available.", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.deps.ImportSuggestions(r.Context()))
}

// handleStartImportSuggestions starts one, unless one is running.
func (s *Server) handleStartImportSuggestions(w http.ResponseWriter, r *http.Request) {
	if s.deps.StartImportSuggestions == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Suggesting memories isn't available.", nil)
		return
	}
	got, err := s.deps.StartImportSuggestions(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	writeJSON(w, http.StatusAccepted, got)
}
