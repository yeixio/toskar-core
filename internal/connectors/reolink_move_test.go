package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/connectors/reolinktest"
)

// hubManager is a hub with a doorbell and a tracking camera on channel 4.
func hubManager(t *testing.T) (*Manager, *reolinktest.Door) {
	t.Helper()
	hub := reolinktest.New(false)
	t.Cleanup(hub.Close)
	hub.Cams = []reolinktest.Cam{{Channel: 4, Name: "Driveway 360", Online: true, Turns: true}}
	m := reolinkManager(t)
	if _, err := m.Connect(context.Background(), "reolink", map[string]string{"url": hub.URL, "username": "admin", "password": hub.Password, "channel": "0"}); err != nil {
		t.Fatal(err)
	}
	return m, hub
}

// A tracking camera turns a step at a time, goes to positions saved in it,
// and follows who it sees or not (#1476). A doorbell isn't listed.
func TestReolinkCameraTurns(t *testing.T) {
	was, turn := reolinkStep, reolinkTurn
	reolinkStep, reolinkTurn = time.Millisecond, time.Millisecond
	defer func() { reolinkStep, reolinkTurn = was, turn }()
	m, hub := hubManager(t)
	hub.SavePosition(4, 1, "Gate")
	ctx := context.Background()
	// Regression: toskar-core#1502
	if a, b := m.CameraName(ctx, "reolink", "camera@4"), m.CameraName(ctx, "reolink", "camera"); a != "Driveway 360" || b != "Front Door" {
		t.Fatalf("camera names %q and %q", a, b)
	}
	if got := m.CameraName(ctx, "homeassistant", "camera.porch"); got != "" {
		t.Fatalf("a camera that isn't Reolink's: %q", got)
	}
	list, err := m.CameraMotions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("cameras that turn: %+v %v", list, err)
	}
	c := list[0]
	if c.Device != "camera@4" || c.Name != "Driveway 360" || !c.Pan || !c.Tilt || c.Zoom || !c.CanSave || c.Follows == nil || *c.Follows ||
		!slices.Equal(c.Positions, []CameraPosition{{1, "Gate"}}) {
		t.Fatalf("camera = %+v", c)
	}
	if err := m.StepCamera(ctx, "camera@4", "left"); err != nil {
		t.Fatal(err)
	}
	if err := m.SavePosition(ctx, "camera@4", " Street "); err != nil {
		t.Fatal(err)
	}
	if err := m.PointCameraAndWait(ctx, "camera@4", 2); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFollow(ctx, "camera@4", true); err != nil {
		t.Fatal(err)
	}
	if err := m.RemovePosition(ctx, "camera@4", 1); err != nil {
		t.Fatal(err)
	}
	if got := hub.Moves(4); !slices.Equal(got, []string{"Left", "Stop", "ToPos 2"}) {
		t.Fatalf("the camera was told %v", got)
	}
	list, _ = m.CameraMotions(ctx)
	if !slices.Equal(list[0].Positions, []CameraPosition{{2, "Street"}}) || !*list[0].Follows || !hub.Follows(4) {
		t.Fatalf("after: %+v", list[0])
	}
	for name, err := range map[string]error{
		"a position that's gone": m.PointCamera(ctx, "camera@4", 1),
		"another direction":      m.StepCamera(ctx, "camera@4", "Reboot"),
		"a sensor":               m.StepCamera(ctx, "person@4", "left"),
		"the doorbell":           m.SetFollow(ctx, "camera", true),
		"no name":                m.SavePosition(ctx, "camera@4", " "),
	} {
		if err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// Someone who leaves while the camera turns doesn't leave it turning.
func TestReolinkStopsWhenTheCallerLeaves(t *testing.T) {
	was := reolinkStep
	reolinkStep = time.Minute
	defer func() { reolinkStep = was }()
	m, hub := hubManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.StepCamera(ctx, "camera@4", "right") }()
	waitFor(t, func() bool { return len(hub.Moves(4)) > 0 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := hub.Moves(4); !slices.Equal(got, []string{"Right", "Stop"}) {
		t.Fatalf("the camera was told %v", got)
	}
}

// A camera with its own address beside a hub has its own picture, its own
// sensors, and its own sign-in (#1476).
func TestReolinkCameraBesideAHub(t *testing.T) {
	m, hub := hubManager(t)
	ctx := context.Background()
	yard := reolinktest.New(false)
	defer yard.Close()
	yard.Name, yard.Password = "Back Yard", "yard-secret"
	yard.Cams = []reolinktest.Cam{{Channel: 2, Name: "Shed", Online: true}}

	if _, err := m.AddCamera(ctx, "", map[string]string{"url": yard.URL, "username": "admin", "password": "wrong"}); err == nil {
		t.Fatal("a wrong password was taken")
	}
	if _, err := m.AddCamera(ctx, "", map[string]string{"url": hub.URL, "username": "admin", "password": hub.Password}); err == nil {
		t.Fatal("the hub was added twice")
	}
	st, err := m.AddCamera(ctx, "", map[string]string{"url": yard.URL, "username": "admin", "password": yard.Password, "channel": "0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Cameras) != 1 || st.Cameras[0].ID != "c1" || !strings.HasPrefix(st.Cameras[0].Account, "Back Yard") {
		t.Fatalf("status = %+v", st.Cameras)
	}
	if raw, _ := json.Marshal(st); bytes.Contains(raw, []byte(yard.Password)) {
		t.Fatalf("the password was shown: %s", raw)
	}
	names := map[string]string{}
	devices, err := m.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range devices {
		names[d.Device] = d.Name
	}
	for device, name := range map[string]string{"camera": "Front Door", "camera@4": "Driveway 360", "camera@c1": "Back Yard", "person@c1": "Back Yard person", "camera@c1.2": "Shed"} {
		if names[device] != name {
			t.Errorf("%s is %q, not %q", device, names[device], name)
		}
	}
	if pic, _, err := m.CameraPicture(ctx, "reolink", "camera@c1.2"); err != nil || !bytes.Equal(pic, reolinktest.PictureOf(2)) {
		t.Fatalf("the shed's picture: %q %v", pic, err)
	}
	yard.VisitAt(2, true)
	if seen, err := m.SeesSomeone(ctx, "reolink", "camera@c1.2"); err != nil || !seen {
		t.Fatalf("someone at the shed: %v %v", seen, err)
	}

	// Changing the hub's own settings keeps it, and so does changing it with
	// its password left blank.
	if _, err := m.Connect(ctx, "reolink", map[string]string{"url": hub.URL, "username": "admin", "channel": "0"}); err != nil {
		t.Fatal(err)
	}
	if st, err = m.AddCamera(ctx, "c1", map[string]string{"url": yard.URL, "username": "admin"}); err != nil || len(st.Cameras) != 1 {
		t.Fatalf("changing it: %+v %v", st.Cameras, err)
	}

	// One that's off is said to be, and the others still work.
	yard.Close()
	if st, err = m.Check(ctx, "reolink"); err != nil || st.Status != StatusConnected || st.Cameras[0].Error == "" {
		t.Fatalf("a check with it off: %+v %v", st, err)
	}
	if devices, err = m.Devices(ctx); err != nil || !slices.ContainsFunc(devices, func(d Device) bool { return d.Device == "camera@4" }) {
		t.Fatalf("the hub's cameras with it off: %+v %v", devices, err)
	}

	// Removed, its devices are nobody's: not the hub's, and not the next
	// camera's.
	if st, err = m.RemoveCamera(ctx, "c1"); err != nil || len(st.Cameras) != 0 {
		t.Fatalf("removing it: %+v %v", st.Cameras, err)
	}
	if _, _, err := m.CameraPicture(ctx, "reolink", "camera@c1"); err == nil {
		t.Fatal("a removed camera gave a picture")
	}
	other := reolinktest.New(false)
	defer other.Close()
	if st, err = m.AddCamera(ctx, "", map[string]string{"url": other.URL, "username": "admin", "password": other.Password}); err != nil || st.Cameras[0].ID != "c2" {
		t.Fatalf("the next camera: %+v %v", st.Cameras, err)
	}
}

// A camera that's off doesn't hold up a watch on another, and is watched
// again once it's back; with all of them off, the watch ends.
func TestReolinkWatchesCamerasApart(t *testing.T) {
	poll, retry := reolinkPoll, reolinkRetry
	reolinkPoll, reolinkRetry = 5*time.Millisecond, 20*time.Millisecond
	defer func() { reolinkPoll, reolinkRetry = poll, retry }()
	m, hub := hubManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	yard := reolinktest.New(false)
	defer yard.Close()
	if _, err := m.AddCamera(ctx, "", map[string]string{"url": yard.URL, "username": "admin", "password": yard.Password}); err != nil {
		t.Fatal(err)
	}
	yard.Password = "changed"
	yard.Forget()
	changes := make(chan DeviceChange, 8)
	done := make(chan error, 1)
	go func() {
		done <- m.WatchDevices(ctx, "reolink", []string{"person", "person@c1"}, func(c DeviceChange) { changes <- c })
	}()
	expect := func(device, to string) {
		t.Helper()
		select {
		case c := <-changes:
			if c.Device != device || c.To != to {
				t.Fatalf("change %+v, not %s %s", c, device, to)
			}
		case err := <-done:
			t.Fatalf("the watch ended: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatalf("no change for %s", device)
		}
	}
	waitFor(t, func() bool { return slices.Contains(hub.Calls(), "GetEvents") })
	time.Sleep(20 * time.Millisecond)
	hub.Visit(true)
	expect("person", "on")
	hub.CloseClientConnections()
	hub.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the watch ended without saying why")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the watch went on with every camera gone")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("it didn't happen in 5 seconds")
}
