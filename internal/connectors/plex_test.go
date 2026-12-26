package connectors

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// newFakePlex answers as Plex Media Server 1.43 did.
func newFakePlex(t *testing.T) *fakeMedia {
	return newFakeMedia(t, "X-Plex-Token", mediaKey, http.StatusUnauthorized, "/identity", map[string]string{
		"/identity":         `{"MediaContainer": {"machineIdentifier": "06f6", "version": "1.43.6.11212-fa660d0cd"}}`,
		"/":                 `{"MediaContainer": {"friendlyName": "nas", "version": "1.43.6.11212-fa660d0cd"}}`,
		"/library/sections": `{"MediaContainer": {"Directory": [{"key": "1", "type": "movie"}, {"key": "2", "type": "show"}, {"key": "3", "type": "artist"}]}}`,
		"/library/sections/1/all": `{"MediaContainer": {"totalSize": 2, "Metadata": [
			{"type": "movie", "title": "Dune", "year": 2021, "duration": 9300000, "audienceRating": 8.1, "Genre": [{"tag": "Science Fiction"}]}]}}`,
		"/library/sections/2/all":   `{"MediaContainer": {"totalSize": 9}}`,
		"/library/sections/1/genre": `{"MediaContainer": {"Directory": [{"key": "17", "title": "Science Fiction"}]}}`,
		"/library/sections/2/genre": `{"MediaContainer": {"size": 0}}`,
		"/library/recentlyAdded": `{"MediaContainer": {"Metadata": [
			{"type": "season", "title": "Season 2", "parentTitle": "Severance", "index": 2, "parentIndex": 1, "leafCount": 4},
			{"type": "album", "title": "Blue"}]}}`,
		"/hubs/search": `{"MediaContainer": {"Hub": [{"type": "movie", "Metadata": [{"type": "movie", "title": "Dune", "year": 2021}]}, {"type": "artist", "Metadata": [{"type": "artist", "title": "Dune"}]}, {"type": "show"}]}}`,
		"/status/sessions": `{"MediaContainer": {"Metadata": [
			{"type": "episode", "title": "Hello, Ms. Cobel", "grandparentTitle": "Severance", "parentIndex": 2, "index": 1, "User": {"title": "Sam"}, "Player": {"machineIdentifier": "tv-1", "title": "Living Room TV", "state": "paused"}},
			{"type": "track", "title": "A song", "Player": {"machineIdentifier": "phone", "title": "Phone", "state": "playing"}}]}}`,
		"/devices": `{"MediaContainer": {"Device": [{"name": "", "clientIdentifier": ""}, {"name": "Chrome", "platform": "Chrome", "clientIdentifier": "c-1"}, {"name": "Living Room TV", "platform": "webOS", "clientIdentifier": "tv-1"}]}}`,
	})
}

func TestPlexConnects(t *testing.T) {
	f := newFakePlex(t)
	ctx := context.Background()
	// The address of Plex's own View XML page, as its help says to copy it.
	cred := Credential{"url": strings.TrimPrefix(f.URL, "http://"), "key": " https://10-0-0-2.abc.plex.direct:32400/library/metadata/1?checkFiles=1&X-Plex-Token=" + mediaKey + "&includeMarkers=1\n"}
	account, err := Plex{}.Check(ctx, f.Client(), cred)
	if err != nil || account != "nas 1.43.6" || cred["url"] != f.URL || cred["key"] != mediaKey {
		t.Errorf("connected as %q with %v: %v", account, cred, err)
	}
	_, err = Plex{}.Check(ctx, f.Client(), Credential{"url": f.URL, "key": "wrong"})
	if code, _ := contracts.ErrorCode(err); code != "LOCAL_APP_KEY" {
		t.Errorf("a wrong token gave %v", err)
	}
	// Another app never gets the token.
	other := newFakeJellyfin(t)
	_, err = Plex{}.Check(ctx, other.Client(), Credential{"url": other.URL, "key": mediaKey})
	if code, _ := contracts.ErrorCode(err); code != "LOCAL_APP_UNREACHABLE" {
		t.Errorf("Jellyfin gave %v", err)
	}
}

func TestPlexLibrary(t *testing.T) {
	f := newFakePlex(t)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{nil, `{"episodes":9,"movies":2,"playing_now":["Sam paused Severance S02E01 \"Hello, Ms. Cobel\" on Living Room TV"],"recently_added":[{"episodes":4,"title":"Severance, Season 2","type":"season"}],"shows":9}`},
		{map[string]any{"title": "dune"}, `{"found":[{"title":"Dune (2021)","type":"movie"}]}`},
		{map[string]any{"genre": "science fiction"}, `{"matched":2,"suggestions":[{"genres":"Science Fiction","minutes":155,"rating":8.1,"title":"Dune (2021)","type":"movie"}]}`},
	} {
		out, err := plexLibrary(context.Background(), f.Client(), mediaCred(f), c.args)
		got := ""
		if err == nil {
			got = strings.ReplaceAll(strings.TrimSpace(asJSON(t, out)), `\\"`, `\"`)
		}
		if got != c.want {
			t.Errorf("%v gave %s (%v), want %s", c.args, got, err, c.want)
		}
	}
	if f.saw("genre=17") != 1 {
		t.Errorf("asked %v", f.asked)
	}
	if _, err := plexLibrary(context.Background(), f.Client(), mediaCred(f), map[string]any{"genre": "Opera"}); err == nil {
		t.Error("a genre with nothing in it gave suggestions")
	}
}

func TestPlexDevices(t *testing.T) {
	f := newFakePlex(t)
	var got []string
	for _, d := range plexDevices(context.Background(), f.Client(), mediaCred(f)) {
		got = append(got, d.Device+" "+d.Name)
	}
	if want := "plex/playing Plex, anywhere|plex/playing/tv-1 Plex on Living Room TV (webOS)|plex/playing/c-1 Plex on Chrome"; strings.Join(got, "|") != want {
		t.Errorf("devices are %q", got)
	}
	playing, err := plexPlaying(context.Background(), f.Client(), mediaCred(f))
	if err != nil || len(playing) != 1 || playing[0].id != "tv-1" || !playing[0].paused {
		t.Errorf("playing is %+v: %v", playing, err)
	}
}
