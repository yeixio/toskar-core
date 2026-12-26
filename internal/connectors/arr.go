package connectors

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Arr is Sonarr, for TV shows, or Radarr, for movies (#1309). Both have the
// same API, so one connection does either: what's coming, downloading, and
// missing, automations that start when something is ready or goes wrong, and
// a search for what's missing or something new.
type Arr struct{ movies bool }

// Sonarr and Radarr are the two services.
var (
	Sonarr = Arr{}
	Radarr = Arr{movies: true}
)

func (a Arr) ID() string { return strings.ToLower(a.Name()) }
func (a Arr) Name() string {
	if a.movies {
		return "Radarr"
	}
	return "Sonarr"
}

func (a Arr) port() string {
	if a.movies {
		return "7878"
	}
	return "8989"
}

func (a Arr) Description() string {
	if a.movies {
		return "Your movies: what's coming out, downloading, or missing, and automations that start when one is ready."
	}
	return "Your TV shows: what's coming up, downloading, or missing, and automations that start when an episode is ready."
}

func (a Arr) Scopes() string {
	return fmt.Sprintf("%s's API key can do everything there. Toskar reads with it, and asks you before it searches for or adds anything. It's in %s under Settings › General.", a.Name(), a.Name())
}

func (a Arr) Fields() []Field {
	return []Field{
		{Key: "url", Label: a.Name() + " address", Placeholder: "192.168.1.20:" + a.port(),
			Help: fmt.Sprintf("The address you open %s at. Without a port, Toskar tries %s's own, %s.", a.Name(), a.Name(), a.port())},
		{Key: "key", Label: "API key", Secret: true},
	}
}

func (a Arr) unreachable() error {
	return contracts.NewError("ARR_UNREACHABLE", map[string]any{"field": "url", "service": a.Name(), "port": a.port()},
		fmt.Errorf("couldn't reach %s at that address. Check the address, such as 192.168.1.20:%s, and that %s is running", a.Name(), a.port(), a.Name()))
}

func (a Arr) refused() error {
	return contracts.NewError("ARR_KEY", map[string]any{"field": "key", "service": a.Name()},
		fmt.Errorf("%s didn't accept the API key. Copy it again from its Settings › General", a.Name()))
}

// addresses are where the service may be, for the address typed.
func (a Arr) addresses(raw string) ([]string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		// It may have a path of its own behind a proxy, such as nas/sonarr.
		host, path, proxied := strings.Cut(raw, "/")
		if _, _, err := net.SplitHostPort(host); err != nil && !proxied {
			return a.addressesOf("http://"+host+":"+a.port(), "https://"+host, "http://"+host)
		}
		if proxied {
			host += "/" + path
		}
		return a.addressesOf("http://"+host, "https://"+host)
	}
	return a.addressesOf(raw)
}

func (a Arr) addressesOf(list ...string) ([]string, error) {
	for _, s := range list {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, a.unreachable()
		}
	}
	return list, nil
}

func (a Arr) Check(ctx context.Context, c *http.Client, cred Credential) (string, error) {
	typed := cred["url"]
	list, err := a.addresses(typed)
	if err != nil {
		return "", err
	}
	first := err
	for _, base := range list {
		cred["url"] = base
		var status struct {
			App     string `json:"appName"`
			Name    string `json:"instanceName"`
			Version string `json:"version"`
		}
		err := a.call(ctx, c, cred, http.MethodGet, "/system/status", nil, nil, &status)
		if err == nil && status.App == a.Name() {
			return strings.TrimSpace(clip(cmp.Or(status.Name, a.Name()), 40) + " " + clip(status.Version, 20)), nil
		}
		if err == nil {
			// Something else answered: often the other of the two.
			err = a.unreachable()
			if status.App != "" {
				err = contracts.NewError("ARR_OTHER_APP", map[string]any{"field": "url", "service": a.Name(), "other": clip(status.App, 40)},
					fmt.Errorf("that's %s, not %s", clip(status.App, 40), a.Name()))
			}
		}
		// The most telling answer is kept: a refused key, not that
		// nothing was at the next address tried.
		if code, _ := contracts.ErrorCode(err); first == nil || code != "ARR_UNREACHABLE" {
			first = err
		}
		if code, _ := contracts.ErrorCode(err); code != "ARR_UNREACHABLE" {
			break
		}
	}
	cred["url"] = typed
	return "", first
}

