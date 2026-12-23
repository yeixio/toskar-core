package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/yeixio/toskar-core/internal/auth"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func (s *Server) handleListAutomations(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListAutomations == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	items, err := s.deps.ListAutomations(r.Context())
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	if items == nil {
		items = []automations.Automation{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateAutomation(w http.ResponseWriter, r *http.Request) {
	// New setup waits for the Unlock once Pro's trial has ended (#336).
	if s.refuseLocked(w) {
		return
	}
	if s.deps.CreateAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	var in automations.CreateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid automation", nil)
		return
	}
	if (len(in.Cameras) > 0 || in.Say != nil || in.Alert != nil) && !camerasAllowed(w, r) {
		return
	}
	created, err := s.deps.CreateAutomation(r.Context(), in)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleCreateDraftedAutomation makes the automation an answer drafted, as
// it was drafted: the request names it and can't change it. A phone's key
// may do this and not POST /automations, so it schedules only what a chat
// showed the person (contract 1.185). Creating a draft again returns the
// automation it already made.
func (s *Server) handleCreateDraftedAutomation(w http.ResponseWriter, r *http.Request) {
	if s.refuseLocked(w) {
		return
	}
	if s.deps.CreateAutomation == nil || s.deps.ListMessages == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	chat, id := mux.Vars(r)["id"], mux.Vars(r)["draft_id"]
	// Only this person's own chats have messages to find it in.
	messages, err := s.deps.ListMessages(r.Context(), chat)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "MESSAGES_LIST_FAILED", err)
		return
	}
	draft := draftIn(messages, id)
	if draft == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "this chat has no such automation draft", nil)
		return
	}
	in := automations.CreateInput{
		Name:             draft.Name,
		Prompt:           draft.Prompt,
		ProfileID:        draft.ProfileID,
		ModelID:          "auto",
		ResponseLanguage: "account",
		ConversationID:   chat,
		DraftID:          draft.ID,
	}
	if in.ProfileID == "" {
		in.ProfileID = "general-assistant"
	}
	if err := errors.Join(json.Unmarshal(draft.Schedule, &in.Schedule), json.Unmarshal(draft.Notification, &in.Notification)); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid automation", nil)
		return
	}
	created, err := s.deps.CreateAutomation(r.Context(), in)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// draftIn is the automation draft with this id in a chat's answers, or nil.
func draftIn(messages []contracts.Message, id string) *contracts.AutomationDraft {
	for _, m := range messages {
		if m.Role == "assistant" && m.Meta != nil && m.Meta.Automation != nil && m.Meta.Automation.ID == id {
			return m.Meta.Automation
		}
	}
	return nil
}

func (s *Server) handleGetAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.GetAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	detail, err := s.deps.GetAutomation(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleListAutomationRuns pages an automation's runs, newest first: before
// is the last run of the page already shown (#204).
func (s *Server) handleListAutomationRuns(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListAutomationRuns == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := s.deps.ListAutomationRuns(r.Context(), mux.Vars(r)["id"], r.URL.Query().Get("before"), limit)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// ClearedRuns is what clearing an automation's history removed (#1335).
type ClearedRuns struct {
	Runs  int64 `json:"runs"`
	Files int   `json:"files"`
}

// handleClearAutomationRuns removes an automation's finished runs, and with
// files=true the camera pictures its runs took (#1335).
func (s *Server) handleClearAutomationRuns(w http.ResponseWriter, r *http.Request) {
	if s.deps.ClearAutomationRuns == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	files := r.URL.Query().Get("files") == "true"
	cleared, err := s.deps.ClearAutomationRuns(r.Context(), mux.Vars(r)["id"], files)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cleared)
}

// handleDeleteAutomationRun removes one finished run (#1335).
func (s *Server) handleDeleteAutomationRun(w http.ResponseWriter, r *http.Request) {
	if s.deps.DeleteAutomationRun == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	vars := mux.Vars(r)
	if err := s.deps.DeleteAutomationRun(r.Context(), vars["id"], vars["run_id"]); err != nil {
		writeAutomationErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleContinueAutomationRun opens a run's result in a chat to reply to:
// the chat it was posted to, or a new one (#204).
func (s *Server) handleContinueAutomationRun(w http.ResponseWriter, r *http.Request) {
	if s.deps.ContinueAutomationRun == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	vars := mux.Vars(r)
	conversationID, err := s.deps.ContinueAutomationRun(r.Context(), vars["id"], vars["run_id"])
	if err != nil {
		// A run with nothing to continue from.
		if code, _ := contracts.ErrorCode(err); code != "" {
			writeErrFrom(w, http.StatusConflict, code, err)
			return
		}
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, continuedRun{ConversationID: conversationID})
}

// maxHookBody is the largest webhook request body.
const maxHookBody = 64 << 10

// handleMakeHookLink makes a webhook trigger's new link and returns its
// token, the only time it's shown (#204).
func (s *Server) handleMakeHookLink(w http.ResponseWriter, r *http.Request) {
	if s.deps.MakeHookLink == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	token, err := s.deps.MakeHookLink(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		if code, _ := contracts.ErrorCode(err); code != "" {
			writeErrFrom(w, http.StatusConflict, code, err)
			return
		}
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hookLink{Token: token, Path: "/hooks/" + token})
}

// handleHook starts the automation a webhook link belongs to (#204). An
// unknown token is not found, whatever the reason, so a caller learns
// nothing from guessing.
func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	if s.deps.RunHook == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "not found", nil)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHookBody))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "HOOK_TOO_LARGE", "the request body is larger than 64 KB", nil)
		return
	}
	run, err := s.deps.RunHook(r.Context(), mux.Vars(r)["token"], body)
	if err != nil {
		code, _ := contracts.ErrorCode(err)
		switch {
		case code == "HOOK_TOO_SOON":
			w.Header().Set("Retry-After", "10")
			writeErrFrom(w, http.StatusTooManyRequests, code, err)
		case code != "":
			writeErrFrom(w, http.StatusConflict, code, err)
		case errors.Is(err, automations.ErrRunning):
			writeErrFrom(w, http.StatusConflict, "AUTOMATION_RUNNING", err)
		default:
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "not found", nil)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, hookRun{RunID: run.ID})
}

