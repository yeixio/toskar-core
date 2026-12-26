package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// told records what a wait was told.
type told struct {
	mu     sync.Mutex
	lines  []string
	cursor string
	ready  int
}

func (w *told) watch() EventWatch {
	add := func(s string) {
		w.mu.Lock()
		w.lines = append(w.lines, s)
		w.mu.Unlock()
	}
	place := func(c string) {
		w.mu.Lock()
		w.cursor = c
		w.mu.Unlock()
	}
	return EventWatch{
		Event:  func(e Event, cursor string) { add(e.ID + "@" + cursor + " " + e.Data); place(cursor) },
		Cursor: place,
		Missed: func() { add("missed") },
		Ready:  func() { w.mu.Lock(); w.ready++; w.mu.Unlock() },
	}
}

func (w *told) all() (string, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.lines, "\n"), w.cursor
}

// waitEvent runs a wait until until is true, stops it, and is its error.
func waitEvent(t *testing.T, m *Manager, id, name string, args map[string]any, cursor string, w *told, until func() bool) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.WatchEvent(ctx, id, name, args, cursor, w.watch()) }()
	deadline := time.After(15 * time.Second)
	for !until() {
		select {
		case err := <-done:
			return err
		case <-deadline:
			lines, _ := w.all()
			t.Fatalf("nothing came: %q", lines)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	return <-done
}

// A server's events stream to a wait, over a program's own output and over
// HTTP, with its secrets taken out and its place kept (#587).
func TestEventsStream(t *testing.T) {
	web := &streamableFake{t: t, f: &fake{}}
	srv := httptest.NewServer(web)
	defer srv.Close()
	for name, spec := range map[string]Spec{
		"program": fakeStdioSpec("Weather", map[string]string{"API_TOKEN": secretToken}),
		"web":     {Name: "Weather", URL: srv.URL + "/mcp"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			added, err := h.m.Add(ctx, AddRequest{Spec: &spec})
			if err != nil {
				t.Fatal(err)
			}
			// The one only a webhook gives isn't offered.
			if ev := added.Server.Events; len(ev) != 2 || ev[0].Name != "rain.started" || ev[0].Description == "" {
				t.Fatalf("events = %+v", ev)
			}
			types := h.m.EventTypes()
			if len(types) != 2 || types[0].Source != "weather" || !strings.Contains(string(types[0].InputSchema), "city") {
				t.Fatalf("types = %+v", types)
			}
			w := &told{}
			err = waitEvent(t, h.m, "weather", "rain.started", map[string]any{"city": "Oslo"}, "", w, func() bool { _, c := w.all(); return c == "c2" })
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ended with %v", err)
			}
			lines, _ := w.all()
			if !strings.HasPrefix(lines, "e1@c1 ") || strings.Contains(lines, "\n") || !strings.Contains(lines, `"Oslo"`) || strings.Contains(lines, "SUPERSECRET") || w.ready != 1 {
				t.Fatalf("told %q, ready %d", lines, w.ready)
			}
			// The server hears that the wait is over.
			waitFor(t, func() bool {
				if name == "web" {
					web.mu.Lock()
					defer web.mu.Unlock()
					return web.streams == 1
				}
				logs, _ := h.m.Logs("weather")
				return hasLog(logs, "stream cancelled")
			})
			// From a place, it says when some were skipped.
			w = &told{}
			_ = waitEvent(t, h.m, "weather", "rain.started", map[string]any{"city": "Oslo"}, "c2", w, func() bool { _, c := w.all(); return c == "c2" })
			if lines, _ := w.all(); !strings.HasPrefix(lines, "missed\n") {
				t.Fatalf("told %q", lines)
			}
			// A refusal and an end are errors.
			for args, want := range map[string]string{"": "city is required", "Gone": "Access revoked"} {
				a := map[string]any{}
				if args != "" {
					a["city"] = args
				}
				err := waitEvent(t, h.m, "weather", "rain.started", a, "", &told{}, func() bool { return false })
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("%q: %v", args, err)
				}
			}
			if err := waitEvent(t, h.m, "weather", "web.only", nil, "", &told{}, func() bool { return false }); !errors.Is(err, ErrNoEvent) {
				t.Fatal(err)
			}
			off := false
			if _, err := h.m.Update(ctx, "weather", Update{Enabled: &off}); err != nil {
				t.Fatal(err)
			}
			if err := waitEvent(t, h.m, "weather", "rain.started", nil, "", &told{}, func() bool { return false }); !errors.Is(err, ErrSourceOff) || len(h.m.EventTypes()) != 0 {
				t.Fatal(err)
			}
			if err := waitEvent(t, h.m, "nobody", "rain.started", nil, "", &told{}, func() bool { return false }); !errors.Is(err, ErrUnknown) {
				t.Fatal(err)
			}
		})
	}
}

