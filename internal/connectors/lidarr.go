package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/tools"
)

// lidarr is Lidarr, for music (#1309). It's of the same family as Sonarr and
// Radarr, with artists and their albums in place of titles.
type lidarr struct{ Arr }

// Lidarr is the service.
var Lidarr = lidarr{Arr{music: true}}

func (lidarr) Description() string {
	return "Your music: albums coming out, downloading, or missing, and automations that start when one is ready."
}

// lidarrArtist is an artist, in the library or found by a look-up.
type lidarrArtist struct {
	ID        int    `json:"id"`
	Name      string `json:"artistName"`
	Which     string `json:"disambiguation"`
	Monitored bool   `json:"monitored"`
	Path      string `json:"path"`
	at        int    // its place in a look-up's answer
}

// name is the artist's, with what tells apart two of one name: Air (French
// duo).
func (a lidarrArtist) name() string {
	if a.Which != "" {
		return clip(a.Name, 200) + " (" + clip(a.Which, 100) + ")"
	}
	return clip(a.Name, 200)
}

// lidarrAlbum is one of an artist's albums.
type lidarrAlbum struct {
	ID        int           `json:"id"`
	Title     string        `json:"title"`
	Released  *time.Time    `json:"releaseDate"`
	Monitored bool          `json:"monitored"`
	Artist    *lidarrArtist `json:"artist"`
	Stats     struct {
		Files  int `json:"trackFileCount"`
		Tracks int `json:"totalTrackCount"`
	} `json:"statistics"`
}

// title is the album alone, with its year.
func (a lidarrAlbum) title() string {
	t := arrTitle{Title: a.Title}
	if a.Released != nil {
		t.Year = a.Released.Year()
	}
	return t.name()
}

func (a lidarrAlbum) name() string {
	if a.Artist == nil || a.Artist.Name == "" {
		return a.title()
	}
	return clip(a.Artist.Name, 200) + ": " + a.title()
}

func (a lidarrAlbum) downloaded() bool { return a.Stats.Tracks > 0 && a.Stats.Files >= a.Stats.Tracks }

