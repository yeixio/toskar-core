package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// fakeMedia answers as Jellyfin or Seerr did when asked for real, by path.
type fakeMedia struct {
	*httptest.Server
	mu      sync.Mutex
	answers map[string]string
	asked   []string
}

func newFakeMedia(t *testing.T, header, key string, refusal int, open string, answers map[string]string) *fakeMedia {
	t.Helper()
	f := &fakeMedia{answers: answers}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != open && r.Header.Get(header) != key {
			w.WriteHeader(refusal)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.Method+" "+r.URL.RequestURI())
		body, ok := f.answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message": "Unable to retrieve movie."}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeMedia) set(path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[path] = body
}

func (f *fakeMedia) saw(what string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, a := range f.asked {
		if strings.Contains(a, what) {
			n++
		}
	}
	return n
}

const (
	mediaKey = "media-key"
	dune     = `{"Name": "Dune (2021)", "Type": "Movie", "ProductionYear": 2021, "RunTimeTicks": 93000000000, "CommunityRating": 7.8, "Genres": ["Science Fiction"], "Overview": "A desert planet."}`
	episode  = `{"Name": "Hello, Ms. Cobel", "Type": "Episode", "SeriesName": "Severance", "ParentIndexNumber": 2, "IndexNumber": 1}`
)

func newFakeJellyfin(t *testing.T) *fakeMedia {
	return newFakeMedia(t, "Authorization", `MediaBrowser Token="`+mediaKey+`"`, http.StatusUnauthorized, "/System/Info/Public", map[string]string{
		"/System/Info/Public": `{"ProductName": "Jellyfin Server", "ServerName": "nas", "Version": "10.11.5"}`,
		"/System/Info":        `{}`,
		"/Sessions":           `[]`,
		"/Items":              `{"Items": [` + dune + `, ` + episode + `], "TotalRecordCount": 2}`,
		"/Items/Counts":       `{"MovieCount": 2, "SeriesCount": 1, "EpisodeCount": 9}`,
	})
}

func mediaCred(f *fakeMedia) Credential { return Credential{"url": f.URL, "key": mediaKey} }

