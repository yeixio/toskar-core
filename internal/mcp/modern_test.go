package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// quickProbe makes a server that doesn't say its versions a short wait.
func quickProbe(t *testing.T, d time.Duration) {
	t.Helper()
	old := probeWait
	probeWait = d
	t.Cleanup(func() { probeWait = old })
}

// A server that speaks the newest version is used in it, and what it asks
// before it answers is answered.
func TestNewestVersion(t *testing.T) {
	web := httptest.NewServer(&streamableFake{t: t, f: &fake{speaks: "modern"}})
	defer web.Close()
	for name, spec := range map[string]Spec{
		"only the newest": fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": "modern"}),
		"both":            fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": "both"}),
		"web":             {Name: "Notes", URL: web.URL + "/mcp"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			h.m.Sample = func(_ context.Context, _ string, msgs []SampleMessage, _ int) (string, string, error) {
				return "hi to " + msgs[0].Text, "tiny", nil
			}
			added, err := h.m.Add(ctx, AddRequest{Spec: &spec})
			if err != nil {
				t.Fatal(err)
			}
			if v := added.Server; v.Protocol != ModernVersion || v.ServerName != "fake-server" || len(v.Tools) < 6 || len(v.Events) != 2 {
				t.Fatalf("view = %+v", v)
			}
			yes := true
			if _, err := h.m.Update(ctx, "notes", Update{AllowSampling: &yes}); err != nil {
				t.Fatal(err)
			}
			for tool, want := range map[string]string{"get_weather": "Sunny in Bergen", "list_roots": `{"roots":[]}`, "ask_ai": "tiny: hi to Say hi"} {
				out, err := h.m.Call(ctx, "notes", tool, map[string]any{"city": "Bergen"})
				if err != nil || out["text"] != want {
					t.Errorf("%s = %v, %v", tool, out, err)
				}
			}
			if text, err := h.m.GetPrompt(ctx, "notes", "summarize", map[string]string{"topic": "bees"}); err != nil || text != "Summarize bees" {
				t.Errorf("prompt = %q, %v", text, err)
			}
			if out, err := h.m.ReadResource(ctx, "notes", "note://1"); err != nil || out["text"] != "hello resource" {
				t.Errorf("resource = %v, %v", out, err)
			}
			if name != "web" {
				// It asked to hear when the tools change.
				waitFor(t, func() bool { logs, _ := h.m.Logs("notes"); return hasLog(logs, "Tool list changed") })
			}
		})
	}
}

