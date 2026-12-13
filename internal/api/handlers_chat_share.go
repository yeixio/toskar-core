package api

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ChatSharer shares chats as read-only pages on the home network (#1585).
type ChatSharer struct {
	Share  func(ctx context.Context, conversationID string) (contracts.ChatShare, error)
	Get    func(ctx context.Context, conversationID string) (contracts.ChatShare, error)
	Stop   func(ctx context.Context, conversationID string) error
	Shared func(ctx context.Context, token string, r *http.Request) (contracts.SharedChat, error)
}

func (s *Server) chatShareRoutes(api *mux.Router) {
	api.HandleFunc("/conversations/{id}/share", s.handleGetChatShare).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/share", s.handleShareChat).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}/share", s.handleStopSharingChat).Methods(http.MethodDelete)
	api.HandleFunc("/shared/{token}", s.handleSharedChat).Methods(http.MethodGet, http.MethodOptions)
}

func (s *Server) chatSharer(w http.ResponseWriter) (*ChatSharer, bool) {
	if s.deps.ChatShares == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Sharing chats is not available.", nil)
		return nil, false
	}
	return s.deps.ChatShares, true
}

// shareErr answers a share failure: a chat that isn't the caller's is not
// found, and sharing turned off for them is forbidden.
func shareErr(w http.ResponseWriter, err error) {
	switch code, _ := contracts.ErrorCode(err); code {
	case "NOT_FOUND":
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
	case "CAPABILITY_OFF":
		writeErrFrom(w, http.StatusForbidden, "CAPABILITY_OFF", err)
	default:
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
	}
}

func (s *Server) handleGetChatShare(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chatSharer(w)
	if !ok {
		return
	}
	share, err := c.Get(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		shareErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.withShareURL(share))
}

// withShareURL adds the link others on the network open.
func (s *Server) withShareURL(share contracts.ChatShare) contracts.ChatShare {
	if share.Token == "" || s.deps.PhoneAddress == nil {
		return share
	}
	addr, reachable := s.deps.PhoneAddress()
	if addr != "" {
		// Plain http: the port answers both, and Toskar's own certificate
		// would stop a browser that hasn't seen it (#213).
		share.URL = "http://" + addr + share.Path
	}
	share.Reachable = reachable && addr != ""
	return share
}

func (s *Server) handleShareChat(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chatSharer(w)
	if !ok {
		return
	}
	share, err := c.Share(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		shareErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.withShareURL(share))
}

func (s *Server) handleStopSharingChat(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chatSharer(w)
	if !ok {
		return
	}
	if err := c.Stop(r.Context(), mux.Vars(r)["id"]); err != nil {
		shareErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSharedChat is a shared chat's page, for anyone with the link on the
// home network: the link is its proof.
func (s *Server) handleSharedChat(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chatSharer(w)
	if !ok {
		return
	}
	chat, err := c.Shared(r.Context(), mux.Vars(r)["token"], r)
	if err != nil {
		shareErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeJSON(w, http.StatusOK, chat)
}