// maxArrBody is the largest answer read: a library of thousands of shows
// lists every season and picture address.
const maxArrBody = 64 << 20

// call asks the service's API, with its key in a header.
func (a Arr) call(ctx context.Context, c *http.Client, cred Credential, method, path string, query url.Values, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	u := strings.TrimRight(cred["url"], "/") + "/api/v3" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return a.unreachable()
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Toskar")
	req.Header.Set("X-Api-Key", cred["key"])
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// A redirect takes the key along, so only one on the same host is
	// followed, such as to the service's own base path.
	own := *c
	own.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Host != req.URL.Host || next.URL.Scheme != req.URL.Scheme || len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := own.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return a.unreachable()
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxArrBody+1))
	switch {
	case err != nil:
		return a.unreachable()
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return a.refused()
	case resp.StatusCode >= 500:
		// Such as a look-up while its own search service is down.
		var why struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &why) == nil && why.Message != "" {
			return fmt.Errorf("%s said: %s", a.Name(), clip(why.Message, 300))
		}
		return fmt.Errorf("%s answered %d; its own log says why", a.Name(), resp.StatusCode)
	case resp.StatusCode == http.StatusBadRequest:
		// What's wrong with a title being added, a line for each problem.
		var why []struct {
			Message string `json:"errorMessage"`
		}
		if json.Unmarshal(raw, &why) == nil && len(why) > 0 && why[0].Message != "" {
			return fmt.Errorf("%s said: %s", a.Name(), clip(why[0].Message, 300))
		}
		return fmt.Errorf("%s refused that", a.Name())
	case resp.StatusCode >= 300:
		return a.unreachable() // something else is at that address
	case len(raw) > maxArrBody:
		return fmt.Errorf("%s's answer was over %d MB", a.Name(), maxArrBody>>20)
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return a.unreachable()
	}
	return nil
}

