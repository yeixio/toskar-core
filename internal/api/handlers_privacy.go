package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/diskcrypt"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/netguard"
	"github.com/yeixio/toskar-core/internal/retention"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Privacy is what left this computer and how long run records are kept
// (spec §63).
type Privacy interface {
	EgressRecords(ctx context.Context, f egress.Filter) ([]egress.Record, error)
	PrivacyOverview(ctx context.Context) (PrivacyOverview, error)
	SetRunRetention(ctx context.Context, days int) error
	DeleteRunRecords(ctx context.Context) (retention.Counts, error)
	SetNothingLeaves(ctx context.Context, on bool, allowed []string) (NothingLeaves, error)
}

// NothingLeaves is the switch that keeps everything on this computer (#232,
// contract 1.189).
type NothingLeaves struct {
	On bool `json:"on"`
	// Allowed are the addresses still reached: names, IP addresses, and
	// ranges.
	Allowed []string `json:"allowed"`
	// By and At are who last changed it, and when.
	By string     `json:"by,omitempty"`
	At *time.Time `json:"at,omitempty"`
	// Fixed is set where Toskar is deployed, so it can't be changed here.
	Fixed bool `json:"fixed,omitempty"`
}

// ErrNothingLeavesFixed refuses a change to what the deployment set.
var ErrNothingLeavesFixed = contracts.NewError("NOTHING_LEAVES_FIXED", nil, errors.New("this is set where Toskar is deployed (TOSKAR_NOTHING_LEAVES), so it can't be changed here"))

// PrivacyOverview is the privacy summary for Settings.
type PrivacyOverview struct {
	// RetentionDays is how long run records are kept; 0 keeps them.
	RetentionDays int `json:"retention_days"`
	// Last30Days counts what left this computer in the last 30 days, by kind.
	Last30Days map[string]int `json:"last_30_days"`
	// DiskEncryption is whether the disk holding Toskar's data is
	// encrypted, and with what (#213).
	DiskEncryption *diskcrypt.Status `json:"disk_encryption,omitempty"`
	// NothingLeaves is whether anything may leave at all.
	NothingLeaves NothingLeaves `json:"nothing_leaves"`
}

// BindPrivacy attaches the privacy routes.
func (s *Server) BindPrivacy(p Privacy) { s.privacy = p }

func (s *Server) privacyRoutes(api *mux.Router) {
	api.HandleFunc("/egress", s.privacyHandler(s.handleListEgress)).Methods(http.MethodGet)
	api.HandleFunc("/privacy", s.privacyHandler(s.handleGetPrivacy)).Methods(http.MethodGet)
	api.HandleFunc("/privacy", s.privacyHandler(s.handlePutPrivacy)).Methods(http.MethodPut)
	api.HandleFunc("/privacy/nothing-leaves", s.privacyHandler(s.handlePutNothingLeaves)).Methods(http.MethodPut)
	api.HandleFunc("/privacy/delete-runs", s.privacyHandler(s.handleDeleteRuns)).Methods(http.MethodPost)
}

func (s *Server) privacyHandler(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.privacy == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Privacy records are not available.", nil)
			return
		}
		h(w, r)
	}
}

// handleListEgress lists what left this computer, newest first.
// ?conversation_id= narrows to one chat; ?limit= caps the list.
func (s *Server) handleListEgress(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.privacy.EgressRecords(r.Context(), egress.Filter{ConversationID: r.URL.Query().Get("conversation_id"), Limit: limit})
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "EGRESS_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetPrivacy(w http.ResponseWriter, r *http.Request) {
	o, err := s.privacy.PrivacyOverview(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "PRIVACY_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// handlePutPrivacy sets how long run records are kept: {"retention_days": n}.
func (s *Server) handlePutPrivacy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RetentionDays *int `json:"retention_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.RetentionDays == nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", `Send {"retention_days": n}.`, nil)
		return
	}
	if err := s.privacy.SetRunRetention(r.Context(), *in.RetentionDays); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INVALID_RETENTION", err)
		return
	}
	s.handleGetPrivacy(w, r)
}

// handlePutNothingLeaves turns the switch on or off, and sets the addresses
// still allowed: {"on": true, "allowed": ["nas.local"]}.
func (s *Server) handlePutNothingLeaves(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On      *bool    `json:"on"`
		Allowed []string `json:"allowed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || in.On == nil || len(in.Allowed) > 200 {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", `Send {"on": true or false, "allowed": [up to 200 addresses]}.`, nil)
		return
	}
	detail := "off"
	if *in.On {
		detail = strings.TrimSpace("on " + strings.Join(in.Allowed, " "))
	}
	noteDetail(r.Context(), detail)
	n, err := s.privacy.SetNothingLeaves(r.Context(), *in.On, in.Allowed)
	if errors.Is(err, ErrNothingLeavesFixed) {
		writeErrFrom(w, http.StatusConflict, "NOTHING_LEAVES_FIXED", err)
		return
	}
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INVALID_ADDRESS", err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// fromInternet reports a request from outside this computer's networks.
func fromInternet(remote string) bool {
	ap, err := netip.ParseAddrPort(remote)
	return err == nil && !netguard.Private(ap.Addr().WithZone(""))
}

// handleDeleteRuns deletes run records now and says how many.
func (s *Server) handleDeleteRuns(w http.ResponseWriter, r *http.Request) {
	c, err := s.privacy.DeleteRunRecords(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "DELETE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}
