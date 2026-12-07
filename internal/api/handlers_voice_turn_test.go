package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/voice"
)

// turnChat answers like voiceLLM and keeps the chat it's in.
type turnChat struct{ id string }

func (c *turnChat) Respond(_ context.Context, text string, delta func(string)) error {
	if c.id == "" {
		c.id = "c-new"
	}
	delta("Hi! ")
	delta("You said " + text + ".")
	return nil
}

func (c *turnChat) Continue(_ context.Context, id string) error {
	if id != "c-mine" {
		return errors.New("not yours")
	}
	c.id = id
	return nil
}

func (c *turnChat) ConversationID() string { return c.id }

func (c *turnChat) Saved(context.Context) {}

func (c *turnChat) AnswerLanguage(context.Context, string) string { return "en" }

// A watch's tap-to-talk turn: a WAV goes up, and what was heard, the
// answer, and the chat to go on in stream back (#1509).
func TestVoiceTurn(t *testing.T) {
	mgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{
		Config: mgr,
		Voice: func(context.Context) (voice.Parts, error) {
			return voice.Parts{Transcriber: voiceSTT{}, Responder: &turnChat{}, Speaker: voiceTTS{}}, nil
		},
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	post := func(query string, body []byte) (*http.Response, string) {
		t.Helper()
		res, err := http.Post(ts.URL+"/api/v1/voice/turn"+query, "audio/wav", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	wav := voice.WAV(make([]int16, 16000), 16000)

	res, got := post("", wav)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%d %s", res.StatusCode, got)
	}
	want := "event: heard\ndata: {\"text\":\"hello\",\"language\":\"\"}\n\n" +
		"event: token\ndata: {\"content\":\"Hi! \"}\n\n" +
		"event: token\ndata: {\"content\":\"You said hello.\"}\n\n" +
		"event: done\ndata: {\"conversation_id\":\"c-new\",\"language\":\"en\"}\n\n"
	if got != want {
		t.Fatalf("stream:\n%s", got)
	}
	if d := checkResponse(specResponses.spec, "post", "/api/v1/voice/turn", 200, "text/event-stream", []byte(got)); len(d) > 0 {
		t.Errorf("against the spec: %v", d)
	}

	if _, got := post("?conversation_id=c-mine", wav); !strings.Contains(got, `"conversation_id":"c-mine"`) {
		t.Fatalf("going on: %s", got)
	}
	if res, _ := post("?conversation_id=c-theirs", wav); res.StatusCode != http.StatusNotFound {
		t.Fatalf("someone else's chat: %d", res.StatusCode)
	}
	if res, _ := post("", []byte("not audio")); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("not a WAV: %d", res.StatusCode)
	}
}
