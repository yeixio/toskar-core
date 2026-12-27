package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"github.com/yeixio/toskar-core/internal/portals"
	"github.com/yeixio/toskar-core/internal/projects"
	"github.com/yeixio/toskar-core/internal/swarm"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/diagnostics"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func (s *Server) handleRecommendModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.RecommendModels == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Recommendations not available.", nil)
		return
	}
	purpose := r.URL.Query().Get("purpose")
	rec, err := s.deps.RecommendModels(r.Context(), purpose)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "RECOMMEND_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleModelsFit(w http.ResponseWriter, r *http.Request) {
	if s.deps.ModelsFit == nil {
		writeJSON(w, http.StatusOK, []contracts.ModelsFitResponse{})
		return
	}
	items, err := s.deps.ModelsFit(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "FIT_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleBrowseModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.BrowseModels == nil {
		writeJSON(w, http.StatusOK, []contracts.BrowseModel{})
		return
	}
	q := r.URL.Query().Get("q")
	limit := 24
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	items, err := s.deps.BrowseModels(r.Context(), q, limit)
	if err != nil {
		writeErrFrom(w, http.StatusBadGateway, "BROWSE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleModelStore(w http.ResponseWriter, r *http.Request) {
	if s.deps.ModelStore == nil {
		writeJSON(w, http.StatusOK, contracts.ModelStore{Shelves: []contracts.StoreShelf{}})
		return
	}
	store, err := s.deps.ModelStore(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "MODELS_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, store)
}

func (s *Server) handleQualityResults(w http.ResponseWriter, r *http.Request) {
	if s.deps.QualityResults == nil {
		writeJSON(w, http.StatusOK, contracts.QualityResults{Results: []contracts.QualityResult{}})
		return
	}
	writeJSON(w, http.StatusOK, s.deps.QualityResults(r.Context()))
}

func (s *Server) handleListRunningModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListRunningModels == nil {
		writeJSON(w, http.StatusOK, []contracts.RunningModelView{})
		return
	}
	items, err := s.deps.ListRunningModels(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "RUNNING_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleInstallFromURL(w http.ResponseWriter, r *http.Request) {
	// New setup waits for the Unlock once Pro's trial has ended (#336).
	if s.refuseLocked(w) {
		return
	}
	if s.deps.InstallModelFromURL == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Install from URL not available.", nil)
		return
	}
	var req contracts.InstallFromURLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	wait := r.URL.Query().Get("wait") == "true"
	id, err := s.deps.InstallModelFromURL(r.Context(), req, wait)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INSTALL_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, modelInstall{Status: "started", ModelID: id})
}

