package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/mcp"
)

// weatherSource is a tool source on the web with one event, whose places are
// how many have happened.
type weatherSource struct {
	mu     sync.Mutex
	events []string
	asked  map[string]any
}

func (s *weatherSource) rain(cities ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, cities...)
}

func (s *weatherSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Arguments map[string]any `json:"arguments"`
			Cursor    *string        `json:"cursor"`
		} `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&m)
	if len(m.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var res any = map[string]any{}
	switch m.Method {
	case "initialize":
		res = map[string]any{"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "weather", "version": "1"},
			"capabilities": map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/events": map[string]any{}}}}
	case "events/list":
		res = map[string]any{"events": []any{map[string]any{"name": "rain.started", "delivery": []string{"poll"}}}}
	case "events/poll":
		s.mu.Lock()
		s.asked = m.Params.Arguments
		from := len(s.events)
		if m.Params.Cursor != nil {
			from, _ = strconv.Atoi(*m.Params.Cursor)
		}
		list := []any{}
		for i, city := range s.events[from:] {
			list = append(list, map[string]any{"eventId": fmt.Sprint("rain-", from+i), "name": "rain.started", "timestamp": "2026-12-26T10:00:00Z", "data": map[string]any{"city": city}})
		}
		res = map[string]any{"events": list, "cursor": strconv.Itoa(len(s.events)), "nextPollMs": 1000}
		s.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res})
}

// notedRuns keeps what each run was told.
type notedRuns struct {
	mu    sync.Mutex
	notes []string
	block chan struct{}
}

func (n *notedRuns) Execute(ctx context.Context, _ automations.Automation) (automations.Execution, error) {
	n.mu.Lock()
	n.notes = append(n.notes, automations.ChangeNote(ctx))
	block := n.block
	n.mu.Unlock()
	if block != nil {
		<-block
	}
	return automations.Execution{Text: "Done."}, nil
}

func (n *notedRuns) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.notes...)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

// A plugin's event runs the automation that waits for it with what it says.
// Ones that come meanwhile wait for the next run, and ones from while Toskar
// was off are told once it's back (#587).
func TestEventTriggers(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	oldCheck, oldRetry, oldBackoff := deviceRecheck, eventRunRetry, deviceBackoff
	deviceRecheck, eventRunRetry, deviceBackoff = 20*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { deviceRecheck, eventRunRetry, deviceBackoff = oldCheck, oldRetry, oldBackoff })
	source := &weatherSource{events: []string{"Long ago"}}
	srv := httptest.NewServer(source)
	defer srv.Close()
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	runs := &notedRuns{}
	a.AutomationRunner.Exec, a.AutomationRunner.Notify = runs, nil
	ctx := context.Background()
	added, err := a.MCP.Add(ctx, mcp.AddRequest{Spec: &mcp.Spec{Name: "Weather", URL: srv.URL + "/mcp"}})
	if err != nil {
		t.Fatal(err)
	}
	auto, err := a.Automations.Create(ctx, automations.CreateInput{Name: "Rain", ModelID: "m", Prompt: "Say to bring the washing in.",
		Schedule: automations.Schedule{Kind: automations.KindManual, TimeZone: "UTC"}, Notification: automations.Notification{Mode: automations.NotifyNone},
		Trigger: &automations.Trigger{Kind: automations.TriggerDevice, Connector: automations.ConnectorPlugin, Device: added.Server.ID + "/rain.started", Cooldown: 1, Arguments: map[string]any{"country": "NO"}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	place := func() string {
		got, err := a.Automations.Get(ctx, auto.ID)
		if err != nil {
			t.Fatal(err)
		}
		var st eventState
		_ = json.Unmarshal(got.WatchState, &st)
		return st.Cursor
	}
	start := func() (stop func()) {
		lctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		e := &eventTriggers{app: a}
		a.events = e
		go func() { defer close(done); e.loop(lctx) }()
		return func() { cancel(); <-done }
	}

	stop := start()
	eventually(t, "it didn't start from now", func() bool { return place() == "1" })
	runs.mu.Lock()
	runs.block = make(chan struct{})
	runs.mu.Unlock()
	source.rain("Oslo")
	eventually(t, "the event ran nothing", func() bool { return len(runs.all()) == 1 })
	if n := runs.all()[0]; !strings.Contains(n, "From Weather, the event rain.started, at 2026-12-26") || !strings.Contains(n, `{"city":"Oslo"}`) || strings.Contains(n, "Long ago") {
		t.Fatalf("told %q", n)
	}
	source.mu.Lock()
	asked := fmt.Sprint(source.asked)
	source.mu.Unlock()
	if asked != "map[country:NO]" {
		t.Fatalf("asked with %s", asked)
	}
	// While that run goes on, and then cools down, two more come.
	source.rain("Bergen")
	time.Sleep(1200 * time.Millisecond)
	source.rain("Bodø")
	time.Sleep(1200 * time.Millisecond)
	if n := len(runs.all()); n != 1 {
		t.Fatalf("%d runs at once", n)
	}
	runs.mu.Lock()
	close(runs.block)
	runs.block = nil
	runs.mu.Unlock()
	eventually(t, "the held events ran nothing", func() bool { return len(runs.all()) == 2 })
	if n := runs.all()[1]; !strings.Contains(n, "Bergen") || !strings.Contains(n, "Bodø") || strings.Contains(n, "Oslo") {
		t.Fatalf("told %q", n)
	}
	eventually(t, "the place wasn't kept", func() bool { return place() == "4" })
	stop()

	// Toskar is off for a while.
	source.rain("Tromsø")
	stop = start()
	defer stop()
	eventually(t, "what happened while it was off was lost", func() bool { return len(runs.all()) == 3 })
	if n := runs.all()[2]; !strings.Contains(n, "Tromsø") || strings.Contains(n, "Bodø") {
		t.Fatalf("told %q", n)
	}

	// Turned off, what happens meanwhile isn't told later.
	off, on := false, true
	if _, err := a.Automations.Update(ctx, auto.ID, automations.Patch{Enabled: &off}, time.Now()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the wait went on", func() bool { return place() == "" })
	source.rain("Narvik")
	if _, err := a.Automations.Update(ctx, auto.ID, automations.Patch{Enabled: &on}, time.Now()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it didn't start again", func() bool { return place() == "6" })
	source.rain("Molde")
	eventually(t, "it didn't run again", func() bool { return len(runs.all()) == 4 })
	if n := runs.all()[3]; strings.Contains(n, "Narvik") || !strings.Contains(n, "Molde") {
		t.Fatalf("told %q", n)
	}

	// It says why nothing can start it.
	code := func() string {
		d, err := a.automationDetail(ctx, auto.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d.TriggerErrorCode
	}
	if c := code(); c != "" {
		t.Fatalf("a problem while it works: %s", c)
	}
	if _, err := a.MCP.Update(ctx, added.Server.ID, mcp.Update{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it doesn't say its source is off", func() bool { return code() == "EVENT_SOURCE_OFF" })
	if list, err := a.listAutomations(ctx); err != nil || len(list) != 1 || list[0].TriggerError == "" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := a.MCP.Remove(ctx, added.Server.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it doesn't say its source is gone", func() bool { return code() == "EVENT_SOURCE_GONE" })
	if _, err := a.Automations.Get(ctx, auto.ID); err != nil {
		t.Fatal(errors.Join(errors.New("the automation went with its source"), err))
	}
}

func TestTakeEvents(t *testing.T) {
	many := make([]heldEvent, 50)
	if n := len(takeEvents(many)); n != eventsPerRun {
		t.Fatalf("took %d", n)
	}
	big := []heldEvent{{Event: mcp.Event{Data: strings.Repeat("x", eventTextPerRun+1)}}, {Event: mcp.Event{Data: "y"}}}
	if n := len(takeEvents(big)); n != 1 {
		t.Fatalf("took %d of a big one", n)
	}
}
