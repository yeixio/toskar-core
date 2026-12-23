package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// frigateConfig is the part of a Frigate's /api/config Toskar reads.
const frigateConfig = `{"mqtt": {"enabled": false}, "cameras": {
	"driveway": {"enabled": true, "friendly_name": null, "objects": {"track": ["person", "car", "traffic light"]},
		"zones": {"front_steps": {"objects": ["person"]}, "street": {"objects": []}}},
	"doorbell": {"enabled": true, "friendly_name": "Front Door", "objects": {"track": ["person"]}, "zones": {"front_steps": {"objects": ["person"]}}},
	"shed": {"enabled": false, "objects": {"track": ["person"]}, "zones": {}}}}`

var frigateJPEG = []byte{0xff, 0xd8, 0xff, 0xe0, 'd', 'r', 'i', 'v', 'e'}

// fakeFrigate is a simulated Frigate: the parts of its API Toskar uses.
type fakeFrigate struct {
	*httptest.Server
	auth    bool // asks to sign in, as port 8971 does
	offline bool

	mu       sync.Mutex
	token    string
	logins   int
	activity string
	conns    []*websocket.Conn
	asked    int
}

func newFrigate(t *testing.T, auth, secure bool) *fakeFrigate {
	t.Helper()
	f := &fakeFrigate{auth: auth, token: "head.one.sig", activity: `{}`}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.logins++
		var in struct{ User, Password string }
		if !f.auth {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || r.Method != http.MethodPost || in.User != "toskar" || in.Password != "sesame" {
			http.Error(w, `{"message":"Login failed"}`, http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "frigate_token", Value: f.token, HttpOnly: true})
	})
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			ok := !f.auth || r.Header.Get("Authorization") == "Bearer "+f.token
			f.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api/version", guard(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("0.16.0-c2f8de9")) }))
	mux.HandleFunc("/api/config", guard(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(frigateConfig)) }))
	mux.HandleFunc("/api/driveway/latest.jpg", guard(func(w http.ResponseWriter, _ *http.Request) {
		if f.offline {
			w.Header().Set("X-Frigate-Offline", "true")
		}
		_, _ = w.Write(frigateJPEG)
	}))
	mux.HandleFunc("/ws", guard(func(w http.ResponseWriter, r *http.Request) {
		websocket.Handler(func(c *websocket.Conn) {
			for {
				var msg map[string]any
				if websocket.JSON.Receive(c, &msg) != nil {
					return
				}
				if msg["topic"] != "onConnect" {
					t.Errorf("Toskar sent %v: it only reads", msg)
				}
				f.mu.Lock()
				_ = websocket.JSON.Send(c, map[string]any{"topic": "camera_activity", "payload": f.activity})
				if !slices.Contains(f.conns, c) {
					f.conns = append(f.conns, c)
				}
				f.asked++
				f.mu.Unlock()
			}
		}).ServeHTTP(w, r)
	}))
	if secure {
		f.Server = httptest.NewTLSServer(mux)
	} else {
		f.Server = httptest.NewServer(mux)
	}
	t.Cleanup(f.Close)
	return f
}

// say sends a message to everyone watching.
func (f *fakeFrigate) say(topic string, payload any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		_ = websocket.JSON.Send(c, map[string]any{"topic": topic, "payload": payload})
	}
}

func (f *fakeFrigate) watching(t *testing.T, asked int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		f.mu.Lock()
		n := f.asked
		f.mu.Unlock()
		if n >= asked {
			return
		}
	}
	t.Fatal("nothing watches Frigate")
}

func frigateManager(t *testing.T) *Manager {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewManager(db.SQL, &memSecrets{m: map[string]string{}}, &memRegistry{tools: map[string]tools.Tool{}}, HomeAssistant{}, Frigate{})
}