// handlePreviewFromURL answers what installing from a link would download,
// without downloading it (#611): the size, the free space, and a copy of
// the same file another app already has.
func (s *Server) handlePreviewFromURL(w http.ResponseWriter, r *http.Request) {
	if s.deps.PreviewModelURL == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Previewing a download isn't available.", nil)
		return
	}
	var req contracts.InstallFromURLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	p, err := s.deps.PreviewModelURL(r.Context(), req.SourceURL)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INSTALL_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleInstallModel(w http.ResponseWriter, r *http.Request) {
	// New setup waits for the Unlock once Pro's trial has ended (#336).
	if s.refuseLocked(w) {
		return
	}
	id := mux.Vars(r)["id"]
	if s.deps.InstallModel == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Model install not available.", nil)
		return
	}
	wait := r.URL.Query().Get("wait") == "true"
	nodeID := r.URL.Query().Get("node_id")
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			NodeID string `json:"node_id"`
			Wait   *bool  `json:"wait"`
			// AcceptLicense is the person accepting the model's license
			// terms, which Toskar keeps a record of (#593).
			AcceptLicense bool `json:"accept_license"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			if body.NodeID != "" {
				nodeID = body.NodeID
			}
			if body.Wait != nil {
				wait = *body.Wait
			}
			if body.AcceptLicense && s.deps.AcceptModelLicense != nil {
				if err := s.deps.AcceptModelLicense(r.Context(), id); err != nil {
					writeErrFrom(w, http.StatusBadRequest, "INSTALL_FAILED", err)
					return
				}
			}
		}
	}
	if err := s.deps.InstallModel(r.Context(), id, wait, nodeID); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INSTALL_FAILED", err)
		return
	}
	status := "started"
	if wait {
		status = "installed"
	}
	writeJSON(w, http.StatusOK, modelInstall{Status: status, ModelID: id})
}

// handleLicenseAcceptances lists who accepted which model's license terms,
// and when (#593). It's for Admins.
func (s *Server) handleLicenseAcceptances(w http.ResponseWriter, r *http.Request) {
	if s.deps.ModelLicenseAcceptances == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "License records aren't available.", nil)
		return
	}
	list, err := s.deps.ModelLicenseAcceptances(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleStartModel(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.StartModel == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Model start not available.", nil)
		return
	}
	var body contracts.ModelStartRequest
	_ = json.NewDecoder(r.Body).Decode(&body)
	view, err := s.deps.StartModel(r.Context(), id, body.NodeID)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "START_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleWarmModel starts loading the model a chat would use and answers at
// once (#498): devices send it when someone starts asking, so the model
// loads while they type or speak.
func (s *Server) handleWarmModel(w http.ResponseWriter, r *http.Request) {
	if s.deps.WarmModel == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Model warm-up not available.", nil)
		return
	}
	var body contracts.ModelWarmRequest
	_ = json.NewDecoder(r.Body).Decode(&body)
	out, err := s.deps.WarmModel(r.Context(), body)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "WARM_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStopModel(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.StopModel == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Model stop not available.", nil)
		return
	}
	var body contracts.ModelStopRequest
	_ = json.NewDecoder(r.Body).Decode(&body)
	instanceID := body.InstanceID
	if instanceID == "" {
		instanceID = id
	}
	if err := s.deps.StopModel(r.Context(), instanceID, body.NodeID); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "STOP_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, okView{OK: true})
}

func (s *Server) handleDeleteModel(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.DeleteModel == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Model delete not available.", nil)
		return
	}
	nodeID := r.URL.Query().Get("node_id")
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			NodeID string `json:"node_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil && body.NodeID != "" {
			nodeID = body.NodeID
		}
	}
	if err := s.deps.DeleteModel(r.Context(), id, nodeID); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "DELETE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListRuntimes(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListRuntimes == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	items, err := s.deps.ListRuntimes(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "RUNTIMES_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleInstallRuntime(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.InstallRuntime == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Runtime install not available.", nil)
		return
	}
	if err := s.deps.InstallRuntime(r.Context(), id); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INSTALL_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, runtimeInstall{Status: "installed", RuntimeID: id})
}

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	if s.deps.CreateProfile == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Profiles not available.", nil)
		return
	}
	var p contracts.AIProfile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	out, err := s.deps.CreateProfile(r.Context(), p)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "PROFILE_CREATE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.GetProfile == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Profiles not available.", nil)
		return
	}
	p, err := s.deps.GetProfile(r.Context(), id)
	if err != nil {
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handlePatchProfile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.UpdateProfile == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Profiles not available.", nil)
		return
	}
	var p contracts.AIProfile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	p.ID = id
	out, err := s.deps.UpdateProfile(r.Context(), p)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "PROFILE_UPDATE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.DeleteProfile == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Profiles not available.", nil)
		return
	}
	if err := s.deps.DeleteProfile(r.Context(), id); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "DELETE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleResetProfile puts a built-in profile back to how Yggdrasil ships it
