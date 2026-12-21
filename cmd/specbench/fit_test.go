package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// The measured model has the computer to itself: the models the daemon
// loads by itself finish loading, then stop.
func TestStopOthers(t *testing.T) {
	defer func(was time.Duration) { pollEvery = was }(pollEvery)
	pollEvery = time.Millisecond
	looks, stopped := 0, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings":
			_, _ = w.Write([]byte(`{"main_model":{"model_id":"main","fits":true}}`))
		case "/api/v1/models":
			_, _ = w.Write([]byte(`[{"id":"measured","always_running":true},{"id":"kept","always_running":true},{"id":"idle"}]`))
		case "/api/v1/models/running":
			running := []runningView{{ModelID: "small", InstanceID: "1"}, {ModelID: "measured", InstanceID: "2"}}
			if looks++; looks > 3 {
				running = append(running, runningView{ModelID: "main", InstanceID: "3"})
			}
			if looks > 5 {
				running = append(running, runningView{ModelID: "kept", InstanceID: "4"})
			}
			_ = json.NewEncoder(w).Encode(running)
		default:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			stopped = append(stopped, r.URL.Path+" "+body["instance_id"])
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	if err := stopOthers(srv.URL, "measured"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/api/v1/models/small/stop 1", "/api/v1/models/main/stop 3", "/api/v1/models/kept/stop 4"}; !slices.Equal(stopped, want) || looks != 6 {
		t.Errorf("stopped %v after %d looks; want %v after 6", stopped, looks, want)
	}
}
