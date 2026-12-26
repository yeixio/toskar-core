package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ToolPages shows the pages that tools answer with (#587).
type ToolPages interface {
	ToolPage(ctx context.Context, conversationID, id string) (contracts.ToolPage, error)
	CallPageTool(ctx context.Context, conversationID, id, name string, args map[string]any) (json.RawMessage, error)
	ReadPageResource(ctx context.Context, conversationID, id, uri string) (json.RawMessage, error)
	PageFrame(token string) (html, policy string, ok bool)
}

// ErrPageNotFound is a page that isn't in the caller's chat.
var ErrPageNotFound = errors.New("that page isn't in this chat")

func (s *Server) registerPageRoutes(api *mux.Router) {
	api.HandleFunc("/conversations/{id}/pages/{page}", s.handleToolPage).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/pages/{page}/call", s.handlePageCall).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/pages/{page}/resource", s.handlePageResource).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/page-frames/{token}", s.handlePageFrame).Methods(http.MethodGet)
}

func writePageErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrPageNotFound) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error(), nil)
		return
	}
	if tools.ErrorKind(err) == tools.ErrKindDenied {
		writeErr(w, http.StatusForbidden, "TOOL_DENIED", "This tool isn't allowed.", nil)
		return
	}
	writeMCPErr(w, err)
}

func (s *Server) showsPages(w http.ResponseWriter) bool {
	if s.deps.ToolPages == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", ErrPageNotFound.Error(), nil)
	}
	return s.deps.ToolPages != nil
}

func (s *Server) handleToolPage(w http.ResponseWriter, r *http.Request) {
	if !s.showsPages(w) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	v := mux.Vars(r)
	p, err := s.deps.ToolPages.ToolPage(r.Context(), v["id"], v["page"])
	if err != nil {
		writePageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handlePageCall runs a tool for a page. It answers once a person has
// allowed it, when it needs that.
func (s *Server) handlePageCall(w http.ResponseWriter, r *http.Request) {
	if !s.showsPages(w) {
		return
	}
	var in struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	v := mux.Vars(r)
	raw, err := s.deps.ToolPages.CallPageTool(r.Context(), v["id"], v["page"], in.Name, in.Arguments)
	if err != nil {
		writePageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

func (s *Server) handlePageResource(w http.ResponseWriter, r *http.Request) {
	if !s.showsPages(w) {
		return
	}
	var in struct {
		URI string `json:"uri"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	v := mux.Vars(r)
	raw, err := s.deps.ToolPages.ReadPageResource(r.Context(), v["id"], v["page"], in.URI)
	if err != nil {
		writePageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

// handlePageFrame is what a page's frame loads. The policy gives it an
// origin of its own, so it has none of Toskar's sign-in or storage.
func (s *Server) handlePageFrame(w http.ResponseWriter, r *http.Request) {
	if s.deps.ToolPages == nil {
		http.NotFound(w, r)
		return
	}
	html, policy, ok := s.deps.ToolPages.PageFrame(mux.Vars(r)["token"])
	if !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", policy)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), display-capture=(), usb=(), serial=(), hid=(), bluetooth=()")
	h.Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, html)
}