// (spec §24).
func (s *Server) handleResetProfile(w http.ResponseWriter, r *http.Request) {
	if s.deps.ResetProfile == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Profiles not available.", nil)
		return
	}
	p, err := s.deps.ResetProfile(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "RESET_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	if s.deps.Chat == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Chat not available.", nil)
		return
	}
	var body struct {
		ConversationID string `json:"conversation_id"`
		ProfileID      string `json:"profile_id"`
		ModelID        string `json:"model_id"`
		Message        string `json:"message"`
		Stream         bool   `json:"stream"`
		Execution      string `json:"execution"`
		// Attachments are artifact ids uploaded with POST /artifacts.
		Attachments []string `json:"attachments"`
		// Effort is auto, fast, balanced, or thorough (spec §15).
		Effort string `json:"effort"`
		// ResearchSources is where research effort looks: web, knowledge,
		// or both when left out (#1583, contract 1.156).
		ResearchSources   string   `json:"research_sources"`
		ResearchPlanFirst bool     `json:"research_plan_first"`
		ResearchPlan      []string `json:"research_plan"`
		// Thinking "off" asks a reasoning model to answer without thinking
		// first (#840), as reasoning_effort "none" does on the API; "on"
		// asks one that answers first by default to think (#593); empty
		// leaves it as the model does.
		Thinking string `json:"thinking"`
		// TimeZone is the person's IANA time zone, from their browser.
		TimeZone string `json:"time_zone"`
		// DeviceLocation is where the person's device is, when they turned
		// on Use this device's location (#1310, contract 1.126). It's used
		// for this message only, for a question that needs it, and isn't
		// stored.
		DeviceLocation *locale.Position `json:"device_location"`
		// ParentID answers from that point in the chat; RetryOf asks an
		// answer's question again; EditOf sends message in place of an
		// earlier one. Each is a new version of its point (#447).
		ParentID string `json:"parent_id"`
		RetryOf  string `json:"retry_of"`
		EditOf   string `json:"edit_of"`
		// Client is the app asking: phone, tablet, watch, car, tv, desktop,
		// or web. Its run is traced with it, to measure first answers (#498).
		Client string `json:"client"`
		// Live sends the answer as it's written, with stream, and a replace
		// event when what was shown changes (#1006, contract 1.77).
		Live bool `json:"live"`
		// ProjectID is the caller's project a new chat starts in (#1136).
		ProjectID string `json:"project_id"`
		// Swarm runs this turn as a swarm: split or race (#1135, contract
		// 1.88). Members and up; a task runs as one for now.
		Swarm string `json:"swarm"`
		// Temperature and the sampler and seed for the answer (#839,
		// contract 1.93); left out, the model's own.
		Temperature *float64 `json:"temperature"`
		// MakeRoom stops the models kept running on this computer when
		// this answer's model doesn't fit beside them (#966, contract
		// 1.98). Admins only, as only they choose what's kept running.
		MakeRoom bool `json:"make_room"`
		// WaitForModel keeps the turn to model_id: when it can't answer
		// now, the turn waits and tries it again instead of answering with
		// another model (contract 1.180). Auto has no model to wait for.
		WaitForModel bool `json:"wait_for_model"`
		// PrivateCards says the app shows the private items an answer
		// names (meta.private), so the answer doesn't send the person to
		// the computer for them (#453, contract 1.202).
		PrivateCards bool `json:"private_cards"`
		// ClientTools are the app's own functions for this turn, which it
		// runs when a tool_call event asks (#1593, contract 1.147). They
		// need stream.
		ClientTools []contracts.ClientTool `json:"client_tools"`
		pluginapi.Sampling
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	if n := btoi(body.ParentID != "") + btoi(body.RetryOf != "") + btoi(body.EditOf != ""); n > 1 {
		writeErr(w, http.StatusBadRequest, "INVALID_BRANCH", "send one of parent_id, retry_of, and edit_of", nil)
		return
	} else if n == 1 && body.ConversationID == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_BRANCH", "parent_id, retry_of, and edit_of need a conversation_id", nil)
		return
	}
	ctx := huginn.WithEffort(artifacts.WithAttachments(r.Context(), body.Attachments), huginn.ParseEffort(body.Effort))
	ctx = huginn.WithResearchSources(ctx, huginn.ParseResearchSources(body.ResearchSources))
	ctx = huginn.WithResearchPlan(ctx, huginn.ParseResearchPlan(body.ResearchPlanFirst, body.ResearchPlan))
	// A portal's guest chats with the portal's profile, tools, memory, and
	// language, whatever the request asks for (#205).
	if _, _, refused := s.portalOf(r); refused {
		writeErr(w, http.StatusForbidden, "PORTAL_MEMBERS", "this chat is for the people who sign in to this Toskar", nil)
		return
	}
	if p, ok, _ := s.portalOf(r); ok {
		if n := utf8.RuneCountInString(body.Message); n > p.MaxMessage {
			writeErr(w, http.StatusBadRequest, "PORTAL_TOO_LONG", fmt.Sprintf("a message here can be %d characters at most", p.MaxMessage), map[string]any{"max": p.MaxMessage})
			return
		}
		done, ok := s.portalLimits.enter(p.ID, p.Concurrency)
		if !ok {
			writeErr(w, http.StatusTooManyRequests, "PORTAL_BUSY", "this chat is busy; try again in a moment", nil)
			return
		}
		defer done()
		if !s.portalLimits.allow(auth.PersonID(r.Context()), p.HourlyLimit) {
			writeErr(w, http.StatusTooManyRequests, "PORTAL_RATE", "you've sent a lot of messages; try again later", map[string]any{"per_hour": p.HourlyLimit})
			return
		}
		body.ProfileID, body.ModelID, body.Execution = p.ProfileID, "", "automatic"
		ctx = huginn.WithEffort(artifacts.WithAttachments(r.Context(), nil), huginn.ParseEffort(body.Effort))
		opts := &turnopts.Options{Memory: p.Memory, Knowledge: true, FixedProfile: true, Language: p.Language, Portal: p.ID}
		switch p.Tools {
		case portals.ToolsNone:
			opts.Tools = []string{}
		case portals.ToolsReadOnly:
			opts.ReadOnlyTools = true
		}
		ctx = turnopts.With(ctx, opts)
	} else if auth.PrincipalFrom(r.Context()).Person.PortalID != "" {
		writeErr(w, http.StatusForbidden, "PORTAL_OFF", "This portal is turned off.", nil)
		return
	} else if pinned := auth.PrincipalFrom(r.Context()).KeyProfile; pinned != "" {
		// A key pinned to a profile chats with it alone (#345).
		var err error
		if body.ProfileID, err = (auth.APIKeyPermissions{Profile: pinned}).Pinned(body.ProfileID, body.ModelID); err != nil {
			writeErr(w, http.StatusForbidden, "PROFILE_PINNED", "this key answers only with profile "+pinned, map[string]any{"profile_id": pinned})
			return
		}
		body.ModelID = ""
		ctx = turnopts.With(ctx, &turnopts.Options{Memory: true, Knowledge: true, FixedProfile: true})
	}
	if body.Thinking != "" && body.Thinking != "on" && body.Thinking != "off" {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", `thinking is "on" or "off"`, map[string]any{"detail": `thinking is "on" or "off"`})
		return
	}
	if err := body.Check(); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), map[string]any{"detail": err.Error()})
		return
	}
	answer := pluginapi.GenerateOptions{Sampling: body.Sampling}
	if t := body.Temperature; t != nil {
		if *t < 0 || *t > 2 {
			writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "temperature must be between 0 and 2", map[string]any{"detail": "temperature must be between 0 and 2"})
			return
		}
		answer.Temperature = *t
		if *t == 0 {
			answer.Temperature = pluginapi.GreedyTemperature
		}
	}
	switch body.Thinking {
	case "off":
		answer.NoThinking = true
	case "on":
		answer.Thinking = true
	}
	if answer != (pluginapi.GenerateOptions{}) {
		ctx = pluginapi.WithAnswerOptions(ctx, answer)
	}
	if body.ProjectID != "" {
		if !s.checkProjectID(w, r, body.ProjectID) {
			return
		}
		ctx = projects.WithID(ctx, body.ProjectID)
	}
	if body.Swarm != "" {
		if !checkSwarmMode(w, body.Swarm) || refuseSwarm(w, r) {
			return
		}
		ctx = swarm.WithMode(ctx, body.Swarm)
	}
	if body.MakeRoom {
		if !auth.PrincipalFrom(r.Context()).Person.Role.AtLeast(auth.RoleAdmin) {
			writeErr(w, http.StatusForbidden, "ROLE_REQUIRED", "stopping a model kept running needs the admin role", map[string]any{"role": string(auth.RoleAdmin)})
			return
		}
		ctx = turnopts.WithMakeRoom(ctx)
	}
	if body.WaitForModel {
		ctx = turnopts.WithWaitForModel(ctx)
	}
	if body.PrivateCards {
		ctx = turnopts.WithPrivateCards(ctx)
	}
	if len(body.ClientTools) > 0 {
		if !s.checkClientTools(w, r, body.ClientTools, body.Stream) {
			return
		}
		turn := s.clientTools.Start(auth.PersonID(r.Context()), body.ClientTools)
		defer turn.End()
		ctx = clienttools.With(ctx, turn)
	}
	ctx = turnopts.WithBranch(ctx, turnopts.Branch{ParentID: body.ParentID, RetryOf: body.RetryOf, EditOf: body.EditOf})
	if body.Live && body.Stream {
		ctx = turnopts.WithLive(ctx)
	}
	ctx = runlog.WithOrigin(ctx, runlog.Origin{Client: body.Client, Remote: remoteRequest(r) || !auth.FromLocalNetwork(r)})
	// The folder a client on this computer is working in (#1017). From
	// anywhere else, a path would name a folder here it may never have seen.
	if name, err := url.PathUnescape(r.Header.Get(contracts.ProjectHeader)); err == nil && name != "" && remoteIsLoopback(r) && !remoteRequest(r) {
		if project := turnopts.Project(name); project != "" {
			ctx = turnopts.WithProject(ctx, project)
		}
	}
	r = r.WithContext(locale.WithPosition(locale.WithTimeZone(ctx, body.TimeZone), body.DeviceLocation))
	if err := s.deps.Chat(w, r, body.ConversationID, body.ProfileID, body.ModelID, body.Message, body.Stream, body.Execution); err != nil {
		status := http.StatusInternalServerError
		// Something turned off for the person, such as attaching files (#589).
		if code, _ := contracts.ErrorCode(err); code == "CAPABILITY_OFF" {
			status = http.StatusForbidden
		}
		writeErrFrom(w, status, "CHAT_FAILED", err)
	}
}

