package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
)

// Device is one of a connected service's devices, by a kind that doesn't
// depend on the service (#586): what automations and, later, speakers and
// microphones pick from.
type Device struct {
	Connector string `json:"connector"`
	// Device is how the service names it, such as camera.driveway.
	Device string `json:"device"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	State  string `json:"state"`
	// Description and InputSchema say what a tool source's event is and
	// what it asks for (#587).
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// Device kinds.
const (
	KindCamera  = "camera"
	KindSensor  = "sensor"
	KindSpeaker = "speaker"
	KindLight   = "light"
	KindSwitch  = "switch"
	KindLock    = "lock"
	KindCover   = "cover"
	KindClimate = "climate"
	KindOther   = "other"
	// KindEvent is something a tool source says happened (#587).
	KindEvent = "event"
)

// haKinds are Home Assistant's domains by kind.
var haKinds = map[string]string{
	"camera": KindCamera, "binary_sensor": KindSensor, "sensor": KindSensor, "media_player": KindSpeaker,
	"light": KindLight, "switch": KindSwitch, "lock": KindLock, "cover": KindCover, "climate": KindClimate,
}

// Devices are the connected services' devices, sorted by kind and name.
// A service that isn't connected has none.
func (m *Manager) Devices(ctx context.Context) ([]Device, error) {
	out, err := m.haDevices(ctx)
	if err != nil {
		return nil, err
	}
	if s, err := m.service("reolink"); err == nil {
		if cred, err := m.credential("reolink"); err == nil {
			cams, err := reolinkDeviceList(ctx, m.client, cred)
			if err != nil {
				return nil, sanitizeErr(err, secretsOnly(s, cred))
			}
			out = append(out, cams...)
		}
	}
	if s, err := m.service("frigate"); err == nil {
		if cred, err := m.credential("frigate"); err == nil {
			cams, err := frigateDeviceList(ctx, m.client, cred)
			// One that's off doesn't hide the other services' devices.
			if err != nil && len(out) == 0 {
				return nil, sanitizeErr(err, secretsOnly(s, cred))
			}
			out = append(out, cams...)
		}
	}
	for _, id := range []string{"sonarr", "radarr", "lidarr", "jellyfin", "plex", "seerr"} {
		s, err := m.service(id)
		if err != nil {
			continue
		}
		cred, err := m.credential(id)
		if err != nil {
			continue
		}
		switch s := s.(type) {
		case arrNews:
			out = append(out, s.devices()...)
		case Jellyfin:
			out = append(out, jellyfinDevices(ctx, m.client, cred)...)
		case Plex:
			out = append(out, plexDevices(ctx, m.client, cred)...)
		case Seerr:
			out = append(out, seerrDevices()...)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// CameraName is the name its owner gave the service's camera, device, such
// as Driveway 360, or "" when it doesn't say or can't be asked.
func (m *Manager) CameraName(ctx context.Context, service, device string) string {
	if service != "reolink" && service != "frigate" {
		return ""
	}
	cred, err := m.credential(service)
	if err != nil {
		return ""
	}
	list := reolinkDeviceList
	if service == "frigate" {
		list = frigateDeviceList
	}
	cams, err := list(ctx, m.client, cred)
	if err != nil {
		return ""
	}
	for _, cam := range cams {
		if cam.Kind == KindCamera && cam.Device == device && cam.Name != reolinkUnnamed {
			return cam.Name
		}
	}
	return ""
}

// haDevices are Home Assistant's devices, when it's connected.
func (m *Manager) haDevices(ctx context.Context) ([]Device, error) {
	out := []Device{}
	s, err := m.service("homeassistant")
	if err != nil {
		return out, nil
	}
	cred, err := m.credential("homeassistant")
	if err != nil {
		return out, nil
	}
	base, err := haBase(cred)
	if err != nil {
		return nil, err
	}
	var states []haState
	if err := call(ctx, m.client, http.MethodGet, base+"/api/states", haHeader(cred), nil, &states); err != nil {
		return nil, sanitizeErr(err, secretsOnly(s, cred))
	}
	for _, st := range states {
		domain, _, _ := strings.Cut(st.EntityID, ".")
		kind := haKinds[domain]
		if kind == "" {
			kind = KindOther
		}
		name, _ := st.Attributes["friendly_name"].(string)
		if name == "" {
			name = st.EntityID
		}
		out = append(out, Device{Connector: "homeassistant", Device: st.EntityID, Name: name, Kind: kind, State: st.State})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}
