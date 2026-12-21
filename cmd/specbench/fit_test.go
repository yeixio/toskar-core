package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// The measured model has the computer to itself: the daemon's main model
// finishes loading, then stops.
func TestStopOthers(t *testing.T) {
	defer func(was time.Duration) { pollEvery = was }(pollEvery)
	pollEvery = time.Millisecond
	looks, stopped := 0, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings":
			_, _ = w.Write([]byte(`{"main_model":{"model_id":"main","fits":true}}`))
		case "/api/v1/models/running":
			running := []runningView{{ModelID: "small", InstanceID: "1"}, {ModelID: "measured", InstanceID: "2"}}
			if looks++; looks > 3 {
				running = append(running, runningView{ModelID: "main", InstanceID: "3"})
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
	if want := []string{"/api/v1/models/small/stop 1", "/api/v1/models/main/stop 3"}; !slices.Equal(stopped, want) || looks != 4 {
		t.Errorf("stopped %v after %d looks; want %v after 4", stopped, looks, want)
	}
}