// handleStopChat stops a conversation's running turn: every model call, tool
// call, and paired computer working on it (spec §67). What was already
// written is kept.
func (s *Server) handleStopChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ConversationID == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "conversation_id required", nil)
		return
	}
	stopped := false
	if s.deps.StopChat != nil {
		stopped = s.deps.StopChat(r.Context(), body.ConversationID)
	}
	writeJSON(w, http.StatusOK, chatStopped{Stopped: stopped})
}

// chatStopped says whether a turn was running to stop.
type chatStopped struct {
	Stopped bool `json:"stopped"`
}

func (s *Server) handleConversationMessages(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.ListMessages == nil {
		writeJSON(w, http.StatusOK, []contracts.Message{})
		return
	}
	msgs, err := s.deps.ListMessages(r.Context(), id)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "MESSAGES_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

// handleChatTurn is what a chat's running turn has done so far, for an app
// that opens the chat in the middle of it (#1017).
func (s *Server) handleChatTurn(w http.ResponseWriter, r *http.Request) {
	if s.deps.ChatTurn == nil {
		writeJSON(w, http.StatusOK, contracts.ChatTurn{})
		return
	}
	turn, err := s.deps.ChatTurn(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
		return
	}
	writeJSON(w, http.StatusOK, turn)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListTasks == nil {
		writeJSON(w, http.StatusOK, []contracts.Task{})
		return
	}
	items, err := s.deps.ListTasks(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "TASKS_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	if s.deps.CreateTask == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Tasks not available.", nil)
		return
	}
	var body struct {
		ProfileID      string `json:"profile_id"`
		ConversationID string `json:"conversation_id"`
		Prompt         string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	if pinned := auth.PrincipalFrom(r.Context()).KeyProfile; pinned != "" {
		// A key pinned to a profile runs tasks with it alone (#345).
		var err error
		if body.ProfileID, err = (auth.APIKeyPermissions{Profile: pinned}).Pinned(body.ProfileID, ""); err != nil {
			writeErr(w, http.StatusForbidden, "PROFILE_PINNED", "this key answers only with profile "+pinned, map[string]any{"profile_id": pinned})
			return
		}
	}
	task, err := s.deps.CreateTask(r.Context(), body.ProfileID, body.ConversationID, body.Prompt)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "TASK_CREATE_FAILED", err)
		return
	}
	if s.deps.RunTask != nil {
		_ = s.deps.RunTask(r.Context(), task.ID)
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.GetTask == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Tasks not available.", nil)
		return
	}
	task, err := s.deps.GetTask(r.Context(), id)
	if err != nil {
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleToolDecide(w http.ResponseWriter, r *http.Request) {
	if s.deps.DecideTool == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Tool decisions not available.", nil)
		return
	}
	var body struct {
		RequestID    string `json:"request_id"`
		Allow        bool   `json:"allow"`
		AllowSession bool   `json:"allow_session"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	if err := s.deps.DecideTool(body.RequestID, body.Allow, body.AllowSession); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "DECIDE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, statusView{Status: "ok"})
}

func (s *Server) handlePairNode(w http.ResponseWriter, r *http.Request) {
	if s.deps.StartPairing == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Pairing not available.", nil)
		return
	}
	var body struct {
		NodeID string `json:"node_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	session, err := s.deps.StartPairing(body.NodeID)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "PAIR_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) handleClaimPairing(w http.ResponseWriter, r *http.Request) {
	if s.deps.ClaimPairing == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Pairing claim not available.", nil)
		return
	}
	var body struct {
		NodeID string `json:"node_id"`
		Code   string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	session, err := s.deps.ClaimPairing(r.Context(), body.NodeID, body.Code)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "CLAIM_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) handleReceivePairingOffer(w http.ResponseWriter, r *http.Request) {
	if s.deps.ReceivePairingOffer == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Pairing offer not available.", nil)
		return
	}
	var offer auth.PairingOffer
	if err := json.NewDecoder(r.Body).Decode(&offer); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	session, err := s.deps.ReceivePairingOffer(offer)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "OFFER_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) handleOutboundPairing(w http.ResponseWriter, r *http.Request) {
	if s.deps.LookupOutboundPairing == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Outbound pairing lookup not available.", nil)
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	offer, err := s.deps.LookupOutboundPairing(host, mux.Vars(r)["code"])
	if errors.Is(err, auth.ErrPairingThrottled) {
		writeErrFrom(w, http.StatusTooManyRequests, "PAIRING_RATE_LIMITED", err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "unknown or expired code", nil)
		return
	}
	writeJSON(w, http.StatusOK, offer)
}

