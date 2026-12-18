package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/voice"
)

// Only an Admin sees and changes the Voice settings and installs Kitten
// (#1304).
func TestSpeechVoicesNeedAnAdmin(t *testing.T) {
	var set, installed, removed string
	srv := NewServer(Dependencies{
		SpeechVoices: func(context.Context) (speech.VoiceSettings, error) {
			return speech.VoiceSettings{Kitten: speech.KittenStatus{State: speech.KittenAbsent, Credit: speech.KittenCredit}}, nil
		},
		SetSpeechVoice: func(_ context.Context, lang, v string) error { set = lang + "=" + v; return nil },
		InstallKitten:  func(context.Context) error { installed = "yes"; return nil },
		RemoveKitten:   func(context.Context) error { removed = "yes"; return nil },
	})
	router := mux.NewRouter()
	srv.speechRoutes(router.PathPrefix("/api/v1").Subrouter())
	call := func(role auth.Role, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Person: auth.Person{ID: "p", Role: role}}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/speech/voices", ""},
		{http.MethodPut, "/api/v1/speech/voices/de", `{"voice":"kitten:de:lena"}`},
		{http.MethodPost, "/api/v1/speech/kitten", ""},
		{http.MethodDelete, "/api/v1/speech/kitten", ""},
	} {
		if w := call(auth.RoleMember, c.method, c.path, c.body); w.Code != http.StatusForbidden {
			t.Fatalf("a Member's %s %s: %d", c.method, c.path, w.Code)
		}
		if w := call(auth.RoleAdmin, c.method, c.path, c.body); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Powered by KittenML") {
			t.Fatalf("an Admin's %s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if set != "de=kitten:de:lena" || installed != "yes" || removed != "yes" {
		t.Fatalf("set %q installed %q removed %q", set, installed, removed)
	}
	if w := call(auth.RoleAdmin, http.MethodPut, "/api/v1/speech/voices/German", `{"voice":""}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a language that isn't a code: %d", w.Code)
	}
}

// An Admin makes a voice from a WAV recording (#1319): it's kept as 24 kHz
// mono, at most 20 seconds; a recording too long, not a WAV, or from a
// Member is turned away.
func TestAddClonedVoice(t *testing.T) {
	var gotName string
	var gotWAV []byte
	var gotSeconds float64
	srv := NewServer(Dependencies{
		SpeechVoices: func(context.Context) (speech.VoiceSettings, error) { return speech.VoiceSettings{}, nil },
		AddClonedVoice: func(_ context.Context, name string, wav []byte, seconds float64) (speech.ClonedVoice, error) {
			gotName, gotWAV, gotSeconds = name, wav, seconds
			return speech.ClonedVoice{ID: "clone:0123456789ab", Name: name}, nil
		},
		RemoveClonedVoice: func(_ context.Context, id string) error { gotName = "removed " + id; return nil },
	})
	router := mux.NewRouter()
	srv.speechRoutes(router.PathPrefix("/api/v1").Subrouter())
	call := func(role auth.Role, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Person: auth.Person{ID: "p", Role: role}}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	wav := func(seconds, rate int) string {
		return base64.StdEncoding.EncodeToString(voice.WAV(make([]int16, seconds*rate), rate))
	}
	body := func(audio string) string { return `{"name":"Grandpa","audio":"` + audio + `"}` }

	if w := call(auth.RoleMember, http.MethodPost, "/api/v1/speech/cloned-voices", body(wav(10, 16000))); w.Code != http.StatusForbidden {
		t.Fatalf("a Member: %d", w.Code)
	}
	if w := call(auth.RoleAdmin, http.MethodPost, "/api/v1/speech/cloned-voices", body(wav(30, 16000))); w.Code != http.StatusOK {
		t.Fatalf("an Admin: %d %s", w.Code, w.Body)
	}
	samples, rate, err := voice.ParseWAV(gotWAV)
	if err != nil || rate != 24000 || len(samples) != 20*24000 || gotSeconds != 20 || gotName != "Grandpa" {
		t.Fatalf("kept %d samples at %d (%v), %v s, %q", len(samples), rate, err, gotSeconds, gotName)
	}
	for _, bad := range []string{wav(70, 16000), base64.StdEncoding.EncodeToString([]byte("not audio")), "%%%"} {
		if w := call(auth.RoleAdmin, http.MethodPost, "/api/v1/speech/cloned-voices", body(bad)); w.Code != http.StatusBadRequest {
			t.Fatalf("bad audio: %d", w.Code)
		}
	}
	if w := call(auth.RoleAdmin, http.MethodDelete, "/api/v1/speech/cloned-voices/clone:0123456789ab", ""); w.Code != http.StatusOK || gotName != "removed clone:0123456789ab" {
		t.Fatalf("delete: %d %q", w.Code, gotName)
	}
}
