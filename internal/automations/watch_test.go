package automations

import (
	"strings"
	"testing"
	"time"
)

// A page counts as changed when its text did, and the run is told which
// lines came and went (#204).
func TestCheckPage(t *testing.T) {
	found, state, err := CheckPage("Jobs\nEngineer\nDesigner", nil)
	if err != nil || found.Changed || len(state) == 0 {
		t.Fatalf("first check = %+v, %v", found, err)
	}
	// Spacing alone isn't a change.
	if found, state, _ = CheckPage("  Jobs \n\nEngineer\n   Designer  ", state); found.Changed {
		t.Fatal("reflowed text counted as a change")
	}
	found, _, _ = CheckPage("Jobs\nEngineer\nProduct manager", state)
	if !found.Changed || !strings.Contains(found.Summary, "+ Product manager") || !strings.Contains(found.Summary, "- Designer") {
		t.Fatalf("change = %+v", found)
	}
}

const rss = `<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title>
<item><title>Second post</title><link>https://example.com/2</link><guid>2</guid></item>
<item><title>First post</title><link>https://example.com/1</link><guid>1</guid></item>
</channel></rss>`

const atom = `<?xml version="1.0" encoding="utf-8"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Releases</title>
<entry><id>tag:v2</id><title>v2.0</title><link rel="alternate" href="https://example.com/v2"/></entry>
</feed>`

// A feed counts as changed when it has posts it hasn't seen (#204).
func TestCheckFeed(t *testing.T) {
	found, state, err := CheckFeed([]byte(rss), nil)
	if err != nil || found.Changed {
		t.Fatalf("first check = %+v, %v", found, err)
	}
	newer := strings.Replace(rss, "<item><title>Second", `<item><title>Third post</title><link>https://example.com/3</link><guid>3</guid></item><item><title>Second`, 1)
	found, state, _ = CheckFeed([]byte(newer), state)
	if !found.Changed || !strings.Contains(found.Summary, "Third post (https://example.com/3)") || strings.Contains(found.Summary, "Second post") {
		t.Fatalf("new post = %+v", found)
	}
	// A post that drops off the feed and comes back isn't new.
	dropped := strings.Replace(newer, `<item><title>First post</title><link>https://example.com/1</link><guid>1</guid></item>`, "", 1)
	_, state, _ = CheckFeed([]byte(dropped), state)
	if found, _, _ = CheckFeed([]byte(newer), state); found.Changed {
		t.Fatalf("returning post counted as new: %+v", found)
	}

	_, astate, err := CheckFeed([]byte(atom), nil)
	if err != nil {
		t.Fatal(err)
	}
	more := strings.Replace(atom, "<entry>", `<entry><id>tag:v3</id><title>v3.0</title><link href="https://example.com/v3"/></entry><entry>`, 1)
	if found, _, _ = CheckFeed([]byte(more), astate); !found.Changed || !strings.Contains(found.Summary, "v3.0") {
		t.Fatalf("atom = %+v", found)
	}
	if _, _, err := CheckFeed([]byte("<html><body>not a feed</body></html>"), nil); err == nil {
		t.Fatal("read a page as a feed")
	}
}