func (s *Server) handleApprovePairing(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.ApprovePairing == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Pairing not available.", nil)
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	session, err := s.deps.ApprovePairing(r.Context(), id, body.Code)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "APPROVE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) handlePendingPairing(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListPairingOffers == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.deps.ListPairingOffers())
}

func (s *Server) handleRevokeNode(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.RevokeNode == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Revoke not available.", nil)
		return
	}
	if err := s.deps.RevokeNode(r.Context(), id); err != nil {
		status := http.StatusBadRequest
		if code, _ := contracts.ErrorCode(err); code == "NODE_NOT_FOUND" {
			status = http.StatusNotFound
		}
		writeErrFrom(w, status, "REVOKE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleUpdateNode sets whether a paired computer is woken when it's needed.
func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	if s.deps.UpdateNode == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Not available.", nil)
		return
	}
	var patch contracts.NodePatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), map[string]any{"detail": err.Error()})
		return
	}
	n, err := s.deps.UpdateNode(r.Context(), mux.Vars(r)["id"], patch)
	if err != nil {
		writeErrFrom(w, nodeErrStatus(err), "NODE_UPDATE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// handleWakeNode starts waking a paired computer; GET /nodes says when it's
// online.
func (s *Server) handleWakeNode(w http.ResponseWriter, r *http.Request) {
	if s.deps.WakeNode == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Not available.", nil)
		return
	}
	if err := s.deps.WakeNode(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeErrFrom(w, nodeErrStatus(err), "WAKE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func nodeErrStatus(err error) int {
	switch code, _ := contracts.ErrorCode(err); code {
	case "NODE_NOT_FOUND":
		return http.StatusNotFound
	case "ROLE_REQUIRED":
		return http.StatusForbidden
	case "WAKE_UNKNOWN":
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListAPIKeys == nil {
		writeJSON(w, http.StatusOK, []auth.APIKeyRecord{})
		return
	}
	items, err := s.deps.ListAPIKeys(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "API_KEYS_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	if s.deps.CreateAPIKey == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "API keys not available.", nil)
		return
	}
	var body struct {
		Name string `json:"name"`
		// Permissions, or a preset's name (ci), are the new key's from the
		// start, so it's never broader than meant (#455).
		Permissions *auth.APIKeyPermissions `json:"permissions"`
		Preset      string                  `json:"preset"`
	}
	// No body makes a key named default; a body that isn't JSON makes none (#1346).
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "The request body isn't valid JSON.", nil)
		return
	}
	perms := body.Permissions
	switch body.Preset {
	case "":
	case "ci":
		p := auth.CIAPIKeyPermissions()
		perms = &p
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "preset must be ci, or left out.", nil)
		return
	}
	if perms != nil {
		if s.deps.SetAPIKeyPermissions == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "API key permissions not available.", nil)
			return
		}
		if err := perms.Validate(); err != nil {
			writeErrFrom(w, http.StatusBadRequest, "PERMISSIONS_FAILED", err)
			return
		}
	}
	rec, secret, err := s.deps.CreateAPIKey(r.Context(), body.Name)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "CREATE_FAILED", err)
		return
	}
	if perms != nil {
		set, err := s.deps.SetAPIKeyPermissions(r.Context(), rec.ID, *perms)
		if err != nil {
			// Not a key broader than asked for.
			if s.deps.RevokeAPIKey != nil {
				_ = s.deps.RevokeAPIKey(r.Context(), rec.ID)
			}
			writeErrFrom(w, http.StatusBadRequest, "PERMISSIONS_FAILED", err)
			return
		}
		rec = set
	}
	writeJSON(w, http.StatusCreated, newAPIKey{Key: rec, Secret: secret})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.RevokeAPIKey == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "API keys not available.", nil)
		return
	}
	if err := s.deps.RevokeAPIKey(r.Context(), id); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "REVOKE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRotateAPIKey(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.RotateAPIKey == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "API keys not available.", nil)
		return
	}
	rec, secret, err := s.deps.RotateAPIKey(r.Context(), id)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "ROTATE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, newAPIKey{Key: rec, Secret: secret})
}