func (s *Server) handleUpdateAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.UpdateAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	var patch automations.Patch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid automation", nil)
		return
	}
	if ((patch.Cameras != nil && len(*patch.Cameras) > 0) || (patch.Say != nil && patch.Say.Connector != "") || patch.Alert != nil) && !camerasAllowed(w, r) {
		return
	}
	updated, err := s.deps.UpdateAutomation(r.Context(), mux.Vars(r)["id"], patch)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.DeleteAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	if err := s.deps.DeleteAutomation(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeAutomationErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleParseAutomation reads a request into an automation to review and
// save: its name, task, schedule, notification, and notes on what was
// assumed (#204). language is the language the request may be written in
// besides English, and the language of the name and notes; empty uses the
// App language.
func (s *Server) handleParseAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.ParseAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	var body struct {
		Text     string `json:"text"`
		TimeZone string `json:"time_zone"`
		Language string `json:"language"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	parsed, err := s.deps.ParseAutomation(r.Context(), body.Text, body.TimeZone, body.Language)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "AUTOMATION_INVALID", err)
		return
	}
	writeJSON(w, http.StatusOK, parsed)
}

func (s *Server) handlePreviewAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.PreviewAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	var in automations.CreateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid automation", nil)
		return
	}
	preview, err := s.deps.PreviewAutomation(r.Context(), in)
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleRunAutomation(w http.ResponseWriter, r *http.Request) {
	if s.deps.RunAutomation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	run, err := s.deps.RunAutomation(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	// The run has started and goes on without this request; its progress
	// and result arrive as automation events (#204).
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handlePauseAutomation(w http.ResponseWriter, r *http.Request) {
	s.handlePauseOrResume(w, r, s.deps.PauseAutomation)
}

func (s *Server) handleResumeAutomation(w http.ResponseWriter, r *http.Request) {
	s.handlePauseOrResume(w, r, s.deps.ResumeAutomation)
}

func (s *Server) handlePauseOrResume(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, id string) (automations.Automation, error)) {
	if fn == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	updated, err := fn(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeAutomationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func writeAutomationErr(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case errors.Is(err, automations.ErrRunning):
		writeErrFrom(w, http.StatusConflict, "AUTOMATION_RUNNING", err)
	case errors.Is(err, automations.ErrRunInProgress):
		writeErrFrom(w, http.StatusConflict, "AUTOMATION_RUN_IN_PROGRESS", err)
	case strings.Contains(msg, "not found"):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", msg, nil)
	case strings.Contains(msg, "already has a run"):
		writeErr(w, http.StatusConflict, "CONFLICT", msg, nil)
	default:
		writeErr(w, http.StatusBadRequest, "AUTOMATION_INVALID", msg, nil)
	}
}

// camerasAllowed reports an Admin or the Owner, who may have an automation
// look at cameras or speak through one (#667): a camera is a live view of
// the home, through a connection an Admin made. Anyone else gets
// ROLE_REQUIRED.
func camerasAllowed(w http.ResponseWriter, r *http.Request) bool {
	if auth.PrincipalFrom(r.Context()).Person.Role.AtLeast(auth.RoleAdmin) {
		return true
	}
	writeErr(w, http.StatusForbidden, "ROLE_REQUIRED", "looking at cameras needs the admin role", map[string]any{"role": string(auth.RoleAdmin)})
	return false
}

// hookLink is an automation's webhook: POST to path to run it.
type hookLink struct {
	Token string `json:"token"`
	Path  string `json:"path"`
}

// continuedRun is the chat that goes on from an automation's run.
type continuedRun struct {
	ConversationID string `json:"conversation_id"`
}

// hookRun is the run a webhook started.
type hookRun struct {
	RunID string `json:"run_id"`
}

// handleAnimalAlerts lists the cameras that can tell about animals, and
// what each is set to (#1508).
func (s *Server) handleAnimalAlerts(w http.ResponseWriter, r *http.Request) {
	if s.deps.AnimalAlerts == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	if !camerasAllowed(w, r) {
		return
	}
	out, err := s.deps.AnimalAlerts(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusBadGateway, "DEVICES_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetAnimalAlert turns a camera's animal alert on or off (#1508).
func (s *Server) handleSetAnimalAlert(w http.ResponseWriter, r *http.Request) {
	if s.deps.SetAnimalAlert == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Automations are not available.", nil)
		return
	}
	if !camerasAllowed(w, r) {
		return
	}
	var set contracts.AnimalAlertSet
	if err := json.NewDecoder(r.Body).Decode(&set); err != nil || set.Device == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	// New setup waits for the Unlock once Pro's trial has ended (#336).
	if set.Enabled && s.refuseLocked(w) {
		return
	}
	out, err := s.deps.SetAnimalAlert(r.Context(), set)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "AUTOMATION_INVALID", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
