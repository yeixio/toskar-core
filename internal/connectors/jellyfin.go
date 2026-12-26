package connectors

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/tools"
)

// Jellyfin is a Jellyfin media server (#1309): what's in it, what's new,
// and what's playing, and automations that start when something plays.
type Jellyfin struct{}

func (Jellyfin) ID() string   { return "jellyfin" }
func (Jellyfin) Name() string { return "Jellyfin" }
func (Jellyfin) Description() string {
	return "Your movies and shows: what you have, what's new, and what to watch, and automations that start when something plays."
}
func (Jellyfin) Scopes() string {
	return "A Jellyfin API key can do everything there. Toskar only reads with it. Make one for Toskar in Jellyfin under Dashboard › API Keys."
}

func (Jellyfin) Fields() []Field {
	return []Field{
		{Key: "url", Label: "Jellyfin address", Placeholder: "192.168.1.20:8096",
			Help: "The address you open Jellyfin at. Without a port, Toskar tries Jellyfin's own, 8096."},
		{Key: "key", Label: "API key", Secret: true},
	}
}

var jellyfinApp = localApp{name: "Jellyfin", port: "8096", where: "Dashboard › API Keys"}

func jellyfinGet(ctx context.Context, c *http.Client, cred Credential, path string, query url.Values, out any) error {
	// The key goes between quotes, so one with a quote in it isn't a key.
	if strings.ContainsAny(cred["key"], "\"\r\n") {
		return jellyfinApp.refused()
	}
	header := map[string]string{"Authorization": `MediaBrowser Token="` + cred["key"] + `"`}
	return jellyfinApp.call(ctx, c, http.MethodGet, cred["url"]+path, query, header, nil, out)
}

func (Jellyfin) Check(ctx context.Context, c *http.Client, cred Credential) (string, error) {
	return jellyfinApp.find(cred, func() (string, error) {
		// Its public page says what it is without a key.
		var info struct {
			Product string `json:"ProductName"`
			Name    string `json:"ServerName"`
			Version string `json:"Version"`
		}
		if err := jellyfinGet(ctx, c, cred, "/System/Info/Public", nil, &info); err != nil {
			return "", err
		}
		if info.Product != "Jellyfin Server" {
			return "", jellyfinApp.another(info.Product)
		}
		if err := jellyfinGet(ctx, c, cred, "/System/Info", nil, nil); err != nil {
			return "", err
		}
		return strings.TrimSpace(clip(info.Name, 40) + " " + clip(info.Version, 20)), nil
	})
}

// jellyfinItem is a movie, show, or episode.
type jellyfinItem struct {
	Name     string   `json:"Name"`
	Type     string   `json:"Type"`
	Year     int      `json:"ProductionYear"`
	Series   string   `json:"SeriesName"`
	Season   *int     `json:"ParentIndexNumber"`
	Episode  *int     `json:"IndexNumber"`
	Ticks    int64    `json:"RunTimeTicks"`
	Rating   float64  `json:"CommunityRating"`
	Genres   []string `json:"Genres"`
	Overview string   `json:"Overview"`
}

func (i jellyfinItem) name() string {
	if i.Series != "" {
		var e *arrEpisode
		if i.Season != nil && i.Episode != nil {
			e = &arrEpisode{Season: *i.Season, Episode: *i.Episode, Title: i.Name}
		}
		return episodeName(&arrTitle{Title: i.Series}, e)
	}
	return arrTitle{Title: i.Name, Year: i.Year}.name()
}

func (i jellyfinItem) view() map[string]any {
	out := map[string]any{"title": i.name(), "type": strings.ToLower(i.Type)}
	if i.Ticks > 0 {
		out["minutes"] = int(time.Duration(i.Ticks) * 100 / time.Minute)
	}
	if i.Rating > 0 {
		out["rating"] = i.Rating
	}
	if len(i.Genres) > 0 {
		out["genres"] = strings.Join(i.Genres[:min(len(i.Genres), 4)], ", ")
	}
	if i.Overview != "" {
		out["about"] = clip(i.Overview, 200)
	}
	return out
}

