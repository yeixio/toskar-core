package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/reqid"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) lines(t *testing.T) []map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(l.b.String()), "\n") {
		var m map[string]any
		if line != "" {
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			out = append(out, m)
		}
	}
	return out
}

// One failed chat's log lines, its events and its answer all say the same
// request ID, so it can be followed through daemon.log (#71).
func TestAFailedChatSharesOneRequestID(t *testing.T) {
	var log lockedBuffer
	a, _ := waitTestAppLogging(t, slog.New(slog.NewJSONHandler(&log, nil)), "llama-server: something broke", 1000)
	id, sub := a.Bus.Subscribe()
	defer a.Bus.Unsubscribe(id)

	const sent = "follow-me-1"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(`{"message":"Write a limerick","stream":false,"model":"chosen-model"}`))
	req.Host, req.RemoteAddr = "127.0.0.1:7331", "127.0.0.1:5000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(reqid.Header, sent)
	res := httptest.NewRecorder()
	a.API.Handler().ServeHTTP(res, req)
	if got := res.Header().Get(reqid.Header); got != sent {
		t.Fatalf("the answer says %q", got)
	}

	want := map[string]bool{events.TaskCreated: false, events.ModelLoadStarted: false}
	deadline := time.After(10 * time.Second)
	for left := len(want); left > 0; {
		select {
		case e := <-sub:
			if seen, ok := want[e.Type]; ok && !seen {
				want[e.Type] = true
				left--
				if e.RequestID != sent {
					t.Errorf("%s has %q", e.Type, e.RequestID)
				}
			}
		case <-deadline:
			t.Fatalf("events seen: %v", want)
		}
	}
	// The chat's own line comes once its run is saved, after the answer.
	found := map[string]bool{}
	for end := time.Now().Add(10 * time.Second); !found["chat failed"] && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for _, line := range log.lines(t) {
			if line[reqid.Key] == sent {
				found[line["msg"].(string)] = true
			}
		}
	}
	if !found["chat failed"] || !found["http"] {
		t.Errorf("lines with the ID: %v\n%v", found, log.lines(t))
	}
}
