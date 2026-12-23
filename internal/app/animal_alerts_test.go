package app

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/connectors/reolinktest"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// yardApp is a Toskar with a camera, whose model sees what sees says.
func yardApp(t *testing.T, sees func(look int32) seenAnimal) (*App, *deviceTriggers) {
	t.Helper()
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	old := lookEvery
	lookEvery = time.Millisecond
	t.Cleanup(func() { lookEvery = old })
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	// Connecting mustn't download reolink-cli.
	connectors.SetReolinkTools("", false)
	door := reolinktest.New(false)
	t.Cleanup(door.Close)
	if _, err := a.Connectors.Connect(context.Background(), "reolink", map[string]string{"url": door.URL, "username": "admin", "password": door.Password}); err != nil {
		t.Fatal(err)
	}
	var looks atomic.Int32
	a.animalEyes = func(context.Context, cameraShot) (seenAnimal, error) { return sees(looks.Add(1)), nil }
	return a, &deviceTriggers{app: a, last: map[string]time.Time{}, now: time.Now}
}

func yardAlert(t *testing.T, a *App, ctx context.Context, animals ...string) automations.Automation {
	t.Helper()
	// Without a model that can see to download, only the alert is made.
	devices, err := a.Connectors.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cam, _ := deviceByID(devices, "reolink:camera")
	motion, ok := motionOf(devices, cam)
	if !ok {
		t.Fatalf("no motion for the camera in %+v", devices)
	}
	auto, err := a.createAutomation(ctx, alertInput(cam, motion, animals, "en"))
	if err != nil {
		t.Fatal(err)
	}
	return auto
}

