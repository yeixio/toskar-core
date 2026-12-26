package automations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// A trigger runs an automation when something changes instead of on every
// occurrence of its schedule (#204). The schedule then says how often to
// check. A check is cheap, a fetch and a comparison with the last one, and
// the model runs only when something changed, told what it was.
type Trigger struct {
	// Kind is page (a web page's text changed), feed (an RSS or Atom
	// feed has new posts), or folder (files in a folder, or one file,
	// changed).
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
	// Path is a folder's or file's, in the home folder; ~ is the home
	// folder.
	Path string `json:"path,omitempty"`
	// AutomationID is the automation an after trigger follows, and When
	// is succeeded (the default: each time it finishes well) or notified
	// (only when it notified) (#204).
	AutomationID string `json:"automation_id,omitempty"`
	When         string `json:"when,omitempty"`
	// Connector and Device are a device trigger's: a connected service's
	// device, such as Home Assistant's binary_sensor.front_door_visitor,
	// whose state changing runs the automation at once (#586, #667). To,
	// when set, is the state it must change to, such as on; Cooldown is
	// the seconds after a run during which changes start no other run, so
	// a flickering sensor runs it once (0 is DefaultDeviceCooldown).
	Connector string `json:"connector,omitempty"`
	Device    string `json:"device,omitempty"`
	To        string `json:"to,omitempty"`
	Cooldown  int    `json:"cooldown_seconds,omitempty"`
	// Arguments are what a plugin's event asks for, such as the city whose
	// weather it tells of (#587).
	Arguments map[string]any `json:"arguments,omitempty"`
}

// Trigger kinds.
const (
	TriggerPage   = "page"
	TriggerFeed   = "feed"
	TriggerFolder = "folder"
	// TriggerWebhook runs it when another service calls its link (#204).
	TriggerWebhook = "webhook"
	// TriggerAfter runs it when another automation finishes, with that
	// one's result (#204).
	TriggerAfter = "after"
	// TriggerDevice runs it when a connected service's device changes
	// state, as it happens (#586).
	TriggerDevice = "device"
)

// ConnectorPlugin is a device trigger's connector for a tool source's
// events (#587). Its device is the source's ID and the event's name, such as
// weather-station/rain.started.
const ConnectorPlugin = "plugin"

// maxEventArguments is how long an event's arguments may be, as JSON.
const maxEventArguments = 4096

// PluginEvent is the tool source and event a device trigger waits for, when
// it waits for one.
func (t *Trigger) PluginEvent() (source, event string, ok bool) {
	if t == nil || t.Kind != TriggerDevice || t.Connector != ConnectorPlugin {
		return "", "", false
	}
	source, event, ok = strings.Cut(t.Device, "/")
	return source, event, ok && source != "" && event != ""
}

// DefaultDeviceCooldown and MaxDeviceCooldown bound a device trigger's
// cooldown, in seconds.
const (
	DefaultDeviceCooldown = 60
	MaxDeviceCooldown     = 86400
)

// DeviceCooldown is how long after a run a device trigger waits.
func (t Trigger) DeviceCooldown() time.Duration {
	if t.Cooldown <= 0 {
		return DefaultDeviceCooldown * time.Second
	}
	return time.Duration(t.Cooldown) * time.Second
}

// When an after trigger follows.
const (
	AfterSucceeded = "succeeded"
	AfterNotified  = "notified"
)

// MaxChain is how many automations in a row one finishing can start.
const MaxChain = 5

