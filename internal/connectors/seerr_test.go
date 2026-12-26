package connectors

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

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