// waitRuns waits for an automation's runs to finish, and is them.
func waitRuns(t *testing.T, a *App, ctx context.Context, id string, want int) []automations.Run {
	t.Helper()
	for range 200 {
		d, err := a.Automations.History(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		done := 0
		for _, r := range d.History {
			// The notification is recorded after the result.
			if r.NotificationSent || r.NotifyDetail == "noAnimal" || r.Status == automations.RunFailed {
				done++
			}
		}
		if done >= want {
			return d.History
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %d finished runs", want)
	return nil
}

// A bear is told about once a visit, with its picture; an empty yard and an
// animal the alert isn't for leave no run (#1508).
func TestAnimalAlertTellsOncePerVisit(t *testing.T) {
	bear := seenAnimal{animal: "bear", text: "A bear is at the trash cans."}
	seen := []seenAnimal{{}, bear}
	a, d := yardApp(t, func(look int32) seenAnimal { return seen[min(int(look), len(seen))-1] })
	ctx := auth.WithSystem(context.Background())
	auto := yardAlert(t, a, ctx, "deer", "bear")
	if !slices.Equal(auto.Alert.Animals, []string{"bear", "deer"}) || auto.NextRunAt != nil || auto.Trigger.Device != "motion" || auto.Trigger.To != "on" {
		t.Fatalf("alert %+v, trigger %+v", auto.Alert, auto.Trigger)
	}

	// The bear walks in on the second picture.
	d.watchForAnimals(ctx, auto)
	runs := waitRuns(t, a, ctx, auto.ID, 1)
	if len(runs) != 1 || runs[0].Result != bear.text || runs[0].PictureID == "" || !runs[0].NotificationSent {
		t.Fatalf("runs %+v", runs)
	}
	if _, data, err := a.Artifacts.Read(ctx, runs[0].PictureID); err != nil || len(data) == 0 {
		t.Fatalf("its picture: %v", err)
	}
	notes, _, err := a.Notifications.List(ctx, false, 20)
	if err != nil || !slices.ContainsFunc(notes, func(n gjallarhorn.Notification) bool { return strings.Contains(n.Body, bear.text) }) {
		t.Fatalf("notifications %+v, %v", notes, err)
	}

	// It's still there minutes later, then comes back an hour after.
	start := time.Now()
	d.now = func() time.Time { return start.Add(20 * time.Minute) }
	d.watchForAnimals(ctx, auto)
	d.now = func() time.Time { return start.Add(45 * time.Minute) }
	d.watchForAnimals(ctx, auto)
	if got, _ := a.Automations.History(ctx, auto.ID); len(got.History) != 1 {
		t.Fatalf("one visit made %d runs", len(got.History))
	}

	// A person's dog isn't what it's for.
	seen = []seenAnimal{{animal: "dog", text: "A dog is on the porch."}}
	d.watchForAnimals(ctx, auto)
	if got, _ := a.Automations.History(ctx, auto.ID); len(got.History) != 1 {
		t.Fatal("told about an animal it isn't for")
	}

	seen = []seenAnimal{bear}
	time.Sleep(time.Second) // runs are a second apart
	d.now = func() time.Time { return start.Add(2 * time.Hour) }
	d.watchForAnimals(ctx, auto)
	waitRuns(t, a, ctx, auto.ID, 2)
}

// Run now looks at the camera, and says when nothing is there without
// notifying (#1508).
func TestAnimalAlertRunNow(t *testing.T) {
	a, _ := yardApp(t, func(int32) seenAnimal { return seenAnimal{} })
	ctx := auth.WithSystem(context.Background())
	auto := yardAlert(t, a, ctx)
	if !slices.Equal(auto.Alert.Animals, automations.DefaultAnimals) {
		t.Fatalf("default animals %v", auto.Alert.Animals)
	}
	if _, err := a.AutomationRunner.RunNow(ctx, auto.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRuns(t, a, ctx, auto.ID, 1)[0]
	if run.Status != automations.RunSucceeded || run.NotificationSent || run.NotifyDetail != "noAnimal" || run.Result == "" {
		t.Fatalf("run %+v", run)
	}
}

// Each camera has one alert, turned on and off and given its animals
// (#1508).
func TestSetAnimalAlert(t *testing.T) {
	a, _ := yardApp(t, func(int32) seenAnimal { return seenAnimal{} })
	ctx := auth.WithSystem(context.Background())
	list, err := a.animalAlerts(ctx)
	if err != nil || len(list.Cameras) != 1 || list.Cameras[0].Name != "Front Door" || list.Cameras[0].Enabled || list.Model == nil || list.Model.State == "ready" {
		t.Fatalf("before %+v, %+v, %v", list, list.Model, err)
	}
	auto := yardAlert(t, a, ctx)
	if list, err = a.setAnimalAlert(ctx, contracts.AnimalAlertSet{Connector: "reolink", Device: "camera", Enabled: false, Animals: []string{"any", "dog"}}); err != nil {
		t.Fatal(err)
	}
	if c := list.Cameras[0]; c.AutomationID != auto.ID || c.Enabled || !slices.Equal(c.Animals, []string{"any"}) {
		t.Fatalf("after %+v", c)
	}
	if _, err := a.setAnimalAlert(ctx, contracts.AnimalAlertSet{Connector: "reolink", Device: "camera", Animals: []string{"dragon"}}); err == nil {
		t.Fatal("took an alert for dragons")
	}
	if _, err := a.setAnimalAlert(ctx, contracts.AnimalAlertSet{Connector: "reolink", Device: "camera@7", Enabled: true}); err == nil {
		t.Fatal("took a camera that isn't there")
	}
}

// A model's reply is an animal only when it's certain and one Toskar knows.
func TestReadAnimal(t *testing.T) {
	for reply, want := range map[string]string{
		`{"animal": "bear", "certain": true, "sentence": "A bear is at the trash cans."}`: "bear",
		"```json\n{\"animal\": \"Mountain Lion\", \"certain\": true}\n```":                "mountain_lion",
		`{"animal": "other", "certain": true, "sentence": "A goat is on the roof."}`:      "other",
		`{"animal": "bear", "certain": false, "sentence": "A dark shape may be a bear."}`: "",
		`{"animal": "none", "certain": true, "sentence": ""}`:                             "",
		`{"animal": "person", "certain": true}`:                                           "",
		`I see a bear.`:                                                                   "",
	} {
		if got := readAnimal(reply).animal; got != want {
			t.Errorf("%s: %q, want %q", reply, got, want)
		}
	}
	any, bears := &automations.Alert{Animals: []string{"any"}}, &automations.Alert{Animals: []string{"bear"}}
	if !any.Wants("other") || any.Wants("") || !bears.Wants("bear") || bears.Wants("dog") {
		t.Fatal("wants")
	}
}

// A camera's motion sensor is its own channel's, or the one named after it.
func TestMotionOf(t *testing.T) {
	devices := []connectors.Device{
		{Connector: "reolink", Device: "camera", Kind: "camera", Name: "Doorbell"}, {Connector: "reolink", Device: "motion", Kind: "sensor"},
		{Connector: "reolink", Device: "camera@4", Kind: "camera", Name: "Driveway 360"}, {Connector: "reolink", Device: "motion@4", Kind: "sensor"},
		{Connector: "homeassistant", Device: "camera.back_yard_fluent", Kind: "camera", Name: "Back yard"}, {Connector: "homeassistant", Device: "binary_sensor.back_yard_motion", Kind: "sensor"},
		{Connector: "homeassistant", Device: "camera.garage", Kind: "camera", Name: "Garage"},
		{Connector: "frigate", Device: "shed", Kind: "camera", Name: "Shed"}, {Connector: "frigate", Device: "yard/motion", Kind: "sensor"}, {Connector: "frigate", Device: "shed/person", Kind: "sensor"}, {Connector: "frigate", Device: "shed/motion", Kind: "sensor"},
	}
	for id, want := range map[string]string{"reolink:camera": "motion", "reolink:camera@4": "motion@4", "homeassistant:camera.back_yard_fluent": "binary_sensor.back_yard_motion", "homeassistant:camera.garage": "", "frigate:shed": "shed/motion"} {
		cam, _ := deviceByID(devices, id)
		if m, _ := motionOf(devices, cam); m.Device != want {
			t.Errorf("%s: %q, want %q", id, m.Device, want)
		}
	}

	for _, c := range []struct {
		text, lang, camera string
		animals            []string
	}{
		{"Tell me when a bear gets in the trash", "en", "camera", []string{"bear"}},
		{"If the Driveway 360 sees wolves or a moose, notify me", "en", "camera@4", []string{"moose", "wolf"}},
		{"Let me know when any animal is outside", "en", "camera", []string{"any"}},
		{"Avísame cuando la cámara vea osos", "es", "camera", []string{"bear"}},
		{"Sag mir, wenn die Kamera einen Bären sieht", "de", "camera", []string{"bear"}},
		{"カメラにクマが映ったら教えて", "ja", "camera", []string{"bear"}},
		{"Tell me when the Bears win", "en", "", nil},
		{"When the camera sees a person, tell me", "en", "", nil},
	} {
		read, ok := animalRequest(c.text, devices, c.lang)
		if ok != (c.camera != "") {
			t.Errorf("%q: read %v", c.text, ok)
			continue
		}
		if ok && (read.Cameras[0].Device != c.camera || !slices.Equal(read.Alert.Animals, c.animals)) {
			t.Errorf("%q: %+v %+v", c.text, read.Cameras, read.Alert)
		}
	}
	if _, ok := animalRequest("Tell me when a bear is on camera", nil, "en"); ok {
		t.Error("read an alert with no camera")
	}
}