// handleSetAPIKeyPermissions changes what a key may ask of the assistant (§62).
func (s *Server) handleSetAPIKeyPermissions(w http.ResponseWriter, r *http.Request) {
	if s.deps.SetAPIKeyPermissions == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "API keys not available.", nil)
		return
	}
	var p auth.APIKeyPermissions
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "Send the permissions as JSON.", nil)
		return
	}
	rec, err := s.deps.SetAPIKeyPermissions(r.Context(), mux.Vars(r)["id"], p)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "PERMISSIONS_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if s.deps.ExportDiagnostics == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Diagnostics export is not available.", nil)
		return
	}
	include := r.URL.Query().Get("include_conversations") == "true"
	if r.Method == http.MethodPost {
		var body struct {
			IncludeConversations bool `json:"include_conversations"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		include = include || body.IncludeConversations
	}
	path, err := s.deps.ExportDiagnostics(r.Context(), include)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "DIAGNOSTICS_FAILED",
			"Could not create a diagnostics bundle.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, diagnosticsBundle{
		Path:    path,
		Message: "Diagnostics bundle created. Secrets and private keys were excluded.",
	})
}

// diagnosticsBundle is where a diagnostics bundle was saved on this
// computer.
type diagnosticsBundle struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// handleLiveFigures reports each computer's CPU, memory, and GPU figures
// now and over the last hour and day, for the Performance page (#317).
func (s *Server) handleLiveFigures(w http.ResponseWriter, r *http.Request) {
	if s.deps.LiveFigures == nil {
		writeJSON(w, http.StatusOK, []contracts.LiveFigures{})
		return
	}
	figures, err := s.deps.LiveFigures(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "LIVE_FIGURES_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, figures)
}

// handleGPUSetup reports what this computer still needs for Toskar to use
// its GPU, and how to fix each piece, for Diagnostics (#317).
func (s *Server) handleGPUSetup(w http.ResponseWriter, r *http.Request) {
	if s.deps.GPUSetup == nil {
		writeJSON(w, http.StatusOK, contracts.GPUSetup{Problems: []contracts.GPUProblem{}})
		return
	}
	setup, err := s.deps.GPUSetup(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "GPU_SETUP_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

// handleRuntimeHistory reports the daemon's memory and goroutines now and
// over the last day, for the Diagnostics page (#231).
func (s *Server) handleRuntimeHistory(w http.ResponseWriter, r *http.Request) {
	if s.deps.RuntimeHistory == nil {
		writeJSON(w, http.StatusOK, diagnostics.RuntimeHistory{Now: diagnostics.Sample()})
		return
	}
	writeJSON(w, http.StatusOK, s.deps.RuntimeHistory())
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// handleShowVersion shows a version of its point in a chat, with what
// followed it, and answers with the chat as shown (#447).
func (s *Server) handleShowVersion(w http.ResponseWriter, r *http.Request) {
	if s.deps.ShowVersion == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Versions aren't available.", nil)
		return
	}
	vars := mux.Vars(r)
	msgs, err := s.deps.ShowVersion(r.Context(), vars["id"], vars["mid"])
	if err != nil {
		writeErr(w, http.StatusNotFound, "MESSAGE_NOT_FOUND", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

// modelInstall is a model's download started, or already installed; its
// progress comes as events.
type modelInstall struct {
	Status  string `json:"status"`
	ModelID string `json:"model_id"`
}

// runtimeInstall is a runtime installed.
type runtimeInstall struct {
	Status    string `json:"status"`
	RuntimeID string `json:"runtime_id"`
}

// newAPIKey is a key just made or rotated, with its secret, shown this once.
type newAPIKey struct {
	Key    auth.APIKeyRecord `json:"key"`
	Secret string            `json:"secret"`
}

// statusView is the answer of a route that only says it's done.
type statusView struct {
	Status string `json:"status"`
}