// Frigate connects by the address typed, with a sign-in or without, and
// lists its cameras and what each looks for, under its own names (#1309).
func TestFrigateConnects(t *testing.T) {
	for _, tc := range []struct {
		name         string
		auth, secure bool
	}{{"signed in over its own certificate", true, true}, {"open port", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFrigate(t, tc.auth, tc.secure)
			m := frigateManager(t)
			ctx := context.Background()
			_, bare, _ := strings.Cut(f.URL, "://")
			values := map[string]string{"url": bare}
			if tc.auth {
				for _, wrong := range []map[string]string{{"url": bare}, {"url": bare, "username": "toskar", "password": "wrong"}} {
					_, err := m.Connect(ctx, "frigate", wrong)
					if code, params := contracts.ErrorCode(err); code != "FRIGATE_SIGN_IN" || params["field"] != "password" || strings.Contains(err.Error(), "wrong") {
						t.Fatalf("a wrong sign-in: %v %v", code, err)
					}
				}
				values["username"], values["password"] = "toskar", "sesame"
			}
			st, err := m.Connect(ctx, "frigate", values)
			if err != nil || st.Account != "Frigate 0.16.0" {
				t.Fatalf("%+v %v", st, err)
			}
			cred, _ := m.credential("frigate")
			if cred["url"] != f.URL || (len(cred["fingerprint"]) == 64) != tc.secure {
				t.Fatalf("kept %q with the pin %q", cred["url"], cred["fingerprint"])
			}
			devices, err := m.Devices(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range devices {
				got = append(got, d.Kind+" "+d.Device+"="+d.Name)
			}
			slices.Sort(got)
			want := []string{"camera doorbell=Front Door", "camera driveway=Driveway",
				"sensor doorbell/motion=Front Door motion", "sensor doorbell/person=Front Door person",
				"sensor driveway/car=Driveway car", "sensor driveway/motion=Driveway motion", "sensor driveway/person=Driveway person", "sensor driveway/traffic light=Driveway traffic light",
				"sensor front_steps/person=Front steps person",
				"sensor street/car=Street car", "sensor street/person=Street person", "sensor street/traffic light=Street traffic light"}
			if !slices.Equal(got, want) {
				t.Fatalf("devices\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if name := m.CameraName(ctx, "frigate", "doorbell"); name != "Front Door" {
				t.Fatalf("camera name %q", name)
			}
			pic, mime, err := m.CameraPicture(ctx, "frigate", "driveway")
			if err != nil || mime != "image/jpeg" || !bytes.Equal(pic, frigateJPEG) {
				t.Fatalf("picture %q %v", mime, err)
			}
			if _, _, err := m.CameraPicture(ctx, "frigate", "attic"); err == nil || !strings.Contains(err.Error(), "no camera attic") {
				t.Fatalf("a camera it doesn't have: %v", err)
			}
			// An old picture of a camera that's offline isn't what's there.
			f.offline = true
			if _, _, err := m.CameraPicture(ctx, "frigate", "driveway"); err == nil || !strings.Contains(err.Error(), "offline") {
				t.Fatalf("an offline camera: %v", err)
			}
		})
	}
}

// A sign-in that ran out is renewed, and one certificate isn't taken for
// another (#1309).
func TestFrigateSignsInAgainAndHoldsItsCertificate(t *testing.T) {
	f := newFrigate(t, true, true)
	m := frigateManager(t)
	ctx := context.Background()
	if _, err := m.Connect(ctx, "frigate", map[string]string{"url": f.URL, "username": "toskar", "password": "sesame"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Devices(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if f.logins != 1 {
		t.Errorf("signed in %d times for one connection", f.logins)
	}
	f.token = "head.two.sig"
	f.mu.Unlock()
	if _, _, err := m.CameraPicture(ctx, "frigate", "driveway"); err != nil {
		t.Fatalf("after the sign-in ran out: %v", err)
	}
	cred, _ := m.credential("frigate")
	cred["fingerprint"] = strings.Repeat("0", 64)
	if _, err := frigateDeviceList(ctx, m.client, cred); !errors.Is(err, errCertificateChanged) {
		t.Fatalf("another certificate: %v", err)
	}
}

func TestFrigateAddress(t *testing.T) {
	for typed, first := range map[string]string{
		"nvr.local":                    "https://nvr.local:8971",
		"192.168.1.20:5000":            "https://192.168.1.20:5000",
		"http://192.168.1.20:5000/":    "http://192.168.1.20:5000",
		"https://home.example/frigate": "https://home.example/frigate",
	} {
		got, err := frigateAddresses(typed)
		if err != nil || got[0] != first {
			t.Errorf("%s: %v %v", typed, got, err)
		}
	}
	m := frigateManager(t)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	for _, typed := range []string{"ftp://nvr", other.URL} {
		_, err := m.Connect(context.Background(), "frigate", map[string]string{"url": typed})
		if code, params := contracts.ErrorCode(err); code != "FRIGATE_UNREACHABLE" || params["field"] != "url" {
			t.Errorf("%s: %v %v", typed, code, err)
		}
	}
}

// A watch tells of each arrival and of the last one leaving, not of a car
// that was parked there already (#1309).
func TestFrigateWatchSeesArrivals(t *testing.T) {
	ping := frigatePing
	frigatePing = 20 * time.Millisecond
	defer func() { frigatePing = ping }()
	for _, secure := range []bool{false, true} {
		f := newFrigate(t, secure, secure)
		f.activity = `{"driveway": {"motion": true, "objects": [{"label": "car", "stationary": true, "current_zones": ["street"]}, {"label": "person-verified", "current_zones": []}]}}`
		m := frigateManager(t)
		ctx, cancel := context.WithCancel(context.Background())
		if _, err := m.Connect(ctx, "frigate", map[string]string{"url": f.URL, "username": "toskar", "password": "sesame"}); err != nil {
			t.Fatal(err)
		}
		changes := make(chan DeviceChange, 20)
		done := make(chan error, 1)
		go func() {
			done <- m.WatchDevices(ctx, "frigate", []string{"driveway/car", "driveway/motion", "driveway/person", "front_steps/person"}, func(c DeviceChange) { changes <- c })
		}()
		f.watching(t, 3) // the later answers say the same again
		f.say("driveway/car", 1)
		f.say("driveway/person", 1)
		f.say("driveway/motion", "ON")
		f.say("driveway/car", 2)
		f.say("doorbell/person", 1) // nobody watches it
		f.say("driveway/car", 1)
		f.say("driveway/person", 0)
		f.say("driveway/motion", "OFF")
		f.say("driveway/car/active", 1)
		f.say("events", `{"type": "new"}`)
		f.say("front_steps/person", 1)
		for _, want := range []string{"driveway/car on", "driveway/person off", "driveway/motion off", "front_steps/person on"} {
			select {
			case c := <-changes:
				if got := c.Device + " " + c.To; got != want || c.From == c.To {
					t.Fatalf("change %+v, want %s", c, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no %s", want)
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("stopped with %v", err)
		}
		if len(changes) > 0 {
			t.Fatalf("one more change: %+v", <-changes)
		}
	}
}

// A watch ends when Frigate stops, so it's connected again.
func TestFrigateWatchEndsWhenFrigateStops(t *testing.T) {
	f := newFrigate(t, false, false)
	m := frigateManager(t)
	ctx := context.Background()
	if _, err := m.Connect(ctx, "frigate", map[string]string{"url": f.URL}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.WatchDevices(ctx, "frigate", []string{"driveway/person"}, func(DeviceChange) {}) }()
	f.watching(t, 1)
	f.mu.Lock()
	for _, c := range f.conns {
		_ = c.Close()
	}
	f.mu.Unlock()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ended without saying why")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
}