func TestTriggerValidate(t *testing.T) {
	for _, bad := range []*Trigger{{Kind: "page", URL: "file:///etc/passwd"}, {Kind: "page"}, {Kind: "folder", URL: "https://x"}} {
		if bad.Validate() == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if (&Trigger{Kind: "feed", URL: "https://example.com/feed.xml"}).Validate() != nil {
		t.Error("a feed link was refused")
	}
}

// A run that no change started, such as Run now, is told what its trigger
// watches, so it opens the page instead of guessing (#460).
func TestWatchNote(t *testing.T) {
	page := WatchNote(&Trigger{Kind: TriggerPage, URL: "https://shop.example/trail-runner"})
	if !strings.Contains(page, "https://shop.example/trail-runner") || !strings.Contains(page, "by hand") {
		t.Fatalf("page note %q", page)
	}
	if !strings.Contains(WatchNote(&Trigger{Kind: TriggerFolder, Path: "~/Invoices"}), "~/Invoices") {
		t.Fatal("folder note lacks the folder")
	}
	for _, none := range []*Trigger{nil, {Kind: TriggerWebhook}, {Kind: TriggerAfter, AutomationID: "a"}} {
		if WatchNote(none) != "" {
			t.Fatalf("note for %+v", none)
		}
	}
}

// A device trigger names a Home Assistant entity, and a cooldown in range
// (#586); 0 is a minute.
func TestDeviceTrigger(t *testing.T) {
	ok := Trigger{Kind: TriggerDevice, Connector: "homeassistant", Device: "binary_sensor.front_door_visitor", To: "on"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.DeviceCooldown() != time.Minute {
		t.Fatalf("default cooldown %v", ok.DeviceCooldown())
	}
	for name, bad := range map[string]Trigger{
		"no device":     {Kind: TriggerDevice, Connector: "homeassistant"},
		"no domain":     {Kind: TriggerDevice, Connector: "homeassistant", Device: "front_door"},
		"a path":        {Kind: TriggerDevice, Connector: "homeassistant", Device: "sensor.a/b"},
		"other service": {Kind: TriggerDevice, Connector: "github", Device: "sensor.a"},
		"long cooldown": {Kind: TriggerDevice, Connector: "homeassistant", Device: "sensor.a", Cooldown: MaxDeviceCooldown + 1},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

// A Reolink camera reached directly names what it detects, and its camera
// is just camera (#667).
func TestReolinkDevices(t *testing.T) {
	for _, d := range []string{"person", "doorbell", "motion", "vehicle", "animal"} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: "reolink", Device: d, To: "on"}).Validate(); err != nil {
			t.Fatalf("%s: %v", d, err)
		}
	}
	for _, d := range []string{"camera", "binary_sensor.person", ""} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: "reolink", Device: d}).Validate(); err == nil {
			t.Fatalf("%q accepted", d)
		}
	}
	if err := ValidateCameras([]Camera{{Connector: CameraReolink, Device: "camera"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCameras([]Camera{{Connector: CameraReolink, Device: "camera.front"}}); err == nil {
		t.Fatal("a Reolink camera named like Home Assistant's was accepted")
	}
}

// A Frigate trigger is what it sees in a camera or zone, by Frigate's own
// name, and its camera is that name alone (#1309).
func TestFrigateDevices(t *testing.T) {
	for _, d := range []string{"driveway/person", "front_steps/traffic light", "Back-Yard/motion"} {
		tr := &Trigger{Kind: TriggerDevice, Connector: CameraFrigate, Device: d, To: "on"}
		if err := tr.Validate(); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for _, d := range []string{"", "driveway", "/person", "driveway/", "a/b/c", "../api/person", "drive way/person", "driveway/person?x"} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: CameraFrigate, Device: d}).Validate(); err == nil {
			t.Errorf("the trigger %q was accepted", d)
		}
	}
	if err := ValidateCameras([]Camera{{Connector: CameraFrigate, Device: "driveway"}}); err != nil {
		t.Error(err)
	}
	for _, d := range []string{"", "driveway/person", "..", "a b", "a?b"} {
		if err := ValidateCameras([]Camera{{Connector: CameraFrigate, Device: d}}); err == nil {
			t.Errorf("the camera %q was accepted", d)
		}
	}
	// Someone seen by a camera named doorbell didn't press one.
	if Rang(&Trigger{Kind: TriggerDevice, Connector: CameraFrigate, Device: "doorbell/person"}) {
		t.Error("a person seen counts as a ring")
	}
}

// A Sonarr or Radarr trigger is something that service did (#1309).
func TestArrDevices(t *testing.T) {
	for _, d := range []string{"sonarr/ready", "sonarr/downloading", "sonarr/failed", "sonarr/problem"} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: "sonarr", Device: d}).Validate(); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for _, d := range []string{"", "ready", "radarr/ready", "sonarr/", "sonarr/deleted"} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: "sonarr", Device: d}).Validate(); err == nil {
			t.Errorf("the trigger %q was accepted", d)
		}
	}
}

// A Jellyfin trigger is something playing, anywhere or in one app, and
// Seerr's is a new request (#1309).
func TestMediaDevices(t *testing.T) {
	for d, want := range map[[2]string]bool{
		{"jellyfin", "jellyfin/playing"}:            true,
		{"jellyfin", "jellyfin/playing/TW96aWxsYQ"}: true,
		{"plex", "plex/playing/3f2a"}:               true,
		{"plex", "jellyfin/playing"}:                false,
		{"lidarr", "lidarr/ready"}:                  true,
		{"seerr", "seerr/request"}:                  true,
		{"jellyfin", "jellyfin/playing/"}:           false,
		{"jellyfin", "jellyfin/playing/a/b"}:        false,
		{"jellyfin", "jellyfin/playingx"}:           false,
		{"jellyfin", "seerr/request"}:               false,
		{"seerr", "seerr/answer"}:                   false,
	} {
		if err := (&Trigger{Kind: TriggerDevice, Connector: d[0], Device: d[1]}).Validate(); (err == nil) != want {
			t.Errorf("%v: %v", d, err)
		}
	}
}