// Validate checks a trigger can be watched.
func (t *Trigger) Validate() error {
	if t == nil {
		return nil
	}
	switch t.Kind {
	case TriggerPage, TriggerFeed:
		u, err := url.Parse(strings.TrimSpace(t.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("trigger url must be an http or https link")
		}
	case TriggerAfter:
		if strings.TrimSpace(t.AutomationID) == "" {
			return errors.New("an after trigger needs the automation it follows")
		}
		if t.When != "" && t.When != AfterSucceeded && t.When != AfterNotified {
			return errors.New("an after trigger's when is succeeded or notified")
		}
	case TriggerDevice:
		switch t.Connector {
		case "homeassistant":
			domain, name, ok := strings.Cut(t.Device, ".")
			if !ok || domain == "" || name == "" || strings.ContainsAny(t.Device, "/?# ") {
				return errors.New("a Home Assistant device is an entity such as binary_sensor.front_door_visitor")
			}
		case "reolink":
			// What a Reolink camera detects (#667), on a hub's channel with @, such as person@1 (#1333).
			if !ReolinkDevice(t.Device, "person", "vehicle", "animal", "motion", "doorbell") {
				return errors.New("a Reolink camera's device is person, vehicle, animal, motion, or doorbell, with @1 for a hub's channel 1")
			}
		case CameraFrigate:
			// What Frigate sees in a camera or zone (#1309).
			if !frigateDevice(t.Device, true) {
				return errors.New("a Frigate device is a camera or zone and what it sees there, such as driveway/person")
			}
		case "sonarr", "radarr", "lidarr":
			// What Sonarr, Radarr, or Lidarr did (#1309).
			what, ok := strings.CutPrefix(t.Device, t.Connector+"/")
			if !ok || !slices.Contains([]string{"ready", "downloading", "failed", "problem"}, what) {
				return fmt.Errorf("a %s device is %s/ready, %s/downloading, %s/failed, or %s/problem", t.Connector, t.Connector, t.Connector, t.Connector, t.Connector)
			}
		case "jellyfin", "plex":
			// Something playing, anywhere or in one app (#1309).
			if app, ok := strings.CutPrefix(t.Device, t.Connector+"/playing"); !ok || app != "" && (len(app) < 2 || app[0] != '/' || len(app) > 301 || strings.ContainsAny(app[1:], "/?# ")) {
				return fmt.Errorf("a device for %s is %[1]s/playing, or that and an app's ID, such as %[1]s/playing/3f2a", t.Connector)
			}
		case "seerr":
			if t.Device != "seerr/request" {
				return errors.New("the device for Seerr is seerr/request")
			}
		case ConnectorPlugin:
			// Something a plugin or other tool source says happened (#587).
			if _, _, ok := t.PluginEvent(); !ok {
				return errors.New("a plugin's event is the tool source and the event's name, such as weather-station/rain.started")
			}
			if raw, err := json.Marshal(t.Arguments); err != nil || len(raw) > maxEventArguments {
				return errors.New("what the event asks for is too long")
			}
		default:
			return fmt.Errorf("unsupported device connector %q", t.Connector)
		}
		if t.Cooldown < 0 || t.Cooldown > MaxDeviceCooldown {
			return fmt.Errorf("a device trigger's cooldown is 0 to %d seconds", MaxDeviceCooldown)
		}
	case TriggerWebhook:
		if t.URL != "" || t.Path != "" {
			return errors.New("a webhook trigger has no url or path; its link is made for it")
		}
	case TriggerFolder:
		if strings.TrimSpace(t.Path) == "" {
			return errors.New("trigger path is required for a folder")
		}
		if _, err := SaveFolderPath(t.Path); err != nil {
			return errors.New("trigger path must be a full path in your home folder, such as ~/Documents/Invoices")
		}
	default:
		return fmt.Errorf("unsupported trigger kind %q", t.Kind)
	}
	return nil
}

// Target is what a trigger watches: its link or its path.
func (t Trigger) Target() string {
	if t.Kind == TriggerFolder {
		return t.Path
	}
	return t.URL
}

// Watcher checks a trigger: whether what it watches changed since state,
// what changed, and the state to keep. The first check has no state, keeps
// what it found, and isn't a change.
type Watcher interface {
	Check(ctx context.Context, trigger Trigger, state []byte) (Found, []byte, error)
}

// Found is what a check found.
type Found struct {
	Changed bool
	// Chain is how many automations in a row led to this run, for one
	// started by an after trigger.
	Chain int
	// Summary is what changed, for the run: lines added and removed on a
	// page, or a feed's new posts.
	Summary string
	// Sighting is the animal an alert's camera saw (#1508).
	Sighting *Sighting
}

type changeKey struct{}

// WithChange gives the run what its trigger found.
func WithChange(ctx context.Context, c Found) context.Context {
	return context.WithValue(ctx, changeKey{}, c)
}

// ChangeNote is the text added to a run's prompt about what its trigger
// found, or "" when it wasn't started by one.
func ChangeNote(ctx context.Context) string {
	c, ok := ctx.Value(changeKey{}).(Found)
	if !ok || !c.Changed || strings.TrimSpace(c.Summary) == "" {
		return ""
	}
	return "This run was started because something changed since the last check:\n\n" + c.Summary
}

// WatchNote is the text added to a run's prompt when it wasn't started by a
// change, such as by Run now: what the trigger watches, so the run can
// look itself instead of guessing (#460). It's "" for triggers that bring
// their own data, and for none.
func WatchNote(t *Trigger) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case TriggerPage:
		return "This run was started by hand, not by a change. The page this automation watches is " + t.URL + ". Open it to answer."
	case TriggerFeed:
		return "This run was started by hand, not by a change. The feed this automation watches is " + t.URL + ". Read it to answer."
	case TriggerFolder:
		return "This run was started by hand, not by a change. The folder this automation watches is " + t.Path + "."
	}
	return ""
}

// maxSummaryLines keeps what changed short enough for a small model.
const maxSummaryLines = 40

type pageState struct {
	Hash  string   `json:"hash"`
	Lines []string `json:"lines"`
}