// jellyfinSession is an app signed in to the server, and what it plays.
type jellyfinSession struct {
	User    string        `json:"UserName"`
	Device  string        `json:"DeviceName"`
	ID      string        `json:"DeviceId"`
	Playing *jellyfinItem `json:"NowPlayingItem"`
	State   struct {
		Paused bool `json:"IsPaused"`
	} `json:"PlayState"`
}

// line is who watches what, in words.
func (s jellyfinSession) line() string {
	verb := "is playing"
	if s.State.Paused {
		verb = "paused"
	}
	who := clip(s.User, 60)
	if who == "" {
		who = "Someone"
	}
	return fmt.Sprintf("%s %s %s on %s", who, verb, s.Playing.name(), clip(s.Device, 60))
}

// jellyfinPlaying are the sessions playing something now.
func jellyfinPlaying(ctx context.Context, c *http.Client, cred Credential) ([]jellyfinSession, error) {
	var list []jellyfinSession
	if err := jellyfinGet(ctx, c, cred, "/Sessions", nil, &list); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(s jellyfinSession) bool { return s.Playing == nil }), nil
}

func (Jellyfin) Tools() []Tool {
	return []Tool{{
		Def: tools.Definition{ID: "jellyfin.library", Name: "Check Jellyfin", Capability: "jellyfin", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Prefetch: true,
			Description: "The user's own movies and shows in Jellyfin: what was added lately, how many there are, and what's playing now. \"title\" looks one up: whether they have it. \"genre\", such as Comedy, suggests some to watch from their library, with length and rating.",
			Schema:      `{"title":"string","genre":"string"}`},
		Run: jellyfinLibrary,
	}}
}

