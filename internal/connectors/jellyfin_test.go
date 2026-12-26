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
func TestJellyfinStates(t *testing.T) {
	session := func(id string, paused bool) jellyfinSession {
		s := jellyfinSession{ID: id, Playing: &jellyfinItem{Name: "Dune"}}
		s.State.Paused = paused
		return s
	}
	got := jellyfinStates([]jellyfinSession{session("a", true), session("b", false), session("c", true)}, []string{"jellyfin/playing", "jellyfin/playing/a", "jellyfin/playing/z"})
	if got["jellyfin/playing"].state != "on" || got["jellyfin/playing/a"].state != "paused" || got["jellyfin/playing/z"].state != "off" || len(got) != 3 {
		t.Errorf("states are %+v", got)
	}
}

func TestJellyfinWatch(t *testing.T) {
	poll := jellyfinPoll
	jellyfinPoll = 5 * time.Millisecond
	f := newFakeJellyfin(t)
	f.set("/Sessions", jellyfinPlays(dune, "true"))
	ctx, cancel := context.WithCancel(context.Background())
	changes, done := make(chan DeviceChange, 20), make(chan struct{})
	go func() {
		defer close(done)
		_ = jellyfinWatch(ctx, f.Client(), mediaCred(f), []string{"jellyfin/playing/tv-1"}, func(c DeviceChange) { changes <- c })
	}()
	t.Cleanup(func() { cancel(); <-done; jellyfinPoll = poll })
	for from, end := f.saw("/Sessions"), time.Now().Add(5*time.Second); f.saw("/Sessions") < from+3; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the watch stopped asking")
		}
	}
	// What was paused as it started isn't told: the first change is this.
	for _, step := range []struct{ sessions, from, to, detail string }{
		{jellyfinPlays(dune, "false"), "paused", "on", "Sam is playing Dune (2021) on Living Room TV"},
		{jellyfinPlays(dune, "true"), "on", "paused", "Sam paused Dune (2021) on Living Room TV"},
		{`[]`, "paused", "off", "It stopped. Before that: Sam paused Dune (2021) on Living Room TV"},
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

// seerrPage is Seerr's list of waiting requests: a movie or a show with its
// seasons, by request ID and TMDB ID.
func seerrPage(items ...string) string {
	return `{"pageInfo": {"results": 2}, "results": [` + strings.Join(items, ",") + `]}`
}

const (
	askDune     = `{"id": 1, "type": "movie", "media": {"tmdbId": 11}, "requestedBy": {"displayName": "Ana"}, "createdAt": "2026-12-20T10:00:00Z"}`
	askDuneTwo  = `{"id": 2, "type": "movie", "is4k": true, "media": {"tmdbId": 12}, "requestedBy": {"displayName": "Ben"}, "createdAt": "2026-12-21T10:00:00Z"}`
	askSeverane = `{"id": 3, "type": "tv", "media": {"tmdbId": 13}, "seasons": [{"seasonNumber": 1}, {"seasonNumber": 2}], "requestedBy": {"displayName": "Ana"}, "createdAt": "2026-12-22T10:00:00Z"}`
	askUnknown  = `{"id": 4, "type": "movie", "media": {"tmdbId": 99}, "requestedBy": {"displayName": "Ben"}, "createdAt": "2026-12-22T11:00:00Z"}`
)

func newFakeSeerr(t *testing.T) *fakeMedia {
	return newFakeMedia(t, "X-Api-Key", mediaKey, http.StatusForbidden, "/api/v1/status", map[string]string{
		"/api/v1/status":            `{"version": "3.5.2"}`,
		"/api/v1/request/count":     `{"pending": 2}`,
		"/api/v1/request":           seerrPage(askDuneTwo, askDune),
		"/api/v1/movie/11":          `{"title": "Dune", "releaseDate": "2021-09-15"}`,
		"/api/v1/movie/12":          `{"title": "Dune: Part Two", "releaseDate": "2024-02-27"}`,
		"/api/v1/tv/13":             `{"name": "Severance", "firstAirDate": "2022-02-17"}`,
		"/api/v1/request/1/approve": `{}`,
		"/api/v1/request/2/decline": `{}`,
	})
}

func TestSeerrConnects(t *testing.T) {
	f := newFakeSeerr(t)
	account, err := Seerr{}.Check(context.Background(), f.Client(), mediaCred(f))
	if err != nil || account != "Seerr 3.5.2" {
		t.Errorf("connected as %q: %v", account, err)
	}
	_, err = Seerr{}.Check(context.Background(), f.Client(), Credential{"url": f.URL, "key": "wrong"})
	if code, args := contracts.ErrorCode(err); code != "LOCAL_APP_KEY" || args["where"] != "Settings › General" {
		t.Errorf("a wrong key gave %v", err)
	}
}

func TestSeerrAnswers(t *testing.T) {
	f := newFakeSeerr(t)
	ctx := context.Background()
	answer := func(title, answer string) error {
		_, err := seerrAnswer(ctx, f.Client(), mediaCred(f), map[string]any{"title": title, "answer": answer})
		return err
	}
	// "Dune" is the one named just that, not Part Two as well.
	if err := answer("dune", "approve"); err != nil || f.saw("POST /api/v1/request/1/approve") != 1 {
		t.Errorf("approving gave %v", err)
	}
	if err := answer("Dune: Part Two (2024)", "Decline"); err != nil || f.saw("POST /api/v1/request/2/decline") != 1 {
		t.Errorf("declining gave %v", err)
	}
	f.set("/api/v1/request", seerrPage(askDuneTwo, askSeverane))
	for title, a := range map[string]string{"Heat": "approve", "Severance": "delete", "": "approve", "e": "approve"} {
		if err := answer(title, a); err == nil {
			t.Errorf("%s %q was accepted", a, title)
		}
	}
	if n := f.saw("POST "); n != 2 {
		t.Errorf("%d answers were sent", n)
	}
}

// Only requests since the last look are news, each in words, and one whose
// title Seerr can't look up is still told.
func TestSeerrNews(t *testing.T) {
	f := newFakeSeerr(t)
	read := seerrNew(context.Background(), f.Client(), mediaCred(f))
	_, place, err := read(newsPlace{})
	if err != nil {
		t.Fatal(err)
	}
	f.set("/api/v1/request", seerrPage(askUnknown, askSeverane, askDuneTwo))
	items, place, err := read(place)
	if err != nil || len(items) != 2 ||
		items[0].line != "Severance (2022) season 1, 2, asked for by Ana" ||
		items[1].line != "Movie 99 at TMDB, asked for by Ben" {
		t.Errorf("news is %+v: %v", items, err)
	}
	// Answered, so none are left; the next look has nothing new.
	f.set("/api/v1/request", seerrPage())
	if items, place, err = read(place); err != nil || len(items) != 0 || place.event != 4 {
		t.Errorf("then %+v at %+v: %v", items, place, err)
	}
}