// arrTitle is a show or a movie, as the API gives it.
type arrTitle struct {
	ID        int    `json:"id"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Monitored bool   `json:"monitored"`
	Path      string `json:"path"`
	Quality   int    `json:"qualityProfileId"`
	at        int    // its place in a look-up's answer
	// Status is continuing or ended for a show; announced, inCinemas, or
	// released for a movie.
	Status string `json:"status"`
	// A show's.
	NextAiring *time.Time `json:"nextAiring"`
	Statistics struct {
		Episodes int `json:"episodeCount"`
		Files    int `json:"episodeFileCount"`
	} `json:"statistics"`
	// A movie's.
	HasFile bool `json:"hasFile"`
	// Available is one that's out, as its minimum availability says.
	Available bool       `json:"isAvailable"`
	Cinemas   *time.Time `json:"inCinemas"`
	Digital   *time.Time `json:"digitalRelease"`
	Physical  *time.Time `json:"physicalRelease"`
}

func (t arrTitle) name() string {
	if t.Year > 0 && !strings.HasSuffix(t.Title, fmt.Sprintf("(%d)", t.Year)) {
		return fmt.Sprintf("%s (%d)", clip(t.Title, 200), t.Year)
	}
	return clip(t.Title, 200)
}

// arrEpisode is one of a show's episodes.
type arrEpisode struct {
	Season  int        `json:"seasonNumber"`
	Episode int        `json:"episodeNumber"`
	Title   string     `json:"title"`
	Airs    *time.Time `json:"airDateUtc"`
	HasFile bool       `json:"hasFile"`
	Series  *arrTitle  `json:"series"`
}

// episodeName is an episode as people write it: Severance S02E03 "Who Is
// Alive?".
func episodeName(show *arrTitle, e *arrEpisode) string {
	out := ""
	if show != nil {
		out = clip(show.Title, 200)
	}
	if e != nil {
		out += fmt.Sprintf(" S%02dE%02d", e.Season, e.Episode)
		if e.Title != "" {
			out += fmt.Sprintf(" %q", clip(e.Title, 200))
		}
	}
	return strings.TrimSpace(out)
}

// arrWhen is a time as this computer's clock has it.
func arrWhen(t time.Time) string { return t.Local().Format("Mon 2 Jan 2006 15:04") }

func arrDay(t time.Time) string { return t.Format("Mon 2 Jan 2006") }

const (
	// arrDays is how far ahead what's coming goes. Movies come out
	// further apart.
	arrDays      = 7
	arrMovieDays = 30
	arrMost      = 25
)

// upcoming is what airs or comes out in the next days.
func (a Arr) upcoming(ctx context.Context, c *http.Client, cred Credential) ([]any, error) {
	now := time.Now()
	from, days := now.Add(-time.Duration(now.Hour())*time.Hour), arrDays
	if a.movies {
		days = arrMovieDays
	}
	to := now.AddDate(0, 0, days)
	q := url.Values{"start": {from.UTC().Format(time.RFC3339)}, "end": {to.UTC().Format(time.RFC3339)}}
	out := []any{}
	if a.movies {
		var list []arrTitle
		if err := a.call(ctx, c, cred, http.MethodGet, "/calendar", q, nil, &list); err != nil {
			return nil, err
		}
		for _, m := range list {
			item := map[string]any{"title": m.name(), "downloaded": m.HasFile}
			// The calendar has a movie for any of its dates; the ones in
			// the window are why it's here.
			for name, d := range map[string]*time.Time{"in_cinemas": m.Cinemas, "digital_release": m.Digital, "disc_release": m.Physical} {
				if d != nil && !d.Before(from.AddDate(0, 0, -1)) && d.Before(to) {
					item[name] = arrDay(*d)
				}
			}
			out = append(out, item)
		}
	} else {
		q.Set("includeSeries", "true")
		var list []arrEpisode
		if err := a.call(ctx, c, cred, http.MethodGet, "/calendar", q, nil, &list); err != nil {
			return nil, err
		}
		slices.SortStableFunc(list, func(x, y arrEpisode) int {
			if x.Airs == nil || y.Airs == nil {
				return 0
			}
			return x.Airs.Compare(*y.Airs)
		})
		for _, e := range list {
			item := map[string]any{"episode": episodeName(e.Series, &e), "downloaded": e.HasFile}
			if e.Airs != nil {
				item["airs"] = arrWhen(*e.Airs)
			}
			out = append(out, item)
		}
	}
	return out[:min(len(out), arrMost)], nil
}

// downloading is what's on its way, a download once however many episodes
// are in it, and why one is stuck.
func (a Arr) downloading(ctx context.Context, c *http.Client, cred Credential) ([]any, error) {
	var page struct {
		Records []struct {
			Title    string      `json:"title"`
			Status   string      `json:"status"`
			Tracked  string      `json:"trackedDownloadStatus"`
			State    string      `json:"trackedDownloadState"`
			Error    string      `json:"errorMessage"`
			Left     string      `json:"timeleft"`
			Size     float64     `json:"size"`
			SizeLeft float64     `json:"sizeleft"`
			Download string      `json:"downloadId"`
			Series   *arrTitle   `json:"series"`
			Episode  *arrEpisode `json:"episode"`
			Movie    *arrTitle   `json:"movie"`
			Messages []struct {
				Messages []string `json:"messages"`
			} `json:"statusMessages"`
		} `json:"records"`
	}
	q := url.Values{"page": {"1"}, "pageSize": {"200"}, "includeSeries": {"true"}, "includeEpisode": {"true"}, "includeMovie": {"true"}}
	if err := a.call(ctx, c, cred, http.MethodGet, "/queue", q, nil, &page); err != nil {
		return nil, err
	}
	out := []any{}
	seen := map[string]map[string]any{}
	for _, r := range page.Records {
		if had := seen[r.Download]; r.Download != "" && had != nil {
			n, _ := had["episodes"].(int)
			had["episodes"] = max(n, 1) + 1
			if r.Series != nil && r.Episode != nil {
				had["title"] = fmt.Sprintf("%s season %d", clip(r.Series.Title, 200), r.Episode.Season)
			}
			continue
		}
		item := map[string]any{"status": r.Status}
		switch {
		case r.Movie != nil:
			item["title"] = r.Movie.name()
		case r.Series != nil:
			item["title"] = episodeName(r.Series, r.Episode)
		default:
			item["title"] = clip(r.Title, 200)
		}
		if r.Size > 0 {
			item["percent"] = int(100 * (r.Size - r.SizeLeft) / r.Size)
		}
		if r.Left != "" && r.Left != "00:00:00" {
			item["time_left"] = r.Left
		}
		if r.Tracked == "warning" || r.Tracked == "error" || r.Status == "failed" || r.State == "importBlocked" {
			why := r.Error
			for _, m := range r.Messages {
				if why == "" && len(m.Messages) > 0 {
					why = m.Messages[0]
				}
			}
			item["needs_attention"] = clip(cmp.Or(why, "see its queue"), 300)
		}
		if r.Download != "" {
			seen[r.Download] = item
		}
		if len(out) < arrMost {
			out = append(out, item)
		}
	}
	return out, nil
}

// missing is what's out but not downloaded, newest first, and how many.
func (a Arr) missing(ctx context.Context, c *http.Client, cred Credential) ([]string, int, error) {
	q := url.Values{"page": {"1"}, "pageSize": {"10"}, "sortDirection": {"descending"}, "monitored": {"true"}, "includeSeries": {"true"}}
	names, total := []string{}, 0
	if a.movies {
		// Movies that aren't out yet are listed too, so more are read.
		q.Set("pageSize", "250")
		q.Set("sortKey", "movieMetadata.digitalRelease")
		var page struct {
			Total   int        `json:"totalRecords"`
			Records []arrTitle `json:"records"`
		}
		if err := a.call(ctx, c, cred, http.MethodGet, "/wanted/missing", q, nil, &page); err != nil {
			return nil, 0, err
		}
		total = page.Total
		for _, m := range page.Records {
			if !m.Available {
				total--
			} else if len(names) < 10 {
				names = append(names, m.name())
			}
		}
	} else {
		q.Set("sortKey", "episodes.airDateUtc")
		var page struct {
			Total   int          `json:"totalRecords"`
			Records []arrEpisode `json:"records"`
		}
		if err := a.call(ctx, c, cred, http.MethodGet, "/wanted/missing", q, nil, &page); err != nil {
			return nil, 0, err
		}
		for _, e := range page.Records {
			names = append(names, episodeName(e.Series, &e))
		}
		total = page.Total
	}
	return names, total, nil
}

// problems are what the service says is wrong with itself, such as an
// indexer that's down.
func (a Arr) problems(ctx context.Context, c *http.Client, cred Credential) ([]string, error) {
	var list []struct {
		Source  string `json:"source"`
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := a.call(ctx, c, cred, http.MethodGet, "/health", nil, nil, &list); err != nil {
		return nil, err
	}
	out := []string{}
	for _, h := range list {
		// An update waiting isn't a problem.
		if (h.Type == "warning" || h.Type == "error") && h.Source != "UpdateCheck" {
			out = append(out, clip(h.Message, 300))
		}
	}
	return out, nil
}

// library is every show or movie.
func (a Arr) library(ctx context.Context, c *http.Client, cred Credential) ([]arrTitle, error) {
	path := "/series"
	if a.movies {
		path = "/movie"
	}
	var list []arrTitle
	err := a.call(ctx, c, cred, http.MethodGet, path, nil, nil, &list)
	return list, err
}

// arrKey is a title to compare: its letters and digits, without a leading
// "the", so "marvels agents of shield" finds Marvel's Agents of
// S.H.I.E.L.D.
func arrKey(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "the ")
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, strings.ReplaceAll(s, "&", "and"))
}

// arrFind are the titles a name fits: the ones it is exactly, with or
// without the year, or else the ones it's part of.
func arrFind(list []arrTitle, name string) []arrTitle {
	key := arrKey(name)
	if key == "" {
		return nil
	}
	var exact, part []arrTitle
	for _, t := range list {
		switch {
		case arrKey(t.Title) == key || arrKey(t.name()) == key:
			exact = append(exact, t)
		case strings.Contains(arrKey(t.name()), key):
			part = append(part, t)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return part
}

// view is a title for the model.
func (a Arr) view(t arrTitle) map[string]any {
	out := map[string]any{"title": t.name(), "watched_for": t.Monitored}
	if a.movies {
		out["downloaded"], out["status"] = t.HasFile, t.Status
		for name, d := range map[string]*time.Time{"in_cinemas": t.Cinemas, "digital_release": t.Digital, "disc_release": t.Physical} {
			if d != nil {
				out[name] = arrDay(*d)
			}
		}
		return out
	}
	out["status"] = t.Status
	out["episodes_downloaded"], out["episodes_out"] = t.Statistics.Files, t.Statistics.Episodes
	if t.NextAiring != nil {
		out["next_episode"] = arrWhen(*t.NextAiring)
	}
	return out
}

func (a Arr) Tools() []Tool {
	item, items, next := "show", "TV shows", "the next week's episodes"
	if a.movies {
		item, items, next = "movie", "movies", "the next month's releases"
	}
	search := `{"title":"string","season":"integer"}`
	what := "\"title\" is one show's name, and \"season\" one of its seasons; leave both empty for every missing episode."
	if a.movies {
		search, what = `{"title":"string"}`, "\"title\" is one movie's name; leave it empty for every missing movie."
	}
	add := `{"title":"string","year":"integer","episodes":"string"}`
	addWhat := "\"year\" tells apart shows with one name. \"episodes\" is all (the default), new for only those still to air, or latest for the latest season."
	if a.movies {
		add, addWhat = `{"title":"string","year":"integer"}`, "\"year\" tells apart movies with one name."
	}
	return []Tool{
		{
			Def: tools.Definition{ID: a.ID() + ".overview", Name: "Check " + a.Name(), Capability: a.ID(), Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Prefetch: true,
				Description: fmt.Sprintf("The user's %s in %s: %s, what's downloading, what's missing, and problems. \"title\" looks up one %s in the library instead: whether it's there and downloaded.", items, a.Name(), next, item),
				Schema:      `{"title":"string"}`},
			Run: a.overview,
		},
		{
			Def: tools.Definition{ID: a.ID() + ".search", Name: "Search with " + a.Name(), Capability: a.ID(), Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAsk,
				Description: fmt.Sprintf("Have %s look for missing %s now and download what it finds. %s Only for a %s already in %s.", a.Name(), items, what, item, a.Name()),
				Schema:      search},
			Run: a.search,
		},
		{
			Def: tools.Definition{ID: a.ID() + ".add", Name: "Add to " + a.Name(), Capability: a.ID(), Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAsk,
				Description: fmt.Sprintf("Add a %s to %s and have it download. %s", item, a.Name(), addWhat),
				Schema:      add},
			Run: a.add,
		},
	}
}

func (a Arr) overview(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	if title := str(args, "title"); title != "" {
		list, err := a.library(ctx, c, cred)
		if err != nil {
			return nil, err
		}
		found := arrFind(list, title)
		out := make([]any, 0, len(found))
		for _, t := range found[:min(len(found), arrMost)] {
			out = append(out, a.view(t))
		}
		return map[string]any{"library": out, "matched": len(found)}, nil
	}
	upcoming, err := a.upcoming(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	downloading, err := a.downloading(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	missing, total, err := a.missing(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	problems, err := a.problems(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	return map[string]any{"upcoming": upcoming, "downloading": downloading, "missing": missing, "missing_total": total, "problems": problems}, nil
}

func (a Arr) search(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	title, season := str(args, "title"), num(args, "season")
	command, looking := map[string]any{"name": "MissingEpisodeSearch"}, "every missing episode"
	if a.movies {
		command, looking = map[string]any{"name": "MissingMoviesSearch"}, "every missing movie"
	}
	if title == "" && season > 0 {
		return nil, errors.New("a season needs its show's title")
	}
	if title != "" {
		list, err := a.library(ctx, c, cred)
		if err != nil {
			return nil, err
		}
		found := arrFind(list, title)
		if len(found) == 0 {
			return nil, fmt.Errorf("%q isn't in %s. Add it first", clip(title, 100), a.Name())
		}
		if len(found) > 1 {
			names := []string{}
			for _, t := range found[:min(len(found), 5)] {
				names = append(names, t.name())
			}
			return nil, fmt.Errorf("%q could be %s. Ask which one", clip(title, 100), strings.Join(names, ", "))
		}
		t := found[0]
		if !t.Monitored {
			return nil, fmt.Errorf("%s isn't watched for in %s. Turn on its Monitored there first", t.name(), a.Name())
		}
		looking = t.name()
		switch {
		case a.movies && t.HasFile:
			return nil, fmt.Errorf("%s is downloaded already", t.name())
		case a.movies:
			command = map[string]any{"name": "MoviesSearch", "movieIds": []int{t.ID}}
		case season > 0:
			command = map[string]any{"name": "SeasonSearch", "seriesId": t.ID, "seasonNumber": season}
			looking += fmt.Sprintf(" season %d", season)
		default:
			command = map[string]any{"name": "SeriesSearch", "seriesId": t.ID}
		}
	}
	if err := a.call(ctx, c, cred, http.MethodPost, "/command", nil, command, nil); err != nil {
		return nil, err
	}
	return map[string]any{"searching_for": looking, "note": a.Name() + " started looking. What it finds downloads on its own and takes a while; it may find nothing."}, nil
}

// arrEpisodes are the episodes to download of a show being added, as
// Sonarr names them.
var arrEpisodes = map[string]string{"": "all", "all": "all", "new": "future", "future": "future", "latest": "latestSeason", "latest season": "latestSeason"}

// add puts a show or movie in the library, as the service's own Add page
// does: found by its name there, in the folder and quality the library
// mostly uses, and searched for at once.
func (a Arr) add(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	title, year := str(args, "title"), num(args, "year")
	if title == "" {
		return nil, errors.New("title is required")
	}
	episodes, ok := arrEpisodes[strings.ToLower(str(args, "episodes"))]
	if !ok {
		return nil, errors.New("episodes is all, new, or latest")
	}
	path := "/series"
	if a.movies {
		path = "/movie"
	}
	// The answer to a look-up is sent back whole to add it.
	var raw []json.RawMessage
	if err := a.call(ctx, c, cred, http.MethodGet, path+"/lookup", url.Values{"term": {title}}, nil, &raw); err != nil {
		return nil, err
	}
	var list []arrTitle
	for i, r := range raw {
		var t arrTitle
		if json.Unmarshal(r, &t) != nil || (year > 0 && t.Year != year) {
			continue
		}
		t.at = i
		list = append(list, t)
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("%s found nothing called %q", a.Name(), clip(title, 100))
	}
	found := arrFind(list, title)
	if len(found) != 1 {
		// The search's own order is its best guess, so its first few are
		// what to ask about.
		if len(found) == 0 {
			found = list
		}
		names := []string{}
		for _, t := range found[:min(len(found), 5)] {
			names = append(names, t.name())
		}
		return nil, fmt.Errorf("%q could be %s. Ask which one, then add it with its year", clip(title, 100), strings.Join(names, ", "))
	}
	t := found[0]
	if t.ID > 0 {
		return nil, fmt.Errorf("%s is in %s already", t.name(), a.Name())
	}
	folder, quality, err := a.place(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if err := json.Unmarshal(raw[t.at], &body); err != nil {
		return nil, err
	}
	body["qualityProfileId"], body["rootFolderPath"], body["monitored"] = quality, folder, true
	if a.movies {
		body["minimumAvailability"] = "released"
		body["addOptions"] = map[string]any{"monitor": "movieOnly", "searchForMovie": true}
	} else {
		body["seasonFolder"] = true
		body["addOptions"] = map[string]any{"monitor": episodes, "searchForMissingEpisodes": true}
	}
	if err := a.call(ctx, c, cred, http.MethodPost, path, nil, body, nil); err != nil {
		return nil, err
	}
	return map[string]any{"added": t.name(), "folder": folder, "note": a.Name() + " is looking for it now. What it finds downloads on its own and takes a while."}, nil
}

// place is the folder and quality profile most of the library has, or the
// first of each in an empty one.
func (a Arr) place(ctx context.Context, c *http.Client, cred Credential) (string, int, error) {
	var folders []struct {
		Path       string `json:"path"`
		Accessible bool   `json:"accessible"`
	}
	if err := a.call(ctx, c, cred, http.MethodGet, "/rootfolder", nil, nil, &folders); err != nil {
		return "", 0, err
	}
	var profiles []struct {
		ID int `json:"id"`
	}
	if err := a.call(ctx, c, cred, http.MethodGet, "/qualityprofile", nil, nil, &profiles); err != nil {
		return "", 0, err
	}
	library, err := a.library(ctx, c, cred)
	if err != nil {
		return "", 0, err
	}
	folder, quality, most := "", 0, -1
	for _, f := range folders {
		n := 0
		for _, t := range library {
			rest, in := strings.CutPrefix(t.Path, strings.TrimRight(f.Path, `/\`))
			if in && strings.IndexAny(rest, `/\`) == 0 {
				n++
			}
		}
		if f.Accessible && n > most {
			folder, most = f.Path, n
		}
	}
	most = -1
	for _, p := range profiles {
		n := 0
		for _, t := range library {
			if t.Quality == p.ID {
				n++
			}
		}
		if n > most {
			quality, most = p.ID, n
		}
	}
	if folder == "" || quality == 0 {
		return "", 0, fmt.Errorf("%s has no folder to put it in. Add a root folder under its Settings › Media Management", a.Name())
	}
	return folder, quality, nil
}

// What an automation can wait for, after the service's name: sonarr/ready.
const (
	ArrReady       = "ready"       // downloaded and in the library
	ArrDownloading = "downloading" // found, and its download started
	ArrFailed      = "failed"      // a download failed
	ArrProblem     = "problem"     // something is wrong with the service itself
)

// devices are what automations can wait for.
func (a Arr) devices() []Device {
	ready := "episode ready"
	if a.movies {
		ready = "movie ready"
	}
	out := []Device{}
	for _, d := range [][2]string{{ArrReady, ready}, {ArrDownloading, "download started"}, {ArrFailed, "download failed"}, {ArrProblem, "problem"}} {
		out = append(out, Device{Connector: a.ID(), Device: a.ID() + "/" + d[0], Name: a.Name() + " " + d[1], Kind: KindSensor, State: "off"})
	}
	return out
}

// arrPoll is how often a watch asks what's new, arrHold the longest it
// keeps news while more comes, so a season's episodes start one run, and
// arrRemember how long a watch that stopped keeps its place.
var (
	arrPoll     = 35 * time.Second
	arrHold     = 2 * time.Minute
	arrRemember = 10 * time.Minute
)

// arrPlace is how far a watch has read: the newest event, and the problems
// there were.
type arrPlace struct {
	event    int
	problems []string
	at       time.Time
}

// arrEvents are the history's events an automation can wait for.
var arrEvents = map[string]string{"downloadFolderImported": ArrReady, "grabbed": ArrDownloading, "downloadFailed": ArrFailed}

type arrEvent struct {
	ID      int         `json:"id"`
	Type    string      `json:"eventType"`
	Source  string      `json:"sourceTitle"`
	Series  *arrTitle   `json:"series"`
	Episode *arrEpisode `json:"episode"`
	Movie   *arrTitle   `json:"movie"`
	Quality struct {
		Quality struct {
			Name string `json:"name"`
		} `json:"quality"`
	} `json:"quality"`
	Data map[string]any `json:"data"`
}

// line is an event in words.
func (e arrEvent) line() string {
	out := clip(e.Source, 200)
	switch {
	case e.Movie != nil:
		out = e.Movie.name()
	case e.Series != nil:
		out = episodeName(e.Series, e.Episode)
	}
	if q := e.Quality.Quality.Name; q != "" {
		out += ", " + clip(q, 40)
	}
	if why, _ := e.Data["message"].(string); e.Type == "downloadFailed" && why != "" {
		out += ": " + clip(why, 200)
	}
	return out
}

// news are the events after the one a watch read last, oldest first, and
// the newest one's id. The ids count up, so neither clock matters.
func (a Arr) news(ctx context.Context, c *http.Client, cred Credential, after int) ([]arrEvent, int, error) {
	var page struct {
		Records []arrEvent `json:"records"`
	}
	q := url.Values{"page": {"1"}, "pageSize": {"100"}, "sortKey": {"date"}, "sortDirection": {"descending"},
		"includeSeries": {"true"}, "includeEpisode": {"true"}, "includeMovie": {"true"}}
	if err := a.call(ctx, c, cred, http.MethodGet, "/history", q, nil, &page); err != nil {
		return nil, 0, err
	}
	newest := 0
	var out []arrEvent
	for _, e := range page.Records {
		newest = max(newest, e.ID)
		if e.ID > after {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out, newest, nil
}

// watch tells onChange of what happened to the devices named, until ctx
// ends or the service stops answering. The service pushes only to a
// webhook set up in it, which couldn't reach a Toskar that keeps to its own
// computer, so it's asked instead.
func (a Arr) watch(ctx context.Context, c *http.Client, cred Credential, devices []string, place *arrPlace, keep func(arrPlace), onChange func(DeviceChange)) error {
	read := func(after int) ([]arrEvent, arrPlace, error) {
		events, newest, err := a.news(ctx, c, cred, after)
		if err != nil {
			return nil, arrPlace{}, err
		}
		problems, err := a.problems(ctx, c, cred)
		return events, arrPlace{event: newest, problems: problems, at: time.Now()}, err
	}
	if place == nil {
		// What happened before isn't news.
		_, now, err := read(0)
		if err != nil {
			return err
		}
		place = &now
		keep(now)
	}
	at := *place
	held := map[string][]string{}
	var since time.Time
	tick := time.NewTicker(arrPoll)
	defer tick.Stop()
	for {
		events, now, err := read(at.event)
		if err != nil {
			return err
		}
		fresh := false
		hold := func(what, line string) {
			device := a.ID() + "/" + what
			if !slices.Contains(devices, device) {
				return
			}
			if len(held) == 0 {
				since = time.Now()
			}
			if !slices.Contains(held[device], line) {
				held[device] = append(held[device], line)
			}
			fresh = true
		}
		for _, e := range events {
			if what := arrEvents[e.Type]; what != "" {
				hold(what, e.line())
			}
		}
		for _, p := range now.problems {
			if !slices.Contains(at.problems, p) {
				hold(ArrProblem, p)
			}
		}
		at = now
		if len(held) > 0 && (!fresh || time.Since(since) >= arrHold) {
			for _, device := range devices {
				if lines := held[device]; len(lines) > 0 {
					onChange(DeviceChange{Device: device, From: "off", To: "on", At: time.Now(), Detail: arrDetail(lines)})
				}
			}
			held = map[string][]string{}
		}
		// News still held is read again if the watch stops here.
		if len(held) == 0 {
			keep(at)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// arrDetail lists what happened, short enough for a small model.
func arrDetail(lines []string) string {
	more := len(lines) - arrMost
	if more > 0 {
		lines = append(slices.Clone(lines[:arrMost]), fmt.Sprintf("and %d more", more))
	}
	return "- " + strings.Join(lines, "\n- ")
}

// watchArr watches Sonarr or Radarr from where the last watch stopped, when
// that was just now: every service's watch starts again when one drops, and
// nothing that finished meanwhile should be lost.
func (m *Manager) watchArr(ctx context.Context, a Arr, cred Credential, devices []string, onChange func(DeviceChange)) error {
	m.arrMu.Lock()
	var place *arrPlace
	if p, ok := m.arrPlaces[a.ID()]; ok && time.Since(p.at) < arrRemember {
		place = &p
	}
	m.arrMu.Unlock()
	return a.watch(ctx, m.client, cred, devices, place, func(p arrPlace) {
		m.arrMu.Lock()
		defer m.arrMu.Unlock()
		if m.arrPlaces == nil {
			m.arrPlaces = map[string]arrPlace{}
		}
		m.arrPlaces[a.ID()] = p
	}, onChange)
}
