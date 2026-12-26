package api

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/news"
	"github.com/yeixio/toskar-core/internal/offline"
)

// News is the AI news from toskar.ai (#750).
type News interface {
	Get(ctx context.Context) (news.View, error)
}

// NewsTranslator shows the news in another of the app's languages (#794).
type NewsTranslator interface {
	Into(v news.View, lang string) news.View
}

// BindNews attaches the news route. tr may be nil: the news is then only in
// English.
func (s *Server) BindNews(n News, tr NewsTranslator) { s.news, s.newsTranslator = n, tr }

func (s *Server) newsRoutes(api *mux.Router) {
	api.HandleFunc("/news", s.handleGetNews).Methods(http.MethodGet)
}

// handleGetNews is the news, read from toskar.ai when the copy kept here is
// over six hours old. With the setting off it's enabled: false and empty;
// when toskar.ai can't be reached, the kept copy comes back as stale.
func (s *Server) handleGetNews(w http.ResponseWriter, r *http.Request) {
	if s.news == nil {
		writeJSON(w, http.StatusOK, news.View{Items: []news.Item{}})
		return
	}
	v, err := s.news.Get(r.Context())
	if err != nil {
		if offline.Is(err) {
			writeErr(w, http.StatusBadGateway, offline.Code, offline.Message(err), nil)
			return
		}
		writeErr(w, http.StatusBadGateway, "NEWS_UNAVAILABLE", "the AI news couldn't be read from toskar.ai: "+err.Error(), nil)
		return
	}
	// language is the App language of whoever asks. Only the app's own
	// languages are translated into, so nobody can ask for endless ones.
	if lang := r.URL.Query().Get("language"); lang != "" && s.newsTranslator != nil {
		if lang = locale.Resolve(lang); lang != "" && lang != "en" {
			v = s.newsTranslator.Into(v, lang)
		}
	}
	writeJSON(w, http.StatusOK, v)
}
