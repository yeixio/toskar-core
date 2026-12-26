package connectors

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/tools"
)

// Plex is a Plex media server on the person's network (#1309), for the same
// things as Jellyfin. Toskar talks to the server alone, never to plex.tv.
type Plex struct{}

func (Plex) ID() string   { return "plex" }
func (Plex) Name() string { return "Plex" }
func (Plex) Description() string {
	return "Your movies and shows: what you have, what's new, and what to watch, and automations that start when something plays."
}
func (Plex) Scopes() string {
	return "A Plex token can do what your Plex account can. Toskar only reads with it, from your own server, and never sends it to plex.tv."
}

func (Plex) Fields() []Field {
	return []Field{
		{Key: "url", Label: "Plex address", Placeholder: "192.168.1.20:32400",
			Help: "The address of the computer Plex Media Server runs on. Without a port, Toskar tries Plex's own, 32400."},
		{Key: "key", Label: "Plex token", Secret: true,
			Help: "In Plex in your browser, open any movie, choose ⋯, Get Info, then View XML. Copy the whole address of the page that opens and paste it here: Toskar takes the token at its end."},
	}
}

var plexApp = localApp{name: "Plex", port: "32400", where: "Get Info › View XML"}

func plexGet(ctx context.Context, c *http.Client, cred Credential, path string, query url.Values, out any) error {
	return plexApp.call(ctx, c, http.MethodGet, cred["url"]+path, query, map[string]string{"X-Plex-Token": cred["key"]}, nil, out)
}

// plexToken is the token in what was pasted: the token itself, or the
// address of a page that has it.
func plexToken(pasted string) string {
	pasted = strings.TrimSpace(pasted)
	if _, token, ok := strings.Cut(pasted, "X-Plex-Token="); ok {
		token, _, _ = strings.Cut(token, "&")
		return token
	}
	return pasted
}

func (Plex) Check(ctx context.Context, c *http.Client, cred Credential) (string, error) {
	cred["key"] = plexToken(cred["key"])
	return plexApp.find(cred, func() (string, error) {
		// What it says without a token, so the token goes only to a Plex
		// server.
		var id struct {
			In struct {
				Machine string `json:"machineIdentifier"`
			} `json:"MediaContainer"`
		}
		if err := plexApp.call(ctx, c, http.MethodGet, cred["url"]+"/identity", nil, nil, nil, &id); err != nil || id.In.Machine == "" {
			return "", plexApp.unreachable()
		}
		var root struct {
			In struct {
				Name    string `json:"friendlyName"`
				Version string `json:"version"`
			} `json:"MediaContainer"`
		}
		if err := plexGet(ctx, c, cred, "/", nil, &root); err != nil {
			return "", err
		}
		// 1.43.6.11212-fa660d0cd is 1.43.6 to people.
		version, _, _ := strings.Cut(root.In.Version, "-")
		if parts := strings.Split(version, "."); len(parts) > 3 {
			version = strings.Join(parts[:3], ".")
		}
		return strings.TrimSpace(clip(root.In.Name, 40) + " " + clip(version, 20)), nil
	})
}

// plexItem is a movie, show, season, or episode.
type plexItem struct {
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Year     int     `json:"year"`
	Show     string  `json:"grandparentTitle"`
	Parent   string  `json:"parentTitle"`
	Season   *int    `json:"parentIndex"`
	Episode  *int    `json:"index"`
	Episodes int     `json:"leafCount"`
	Millis   int64   `json:"duration"`
	Rating   float64 `json:"rating"`
	Audience float64 `json:"audienceRating"`
	Summary  string  `json:"summary"`
	Genres   []struct {
		Tag string `json:"tag"`
	} `json:"Genre"`
	User struct {
		Name string `json:"title"`
	} `json:"User"`
	Player struct {
		ID      string `json:"machineIdentifier"`
		Name    string `json:"title"`
		Product string `json:"product"`
		State   string `json:"state"`
	} `json:"Player"`
}

