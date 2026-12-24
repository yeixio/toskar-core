package connectors

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/websocket"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Frigate is a Frigate NVR on this network (#1309): its cameras' pictures
// now, and what it detects in them, such as a person in the driveway, with
// no Home Assistant or MQTT broker in between.
type Frigate struct{}

func (Frigate) ID() string   { return "frigate" }
func (Frigate) Name() string { return "Frigate" }
func (Frigate) Description() string {
	return "Your Frigate cameras: their pictures, and automations that start when Frigate sees a person, a car, or an animal."
}
func (Frigate) Scopes() string {
	return "Toskar talks to Frigate itself, on your network, and only reads. In Frigate, add a user for Toskar under Settings › Users; the viewer role is enough."
}

func (Frigate) Fields() []Field {
	return []Field{
		{Key: "url", Label: "Frigate address", Placeholder: "192.168.1.20:8971",
			Help: "The address you open Frigate at. Without a port, Toskar tries Frigate's own, 8971 and 5000. Toskar remembers the certificate Frigate made itself the first time it connects."},
		{Key: "username", Label: "User name", Optional: true, Help: "Leave empty when Frigate doesn't ask you to sign in, as on port 5000."},
		{Key: "password", Label: "Password", Secret: true, Optional: true},
	}
}

func (Frigate) Tools() []Tool { return nil }

// FrigateMotion is the detection every Frigate camera has, whatever moved.
const FrigateMotion = "motion"

// Errors connecting Frigate, said at the field to change.
var (
	errFrigateNotThere = contracts.NewError("FRIGATE_UNREACHABLE", map[string]any{"field": "url"},
		errors.New("couldn't reach Frigate at that address. Check the address, such as 192.168.1.20:8971, and that Frigate is running"))
	errFrigateLogin = contracts.NewError("FRIGATE_SIGN_IN", map[string]any{"field": "password"},
		errors.New("Frigate refused the sign-in. Check the user name and password"))
)