// A server with no stream is asked, right away while it has more.
func TestEventsPoll(t *testing.T) {
	old := pollMin
	pollMin = time.Millisecond
	defer func() { pollMin = old }()
	h := newHarness(t)
	spec := fakeStdioSpec("Weather", nil)
	if _, err := h.m.Add(context.Background(), AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	w := &told{}
	_ = waitEvent(t, h.m, "weather", "wind.gust", nil, "", w, func() bool { _, c := w.all(); return c == "p3" })
	// Until the last of an answer is told, the place is still before it.
	if lines, _ := w.all(); lines != "g1@p1 {\"kmh\":80}\ng2@p2 {\"kmh\":80}\ng3@p3 {\"kmh\":80}" {
		t.Fatalf("told %q", lines)
	}
	w = &told{}
	_ = waitEvent(t, h.m, "weather", "wind.gust", nil, "too old", w, func() bool { _, c := w.all(); return c == "p3" })
	if lines, _ := w.all(); !strings.HasPrefix(lines, "missed\ng1@p1 ") {
		t.Fatalf("told %q", lines)
	}
}

// A source keeps running while something waits for its events.
func TestWaitingKeepsASourceRunning(t *testing.T) {
	h := newHarness(t)
	spec := fakeStdioSpec("Weather", nil)
	if _, err := h.m.Add(context.Background(), AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	h.m.IdleAfter = -time.Second
	w := &told{}
	_ = waitEvent(t, h.m, "weather", "rain.started", map[string]any{"city": "Oslo"}, "", w, func() bool {
		if _, c := w.all(); c != "c2" {
			return false
		}
		h.m.stopIdle()
		if v, _ := h.m.Get("weather"); !v.Running {
			t.Error("stopped while waited for")
		}
		return true
	})
	h.m.stopIdle()
	if v, _ := h.m.Get("weather"); v.Running {
		t.Error("still running once nothing waits")
	}
}

// A stream that says nothing for three heartbeats is dead.
func TestQuietEventStreamEnds(t *testing.T) {
	old := eventsHeartbeat
	eventsHeartbeat = 30 * time.Millisecond
	defer func() { eventsHeartbeat = old }()
	h := newHarness(t)
	srv := httptest.NewServer(&streamableFake{t: t, f: &fake{}})
	defer srv.Close()
	spec := Spec{Name: "Weather", URL: srv.URL + "/mcp"}
	if _, err := h.m.Add(context.Background(), AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err := waitEvent(t, h.m, "weather", "rain.started", map[string]any{"city": "Oslo"}, "", &told{}, func() bool { return false })
	if err == nil || !strings.Contains(err.Error(), "quiet") || time.Since(start) < 2*time.Second {
		t.Fatalf("after %s: %v", time.Since(start), err)
	}
}

func TestEventHeaders(t *testing.T) {
	for name, want := range map[string]string{"rain.started": "rain.started", "Régen": "=?base64?UsOpZ2Vu?=", " x": "=?base64?IHg=?="} {
		h := http.Header{}
		eventHeaders(h, mustJSON(map[string]any{"method": "events/poll", "params": map[string]any{"name": name}}))
		if h.Get("Mcp-Name") != want || h.Get("Mcp-Method") != "events/poll" {
			t.Fatalf("%q: %v", name, h)
		}
	}
	h := http.Header{}
	eventHeaders(h, mustJSON(map[string]any{"method": "tools/call", "params": map[string]any{"name": "events/x"}}))
	if len(h) != 0 {
		t.Fatalf("a tool call got %v", h)
	}
}
