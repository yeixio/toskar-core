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