func asJSON(t *testing.T, v any) string {
	t.Helper()
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestJellyfinConnects(t *testing.T) {
	f := newFakeJellyfin(t)
	ctx := context.Background()
	// Its address as people type it, without http://.
	cred := Credential{"url": strings.TrimPrefix(f.URL, "http://"), "key": mediaKey}
	account, err := Jellyfin{}.Check(ctx, f.Client(), cred)
	if err != nil || account != "nas 10.11.5" || cred["url"] != f.URL {
		t.Errorf("connected as %q at %q: %v", account, cred["url"], err)
	}
	for _, key := range []string{"wrong", `a", Client="x`} {
		_, err = Jellyfin{}.Check(ctx, f.Client(), Credential{"url": f.URL, "key": key})
		if code, _ := contracts.ErrorCode(err); code != "LOCAL_APP_KEY" {
			t.Errorf("the key %q gave %v", key, err)
		}
	}
	f.set("/System/Info/Public", `{"ProductName": "Emby Server"}`)
	_, err = Jellyfin{}.Check(ctx, f.Client(), mediaCred(f))
	if code, _ := contracts.ErrorCode(err); code != "LOCAL_APP_OTHER" {
		t.Errorf("another server gave %v", err)
	}
}

func jellyfinPlays(item string, paused string) string {
	return `[{"UserName": "Sam", "DeviceName": "Phone", "DeviceId": "phone"},
		{"UserName": "Sam", "DeviceName": "Living Room TV", "DeviceId": "tv-1", "NowPlayingItem": ` + item + `, "PlayState": {"IsPaused": ` + paused + `}}]`
}

func TestJellyfinLibrary(t *testing.T) {
	f := newFakeJellyfin(t)
	f.set("/Sessions", jellyfinPlays(episode, "false"))
	ctx := context.Background()
	out, err := jellyfinLibrary(ctx, f.Client(), mediaCred(f), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := asJSON(t, out)
	for _, want := range []string{`"title":"Dune (2021)"`, `"minutes":155`, `"movies":2`, `Sam is playing Severance S02E01 \"Hello, Ms. Cobel\" on Living Room TV`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if _, err := jellyfinLibrary(ctx, f.Client(), mediaCred(f), map[string]any{"title": "dune & more"}); err != nil || f.saw("searchTerm=dune+%26+more") != 1 {
		t.Errorf("looked up %v: %v", f.asked, err)
	}
	f.set("/Items", `{"Items": [], "TotalRecordCount": 0}`)
	if _, err := jellyfinLibrary(ctx, f.Client(), mediaCred(f), map[string]any{"genre": "Opera"}); err == nil {
		t.Error("a genre with nothing in it gave suggestions")
	}
}

func TestJellyfinDevices(t *testing.T) {
	f := newFakeJellyfin(t)
	now := time.Now().UTC().Format(time.RFC3339)
	plays := `"Capabilities": {"PlayableMediaTypes": ["Video"]}`
	f.set("/Devices", `{"Items": [
		{"Name": "TV", "CustomName": "Living Room TV", "Id": "tv-1", "AppName": "Jellyfin Android TV", "DateLastActivity": "`+now+`", `+plays+`},
		{"Name": "old", "Id": "old", "AppName": "x", "DateLastActivity": "2020-01-01T00:00:00Z", `+plays+`},
		{"Name": "script", "Id": "s", "AppName": "x", "DateLastActivity": "`+now+`", "Capabilities": {}},
		{"Name": "odd", "Id": "a/b", "AppName": "x", "DateLastActivity": "`+now+`", `+plays+`}]}`)
	list := jellyfinDevices(context.Background(), f.Client(), mediaCred(f))
	if len(list) != 2 || list[0].Device != "jellyfin/playing" || list[1].Device != "jellyfin/playing/tv-1" || list[1].Name != "Jellyfin on Living Room TV (Jellyfin Android TV)" {
		t.Errorf("devices are %+v", list)
	}
}

// The states two sessions make: one that plays counts over a paused one.
func TestMediaStates(t *testing.T) {
	got := mediaStates("jellyfin", []mediaSession{{id: "a", paused: true}, {id: "b"}, {id: "c", paused: true}}, []string{"jellyfin/playing", "jellyfin/playing/a", "jellyfin/playing/z"})
	if got["jellyfin/playing"].state != "on" || got["jellyfin/playing/a"].state != "paused" || got["jellyfin/playing/z"].state != "off" || len(got) != 3 {
		t.Errorf("states are %+v", got)
	}
}

func TestJellyfinWatch(t *testing.T) {
	poll := mediaPoll
	mediaPoll = 5 * time.Millisecond
	f := newFakeJellyfin(t)
	f.set("/Sessions", jellyfinPlays(dune, "true"))
	ctx, cancel := context.WithCancel(context.Background())
	changes, done := make(chan DeviceChange, 20), make(chan struct{})
	go func() {
		defer close(done)
		_ = watchMedia(ctx, "jellyfin", []string{"jellyfin/playing/tv-1"}, func() ([]mediaSession, error) { return jellyfinPlaying(ctx, f.Client(), mediaCred(f)) }, func(c DeviceChange) { changes <- c })
	}()
	t.Cleanup(func() { cancel(); <-done; mediaPoll = poll })
	for from, end := f.saw("/Sessions"), time.Now().Add(5*time.Second); f.saw("/Sessions") < from+3; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the watch stopped asking")
		}
	}
	// What was paused as it started isn't told: the first change is this.
	for _, step := range []struct{ sessions, from, to, detail string }{
		{jellyfinPlays(dune, "false"), "paused", "on", "Sam is playing Dune (2021) on Living Room TV"},
		{jellyfinPlays(dune, "true"), "on", "paused", "Sam paused Dune (2021) on Living Room TV"},
		{jellyfinPlays(`{"Name": "A song", "MediaType": "Audio"}`, "false"), "paused", "off", "It stopped. Before that: Sam paused Dune (2021) on Living Room TV"},
	} {
		f.set("/Sessions", step.sessions)
		select {
		case c := <-changes:
			if c.Device != "jellyfin/playing/tv-1" || c.From != step.from || c.To != step.to || c.Detail != step.detail {
				t.Errorf("told of %+v, want %+v", c, step)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("not told of %s", step.to)
		}
	}
}
