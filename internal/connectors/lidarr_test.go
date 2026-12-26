package connectors

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	airFrench  = `{"id": 2, "artistName": "Air", "disambiguation": "French duo", "monitored": true, "path": "/music/Air"}`
	moonSafari = `{"id": 3, "title": "Moon Safari", "releaseDate": "1998-01-16T00:00:00Z", "monitored": true, "artist": ` + airFrench + `, "statistics": {"trackFileCount": 0, "totalTrackCount": 10}}`
	talkie     = `{"id": 4, "title": "Talkie Walkie", "releaseDate": "2004-01-26T00:00:00Z", "monitored": true, "artist": ` + airFrench + `, "statistics": {"trackFileCount": 10, "totalTrackCount": 10}}`
)

// lidarrTold is a Lidarr that answers as 3.1 did, and what it's told to do.
func lidarrTold(t *testing.T, answers map[string]string) (*http.Client, Credential, func() []string) {
	t.Helper()
	all := map[string]string{
		"/system/status": `{"appName": "Lidarr", "instanceName": "Lidarr", "version": "3.1.6.5079"}`,
		"/artist":        `[` + airFrench + `, {"id": 5, "artistName": "Fair Play", "monitored": true, "path": "/other/Fair Play"}]`,
		"/album":         `[` + moonSafari + `, ` + talkie + `]`,
		"/calendar":      `[` + talkie + `]`,
		"/queue": `{"records": [{"title": "Air-FLAC", "status": "downloading", "size": 100, "sizeleft": 25, "downloadId": "D", "album": ` + moonSafari + `},
			{"title": "Air-FLAC", "status": "downloading", "downloadId": "D", "album": ` + talkie + `}]}`,
		"/wanted/missing": `{"totalRecords": 1, "records": [` + moonSafari + `]}`,
		"/health":         `[]`,
		"/history": `{"records": [{"id": 9, "eventType": "downloadImported", "album": ` + moonSafari + `, "quality": {"quality": {"name": "FLAC"}}},
			{"id": 8, "eventType": "trackFileImported", "album": ` + moonSafari + `}]}`,
		"/rootfolder": `[{"path": "/other", "accessible": true, "defaultQualityProfileId": 1, "defaultMetadataProfileId": 1},
			{"path": "/music", "accessible": true, "defaultQualityProfileId": 2, "defaultMetadataProfileId": 3}]`,
		"/artist/lookup": `[{"artistName": "ABBA", "foreignArtistId": "abba"}, {"artistName": "Abba Father", "foreignArtistId": "x"}]`,
	}
	for k, v := range answers {
		all[k] = v
	}
	var mu sync.Mutex
	var told []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := strings.CutPrefix(r.URL.Path, "/api/v1")
		if !ok || r.Header.Get("X-Api-Key") != arrSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			told = append(told, path+" "+string(body))
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(all[path]))
	}))
	t.Cleanup(srv.Close)
	return srv.Client(), Credential{"url": srv.URL, "key": arrSecret}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
}

func TestLidarrOverview(t *testing.T) {
	c, cred, _ := lidarrTold(t, nil)
	ctx := context.Background()
	if account, err := Lidarr.Check(ctx, c, cred); err != nil || account != "Lidarr 3.1.6.5079" {
		t.Errorf("connected as %q: %v", account, err)
	}
	out, err := Lidarr.overview(ctx, c, cred, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := asJSON(t, out)
	for _, want := range []string{`"album":"Air: Talkie Walkie (2004)","downloaded":true`, `"percent":75`, `"title":"Air: Moon Safari (1998), Talkie Walkie"`, `"missing":["Air: Moon Safari (1998)"]`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	// Air, not Fair Play as well.
	out, err = Lidarr.overview(ctx, c, cred, map[string]any{"artist": "air"})
	if got = asJSON(t, out); err != nil || !strings.Contains(got, `"artists":["Air (French duo)"]`) || !strings.Contains(got, `{"downloaded":true,"title":"Talkie Walkie (2004)","watched_for":true}`) {
		t.Errorf("Air is %s: %v", got, err)
	}
}

func TestLidarrSearches(t *testing.T) {
	c, cred, told := lidarrTold(t, nil)
	for _, args := range []map[string]any{{}, {"artist": "Air"}, {"artist": "Air (French duo)", "album": "moon safari"}} {
		if _, err := Lidarr.search(context.Background(), c, cred, args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	for _, args := range []map[string]any{{"album": "Moon Safari"}, {"artist": "Nobody"}, {"artist": "a"}, {"artist": "Air", "album": "Talkie Walkie"}, {"artist": "Air", "album": "Nothing"}} {
		if _, err := Lidarr.search(context.Background(), c, cred, args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	want := []string{`/command {"name":"MissingAlbumSearch"}`, `/command {"artistId":2,"name":"ArtistSearch"}`, `/command {"albumIds":[3],"name":"AlbumSearch"}`}
	if got := told(); !slices.Equal(got, want) {
		t.Errorf("Lidarr was told %q", got)
	}
}

// An artist goes in the folder most of the library is in, with that
// folder's own profiles.
func TestLidarrAdds(t *testing.T) {
	c, cred, told := lidarrTold(t, map[string]string{"/artist": `[` + airFrench + `]`})
	if _, err := Lidarr.add(context.Background(), c, cred, map[string]any{"artist": "abba", "albums": "new"}); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Name     string `json:"artistName"`
		ID       string `json:"foreignArtistId"`
		Folder   string `json:"rootFolderPath"`
		Quality  int    `json:"qualityProfileId"`
		Metadata int    `json:"metadataProfileId"`
		Options  struct {
			Monitor string `json:"monitor"`
			Search  bool   `json:"searchForMissingAlbums"`
		} `json:"addOptions"`
	}
	raw, ok := strings.CutPrefix(told()[0], "/artist ")
	if err := json.Unmarshal([]byte(raw), &body); err != nil || !ok || body.Name != "ABBA" || body.ID != "abba" || body.Folder != "/music" ||
		body.Quality != 2 || body.Metadata != 3 || body.Options.Monitor != "future" || !body.Options.Search {
		t.Errorf("added %s: %v", raw, err)
	}
	for name, answer := range map[string]string{
		"two of one name": `[{"artistName": "Abba", "disambiguation": "Swedish"}, {"artistName": "ABBA", "disambiguation": "tribute"}]`,
		"another name":    `[{"artistName": "Ab Soul"}]`,
		"there already":   `[{"artistName": "ABBA", "id": 7}]`,
		"nobody":          `[]`,
	} {
		c, cred, told := lidarrTold(t, map[string]string{"/artist/lookup": answer})
		if _, err := Lidarr.add(context.Background(), c, cred, map[string]any{"artist": "abba"}); err == nil || len(told()) != 0 {
			t.Errorf("%s: %v, told %q", name, err, told())
		}
	}
}

// A whole album is news; each of its tracks isn't.
func TestLidarrNews(t *testing.T) {
	c, cred, _ := lidarrTold(t, nil)
	items, place, err := Lidarr.whatsNew(context.Background(), c, cred)(newsPlace{})
	if err != nil || place.event != 9 || !slices.Equal(items, []newsItem{{ArrReady, "Air: Moon Safari (1998), FLAC"}}) {
		t.Errorf("news is %+v at %+v: %v", items, place, err)
	}
}