func (i plexItem) name() string {
	switch i.Type {
	case "episode":
		var e *arrEpisode
		if i.Season != nil && i.Episode != nil {
			e = &arrEpisode{Season: *i.Season, Episode: *i.Episode, Title: i.Title}
		}
		return episodeName(&arrTitle{Title: i.Show}, e)
	case "season":
		return clip(i.Parent, 100) + ", " + clip(i.Title, 60)
	}
	return arrTitle{Title: i.Title, Year: i.Year}.name()
}

func (i plexItem) view() map[string]any {
	out := map[string]any{"title": i.name(), "type": i.Type}
	if i.Episodes > 0 {
		out["episodes"] = i.Episodes
	}
	if i.Millis > 0 {
		out["minutes"] = int(time.Duration(i.Millis) * time.Millisecond / time.Minute)
	}
	if r := cmp.Or(i.Audience, i.Rating); r > 0 {
		out["rating"] = r
	}
	genres := []string{}
	for _, g := range i.Genres[:min(len(i.Genres), 4)] {
		genres = append(genres, g.Tag)
	}
	if len(genres) > 0 {
		out["genres"] = strings.Join(genres, ", ")
	}
	if i.Summary != "" {
		out["about"] = clip(i.Summary, 200)
	}
	return out
}

// video reports a movie or something of a show, not music or a photo.
func (i plexItem) video() bool {
	switch i.Type {
	case "movie", "show", "season", "episode":
		return true
	}
	return false
}

// plexPage is a list of items as Plex answers it.
type plexPage struct {
	In struct {
		Total int        `json:"totalSize"`
		Items []plexItem `json:"Metadata"`
	} `json:"MediaContainer"`
}

// plexPlaying are the movies and episodes playing now.
func plexPlaying(ctx context.Context, c *http.Client, cred Credential) ([]mediaSession, error) {
	var page plexPage
	if err := plexGet(ctx, c, cred, "/status/sessions", nil, &page); err != nil {
		return nil, err
	}
	var out []mediaSession
	for _, i := range page.In.Items {
		if i.video() || i.Type == "clip" {
			out = append(out, mediaSession{user: i.User.Name, device: cmp.Or(i.Player.Name, i.Player.Product), id: i.Player.ID, title: i.name(), paused: i.Player.State == "paused"})
		}
	}
	return out, nil
}

func (Plex) Tools() []Tool {
	return []Tool{{
		Def: tools.Definition{ID: "plex.library", Name: "Check Plex", Capability: "plex", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Prefetch: true,
			Description: "The user's own movies and shows in Plex: what was added lately, how many there are, and what's playing now. \"title\" looks one up: whether they have it. \"genre\", such as Comedy, suggests some to watch from their library, with length and rating.",
			Schema:      `{"title":"string","genre":"string"}`},
		Run: plexLibrary,
	}}
}

// plexSection is a library, such as Movies.
type plexSection struct {
	Key  string `json:"key"`
	Type string `json:"type"`
}

