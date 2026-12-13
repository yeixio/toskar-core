package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/webtools"
)

// BindWebTools attaches the web API tools routes (#1139). They're Admin
// routes: an API added here is a tool for every chat.
func (s *Server) BindWebTools(w *webtools.Store) { s.webTools = w }

func (s *Server) webToolRoutes(api *mux.Router) {
	api.HandleFunc("/web-apis", s.webToolHandler(s.handleListWebAPIs)).Methods(http.MethodGet)
	api.HandleFunc("/web-apis", s.webToolHandler(s.handleAddWebAPI)).Methods(http.MethodPost)
	api.HandleFunc("/web-apis/preview", s.webToolHandler(s.handlePreviewWebAPI)).Methods(http.MethodPost)
	api.HandleFunc("/web-apis/oauth/callback", s.webToolHandler(s.handleWebAPISignInCallback)).Methods(http.MethodGet)
	api.HandleFunc("/web-apis/{id}/oauth/start", s.webToolHandler(s.handleStartWebAPISignIn)).Methods(http.MethodPost)
	api.HandleFunc("/web-apis/{id}", s.webToolHandler(s.handleUpdateWebAPI)).Methods(http.MethodPatch)
	api.HandleFunc("/web-apis/{id}", s.webToolHandler(s.handleDeleteWebAPI)).Methods(http.MethodDelete)
}

func (s *Server) webToolHandler(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.webTools == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Web API tools are not available.", nil)
			return
		}
		h(w, r)
	}
}

// webAPIList is the added web APIs.
type webAPIList struct {
	APIs []webtools.API `json:"apis"`
}

func (s *Server) handleListWebAPIs(w http.ResponseWriter, r *http.Request) {
	list, err := s.webTools.List(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, webAPIList{APIs: list})
}

func (s *Server) handleAddWebAPI(w http.ResponseWriter, r *http.Request) {
	var in webtools.Input
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid web API", nil)
		return
	}
	a, err := s.webTools.Add(r.Context(), in)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "WEB_TOOL_INVALID", err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

// handlePreviewWebAPI reads a description and shows what tools it would
// make, so the Admin can pick the operations before adding it.
func (s *Server) handlePreviewWebAPI(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OpenAPI string `json:"openapi"`
		// OpenAPIURL is where to read it instead (#1593).
		OpenAPIURL   string `json:"openapi_url"`
		LocalNetwork bool   `json:"local_network"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid description", nil)
		return
	}
	if in.OpenAPI == "" && in.OpenAPIURL != "" {
		text, err := s.webTools.Fetch(r.Context(), in.OpenAPIURL, in.LocalNetwork)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "WEB_TOOL_INVALID", err.Error(), map[string]any{"reason": err.Error()})
			return
		}
		in.OpenAPI = text
	}
	spec, err := webtools.ParseOpenAPI([]byte(in.OpenAPI))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "WEB_TOOL_INVALID", err.Error(), map[string]any{"reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, spec)
}

func (s *Server) handleUpdateWebAPI(w http.ResponseWriter, r *http.Request) {
	var in webtools.Patch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid change", nil)
		return
	}
	a, err := s.webTools.Update(r.Context(), mux.Vars(r)["id"], in)
	if errors.Is(err, webtools.ErrNotFound) {
		writeErrFrom(w, http.StatusNotFound, "WEB_TOOL_NOT_FOUND", err)
		return
	}
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "WEB_TOOL_INVALID", err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleDeleteWebAPI(w http.ResponseWriter, r *http.Request) {
	err := s.webTools.Delete(r.Context(), mux.Vars(r)["id"])
	if errors.Is(err, webtools.ErrNotFound) {
		writeErrFrom(w, http.StatusNotFound, "WEB_TOOL_NOT_FOUND", err)
		return
	}
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// webAPISignIn is where to send the browser to sign in to a web API.
type webAPISignIn struct {
	URL         string `json:"url"`
	RedirectURI string `json:"redirect_uri"`
}

// signInRedirect is the address the provider sends the browser back to:
// this Toskar as the browser reached it.
func signInRedirect(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/api/v1/web-apis/oauth/callback"
}

func (s *Server) handleStartWebAPISignIn(w http.ResponseWriter, r *http.Request) {
	redirect := signInRedirect(r)
	addr, err := s.webTools.StartSignIn(r.Context(), mux.Vars(r)["id"], redirect)
	if errors.Is(err, webtools.ErrNotFound) {
		writeErrFrom(w, http.StatusNotFound, "WEB_TOOL_NOT_FOUND", err)
		return
	}
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "WEB_TOOL_INVALID", err)
		return
	}
	writeJSON(w, http.StatusOK, webAPISignIn{URL: addr, RedirectURI: redirect})
}

// handleWebAPISignInCallback finishes a sign-in and sends the browser back
// to Tools, saying how it went.
func (s *Server) handleWebAPISignInCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back := url.Values{}
	if why := q.Get("error"); why != "" {
		if d := q.Get("error_description"); d != "" {
			why += ": " + d
		}
		back.Set("sign_in_error", why)
	} else if a, err := s.webTools.FinishSignIn(r.Context(), q.Get("state"), q.Get("code")); err != nil {
		back.Set("sign_in_error", err.Error())
	} else {
		back.Set("signed_in", a.ID)
	}
	http.Redirect(w, r, "/tools?"+back.Encode(), http.StatusSeeOther)
}
