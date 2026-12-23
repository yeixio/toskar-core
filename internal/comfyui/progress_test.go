package comfyui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestProgressReader(t *testing.T) {
	var got []Progress
	r := progressReader{report: func(p Progress) { got = append(got, p) }}
	now := time.Unix(1000, 0)
	for i, m := range []string{
		`{"type":"status","data":{"status":{"exec_info":{"queue_remaining":1}}}}`,
		`{"type":"execution_start","data":{"prompt_id":"p1"}}`,
		`{"type":"executing","data":{"node":"4","prompt_id":"p1"}}`,
		`{"type":"progress","data":{"value":1,"max":4,"node":"3"}}`,
		`{"type":"progress","data":{"value":2,"max":4,"node":"3"}}`,
		"\x00\x00\x00\x01 a preview",
		`{"type":"progress","data":{"value":4,"max":4,"node":"3"}}`,
		`{"type":"executing","data":{"node":"8"}}`,
		// A node that only says it's done isn't counted.
		`{"type":"progress","data":{"value":1,"max":1,"node":"8"}}`,
		`{"type":"executing","data":{"node":null}}`,
	} {
		r.message([]byte(m), now.Add(time.Duration(i)*3*time.Second))
	}
	want := []Progress{{Stage: "loading"}, {Stage: "drawing", Step: 1, Steps: 4}, {Stage: "drawing", Step: 2, Steps: 4, SecondsLeft: 6},
		{Stage: "drawing", Step: 4, Steps: 4}, {Stage: "finishing"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// A run listens as the client that queued the workflow, with the token.
func TestRunReportsProgress(t *testing.T) {
	f := &fake{token: "s3cret"}
	var mu sync.Mutex
	listening := ""
	said := make(chan struct{})
	ws := websocket.Server{Handler: func(conn *websocket.Conn) {
		mu.Lock()
		listening = conn.Request().URL.Query().Get("clientId")
		mu.Unlock()
		_ = websocket.Message.Send(conn, `{"type":"execution_start","data":{}}`)
		_ = websocket.Message.Send(conn, `{"type":"progress","data":{"value":3,"max":20}}`)
		_, _ = io.Copy(io.Discard, conn)
	}}
	rest := f.handler(t)
	var queuedBy string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer s3cret":
			http.Error(w, "no", http.StatusUnauthorized)
		case r.URL.Path == "/ws":
			ws.ServeHTTP(w, r)
		case r.URL.Path == "/prompt":
			var body struct {
				ClientID string `json:"client_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			queuedBy = body.ClientID
			mu.Unlock()
			_, _ = io.WriteString(w, `{"prompt_id":"p1"}`)
		case r.URL.Path == "/history/p1":
			<-said
			rest.ServeHTTP(w, r)
		default:
			rest.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Poll: time.Millisecond}
	c.SetConfig(Config{BaseURL: srv.URL, Token: "s3cret"})
	var got []Progress
	if _, err := c.Run(context.Background(), map[string]any{}, func(p Progress) {
		got = append(got, p)
		if p.Step == 3 {
			close(said)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if want := []Progress{{Stage: "loading"}, {Stage: "drawing", Step: 3, Steps: 20}}; !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	if listening == "" || listening != queuedBy {
		t.Fatalf("listened as %q, queued as %q", listening, queuedBy)
	}
}

// Without its messages, a run still finishes.
func TestRunWithoutMessages(t *testing.T) {
	c := setup(t, &fake{}, "")
	files, err := c.Run(context.Background(), map[string]any{}, func(p Progress) { t.Errorf("reported %+v", p) })
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %d, %v", len(files), err)
	}
}

func TestStoreUse(t *testing.T) {
	s := &Store{Path: t.TempDir() + "/w.json"}
	prompt := func(name string) Workflow {
		in, err := Detect(fixture(t, "txt2img.json"))
		if err != nil {
			t.Fatal(err)
		}
		return Workflow{Name: name, Graph: fixture(t, "txt2img.json"), Inputs: in}
	}
	for _, name := range []string{"one", "two"} {
		if err := s.Save(prompt(name)); err != nil {
			t.Fatal(err)
		}
	}
	in, _ := Detect(fixture(t, "upscale.json"))
	if err := s.Save(Workflow{Name: "upscale", Graph: fixture(t, "upscale.json"), Inputs: in}); err != nil {
		t.Fatal(err)
	}
	uses := func() map[string]string {
		list, _ := s.List()
		out := map[string]string{}
		for _, w := range list {
			out[w.Name] = w.UseFor
		}
		return out
	}
	if _, err := s.Use("one", ForPictures); err != nil {
		t.Fatal(err)
	}
	// Another takes the use; saving a new version keeps it.
	if _, err := s.Use("two", ForPictures); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(prompt("two")); err != nil {
		t.Fatal(err)
	}
	if u := uses(); u["one"] != "" || u["two"] != ForPictures {
		t.Fatalf("uses = %v", u)
	}
	if _, err := s.Use("two", ""); err != nil || uses()["two"] != "" {
		t.Fatalf("cleared: %v %v", err, uses())
	}
	if _, err := s.Use("upscale", ForPictures); err == nil {
		t.Error("a workflow without a prompt makes pictures")
	}
	if _, err := s.Use("one", "music"); err == nil {
		t.Error("took an unknown use")
	}
	if _, err := s.Use("gone", ForClips); err != ErrNoWorkflow {
		t.Errorf("gone: %v", err)
	}
}
