package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/yeixio/toskar-core/internal/news"
)

type fixedNews struct{}

func (fixedNews) Get(context.Context) (news.View, error) {
	return news.View{Enabled: true, Items: []news.Item{{ID: "a", Title: "New model"}}}, nil
}

type namesLanguage struct{}

func (namesLanguage) Into(v news.View, lang string) news.View {
	v.Translation = lang
	return v
}

// Only the app's own languages are translated into, and never English
// (#794): a request can't have the model write in anything it likes.
func TestNewsLanguage(t *testing.T) {
	s := &Server{}
	s.BindNews(fixedNews{}, namesLanguage{})
	for query, want := range map[string]string{
		"":                          "",
		"?language=en":              "",
		"?language=en-GB":           "",
		"?language=fr":              "fr",
		"?language=fr-CA":           "fr",
		"?language=zh-TW":           "zh-Hant",
		"?language=../../etc":       "",
		"?language=Klingon,+rudely": "",
	} {
		w := httptest.NewRecorder()
		s.handleGetNews(w, httptest.NewRequest("GET", "/api/v1/news"+query, nil))
		var v news.View
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if v.Translation != want {
			t.Errorf("%q: into %q, want %q", query, v.Translation, want)
		}
	}
}
