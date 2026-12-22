package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/connectors"
)

// cameraMotionRoutes turn a Reolink camera that can pan and tilt (#1476).
// They need the Admin role: they move a camera in someone's home, and show
// what it sees.
func (s *Server) cameraMotionRoutes(api *mux.Router) {
	admin := func(h http.HandlerFunc) http.HandlerFunc { return s.atLeast(auth.RoleAdmin, s.connectorHandler(h)) }
	api.HandleFunc("/cameras/motion", admin(s.handleCameraMotions)).Methods(http.MethodGet)
	api.HandleFunc("/cameras/picture", admin(s.handleCameraPicture)).Methods(http.MethodGet)
	api.HandleFunc("/cameras/move", admin(s.handleCameraMove)).Methods(http.MethodPost)
}

func (s *Server) handleCameraMotions(w http.ResponseWriter, r *http.Request) {
	list, err := s.connectors.CameraMotions(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusBadGateway, "DEVICES_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cameras": list})
}

// handleCameraPicture is what a Reolink camera sees now, so whoever turns
// it sees where it points. It isn't kept.
func (s *Server) handleCameraPicture(w http.ResponseWriter, r *http.Request) {
	device := r.URL.Query().Get("device")
	data, mime, err := s.connectors.CameraPicture(r.Context(), "reolink", device)
	if err != nil {
		writeConnectorErr(w, err)
		return
	}
	if s.deps.TookPicture != nil {
		s.deps.TookPicture(r.Context(), device)
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// CameraMoveInput is one thing for a camera to do: turn a step, go to a
// saved position, save or forget one, or follow who it sees.
type CameraMoveInput struct {
	Device string `json:"device"`
	// Step is left, right, up, down, closer or wider.
	Step     string `json:"step,omitempty"`
	Position *int   `json:"position,omitempty"`
	// Save names the position the camera has now, and Forget is the ID of
	// one to remove.
	Save   string `json:"save,omitempty"`
	Forget *int   `json:"forget,omitempty"`
	Follow *bool  `json:"follow,omitempty"`
}

func moveCamera(r *http.Request, m *connectors.Manager, in CameraMoveInput) error {
	asked := 0
	for _, set := range []bool{in.Step != "", in.Position != nil, in.Save != "", in.Forget != nil, in.Follow != nil} {
		if set {
			asked++
		}
	}
	if asked != 1 {
		return errors.New("send one of step, position, save, forget and follow")
	}
	ctx := r.Context()
	switch {
	case in.Step != "":
		return m.StepCamera(ctx, in.Device, in.Step)
	case in.Position != nil:
		return m.PointCamera(ctx, in.Device, *in.Position)
	case in.Save != "":
		return m.SavePosition(ctx, in.Device, in.Save)
	case in.Forget != nil:
		return m.RemovePosition(ctx, in.Device, *in.Forget)
	}
	return m.SetFollow(ctx, in.Device, *in.Follow)
}

func (s *Server) handleCameraMove(w http.ResponseWriter, r *http.Request) {
	var in CameraMoveInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "Send {\"device\": \"camera\", \"step\": \"left\"}.", nil)
		return
	}
	if err := moveCamera(r, s.connectors, in); err != nil {
		writeConnectorErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
