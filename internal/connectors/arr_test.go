package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const arrSecret = "0123456789abcdef0123456789abcdef"

// fakeArr is a simulated Sonarr or Radarr: answers as Sonarr 4.0.15 and
// Radarr 5.26 give them, cut to the parts Toskar reads.
type fakeArr struct {
	*httptest.Server
	mu       sync.Mutex
	app      string
	answers  map[string]string
	commands []string
	added    []string
	refuse   string // what it says to anything added
	asked    int
}

func newFakeArr(t *testing.T, app string, answers map[string]string) *fakeArr {
	t.Helper()
	f := &fakeArr{app: app, answers: answers}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != arrSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/api/v3")
		switch {
		case path == "/system/status":
			fmt.Fprintf(w, `{"appName": %q, "instanceName": %q, "version": "4.0.15.2941"}`, f.app, f.app)
		case path == "/command" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			f.commands = append(f.commands, string(body))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 9, "status": "queued"}`))
		case r.Method == http.MethodPost && f.refuse != "":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(f.refuse))
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			f.added = append(f.added, string(body))
			w.WriteHeader(http.StatusCreated)
		case f.answers[path] != "":
			if path == "/history" {
				f.asked++
			}
			_, _ = w.Write([]byte(f.answers[path]))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeArr) set(path, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[path] = answer
}

func (f *fakeArr) polls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func (f *fakeArr) cred() Credential { return Credential{"url": f.URL, "key": arrSecret} }

const severance = `{"id": 1, "title": "Severance", "year": 2022, "monitored": true}`

func sonarrAnswers() map[string]string {
	soon := time.Now().Add(30 * time.Hour).UTC().Format(time.RFC3339)
	episode := func(n int, title string) string {
		return fmt.Sprintf(`"seasonNumber": 2, "episodeNumber": %d, "title": %q`, n, title)
	}
	return map[string]string{
		"/calendar": `[{` + episode(3, "Who Is Alive?") + `, "airDateUtc": "` + soon + `", "hasFile": false, "series": ` + severance + `}]`,
		"/queue": `{"totalRecords": 3, "records": [
			{"title": "Sev.S02E02", "status": "downloading", "trackedDownloadStatus": "ok", "size": 1000, "sizeleft": 250, "timeleft": "00:12:00", "downloadId": "a", "series": ` + severance + `, "episode": {` + episode(2, "Goodbye, Mrs. Selvig") + `}},
			{"title": "Pack", "status": "completed", "trackedDownloadStatus": "warning", "size": 10, "sizeleft": 0, "downloadId": "b", "series": ` + severance + `, "episode": {` + episode(4, "Four") + `}, "statusMessages": [{"title": "x", "messages": ["No files found are eligible for import"]}]},
			{"title": "Pack", "status": "completed", "downloadId": "b", "series": ` + severance + `, "episode": {` + episode(5, "Five") + `}}]}`,
		"/wanted/missing": `{"totalRecords": 12, "records": [{` + episode(1, "Hello, Ms. Cobel") + `, "series": ` + severance + `}]}`,
		"/health":         `[{"source": "UpdateCheck", "type": "warning", "message": "New update is available"}, {"source": "IndexerStatusCheck", "type": "error", "message": "All indexers are unavailable"}]`,
		"/series": `[` + severance + `, {"id": 2, "title": "The Office", "year": 2001, "monitored": true}, {"id": 3, "title": "The Office (US)", "year": 2005, "monitored": true},
			{"id": 4, "title": "Marvel's Agents of S.H.I.E.L.D.", "year": 2013, "monitored": false}]`,
		"/history": `{"records": []}`,
	}
}

func TestSonarrOverviewSaysWhatsComing(t *testing.T) {
	f := newFakeArr(t, "Sonarr", sonarrAnswers())
	out, err := Sonarr.overview(context.Background(), f.Client(), f.cred(), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	for _, want := range []string{
		`"episode":"Severance S02E03 \"Who Is Alive?\""`, `"airs":`,
		`"percent":75`, `"time_left":"00:12:00"`,
		// A download with several episodes is one, and says why it's stuck.
		`"episodes":2`, `"title":"Severance season 2"`, `"needs_attention":"No files found are eligible for import"`,
		`"missing_total":12`, `"problems":["All indexers are unavailable"]`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	out, err = Sonarr.overview(context.Background(), f.Client(), f.cred(), map[string]any{"title": "marvels agents of shield"})
	if err != nil || out["matched"] != 1 {
		t.Fatalf("the show by a loose name: %v %v", out, err)
	}
}

func TestRadarrCountsOnlyMoviesThatAreOut(t *testing.T) {
	f := newFakeArr(t, "Radarr", map[string]string{
		"/calendar": `[]`, "/queue": `{"records": []}`, "/health": `[]`,
		"/wanted/missing": `{"totalRecords": 3, "records": [{"title": "Next Year", "year": 2028}, {"title": "Dune", "year": 2021, "isAvailable": true}, {"title": "Dune", "year": 1984, "isAvailable": true}]}`,
		"/movie":          `[{"id": 1, "title": "Dune", "year": 2021, "monitored": true}, {"id": 2, "title": "Dune", "year": 1984, "monitored": true}, {"id": 3, "title": "Heat", "year": 1995, "monitored": true, "hasFile": true}]`,
	})
	out, err := Radarr.overview(context.Background(), f.Client(), f.cred(), nil)
	if err != nil || out["missing_total"] != 2 || !slices.Equal(out["missing"].([]string), []string{"Dune (2021)", "Dune (1984)"}) {
		t.Fatalf("got %v, %v", out, err)
	}
	for title, want := range map[string]string{"dune": "Ask which one", "Heat": "downloaded already", "Up": "isn't in Radarr"} {
		if _, err := Radarr.search(context.Background(), f.Client(), f.cred(), map[string]any{"title": title}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", title, err)
		}
	}
	if _, err := Radarr.search(context.Background(), f.Client(), f.cred(), map[string]any{"title": "Dune (1984)"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{`{"movieIds":[2],"name":"MoviesSearch"}`}; !slices.Equal(f.commands, want) {
		t.Errorf("sent %v", f.commands)
	}
}

func TestSonarrSearches(t *testing.T) {
	f := newFakeArr(t, "Sonarr", sonarrAnswers())
	search := func(args map[string]any) error {
		_, err := Sonarr.search(context.Background(), f.Client(), f.cred(), args)
		return err
	}
	for _, args := range []map[string]any{{}, {"title": "severance"}, {"title": "Severance (2022)", "season": 2.0}, {"title": "the office"}} {
		if err := search(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	if want := []string{`{"name":"MissingEpisodeSearch"}`, `{"name":"SeriesSearch","seriesId":1}`, `{"name":"SeasonSearch","seasonNumber":2,"seriesId":1}`, `{"name":"SeriesSearch","seriesId":2}`}; !slices.Equal(f.commands, want) {
		t.Errorf("sent %v", f.commands)
	}
	for want, args := range map[string]map[string]any{
		"isn't watched for": {"title": "agents of shield"}, "Ask which one": {"title": "offi"},
		"isn't in Sonarr": {"title": "Dune"}, "needs its show": {"season": 1.0},
	} {
		if err := search(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %s", args, err, want)
		}
	}
}

func TestArrConnects(t *testing.T) {
	sonarr, radarr := newFakeArr(t, "Sonarr", sonarrAnswers()), newFakeArr(t, "Radarr", map[string]string{})
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(db.SQL, &memSecrets{m: map[string]string{}}, &memRegistry{tools: map[string]tools.Tool{}}, Sonarr, Radarr)
	bare := strings.TrimPrefix(sonarr.URL, "http://")
	st, err := m.Connect(context.Background(), "sonarr", map[string]string{"url": bare, "key": arrSecret})
	if err != nil || st.Account != "Sonarr 4.0.15.2941" || st.Values["url"] != sonarr.URL {
		t.Fatalf("connected as %+v, %v", st, err)
	}
	if raw, _ := json.Marshal(st); strings.Contains(string(raw), arrSecret) {
		t.Error("the key is shown")
	}
	devices, err := m.Devices(context.Background())
	if err != nil || len(devices) != 4 || !slices.ContainsFunc(devices, func(d Device) bool { return d.Device == "sonarr/ready" && d.Connector == "sonarr" }) {
		t.Errorf("devices %v, %v", devices, err)
	}
	for want, values := range map[string]map[string]string{
		"LOCAL_APP_KEY":         {"url": sonarr.URL, "key": "wrong"},
		"LOCAL_APP_OTHER":       {"url": radarr.URL, "key": arrSecret},
		"LOCAL_APP_UNREACHABLE": {"url": "ftp://nas", "key": arrSecret},
	} {
		_, err := m.Connect(context.Background(), "sonarr", values)
		if code, _ := contracts.ErrorCode(err); code != want {
			t.Errorf("%v: %v (%s), want %s", values["url"], err, code, want)
		}
	}
}

func TestArrAddresses(t *testing.T) {
	for typed, want := range map[string]string{
		"nas":                   "http://nas:8989 https://nas http://nas",
		"192.168.1.20:9000":     "http://192.168.1.20:9000 https://192.168.1.20:9000",
		"nas.local/sonarr/":     "http://nas.local/sonarr https://nas.local/sonarr",
		"https://tv.example.ts": "https://tv.example.ts",
		"http://nas/?apikey=x":  "", "": "",
	} {
		got, _ := Sonarr.app().addresses(typed)
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %v, want %s", typed, got, want)
		}
	}
}

// The key goes only to the address given, whatever answers there.
func TestArrKeepsItsKeyFromAnotherHost(t *testing.T) {
	var got string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("X-Api-Key") }))
	defer other.Close()
	sends := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer sends.Close()
	_, err := Sonarr.Check(context.Background(), sends.Client(), Credential{"url": sends.URL, "key": arrSecret})
	if err == nil || got != "" {
		t.Errorf("the other host got %q, err %v", got, err)
	}
}

// arrHistory is a page of history: an event for each id, type, and episode.
func arrHistory(events ...string) string {
	return `{"records": [` + strings.Join(events, ",") + `]}`
}

func arrImported(id int, kind string, episode int) string {
	return fmt.Sprintf(`{"id": %d, "eventType": %q, "sourceTitle": "Sev", "quality": {"quality": {"name": "WEBDL-1080p"}}, "data": {"message": "Out of space"}, "series": %s, "episode": {"seasonNumber": 2, "episodeNumber": %d}}`, id, kind, severance, episode)
}

// A season arriving over several looks starts one run, with every episode,
// and what was there before isn't news, nor is it news again after a drop.
func TestArrWatchTellsOfWhatsNewOnce(t *testing.T) {
	poll := newsPoll
	newsPoll = 20 * time.Millisecond
	t.Cleanup(func() { newsPoll = poll })
	answers := sonarrAnswers()
	old := arrImported(7, "downloadFolderImported", 1)
	answers["/history"] = arrHistory(old)
	f := newFakeArr(t, "Sonarr", answers)
	m := &Manager{client: f.Client()}
	changes := make(chan DeviceChange, 20)
	start := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = m.watchNews(ctx, "sonarr", []string{"sonarr/ready", "sonarr/failed", "sonarr/problem"}, Sonarr.whatsNew(ctx, m.client, f.cred()), func(c DeviceChange) { changes <- c })
		}()
		return func() { cancel(); <-done }
	}
	looks := func(n int) {
		t.Helper()
		for from, end := f.polls(), time.Now().Add(5*time.Second); f.polls() < from+n; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the watch stopped asking")
			}
		}
	}
	next := func() DeviceChange {
		t.Helper()
		select {
		case c := <-changes:
			return c
		case <-time.After(5 * time.Second):
			t.Fatal("nothing was told")
			return DeviceChange{}
		}
	}
	stop := start()
	looks(3)
	f.set("/history", arrHistory(arrImported(9, "downloadFolderImported", 2), arrImported(8, "grabbed", 2), old))
	c := next()
	if c.Device != "sonarr/ready" || c.To != "on" || c.Detail != "- Severance S02E02, WEBDL-1080p" {
		t.Errorf("told of %+v", c)
	}
	f.set("/history", arrHistory(arrImported(11, "downloadFolderImported", 4), arrImported(10, "downloadFolderImported", 3)))
	if c = next(); c.Detail != "- Severance S02E03, WEBDL-1080p\n- Severance S02E04, WEBDL-1080p" {
		t.Errorf("told of %+v", c)
	}
	looks(2)
	stop()

	// What happens while the watch is down is told when it's back.
	f.set("/history", arrHistory(arrImported(12, "downloadFailed", 5), arrImported(11, "downloadFolderImported", 4)))
	f.set("/health", `[{"source": "RootFolderCheck", "type": "error", "message": "Missing root folder: /tv"}]`)
	stop = start()
	if c = next(); c.Device != "sonarr/failed" || c.Detail != "- Severance S02E05, WEBDL-1080p: Out of space" {
		t.Errorf("told of %+v", c)
	}
	if c = next(); c.Device != "sonarr/problem" || c.Detail != "- Missing root folder: /tv" {
		t.Errorf("told of %+v", c)
	}
	looks(2)
	stop()
	if len(changes) > 0 {
		t.Errorf("told again of %+v", <-changes)
	}
}

// A title is added as the service's own page does, where the library's
// others are, and never when it could be another.
func TestArrAdds(t *testing.T) {
	f := newFakeArr(t, "Radarr", map[string]string{
		"/movie/lookup": `[{"title": "Dune", "year": 2021, "tmdbId": 438631, "images": []}, {"title": "Dune", "year": 1984, "tmdbId": 841}, {"title": "Dune: Part Two", "year": 2024, "tmdbId": 693134}, {"id": 5, "title": "Heat", "year": 1995}]`,
		"/movie":        `[{"id": 5, "title": "Heat", "year": 1995, "path": "/films/Heat", "qualityProfileId": 4}]`,
		"/rootfolder":   `[{"path": "/gone", "accessible": false}, {"path": "/film", "accessible": true}, {"path": "/films", "accessible": true}]`, "/qualityprofile": `[{"id": 1}, {"id": 4}]`,
	})
	add := func(args map[string]any) (map[string]any, error) {
		return Radarr.add(context.Background(), f.Client(), f.cred(), args)
	}
	for want, args := range map[string]map[string]any{
		"Dune (2021), Dune (1984). Ask": {"title": "dune"}, "in Radarr already": {"title": "Heat"},
		"nothing called": {"title": "Dune", "year": 1999.0}, "title is required": {},
	} {
		if _, err := add(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %s", args, err, want)
		}
	}
	if len(f.added) > 0 {
		t.Fatalf("added %v", f.added)
	}
	out, err := add(map[string]any{"title": "Dune", "year": 2021.0})
	if err != nil || out["added"] != "Dune (2021)" {
		t.Fatalf("got %v, %v", out, err)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(f.added[0]), &sent)
	if sent["tmdbId"] != 438631.0 || sent["rootFolderPath"] != "/films" || sent["qualityProfileId"] != 4.0 || sent["monitored"] != true || sent["addOptions"].(map[string]any)["searchForMovie"] != true {
		t.Errorf("sent %v", sent)
	}

	s := newFakeArr(t, "Sonarr", map[string]string{
		"/series/lookup": `[{"title": "Severance", "year": 2022, "tvdbId": 371980, "seasons": [{"seasonNumber": 1}]}]`,
		"/series":        `[]`, "/rootfolder": `[{"path": "/tv", "accessible": true}]`, "/qualityprofile": `[{"id": 6}, {"id": 1}]`,
	})
	if _, err := Sonarr.add(context.Background(), s.Client(), s.cred(), map[string]any{"title": "severance", "episodes": "new"}); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(s.added[0]), &sent)
	if sent["tvdbId"] != 371980.0 || sent["addOptions"].(map[string]any)["monitor"] != "future" || sent["qualityProfileId"] != 6.0 {
		t.Errorf("sent %v", sent)
	}
	s.refuse = `[{"propertyName": "Path", "errorMessage": "Folder is not writable by user 'sonarr'"}]`
	if _, err := Sonarr.add(context.Background(), s.Client(), s.cred(), map[string]any{"title": "severance"}); err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Errorf("a refusal said %v", err)
	}
	s.set("/rootfolder", `[]`)
	if _, err := Sonarr.add(context.Background(), s.Client(), s.cred(), map[string]any{"title": "severance"}); err == nil || !strings.Contains(err.Error(), "root folder") {
		t.Errorf("without a folder: %v", err)
	}
}