// lidarrFind are the artists a name fits: the ones it is exactly, or else
// the ones it's part of.
func lidarrFind(list []lidarrArtist, name string) []lidarrArtist {
	key := arrKey(name)
	if key == "" {
		return nil
	}
	for _, fits := range []func(lidarrArtist) bool{
		func(a lidarrArtist) bool { return a.Which != "" && arrKey(a.name()) == key },
		func(a lidarrArtist) bool { return arrKey(a.Name) == key },
		func(a lidarrArtist) bool { return strings.Contains(arrKey(a.Name), key) },
	} {
		var out []lidarrArtist
		for _, a := range list {
			if fits(a) {
				out = append(out, a)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// oneArtist is the artist in found, or an error that asks which.
func oneArtist(found []lidarrArtist, name string) (lidarrArtist, error) {
	if len(found) == 1 {
		return found[0], nil
	}
	names := []string{}
	for _, a := range found[:min(len(found), 5)] {
		names = append(names, a.name())
	}
	return lidarrArtist{}, fmt.Errorf("%q could be %s. Ask which one, and give the whole name as it is here", clip(name, 100), strings.Join(names, "; "))
}

func (l lidarr) Tools() []Tool {
	return []Tool{
		{
			Def: tools.Definition{ID: "lidarr.overview", Name: "Check Lidarr", Capability: "lidarr", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Prefetch: true,
				Description: "The user's music in Lidarr: albums out in the next month, what's downloading, what's missing, and problems. \"artist\" looks up one artist in the library instead: their albums, and which are downloaded.",
				Schema:      `{"artist":"string"}`},
			Run: l.overview,
		},
		{
			Def: tools.Definition{ID: "lidarr.search", Name: "Search with Lidarr", Capability: "lidarr", Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAsk,
				Description: "Have Lidarr look for missing albums now and download what it finds. \"artist\" is one artist's name, and \"album\" one of their albums; leave both empty for every missing album. Only for an artist already in Lidarr.",
				Schema:      `{"artist":"string","album":"string"}`},
			Run: l.search,
		},
		{
			Def: tools.Definition{ID: "lidarr.add", Name: "Add to Lidarr", Capability: "lidarr", Risk: tools.RiskWrite, DefaultPolicy: tools.PolicyAsk,
				Description: "Add an artist to Lidarr and have it download their albums. \"albums\" is all (the default), new for only those still to come out, or latest for the latest one.",
				Schema:      `{"artist":"string","albums":"string"}`},
			Run: l.add,
		},
	}
}

func (l lidarr) artists(ctx context.Context, c *http.Client, cred Credential) ([]lidarrArtist, error) {
	var list []lidarrArtist
	err := l.call(ctx, c, cred, http.MethodGet, "/artist", nil, nil, &list)
	return list, err
}

func (l lidarr) albums(ctx context.Context, c *http.Client, cred Credential, artist int) ([]lidarrAlbum, error) {
	var list []lidarrAlbum
	err := l.call(ctx, c, cred, http.MethodGet, "/album", url.Values{"artistId": {fmt.Sprint(artist)}}, nil, &list)
	return list, err
}

func (l lidarr) overview(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	if name := str(args, "artist"); name != "" {
		return l.artist(ctx, c, cred, name)
	}
	now := time.Now()
	q := url.Values{"start": {now.UTC().Format(time.DateOnly)}, "end": {now.AddDate(0, 0, arrMovieDays).UTC().Format(time.DateOnly)}, "includeArtist": {"true"}}
	var coming []lidarrAlbum
	if err := l.call(ctx, c, cred, http.MethodGet, "/calendar", q, nil, &coming); err != nil {
		return nil, err
	}
	upcoming := []any{}
	for _, a := range coming[:min(len(coming), arrMost)] {
		item := map[string]any{"album": a.name(), "downloaded": a.downloaded()}
		if a.Released != nil {
			item["out"] = arrDay(*a.Released)
		}
		upcoming = append(upcoming, item)
	}
	downloading, err := l.downloading(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	q = url.Values{"page": {"1"}, "pageSize": {"10"}, "sortKey": {"albums.releaseDate"}, "sortDirection": {"descending"}, "monitored": {"true"}, "includeArtist": {"true"}}
	var page struct {
		Total   int           `json:"totalRecords"`
		Records []lidarrAlbum `json:"records"`
	}
	if err := l.call(ctx, c, cred, http.MethodGet, "/wanted/missing", q, nil, &page); err != nil {
		return nil, err
	}
	missing := []string{}
	for _, a := range page.Records {
		missing = append(missing, a.name())
	}
	problems, err := l.problems(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	return map[string]any{"upcoming": upcoming, "downloading": downloading, "missing": missing, "missing_total": page.Total, "problems": problems}, nil
}

// artist is one artist in the library and their albums.
func (l lidarr) artist(ctx context.Context, c *http.Client, cred Credential, name string) (map[string]any, error) {
	list, err := l.artists(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	found := lidarrFind(list, name)
	names := []string{}
	for _, a := range found[:min(len(found), arrMost)] {
		names = append(names, a.name())
	}
	out := map[string]any{"artists": names, "matched": len(found)}
	if len(found) != 1 {
		return out, nil
	}
	albums, err := l.albums(ctx, c, cred, found[0].ID)
	if err != nil {
		return nil, err
	}
	views := []any{}
	for _, a := range albums[:min(len(albums), arrMost)] {
		views = append(views, map[string]any{"title": a.title(), "downloaded": a.downloaded(), "watched_for": a.Monitored})
	}
	out["albums"], out["watched_for"] = views, found[0].Monitored
	return out, nil
}

func (l lidarr) search(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	name, album := str(args, "artist"), str(args, "album")
	command, looking := map[string]any{"name": "MissingAlbumSearch"}, "every missing album"
	if name == "" && album != "" {
		return nil, errors.New("an album needs its artist")
	}
	if name != "" {
		list, err := l.artists(ctx, c, cred)
		if err != nil {
			return nil, err
		}
		found := lidarrFind(list, name)
		if len(found) == 0 {
			return nil, fmt.Errorf("%q isn't in Lidarr. Add them first", clip(name, 100))
		}
		artist, err := oneArtist(found, name)
		if err != nil {
			return nil, err
		}
		if !artist.Monitored {
			return nil, fmt.Errorf("%s isn't watched for in Lidarr. Turn on their Monitored there first", artist.name())
		}
		command, looking = map[string]any{"name": "ArtistSearch", "artistId": artist.ID}, artist.name()
		if album != "" {
			a, err := l.album(ctx, c, cred, artist, album)
			if err != nil {
				return nil, err
			}
			command, looking = map[string]any{"name": "AlbumSearch", "albumIds": []int{a.ID}}, artist.name()+": "+a.title()
		}
	}
	if err := l.call(ctx, c, cred, http.MethodPost, "/command", nil, command, nil); err != nil {
		return nil, err
	}
	return map[string]any{"searching_for": looking, "note": "Lidarr started looking. What it finds downloads on its own and takes a while; it may find nothing."}, nil
}

// album is the one of an artist's that's named, and isn't downloaded yet.
func (l lidarr) album(ctx context.Context, c *http.Client, cred Credential, artist lidarrArtist, name string) (lidarrAlbum, error) {
	albums, err := l.albums(ctx, c, cred, artist.ID)
	if err != nil {
		return lidarrAlbum{}, err
	}
	titles := make([]arrTitle, len(albums))
	for i, a := range albums {
		titles[i] = arrTitle{Title: a.Title, at: i}
		if a.Released != nil {
			titles[i].Year = a.Released.Year()
		}
	}
	found := arrFind(titles, name)
	switch len(found) {
	case 0:
		return lidarrAlbum{}, fmt.Errorf("%s has no album called %q in Lidarr", artist.name(), clip(name, 100))
	case 1:
	default:
		names := []string{}
		for _, t := range found[:min(len(found), 5)] {
			names = append(names, t.name())
		}
		return lidarrAlbum{}, fmt.Errorf("%q could be %s. Ask which one", clip(name, 100), strings.Join(names, ", "))
	}
	a := albums[found[0].at]
	if a.downloaded() {
		return lidarrAlbum{}, fmt.Errorf("%s is downloaded already", a.title())
	}
	return a, nil
}

// lidarrAlbums are the albums to download of an artist being added, as
// Lidarr names them.
var lidarrAlbums = map[string]string{"": "all", "all": "all", "new": "future", "future": "future", "latest": "latest"}

// add puts an artist in the library, as Lidarr's own Add page does: found by
// name there, in the folder most of the library is in, with that folder's
// own quality and kinds of album.
func (l lidarr) add(ctx context.Context, c *http.Client, cred Credential, args map[string]any) (map[string]any, error) {
	name := str(args, "artist")
	if name == "" {
		return nil, errors.New("artist is required")
	}
	albums, ok := lidarrAlbums[strings.ToLower(str(args, "albums"))]
	if !ok {
		return nil, errors.New("albums is all, new, or latest")
	}
	// The answer to a look-up is sent back whole to add it.
	var raw []json.RawMessage
	if err := l.call(ctx, c, cred, http.MethodGet, "/artist/lookup", url.Values{"term": {name}}, nil, &raw); err != nil {
		return nil, err
	}
	var list []lidarrArtist
	for i, r := range raw {
		var a lidarrArtist
		if json.Unmarshal(r, &a) == nil {
			a.at = i
			list = append(list, a)
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("nobody called %q was found in Lidarr", clip(name, 100))
	}
	found := lidarrFind(list, name)
	if len(found) == 0 {
		found = list // its best guesses, to ask about
		if len(found) == 1 {
			return nil, fmt.Errorf("only %s was found. Ask whether that's who they mean", found[0].name())
		}
	}
	artist, err := oneArtist(found, name)
	if err != nil {
		return nil, err
	}
	if artist.ID > 0 {
		return nil, fmt.Errorf("%s is in Lidarr already", artist.name())
	}
	library, err := l.artists(ctx, c, cred)
	if err != nil {
		return nil, err
	}
	var folders []struct {
		Path       string `json:"path"`
		Accessible bool   `json:"accessible"`
		Quality    int    `json:"defaultQualityProfileId"`
		Metadata   int    `json:"defaultMetadataProfileId"`
	}
	if err := l.call(ctx, c, cred, http.MethodGet, "/rootfolder", nil, nil, &folders); err != nil {
		return nil, err
	}
	folder, quality, metadata, most := "", 0, 0, -1
	for _, f := range folders {
		n := 0
		for _, a := range library {
			rest, in := strings.CutPrefix(a.Path, strings.TrimRight(f.Path, `/\`))
			if in && strings.IndexAny(rest, `/\`) == 0 {
				n++
			}
		}
		if f.Accessible && n > most {
			folder, quality, metadata, most = f.Path, f.Quality, f.Metadata, n
		}
	}
	if folder == "" {
		return nil, errors.New("no folder in Lidarr to put them in. Add a root folder under its Settings › Media Management")
	}
	body := map[string]any{}
	if err := json.Unmarshal(raw[artist.at], &body); err != nil {
		return nil, err
	}
	body["rootFolderPath"], body["qualityProfileId"], body["metadataProfileId"] = folder, quality, metadata
	body["monitored"], body["monitorNewItems"] = true, "all"
	body["addOptions"] = map[string]any{"monitor": albums, "searchForMissingAlbums": true}
	if err := l.call(ctx, c, cred, http.MethodPost, "/artist", nil, body, nil); err != nil {
		return nil, err
	}
	return map[string]any{"added": artist.name(), "folder": folder, "note": "Lidarr is looking for their albums now. What it finds downloads on its own and takes a while."}, nil
}
