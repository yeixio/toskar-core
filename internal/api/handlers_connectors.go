package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
)

// BindConnectors attaches the connected services routes (spec §32).
func (s *Server) BindConnectors(m *connectors.Manager) { s.connectors = m }

func (s *Server) connectorRoutes(api *mux.Router) {
	api.HandleFunc("/connectors", s.connectorHandler(s.handleListConnectors)).Methods(http.MethodGet)
	api.HandleFunc("/connectors/{id}", s.connectorHandler(s.handleConnect)).Methods(http.MethodPut)
	api.HandleFunc("/connectors/{id}", s.connectorHandler(s.handleDisconnect)).Methods(http.MethodDelete)
	api.HandleFunc("/connectors/{id}/check", s.connectorHandler(s.handleCheckConnector)).Methods(http.MethodPost)
	api.HandleFunc("/connectors/{id}/helper", s.connectorHandler(s.handleInstallHelper)).Methods(http.MethodPost)
	api.HandleFunc("/connectors/reolink/cameras", s.connectorHandler(s.handleAddCamera)).Methods(http.MethodPost)
	api.HandleFunc("/connectors/reolink/cameras/{camera}", s.connectorHandler(s.handleAddCamera)).Methods(http.MethodPut)
	api.HandleFunc("/connectors/reolink/cameras/{camera}", s.connectorHandler(s.handleRemoveCamera)).Methods(http.MethodDelete)
	s.cameraMotionRoutes(api)
	api.HandleFunc("/devices", s.connectorHandler(s.handleDevices)).Methods(http.MethodGet)
}

// handleDevices lists the connected services' devices (#586), by a kind
// that doesn't depend on the service; ?kind=camera narrows to one kind.
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.connectors.Devices(r.Context())
	events := s.toolEvents()
	// A service that's off doesn't hide what the tool sources offer.
	if err != nil && len(events) == 0 {
		writeErrFrom(w, http.StatusBadGateway, "DEVICES_FAILED", err)
		return
	}
	list = append(list, events...)
	if kind := r.URL.Query().Get("kind"); kind != "" {
		out := []connectors.Device{}
		for _, d := range list {
			if d.Kind == kind {
				out = append(out, d)
			}
		}
		list = out
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
}

// toolEvents are the tool sources' events an automation can wait for, by
// name (#587).
func (s *Server) toolEvents() []connectors.Device {
	if s.mcp == nil {
		return nil
	}
	var out []connectors.Device
	for _, e := range s.mcp.EventTypes() {
		out = append(out, connectors.Device{Connector: automations.ConnectorPlugin, Device: e.Source + "/" + e.Name,
			Name: e.SourceName + ": " + e.Name, Kind: connectors.KindEvent, Description: e.Description, InputSchema: e.InputSchema})
	}
	slices.SortFunc(out, func(a, b connectors.Device) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func (s *Server) connectorHandler(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.connectors == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Connected services are not available.", nil)
			return
		}
		h(w, r)
	}
}

func writeConnectorErr(w http.ResponseWriter, err error) {
	if errors.Is(err, connectors.ErrUnknown) {
		writeErrFrom(w, http.StatusNotFound, "CONNECTOR_NOT_FOUND", err)
		return
	}
	writeErrFrom(w, http.StatusBadRequest, "CONNECTOR_FAILED", err)
}

// handleListConnectors lists every service and whether it is connected.
// Secret values are never returned; a stored token shows its last four
// characters only.
func (s *Server) handleListConnectors(w http.ResponseWriter, r *http.Request) {
	list, err := s.connectors.List(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "CONNECTORS_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleConnect checks and stores a service's values: {"values": {...}}.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "Send {\"values\": {...}}.", nil)
		return
	}
	st, err := s.connectors.Connect(r.Context(), mux.Vars(r)["id"], body.Values)
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleAddCamera connects a Reolink camera with an address of its own
// beside the connection's, or changes one (#1476): {"values": {...}}.
func (s *Server) handleAddCamera(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "Send {\"values\": {...}}.", nil)
		return
	}
	st, err := s.connectors.AddCamera(r.Context(), mux.Vars(r)["camera"], body.Values)
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRemoveCamera(w http.ResponseWriter, r *http.Request) {
	st, err := s.connectors.RemoveCamera(r.Context(), mux.Vars(r)["camera"])
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.connectors.Disconnect(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeConnectorErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCheckConnector(w http.ResponseWriter, r *http.Request) {
	st, err := s.connectors.Check(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleInstallHelper installs, updates, or repairs the program a service
// runs on this computer, such as a Reolink camera's reolink-cli (#1559).
func (s *Server) handleInstallHelper(w http.ResponseWriter, r *http.Request) {
	st, err := s.connectors.InstallHelper(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}