func jellyfinLibrary(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	items := func(q url.Values) ([]any, int, error) {
		q.Set("recursive", "true")
		q.Set("enableImages", "false")
		q.Set("limit", "10")
		var page struct {
			Items []jellyfinItem `json:"Items"`
			Total int            `json:"TotalRecordCount"`
		}
		if err := jellyfinGet(ctx, c, cred, "/Items", q, &page); err != nil {
			return nil, 0, err
		}
		out := make([]any, 0, len(page.Items))
		for _, i := range page.Items {
			out = append(out, i.view())
		}
		return out, page.Total, nil
	}
	const about = "Genres,Overview"
	if title := str(args, "title"); title != "" {
		found, total, err := items(url.Values{"searchTerm": {title}, "includeItemTypes": {"Movie,Series,Episode"}, "fields": {about}})
		if err != nil {
			return nil, err
		}
		return map[string]any{"found": found, "matched": total}, nil
	}
	if genre := str(args, "genre"); genre != "" {
		found, total, err := items(url.Values{"genres": {genre}, "includeItemTypes": {"Movie,Series"}, "sortBy": {"Random"}, "fields": {about}})
		if err != nil {
			return nil, err
		}
		if total == 0 {
			return nil, fmt.Errorf("nothing in Jellyfin has the genre %q; its genres are named as Jellyfin shows them", clip(genre, 60))
		}
		return map[string]any{"suggestions": found, "matched": total}, nil
	}
	added, _, err := items(url.Values{"includeItemTypes": {"Movie,Episode"}, "sortBy": {"DateCreated"}, "sortOrder": {"Descending"}})
	if err != nil {
		return nil, err
	}
	var counts struct {
		Movies   int `json:"MovieCount"`
		Shows    int `json:"SeriesCount"`
		Episodes int `json:"EpisodeCount"`
	}
	if err := jellyfinGet(ctx, c, cred, "/Items/Counts", nil, &counts); err != nil {
		return nil, err
	}
	playing, err := jellyfinPlaying(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	now := []string{}
	for _, s := range playing {
		now = append(now, s.line())
	}
	return map[string]any{"recently_added": added, "playing_now": now, "movies": counts.Movies, "shows": counts.Shows, "episodes": counts.Episodes}, nil
}

// jellyfinAny is the device that's on while anything plays, wherever it is.
const jellyfinAny = "jellyfin/playing"

// jellyfinDevices are what automations can wait for: anything playing, and
// each app that can play, seen in the last months.
func jellyfinDevices(ctx context.Context, c *http.Client, cred Credential) []Device {
	out := []Device{{Connector: "jellyfin", Device: jellyfinAny, Name: "Jellyfin, anywhere", Kind: KindSensor, State: "off"}}
	var page struct {
		Items []struct {
			Name   string    `json:"Name"`
			Custom string    `json:"CustomName"`
			ID     string    `json:"Id"`
			App    string    `json:"AppName"`
			Last   time.Time `json:"DateLastActivity"`
			Can    struct {
				Play []string `json:"PlayableMediaTypes"`
			} `json:"Capabilities"`
		} `json:"Items"`
	}
	// A server that's off doesn't hide the other services' devices.
	if err := jellyfinGet(ctx, c, cred, "/Devices", nil, &page); err != nil {
		return out
	}
	for _, d := range page.Items {
		if len(d.Can.Play) == 0 || time.Since(d.Last) > 90*24*time.Hour || d.ID == "" || len(d.ID) > 300 || strings.ContainsAny(d.ID, "/?# ") {
			continue
		}
		name := d.Custom
		if name == "" {
			name = d.Name
		}
		out = append(out, Device{Connector: "jellyfin", Device: jellyfinAny + "/" + d.ID, Name: fmt.Sprintf("Jellyfin on %s (%s)", clip(name, 60), clip(d.App, 40)), Kind: KindSensor, State: "off"})
	}
	return out
}

// jellyfinPoll is how often a watch asks what's playing: often enough for
// lights to dim as a film starts.
var jellyfinPoll = 4 * time.Second

// jellyfinState is a device's state and what's said of it.
type jellyfinState struct{ state, line string }

// jellyfinStates are the watched devices' states: on, paused, or off.
func jellyfinStates(playing []jellyfinSession, devices []string) map[string]jellyfinState {
	out := map[string]jellyfinState{}
	for _, d := range devices {
		out[d] = jellyfinState{state: "off"}
	}
	for _, s := range playing {
		now := jellyfinState{"on", s.line()}
		if s.State.Paused {
			now.state = "paused"
		}
		for _, d := range []string{jellyfinAny, jellyfinAny + "/" + s.ID} {
			// Of several, one that plays counts over one that's paused.
			if had, watched := out[d]; watched && (had.state == "off" || now.state == "on" && had.state == "paused") {
				out[d] = now
			}
		}
	}
	return out
}

// jellyfinWatch tells onChange as devices start, pause, and stop playing.
// One that stops counts only when it's still stopped the next time, so the
// moment between two episodes doesn't bring the lights up.
func jellyfinWatch(ctx context.Context, c *http.Client, cred Credential, devices []string, onChange func(DeviceChange)) error {
	var before map[string]jellyfinState
	stopping := map[string]bool{}
	tick := time.NewTicker(jellyfinPoll)
	defer tick.Stop()
	for {
		playing, err := jellyfinPlaying(ctx, c, cred)
		if err != nil {
			return err
		}
		now := jellyfinStates(playing, devices)
		if before == nil {
			before = now // what plays already isn't news
		}
		for _, d := range devices {
			from, to := before[d], now[d]
			if from.state == to.state {
				delete(stopping, d)
				before[d] = to
				continue
			}
			if to.state == "off" {
				if !stopping[d] {
					stopping[d] = true
					continue
				}
				to.line = "It stopped. Before that: " + from.line
			}
			delete(stopping, d)
			before[d] = to
			onChange(DeviceChange{Device: d, From: from.state, To: to.state, At: time.Now(), Detail: to.line})
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// Seerr takes a household's requests for movies and shows (#1309): what's
// waiting for an answer, and approving or declining it. It's the app
// Overseerr and Jellyseerr became, and their API is the same.
type Seerr struct{}

func (Seerr) ID() string   { return "seerr" }
func (Seerr) Name() string { return "Seerr" }
func (Seerr) Description() string {
	return "What people asked for in Seerr, Overseerr, or Jellyseerr: see and answer requests, and automations that start when one comes in."
}
func (Seerr) Scopes() string {
	return "Seerr's API key can do everything there. Toskar reads requests with it, and asks you before it approves or declines one. It's in Seerr under Settings › General."
}

func (Seerr) Fields() []Field {
	return []Field{
		{Key: "url", Label: "Seerr address", Placeholder: "192.168.1.20:5055",
			Help: "The address you open Seerr, Overseerr, or Jellyseerr at. Without a port, Toskar tries its own, 5055."},
		{Key: "key", Label: "API key", Secret: true},
	}
}

var seerrApp = localApp{name: "Seerr", port: "5055", where: "Settings › General"}

func seerrCall(ctx context.Context, c *http.Client, cred Credential, method, path string, query url.Values, out any) error {
	return seerrApp.call(ctx, c, method, cred["url"]+"/api/v1"+path, query, map[string]string{"X-Api-Key": cred["key"]}, nil, out)
}

func (Seerr) Check(ctx context.Context, c *http.Client, cred Credential) (string, error) {
	return seerrApp.find(cred, func() (string, error) {
		var status struct {
			Version string `json:"version"`
		}
		if err := seerrCall(ctx, c, cred, http.MethodGet, "/status", nil, &status); err != nil {
			return "", err
		}
		if status.Version == "" {
			return "", seerrApp.unreachable()
		}
		if err := seerrCall(ctx, c, cred, http.MethodGet, "/request/count", nil, nil); err != nil {
			return "", err
		}
		return "Seerr " + clip(status.Version, 20), nil
	})
}

// seerrRequest is one waiting request, with its title looked up.
type seerrRequest struct {
	ID    int    `json:"id"`
	Type  string `json:"type"`
	Media struct {
		TMDB int `json:"tmdbId"`
	} `json:"media"`
	By struct {
		Name string `json:"displayName"`
	} `json:"requestedBy"`
	Is4K    bool      `json:"is4k"`
	Created time.Time `json:"createdAt"`
	Seasons []struct {
		Number int `json:"seasonNumber"`
	} `json:"seasons"`
	// named is the movie or show.
	named arrTitle
}

// line is a request in words.
func (r seerrRequest) line() string {
	out := r.named.name()
	if len(r.Seasons) > 0 {
		nums := []string{}
		for _, s := range r.Seasons {
			nums = append(nums, fmt.Sprint(s.Number))
		}
		out += " season " + strings.Join(nums, ", ")
	}
	if r.Is4K {
		out += " in 4K"
	}
	if r.By.Name != "" {
		out += ", asked for by " + clip(r.By.Name, 60)
	}
	return out
}

// seerrPending are the requests waiting for an answer after the one with
// id after, newest first, and how many wait in all.
func seerrPending(ctx context.Context, c *http.Client, cred Credential, after int) ([]seerrRequest, int, error) {
	var page struct {
		Info struct {
			Results int `json:"results"`
		} `json:"pageInfo"`
		Results []seerrRequest `json:"results"`
	}
	q := url.Values{"take": {"20"}, "skip": {"0"}, "filter": {"pending"}, "sort": {"added"}}
	if err := seerrCall(ctx, c, cred, http.MethodGet, "/request", q, &page); err != nil {
		return nil, 0, err
	}
	out := []seerrRequest{}
	for _, r := range page.Results {
		if r.ID <= after {
			continue
		}
		// A request has only its number at TMDB, which Seerr looks up.
		kind := "movie"
		if r.Type == "tv" {
			kind = "tv"
		}
		var t struct {
			Title    string `json:"title"`
			Name     string `json:"name"`
			Released string `json:"releaseDate"`
			Aired    string `json:"firstAirDate"`
		}
		if err := seerrCall(ctx, c, cred, http.MethodGet, fmt.Sprintf("/%s/%d", kind, r.Media.TMDB), nil, &t); err != nil && ctx.Err() != nil {
			return nil, 0, err
		}
		r.named.Title = t.Title + t.Name
		_, _ = fmt.Sscanf(t.Released+t.Aired, "%4d", &r.named.Year)
		if r.named.Title == "" {
			r.named.Title = fmt.Sprintf("%s %d at TMDB", map[string]string{"movie": "Movie", "tv": "Show"}[kind], r.Media.TMDB)
		}
		out = append(out, r)
	}
	return out, page.Info.Results, nil
}

func (Seerr) Tools() []Tool {
	return []Tool{
		{
			Def: tools.Definition{ID: "seerr.requests", Name: "Check Seerr", Capability: "seerr", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Prefetch: true,
				Description: "The movies and shows people asked for in Seerr (or Overseerr or Jellyseerr) that wait for an answer: the title, who asked, and when.",
				Schema:      `{}`},
			Run: func(ctx context.Context, c *http.Client, cred Credential, _ map[string]any) (map[string]any, error) {
				list, total, err := seerrPending(ctx, c, cred, 0)
				if err != nil {
					return nil, err
				}
				out := make([]any, 0, len(list))
				for _, r := range list {
					out = append(out, map[string]any{"title": r.named.name(), "request": r.line(), "asked": arrWhen(r.Created)})
				}
				return map[string]any{"waiting": out, "total": total}, nil
			},
		},
		{
			Def: tools.Definition{ID: "seerr.answer", Name: "Answer a Seerr request", Capability: "seerr", Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAsk,
				Description: "Approve or decline one waiting request in Seerr. \"title\" is the movie's or show's, as seerr.requests gives it, and \"answer\" is approve or decline.",
				Schema:      `{"title":"string","answer":"string"}`},
			Run: seerrAnswer,
		},
	}
}

func seerrAnswer(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	title, answer := str(args, "title"), strings.ToLower(str(args, "answer"))
	if answer != "approve" && answer != "decline" {
		return nil, errors.New("answer is approve or decline")
	}
	list, _, err := seerrPending(ctx, c, cred, 0)
	if err != nil {
		return nil, err
	}
	titles := make([]arrTitle, len(list))
	for i, r := range list {
		titles[i] = r.named
		titles[i].at = i
	}
	found := arrFind(titles, title)
	if len(found) == 0 {
		return nil, fmt.Errorf("nobody's request for %q is waiting in Seerr", clip(title, 100))
	}
	if len(found) > 1 {
		names := []string{}
		for _, t := range found[:min(len(found), 5)] {
			names = append(names, list[t.at].line())
		}
		return nil, fmt.Errorf("%q could be: %s. Ask which one. Two for the same title are answered in Seerr itself", clip(title, 100), strings.Join(names, "; "))
	}
	r := list[found[0].at]
	if err := seerrCall(ctx, c, cred, http.MethodPost, fmt.Sprintf("/request/%d/%s", r.ID, answer), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"answered": r.line(), "answer": answer + "d"}, nil
}

// SeerrRequest is what an automation can wait for: someone asks for
// something that needs an answer.
const SeerrRequest = "request"

func seerrDevices() []Device {
	return []Device{{Connector: "seerr", Device: "seerr/" + SeerrRequest, Name: "Seerr new request", Kind: KindSensor, State: "off"}}
}

// seerrNew are the requests since a watch last read.
func seerrNew(ctx context.Context, c *http.Client, cred Credential) newsReader {
	return func(place newsPlace) ([]newsItem, newsPlace, error) {
		list, _, err := seerrPending(ctx, c, cred, place.event)
		if err != nil {
			return nil, place, err
		}
		slices.Reverse(list)
		var out []newsItem
		for _, r := range list {
			place.event = max(place.event, r.ID)
			out = append(out, newsItem{SeerrRequest, r.line()})
		}
		return out, place, nil
	}
}