// CheckPage compares a page's readable text with the last check's.
func CheckPage(text string, state []byte) (Found, []byte, error) {
	lines := pageLines(text)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	next := pageState{Hash: hex.EncodeToString(sum[:]), Lines: lines}
	raw, err := json.Marshal(next)
	if err != nil {
		return Found{}, nil, err
	}
	var prev pageState
	if len(state) == 0 || json.Unmarshal(state, &prev) != nil || prev.Hash == "" {
		return Found{}, raw, nil
	}
	if prev.Hash == next.Hash {
		return Found{}, raw, nil
	}
	return Found{Changed: true, Summary: lineDiff(prev.Lines, lines)}, raw, nil
}

func pageLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// lineDiff lists lines added and removed, as a set: pages reflow, so line
// order matters less than what's new.
func lineDiff(before, after []string) string {
	had := map[string]int{}
	for _, l := range before {
		had[l]++
	}
	has := map[string]int{}
	for _, l := range after {
		has[l]++
	}
	var b strings.Builder
	n := 0
	for _, l := range after {
		if had[l] > 0 {
			had[l]--
			continue
		}
		if n < maxSummaryLines {
			b.WriteString("+ " + l + "\n")
		}
		n++
	}
	for _, l := range before {
		if has[l] > 0 {
			has[l]--
			continue
		}
		if n < maxSummaryLines {
			b.WriteString("- " + l + "\n")
		}
		n++
	}
	if n > maxSummaryLines {
		fmt.Fprintf(&b, "(and %d more lines)\n", n-maxSummaryLines)
	}
	return strings.TrimSpace(b.String())
}

type feedState struct {
	Seen []string `json:"seen"`
}

// maxSeen is how many post ids a feed remembers.
const maxSeen = 500

type feedItem struct {
	ID, Title, Link string
}

// CheckFeed finds posts in an RSS or Atom feed it hasn't seen before.
func CheckFeed(body []byte, state []byte) (Found, []byte, error) {
	items, err := parseFeed(body)
	if err != nil {
		return Found{}, nil, err
	}
	var prev feedState
	first := len(state) == 0 || json.Unmarshal(state, &prev) != nil
	seen := map[string]bool{}
	for _, id := range prev.Seen {
		seen[id] = true
	}
	var fresh []feedItem
	next := feedState{}
	for _, it := range items {
		if !seen[it.ID] {
			fresh = append(fresh, it)
		}
		next.Seen = append(next.Seen, it.ID)
	}
	// Keep older ids too, so a post that drops off and comes back isn't new.
	for _, id := range prev.Seen {
		if len(next.Seen) >= maxSeen {
			break
		}
		if !containsString(next.Seen, id) {
			next.Seen = append(next.Seen, id)
		}
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return Found{}, nil, err
	}
	if first || len(fresh) == 0 {
		return Found{}, raw, nil
	}
	var b strings.Builder
	for i, it := range fresh {
		if i == maxSummaryLines {
			fmt.Fprintf(&b, "(and %d more posts)\n", len(fresh)-i)
			break
		}
		title := it.Title
		if title == "" {
			title = it.Link
		}
		b.WriteString("- " + title)
		if it.Link != "" && it.Link != title {
			b.WriteString(" (" + it.Link + ")")
		}
		b.WriteString("\n")
	}
	return Found{Changed: true, Summary: "New posts:\n" + strings.TrimSpace(b.String())}, raw, nil
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// parseFeed reads RSS 2.0 or Atom.
func parseFeed(body []byte) ([]feedItem, error) {
	var doc struct {
		XMLName xml.Name
		Channel struct {
			Items []struct {
				GUID  string `xml:"guid"`
				Title string `xml:"title"`
				Link  string `xml:"link"`
			} `xml:"item"`
		} `xml:"channel"`
		Entries []struct {
			ID    string `xml:"id"`
			Title string `xml:"title"`
			Links []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("not an RSS or Atom feed")
	}
	var out []feedItem
	switch strings.ToLower(doc.XMLName.Local) {
	case "rss":
		for _, it := range doc.Channel.Items {
			id := firstNonBlank(it.GUID, it.Link, it.Title)
			if id != "" {
				out = append(out, feedItem{ID: id, Title: strings.TrimSpace(it.Title), Link: strings.TrimSpace(it.Link)})
			}
		}
	case "feed":
		for _, e := range doc.Entries {
			link := ""
			for _, l := range e.Links {
				if l.Rel == "" || l.Rel == "alternate" {
					link = l.Href
					break
				}
			}
			id := firstNonBlank(e.ID, link, e.Title)
			if id != "" {
				out = append(out, feedItem{ID: id, Title: strings.TrimSpace(e.Title), Link: strings.TrimSpace(link)})
			}
		}
	default:
		return nil, errors.New("not an RSS or Atom feed")
	}
	return out, nil
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
