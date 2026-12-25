package api

import "net/http"

// handleDashboard is what Toskar did over ?range=today, 7d, 30d, or 90d
// (#344): counts, never what was asked. It needs the Admin role, since the
// counts are everyone's.
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if s.deps.Dashboard == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "The dashboard is not available.", nil)
		return
	}
	days := r.URL.Query().Get("range")
	switch days {
	case "":
		days = "30d"
	case "today", "7d", "30d", "90d":
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_RANGE", "range is today, 7d, 30d, or 90d.", nil)
		return
	}
	out, err := s.deps.Dashboard(r.Context(), days)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "DASHBOARD_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