// frigateAddresses are where Frigate may be, for the address typed: as it
// is with a scheme, over HTTPS then HTTP with a port, and on Frigate's own
// ports first without one: 8971 signs people in, 5000 doesn't.
func frigateAddresses(raw string) ([]string, error) {
	if addr, ok := bareAddress(raw); ok {
		if _, _, err := net.SplitHostPort(addr); err == nil {
			return []string{"https://" + addr, "http://" + addr}, nil
		}
		return []string{"https://" + addr + ":8971", "http://" + addr + ":8971", "http://" + addr + ":5000", "https://" + addr, "http://" + addr}, nil
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errFrigateNotThere
	}
	return []string{u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")}, nil
}

func (Frigate) Check(ctx context.Context, c *http.Client, cred Credential) (string, error) {
	typed, pin := cred["url"], cred["fingerprint"]
	addrs, err := frigateAddresses(typed)
	if err != nil {
		return "", err
	}
	for _, base := range addrs {
		cred["url"], cred["fingerprint"] = base, pin
		if pin == "" {
			if cred["fingerprint"], err = frigateCertificate(ctx, c, base); err != nil {
				continue
			}
		}
		frigateForget(cred)
		_, err := frigateCameras(ctx, c, cred)
		if err == nil {
			// Its version is a line such as 0.16.0-c2f8de9.
			resp, version, err := frigateGet(ctx, c, cred, "/api/version", 1<<10)
			if err != nil || resp.StatusCode != http.StatusOK {
				return "Frigate", nil
			}
			v, _, _ := strings.Cut(strings.TrimSpace(string(version)), "-")
			return strings.TrimSpace("Frigate " + clip(v, 40)), nil
		}
		// Frigate answered, so another address wouldn't do better.
		if !errors.Is(err, errFrigateNotThere) {
			cred["url"] = typed
			return "", err
		}
	}
	cred["url"] = typed
	return "", errFrigateNotThere
}

// frigateCertificate is the fingerprint of the certificate Frigate made
// itself, to hold it to from now on, or "" over HTTP or for one an
// authority signed, such as a reverse proxy's, which may be renewed.
func frigateCertificate(ctx context.Context, c *http.Client, base string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err == nil {
		resp.Body.Close()
		return "", nil
	}
	var untrusted *tls.CertificateVerificationError
	if !errors.As(err, &untrusted) || len(untrusted.UnverifiedCertificates) == 0 {
		return "", err
	}
	return fingerprint(untrusted.UnverifiedCertificates[0].Raw), nil
}

// frigateSession is a connection's client and sign-in, kept while they last.
type frigateSession struct {
	client *http.Client
	token  string
}

var (
	frigateMu       sync.Mutex
	frigateSessions = map[string]frigateSession{}
)

func frigateKey(cred Credential) string {
	return cred["url"] + "\x00" + cred["username"] + "\x00" + cred["fingerprint"]
}

func frigateForget(cred Credential) {
	frigateMu.Lock()
	delete(frigateSessions, frigateKey(cred))
	frigateMu.Unlock()
}

// frigateSignIn is the client for Frigate and its sign-in: the one kept,
// or a new one. A Frigate that asks for none has an empty token.
func frigateSignIn(ctx context.Context, c *http.Client, cred Credential) (frigateSession, error) {
	key := frigateKey(cred)
	frigateMu.Lock()
	s, ok := frigateSessions[key]
	frigateMu.Unlock()
	if ok {
		return s, nil
	}
	s.client = c
	if cred["fingerprint"] != "" {
		s.client = pinnedHTTP(c, cred["fingerprint"], "Frigate")
	}
	if cred["username"] != "" {
		body, _ := json.Marshal(map[string]string{"user": cred["username"], "password": cred["password"]})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cred["url"]+"/api/login", bytes.NewReader(body))
		if err != nil {
			return s, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Toskar")
		resp, err := s.client.Do(req)
		if err != nil {
			return s, frigateGone(err)
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			// The sign-in is a JWT in a cookie, whose name can be changed.
			for _, cookie := range resp.Cookies() {
				if strings.Count(cookie.Value, ".") == 2 {
					s.token = cookie.Value
				}
			}
		case http.StatusNotFound: // sign-in is turned off
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
			return s, errFrigateLogin
		case http.StatusTooManyRequests:
			return s, errors.New("Frigate had too many sign-ins; try again in a minute")
		default:
			return s, fmt.Errorf("Frigate answered %d to the sign-in", resp.StatusCode)
		}
	}
	frigateMu.Lock()
	frigateSessions[key] = s
	frigateMu.Unlock()
	return s, nil
}

// frigateGone is a Frigate that didn't answer. A certificate that isn't
// the one it had says so itself.
func frigateGone(err error) error {
	if errors.Is(err, errCertificateChanged) {
		return unwrapURLError(err)
	}
	return errFrigateNotThere
}

// frigateGet reads from Frigate's API, signing in again once when the
// sign-in ran out. most is the largest answer it reads.
func frigateGet(ctx context.Context, c *http.Client, cred Credential, path string, most int64) (*http.Response, []byte, error) {
	for attempt := 0; ; attempt++ {
		s, err := frigateSignIn(ctx, c, cred)
		if err != nil {
			return nil, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cred["url"]+path, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("User-Agent", "Toskar")
		if s.token != "" {
			req.Header.Set("Authorization", "Bearer "+s.token)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, nil, frigateGone(err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
		resp.Body.Close()
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized {
			frigateForget(cred)
			if attempt == 0 && s.token != "" {
				continue
			}
			return nil, nil, errFrigateLogin
		}
		if int64(len(data)) > most {
			return nil, nil, fmt.Errorf("an answer from Frigate was over %d MB", most>>20)
		}
		return resp, data, nil
	}
}

// frigateCam is a camera in Frigate's config.
type frigateCam struct {
	Enabled      *bool  `json:"enabled"`
	FriendlyName string `json:"friendly_name"`
	Objects      struct {
		Track []string `json:"track"`
	} `json:"objects"`
	Zones map[string]struct {
		FriendlyName string   `json:"friendly_name"`
		Objects      []string `json:"objects"`
	} `json:"zones"`
}

// frigateCameras are the cameras Frigate has on, by name.
func frigateCameras(ctx context.Context, c *http.Client, cred Credential) (map[string]frigateCam, error) {
	resp, data, err := frigateGet(ctx, c, cred, "/api/config", maxFrigateConfig)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Cameras map[string]frigateCam `json:"cameras"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &cfg) != nil || cfg.Cameras == nil {
		return nil, errFrigateNotThere // something else is at that address
	}
	for name, cam := range cfg.Cameras {
		if cam.Enabled != nil && !*cam.Enabled {
			delete(cfg.Cameras, name)
		}
	}
	return cfg.Cameras, nil
}

// maxFrigateConfig is the largest config read: every camera's, spelled out.
const maxFrigateConfig = 16 << 20

// frigateName is a camera's, zone's, or object's name as a person reads it:
// its own, or front_door as Front door.
func frigateName(friendly, name string) string {
	if friendly = strings.TrimSpace(friendly); friendly != "" {
		return friendly
	}
	name = strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// frigateDeviceList is Frigate's devices for automations to pick from: each
// camera, such as driveway, and what it looks for there, such as
// driveway/person, as Frigate names them itself. A zone has its own, such
// as front_steps/person, once however many cameras see it.
func frigateDeviceList(ctx context.Context, c *http.Client, cred Credential) ([]Device, error) {
	cams, err := frigateCameras(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	out := []Device{}
	seen := map[string]bool{}
	sensor := func(place, name, label string) {
		id := place + "/" + label
		if label == "" || strings.Contains(label, "/") || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, Device{Connector: "frigate", Device: id, Name: name + " " + strings.ReplaceAll(label, "_", " "), Kind: KindSensor, State: "off"})
	}
	for id, cam := range cams {
		name := frigateName(cam.FriendlyName, id)
		out = append(out, Device{Connector: "frigate", Device: id, Name: name, Kind: KindCamera, State: "on"})
		for _, label := range cam.Objects.Track {
			sensor(id, name, label)
		}
		sensor(id, name, FrigateMotion)
		for zone, z := range cam.Zones {
			labels := z.Objects
			if len(labels) == 0 {
				labels = cam.Objects.Track
			}
			for _, label := range labels {
				sensor(zone, frigateName(z.FriendlyName, zone), label)
			}
		}
	}
	return out, nil
}

// frigatePicture is what a camera sees now, as a JPEG.
func frigatePicture(ctx context.Context, c *http.Client, cred Credential, camera string) ([]byte, string, error) {
	resp, data, err := frigateGet(ctx, c, cred, "/api/"+url.PathEscape(camera)+"/latest.jpg", maxCameraPicture)
	if err != nil {
		return nil, "", err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, "", fmt.Errorf("no camera %s in Frigate", camera)
	case resp.StatusCode == http.StatusForbidden:
		return nil, "", fmt.Errorf("the Frigate user can't see the camera %s", camera)
	case resp.StatusCode != http.StatusOK:
		return nil, "", fmt.Errorf("the camera %s: Frigate answered %d", camera, resp.StatusCode)
	case resp.Header.Get("X-Frigate-Offline") == "true":
		// It sends an older picture instead, which isn't what's there now.
		return nil, "", fmt.Errorf("the camera %s is offline in Frigate", camera)
	case !bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		return nil, "", fmt.Errorf("the camera %s: Frigate didn't send a picture", camera)
	}
	return data, "image/jpeg", nil
}

// frigatePing is how often a watch asks Frigate for its cameras' state, so
// a quiet connection is known to be alive; frigateQuiet is how long it
// waits for anything before giving up; and frigateSettle, how long for the
// first state before what it hears counts as new.
var (
	frigatePing   = 30 * time.Second
	frigateQuiet  = 90 * time.Second
	frigateSettle = 5 * time.Second
)

// frigateActivity is a camera's state as a watch starts.
type frigateActivity struct {
	Motion  any `json:"motion"` // true, or a count when it's off
	Objects []struct {
		Label string   `json:"label"`
		Zones []string `json:"current_zones"`
	} `json:"objects"`
}

// frigateWatch tells onChange of what Frigate sees in the devices named, as
// it happens, over the WebSocket its own pages use: how many of each object
// a camera or zone has now, on driveway/person and the like, which works
// with recordings and snapshots off and without an MQTT broker. A device is
// on while there is one. Each more of them counts as it turning on again,
// so a van arriving starts an automation with a car already parked there.
func frigateWatch(ctx context.Context, c *http.Client, cred Credential, devices []string, onChange func(DeviceChange)) error {
	// A request first, since a sign-in that ran out is renewed there.
	if _, err := frigateCameras(ctx, c, cred); err != nil {
		return err
	}
	s, err := frigateSignIn(ctx, c, cred)
	if err != nil {
		return err
	}
	cfg, err := websocket.NewConfig("ws"+strings.TrimPrefix(cred["url"], "http")+"/ws", cred["url"])
	if err != nil {
		return err
	}
	if t, ok := s.client.Transport.(*http.Transport); ok && t.TLSClientConfig != nil {
		cfg.TlsConfig = t.TLSClientConfig.Clone()
		cfg.TlsConfig.NextProtos = nil // a WebSocket starts as HTTP/1.1
	}
	if s.token != "" {
		cfg.Header = http.Header{"Authorization": {"Bearer " + s.token}}
	}
	conn, err := cfg.DialContext(ctx)
	if err != nil {
		return fmt.Errorf("couldn't watch Frigate: %w", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	ask := func() error {
		return websocket.JSON.Send(conn, map[string]string{"topic": "onConnect", "payload": ""})
	}
	if err := ask(); err != nil {
		return err
	}
	go func() {
		tick := time.NewTicker(frigatePing)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if ask() != nil {
					return
				}
			}
		}
	}()
	counts := map[string]int{}
	settled, started := false, time.Now()
	for {
		var msg struct {
			Topic   string `json:"topic"`
			Payload any    `json:"payload"`
		}
		_ = conn.SetReadDeadline(time.Now().Add(frigateQuiet))
		if err := websocket.JSON.Receive(conn, &msg); err != nil {
			return err
		}
		if msg.Topic == "camera_activity" {
			// What's there already isn't news. Later ones are only the
			// answers to the pings, and may be older than the counts.
			if !settled {
				text, _ := msg.Payload.(string)
				counts = frigateCounts(text)
				settled = true
			}
			continue
		}
		if !slices.Contains(devices, msg.Topic) {
			continue
		}
		now, ok := frigateCount(msg.Payload)
		if !ok {
			continue
		}
		before := counts[msg.Topic]
		counts[msg.Topic] = now
		if !settled && time.Since(started) < frigateSettle {
			continue
		}
		change := DeviceChange{Device: msg.Topic, From: "off", To: "on", At: time.Now()}
		switch {
		case now > before:
		case now == 0 && before > 0:
			change.From, change.To = "on", "off"
		default:
			continue
		}
		onChange(change)
	}
}

// frigateCount reads a device's message: a number of objects, or ON or OFF
// for motion.
func frigateCount(payload any) (int, bool) {
	switch v := payload.(type) {
	case float64:
		return int(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case string:
		switch strings.ToUpper(v) {
		case "ON":
			return 1, true
		case "OFF":
			return 0, true
		}
	}
	return 0, false
}

// frigateCounts are the devices' counts in a camera_activity message.
func frigateCounts(payload string) map[string]int {
	var cams map[string]frigateActivity
	_ = json.Unmarshal([]byte(payload), &cams)
	out := map[string]int{}
	for cam, a := range cams {
		out[cam+"/"+FrigateMotion], _ = frigateCount(a.Motion)
		for _, o := range a.Objects {
			// A person whose face or a parcel whose company it knows is
			// person-verified there, and person in the counts.
			label := strings.TrimSuffix(o.Label, "-verified")
			out[cam+"/"+label]++
			for _, zone := range o.Zones {
				out[zone+"/"+label]++
			}
		}
	}
	return out
}