// A server may say its tools changed before Toskar is done starting it.
func TestToolsChangedWhileStarting(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	spec := fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": "older"})
	if _, err := h.m.Add(ctx, AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	h.m.IdleAfter = -time.Second
	h.m.stopIdle()
	h.m.refreshTools(ctx, h.m.servers["notes"])
	if logs, _ := h.m.Logs("notes"); hasLog(logs, "Tool list changed") {
		t.Fatal("listed the tools of a stopped server")
	}
	if _, err := h.m.Call(ctx, "notes", "get_weather", map[string]any{"city": "Bergen"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { logs, _ := h.m.Logs("notes"); return hasLog(logs, "Tool list changed") })
}

// A server that never stops asking gets an end.
func TestServerThatOnlyAsks(t *testing.T) {
	h := newHarness(t)
	spec := fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": "modern"})
	if _, err := h.m.Add(context.Background(), AddRequest{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Call(context.Background(), "notes", "fail", nil); err == nil || !strings.Contains(err.Error(), "kept asking") {
		t.Fatal(err)
	}
}

// Older servers work as before, also ones that stop, or say nothing, when
// asked something before the handshake. Those aren't asked at each start.
func TestOlderServersThatDislikeTheQuestion(t *testing.T) {
	quickProbe(t, 2*time.Second)
	for speaks, starts := range map[string]int{"older": 1, "stops": 2, "silent": 1} {
		t.Run("speaks "+speaks, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			spec := fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": speaks})
			added, err := h.m.Add(ctx, AddRequest{Spec: &spec})
			if err != nil {
				t.Fatal(err)
			}
			if added.Server.Protocol != ProtocolVersion {
				t.Fatalf("protocol = %q", added.Server.Protocol)
			}
			count := func() int {
				logs, _ := h.m.Logs("notes")
				n := 0
				for _, l := range logs {
					if strings.Contains(l.Text, "fake server log line") {
						n++
					}
				}
				return n
			}
			waitFor(t, func() bool { return count() == starts })
			srv := h.m.servers["notes"]
			if asked := srv.info.AskAfter.IsZero(); asked != (speaks == "older") {
				t.Fatalf("ask after %v", srv.info.AskAfter)
			}
			h.m.IdleAfter = -time.Second
			h.m.stopIdle()
			start := time.Now()
			if out, err := h.m.Call(ctx, "notes", "get_weather", map[string]any{"city": "Bergen"}); err != nil || out["text"] != "Sunny in Bergen" {
				t.Fatalf("call = %v, %v", out, err)
			}
			if speaks != "older" && time.Since(start) > probeWait {
				t.Errorf("asked again: took %s", time.Since(start))
			}
			waitFor(t, func() bool { return count() == starts+1 })
		})
	}
}

// One that only starts slowly answers the question and the handshake at
// once, and isn't taken for one that says nothing.
func TestSlowStart(t *testing.T) {
	quickProbe(t, 50*time.Millisecond)
	for speaks, want := range map[string]string{"older": ProtocolVersion, "both": ProtocolVersion, "modern": ModernVersion} {
		t.Run("speaks "+speaks, func(t *testing.T) {
			h := newHarness(t)
			spec := fakeStdioSpec("Notes", map[string]string{"MCP_FAKE_SPEAKS": speaks, "MCP_FAKE_STARTS_IN": "700ms"})
			added, err := h.m.Add(context.Background(), AddRequest{Spec: &spec})
			if err != nil {
				t.Fatal(err)
			}
			if added.Server.Protocol != want {
				t.Fatalf("protocol = %q", added.Server.Protocol)
			}
			if speaks == "both" && !h.m.servers["notes"].info.AskAfter.IsZero() {
				t.Fatal("won't be asked again soon")
			}
		})
	}
}

// Arguments a tool wants in headers go there too, and a tool that asks for
// them in a way that isn't allowed is left out.
func TestArgumentsInHeaders(t *testing.T) {
	name := "Region"
	refused := 0
	sf := &streamableFake{t: t, f: &fake{speaks: "modern"}}
	sf.answer = func(r *http.Request, m message) (any, *rpcError) {
		switch m.Method {
		case "tools/list":
			return map[string]any{"resultType": "complete", "tools": []any{
				map[string]any{"name": "query", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{
					"region": map[string]any{"type": "string", "x-mcp-header": name},
					"where":  map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer", "x-mcp-header": "Limit"}}},
				}}},
				map[string]any{"name": "bad", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string", "x-mcp-header": "a b"}}}},
			}}, nil
		case "tools/call":
			if r.Header.Get("Mcp-Param-"+name) == "" {
				refused++
				return nil, &rpcError{Code: codeHeaderMismatch, Message: "Header mismatch"}
			}
			text := r.Header.Get("Mcp-Param-"+name) + " " + r.Header.Get("Mcp-Param-Limit")
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}, nil
		}
		return nil, nil
	}
	srv := httptest.NewServer(sf)
	defer srv.Close()
	h := newHarness(t)
	ctx := context.Background()
	added, err := h.m.Add(ctx, AddRequest{Spec: &Spec{Name: "Data", URL: srv.URL + "/mcp"}})
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(mustJSON(added.Server.Tools)); !strings.Contains(raw, "data.query") || strings.Contains(raw, "data.bad") {
		t.Fatalf("tools = %+v", added.Server.Tools)
	}
	call := func(want string) {
		t.Helper()
		out, err := h.m.Call(ctx, "data", "query", map[string]any{"region": "Tromsø", "where": map[string]any{"limit": 20.0}})
		if err != nil || out["text"] != want {
			t.Fatalf("call = %v, %v", out, err)
		}
	}
	want := "=?base64?VHJvbXPDuA==?= 20"
	call(want)
	// After sitting idle, the list it gave before is enough.
	h.m.IdleAfter = -time.Second
	h.m.stopIdle()
	call(want)
	if refused != 0 {
		t.Fatalf("%d calls without the header", refused)
	}
	// It changed what it wants since.
	name = "Area"
	call(want)
	if refused != 1 {
		t.Fatalf("refused %d times", refused)
	}
}

func TestHeaderParams(t *testing.T) {
	for schema, want := range map[string]string{
		`{"properties":{"a":{"type":["string","null"],"x-mcp-header":"A"}}}`:                                 "A=a",
		`{"properties":{"x-mcp-header":{"type":"string"}}}`:                                                  "",
		`{"properties":{"a":{"type":"object","default":{"x-mcp-header":"no"}}}}`:                             "",
		`{"properties":{"a":{"type":"number","x-mcp-header":"A"}}}`:                                          "error",
		`{"properties":{"a":{"type":"string","x-mcp-header":""}}}`:                                           "error",
		`{"properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"a"}}}`: "error",
		`{"properties":{"a":{"type":"array","items":{"type":"string","x-mcp-header":"A"}}}}`:                 "error",
		`{"anyOf":[{"properties":{"a":{"type":"string","x-mcp-header":"A"}}}]}`:                              "error",
		`{"$defs":{"d":{"type":"string","x-mcp-header":"A"}}}`:                                               "error",
		`{"properties":{"a":{"type":"object","properties":{"b":{"type":"boolean","x-mcp-header":"B"}}}}}`:    "B=a.b",
	} {
		params, err := headerParams(json.RawMessage(schema))
		got := ""
		for _, p := range params {
			got += p.name + "=" + strings.Join(p.path, ".")
		}
		if err != nil {
			got = "error"
		}
		if got != want {
			t.Errorf("%s: %q (%v), want %q", schema, got, err, want)
		}
	}
}

func TestHeaderValue(t *testing.T) {
	for in, want := range map[string]string{"rain.started": "rain.started", "Régen": "=?base64?UsOpZ2Vu?=", " x": "=?base64?IHg=?=", "=?base64?literal?=": "=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?="} {
		if got := headerValue(in); got != want {
			t.Errorf("%q = %q", in, got)
		}
	}
}

// A server whose versions are all unknown says so instead of failing at the
// handshake.
func TestUnknownVersion(t *testing.T) {
	sf := &streamableFake{t: t, f: &fake{speaks: "modern"}}
	sf.answer = func(*http.Request, message) (any, *rpcError) {
		return nil, &rpcError{Code: codeUnsupportedVersion, Message: "no", Data: mustJSON(map[string]any{"supported": []string{"2031-01-01"}})}
	}
	srv := httptest.NewServer(sf)
	defer srv.Close()
	if _, err := newHarness(t).m.Add(context.Background(), AddRequest{Spec: &Spec{Name: "Data", URL: srv.URL + "/mcp"}}); err == nil || !strings.Contains(err.Error(), "2031-01-01") {
		t.Fatal(err)
	}
}