func plexLibrary(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	size := func(n int) url.Values {
		return url.Values{"X-Plex-Container-Start": {"0"}, "X-Plex-Container-Size": {fmt.Sprint(n)}}
	}
	if title := str(args, "title"); title != "" {
		var found struct {
			In struct {
				Hubs []struct {
					Items []plexItem `json:"Metadata"`
				} `json:"Hub"`
			} `json:"MediaContainer"`
		}
		if err := plexGet(ctx, c, cred, "/hubs/search", url.Values{"query": {title}, "limit": {"10"}}, &found); err != nil {
			return nil, err
		}
		out := []any{}
		for _, h := range found.In.Hubs {
			for _, i := range h.Items {
				if i.video() && len(out) < 10 {
					out = append(out, i.view())
				}
			}
		}
		return map[string]any{"found": out}, nil
	}
	var libraries struct {
		In struct {
			Sections []plexSection `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := plexGet(ctx, c, cred, "/library/sections", nil, &libraries); err != nil {
		return nil, err
	}
	if genre := str(args, "genre"); genre != "" {
		return plexGenre(ctx, c, cred, libraries.In.Sections, genre, size)
	}
	// 1 is a movie in Plex's lists, 2 a show, and 4 an episode.
	counts := map[string]int{}
	for _, s := range libraries.In.Sections {
		kinds := map[string]string{"movies": "1"}
		if s.Type == "show" {
			kinds = map[string]string{"shows": "2", "episodes": "4"}
		} else if s.Type != "movie" {
			continue
		}
		for name, kind := range kinds {
			q := size(0)
			q.Set("type", kind)
			var page plexPage
			if err := plexGet(ctx, c, cred, "/library/sections/"+url.PathEscape(s.Key)+"/all", q, &page); err != nil {
				return nil, err
			}
			counts[name] += page.In.Total
		}
	}
	var added plexPage
	if err := plexGet(ctx, c, cred, "/library/recentlyAdded", size(30), &added); err != nil {
		return nil, err
	}
	recent := []any{}
	for _, i := range added.In.Items {
		if i.video() && len(recent) < 10 {
			recent = append(recent, i.view())
		}
	}
	playing, err := plexPlaying(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	return map[string]any{"recently_added": recent, "playing_now": playingNow(playing), "movies": counts["movies"], "shows": counts["shows"], "episodes": counts["episodes"]}, nil
}

// plexGenre picks from the libraries that have genre, in any order.
func plexGenre(ctx context.Context, c *http.Client, cred Credential, sections []plexSection, genre string, size func(int) url.Values) (map[string]any, error) {
	picks := []any{}
	matched := 0
	for _, s := range sections {
		if s.Type != "movie" && s.Type != "show" {
			continue
		}
		base := "/library/sections/" + url.PathEscape(s.Key)
		var genres struct {
			In struct {
				List []struct {
					Key   string `json:"key"`
					Title string `json:"title"`
				} `json:"Directory"`
			} `json:"MediaContainer"`
		}
		if err := plexGet(ctx, c, cred, base+"/genre", nil, &genres); err != nil {
			return nil, err
		}
		for _, g := range genres.In.List {
			if !strings.EqualFold(g.Title, genre) {
				continue
			}
			q := size(5)
			q.Set("genre", g.Key)
			q.Set("sort", "random")
			var page plexPage
			if err := plexGet(ctx, c, cred, base+"/all", q, &page); err != nil {
				return nil, err
			}
			matched += page.In.Total
			for _, i := range page.In.Items {
				picks = append(picks, i.view())
			}
			break
		}
	}
	if len(picks) == 0 {
		return nil, fmt.Errorf("nothing in Plex has the genre %q; its genres are named as Plex shows them", clip(genre, 60))
	}
	return map[string]any{"suggestions": picks, "matched": matched}, nil
}

// plexDevices are what automations can wait for: anything playing, and each
// app that has used the server, newest first.
func plexDevices(ctx context.Context, c *http.Client, cred Credential) []Device {
	out := []Device{mediaDevice("plex", "", "Plex, anywhere")}
	var page struct {
		In struct {
			List []struct {
				Name     string `json:"name"`
				ID       string `json:"clientIdentifier"`
				Platform string `json:"platform"`
			} `json:"Device"`
		} `json:"MediaContainer"`
	}
	// A server that's off doesn't hide the other services' devices.
	if err := plexGet(ctx, c, cred, "/devices", nil, &page); err != nil {
		return out
	}
	for k := len(page.In.List) - 1; k >= 0 && len(out) <= maxPlexApps; k-- {
		d := page.In.List[k]
		if d.Name == "" || !mediaID(d.ID) {
			continue
		}
		name := "Plex on " + clip(d.Name, 60)
		if d.Platform != "" && !strings.EqualFold(d.Platform, d.Name) {
			name += " (" + clip(d.Platform, 40) + ")"
		}
		out = append(out, mediaDevice("plex", d.ID, name))
	}
	return out
}

// maxPlexApps is how many apps are listed: Plex keeps every browser that
// ever opened it.
const maxPlexApps = 30
