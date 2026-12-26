package connectors

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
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
	Media    string   `json:"MediaType"`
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

// jellyfinPlaying are the movies and episodes playing now. Music doesn't
// count: nobody wants the lights down for it.
func jellyfinPlaying(ctx context.Context, c *http.Client, cred Credential) ([]mediaSession, error) {
	var list []struct {
		User    string        `json:"UserName"`
		Device  string        `json:"DeviceName"`
		ID      string        `json:"DeviceId"`
		Playing *jellyfinItem `json:"NowPlayingItem"`
		State   struct {
			Paused bool `json:"IsPaused"`
		} `json:"PlayState"`
	}
	if err := jellyfinGet(ctx, c, cred, "/Sessions", nil, &list); err != nil {
		return nil, err
	}
	var out []mediaSession
	for _, s := range list {
		if s.Playing != nil && s.Playing.Media != "Audio" && s.Playing.Media != "Photo" {
			out = append(out, mediaSession{user: s.User, device: s.Device, id: s.ID, title: s.Playing.name(), paused: s.State.Paused})
		}
	}
	return out, nil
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
	return map[string]any{"recently_added": added, "playing_now": playingNow(playing), "movies": counts.Movies, "shows": counts.Shows, "episodes": counts.Episodes}, nil
}

// jellyfinDevices are what automations can wait for: anything playing, and
// each app that can play, seen in the last months.
func jellyfinDevices(ctx context.Context, c *http.Client, cred Credential) []Device {
	out := []Device{mediaDevice("jellyfin", "", "Jellyfin, anywhere")}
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
		if len(d.Can.Play) == 0 || time.Since(d.Last) > 90*24*time.Hour || !mediaID(d.ID) {
			continue
		}
		name := d.Custom
		if name == "" {
			name = d.Name
		}
		out = append(out, mediaDevice("jellyfin", d.ID, fmt.Sprintf("Jellyfin on %s (%s)", clip(name, 60), clip(d.App, 40))))
	}
	return out
}
