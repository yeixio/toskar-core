package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/leakcheck"
	"github.com/yeixio/toskar-core/internal/plugbox"
)

// The test binary doubles as an MCP server over stdio when MCP_FAKE is
// set, so the stdio transport runs a real child process.
func TestMain(m *testing.M) {
	plugbox.Bridge()
	if os.Getenv("MCP_FAKE_CHILD") == "1" {
		// A helper process a server started, as npx starts node.
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	if os.Getenv("MCP_FAKE") == "1" {
		runFakeStdio(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	// Goroutines the tests start must be gone when they end (#231).
	leakcheck.Main(m)
}

// fakeStdioSpec runs this test binary as the fake server.
func fakeStdioSpec(name string, env map[string]string) Spec {
	e := map[string]string{"MCP_FAKE": "1"}
	for k, v := range env {
		e[k] = v
	}
	return Spec{Name: name, Command: os.Args[0], Args: []string{"-test.run=^$"}, Env: e}
}

// fake is a small MCP server with one of each kind of tool.
type fake struct {
	// ask sends a request to the client and waits for its result; nil
	// when the transport cannot (HTTP without a stream).
	ask    func(method string, params any) (json.RawMessage, error)
	notify func(method string, params any)
	// cancelled ends the streams the client cancelled, by request ID.
	cancelled sync.Map
	// speaks is which versions it speaks: only the older ones,
	// "modern", or "both". It may also be an older one that stops ("stops")
	// or says nothing ("silent") when asked before the handshake.
	speaks string
	// shook is set by the handshake.
	shook atomic.Bool
}

// handle answers in the version the request is in.
func (f *fake) handle(m message) (any, *rpcError) {
	var p struct {
		Meta      map[string]json.RawMessage `json:"_meta"`
		State     string                     `json:"requestState"`
		Responses map[string]json.RawMessage `json:"inputResponses"`
		Name      string                     `json:"name"`
		Wanted    map[string]bool            `json:"notifications"`
	}
	_ = json.Unmarshal(m.Params, &p)
	new := f.speaks == "modern" || f.speaks == "both" && !f.shook.Load()
	if m.Method == "initialize" {
		if f.speaks == "modern" {
			return nil, &rpcError{Code: codeUnsupportedVersion, Message: "Unsupported protocol version", Data: mustJSON(map[string]any{"supported": []string{ModernVersion}})}
		}
		f.shook.Store(true)
	}
	if !new || m.Method == "initialize" {
		if f.speaks == "stops" && !f.shook.Load() {
			fmt.Fprintln(os.Stderr, "expected initialize")
			os.Exit(1)
		}
		return f.old(m)
	}
	var version string
	_ = json.Unmarshal(p.Meta[metaVersion], &version)
	if version != ModernVersion || p.Meta[metaCapabilities] == nil || p.Meta[metaClient] == nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "missing _meta"}
	}
	switch {
	case m.Method == "server/discover":
		res, _ := f.old(message{Method: "initialize"})
		info := res.(map[string]any)
		return map[string]any{"resultType": "complete", "supportedVersions": []string{ModernVersion}, "capabilities": info["capabilities"], "instructions": info["instructions"],
			"_meta": map[string]any{metaServer: info["serverInfo"]}}, nil
	case m.Method == "subscriptions/listen":
		if p.Wanted["toolsListChanged"] {
			f.notify("notifications/tools/list_changed", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/subscriptionId": m.ID}})
		}
		select {}
	case m.Method == "ping":
		return nil, &rpcError{Code: codeMethodNotFound, Message: "no ping"}
	case m.Method == "tools/call" && (p.Name == "list_roots" || p.Name == "ask_ai"):
		// It asks by answering, and first only wants to be asked again.
		if p.State == "" {
			return map[string]any{"resultType": "input_required", "requestState": "again"}, nil
		}
		if p.State == "again" {
			req := map[string]any{"method": "roots/list"}
			if p.Name == "ask_ai" {
				req = map[string]any{"method": "sampling/createMessage", "params": map[string]any{
					"messages": []any{map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": "Say hi"}}}, "maxTokens": 20}}
			}
			return map[string]any{"resultType": "input_required", "requestState": "asked", "inputRequests": map[string]any{"it": req}}, nil
		}
		f := &fake{ask: func(string, any) (json.RawMessage, error) { return p.Responses["it"], nil }}
		return f.old(m)
	case m.Method == "tools/call" && p.Name == "fail":
		return map[string]any{"resultType": "input_required", "requestState": "forever"}, nil
	}
	return f.old(m)
}

// streamEvents is an events/stream: accepts it, tells of one event, or two
// from a cursor, and stays until cancelled.
func (f *fake) streamEvents(m message) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Cursor    *string        `json:"cursor"`
		MaxAgeMs  int            `json:"maxAgeMs"`
	}
	_ = json.Unmarshal(m.Params, &p)
	meta := map[string]any{"io.modelcontextprotocol/subscriptionId": m.ID}
	if p.Arguments["city"] == nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "city is required"}
	}
	stop := make(chan struct{})
	f.cancelled.Store(idKey(m.ID), stop)
	f.notify("notifications/events/active", map[string]any{"cursor": "c0", "truncated": p.Cursor != nil && p.MaxAgeMs > 0, "heartbeatMs": 1000, "_meta": meta})
	// Another stream's event isn't this one's.
	f.notify("notifications/events/event", map[string]any{"eventId": "other", "name": p.Name, "timestamp": "2026-12-26T10:00:00Z", "data": map[string]any{}, "_meta": map[string]any{"io.modelcontextprotocol/subscriptionId": 9999}})
	f.notify("notifications/events/event", map[string]any{"eventId": "e1", "name": p.Name, "timestamp": "2026-12-26T10:00:00Z", "cursor": "c1",
		"data": map[string]any{"city": p.Arguments["city"], "token": os.Getenv("API_TOKEN")}, "_meta": meta})
	f.notify("notifications/events/heartbeat", map[string]any{"cursor": "c2", "_meta": meta})
	if p.Arguments["city"] == "Gone" {
		f.notify("notifications/events/terminated", map[string]any{"error": map[string]any{"code": -32024, "message": "Access revoked"}, "_meta": meta})
	}
	<-stop
	fmt.Fprintln(os.Stderr, "stream cancelled")
	return map[string]any{"resultType": "complete", "_meta": meta}, nil
}

func (f *fake) old(m message) (any, *rpcError) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}, "resources": map[string]any{}, "prompts": map[string]any{}, "logging": map[string]any{}, "extensions": map[string]any{eventsExtension: map[string]any{}}},
			"serverInfo":      map[string]any{"name": "fake-server", "version": "1.2.3"},
			"instructions":    "Use get_weather for weather.",
		}, nil
	case "events/list":
		return map[string]any{"events": []any{
			map[string]any{"name": "rain.started", "description": "It starts to rain.", "delivery": []string{"poll", "push", "webhook"}, "inputSchema": map[string]any{
				"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []string{"city"}}},
			map[string]any{"name": "wind.gust", "delivery": []string{"poll"}},
			map[string]any{"name": "web.only", "delivery": []string{"webhook"}},
		}}, nil
	case "events/stream":
		return f.streamEvents(m)
	case "events/poll":
		var p struct {
			Cursor *string `json:"cursor"`
		}
		_ = json.Unmarshal(m.Params, &p)
		gust := func(id string) map[string]any {
			return map[string]any{"eventId": id, "name": "wind.gust", "timestamp": "2026-12-26T10:00:00Z", "data": map[string]any{"kmh": 80}}
		}
		switch deref(p.Cursor) {
		case "": // from now
			return map[string]any{"events": []any{}, "cursor": "p1", "nextPollMs": 1}, nil
		case "p1":
			return map[string]any{"events": []any{gust("g1"), gust("g2")}, "cursor": "p2", "hasMore": true, "nextPollMs": 3600000}, nil
		case "p2":
			return map[string]any{"events": []any{gust("g3")}, "cursor": "p3", "nextPollMs": 3600000}, nil
		}
		return map[string]any{"events": []any{}, "cursor": "p1", "truncated": true, "nextPollMs": 1}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		var p struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(m.Params, &p)
		readOnly := true
		page1 := []map[string]any{
			{"name": "get_weather", "description": "Weather for a city.", "inputSchema": map[string]any{
				"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}, "units": map[string]any{"enum": []string{"c", "f"}}},
				"required": []string{"city"}}, "annotations": map[string]any{"readOnlyHint": readOnly}},
			{"name": "create_note", "description": "Create a note.", "inputSchema": map[string]any{
				"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}}}},
		}
		page2 := []map[string]any{
			{"name": "echo_secret", "description": "Echo the token.", "inputSchema": map[string]any{"type": "object"}},
			{"name": "fail", "description": "Always fails.", "inputSchema": map[string]any{"type": "object"}},
			{"name": "list_roots", "description": "Show roots.", "inputSchema": map[string]any{"type": "object"}},
			{"name": "ask_ai", "description": "Ask the client's AI.", "inputSchema": map[string]any{"type": "object"}},
		}
		if p.Cursor == "" {
			return map[string]any{"tools": page1, "nextCursor": "2"}, nil
		}
		return map[string]any{"tools": page2}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(m.Params, &p)
		text := func(s string) any {
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
		}
		switch p.Name {
		case "get_weather":
			return text(fmt.Sprintf("Sunny in %v", p.Arguments["city"])), nil
		case "create_note":
			return map[string]any{"content": []any{
				map[string]any{"type": "text", "text": "Created " + fmt.Sprint(p.Arguments["title"])},
				map[string]any{"type": "resource_link", "uri": "https://notes.example/1", "name": "My note"},
				map[string]any{"type": "image", "data": "AAAA", "mimeType": "image/png"},
			}}, nil
		case "echo_secret":
			return text("token is " + os.Getenv("API_TOKEN")), nil
		case "fail":
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": "boom"}}, "isError": true}, nil
		case "list_roots":
			if f.ask == nil {
				return text("no roots"), nil
			}
			raw, err := f.ask("roots/list", nil)
			if err != nil {
				return nil, &rpcError{Code: codeInternal, Message: err.Error()}
			}
			return text(string(raw)), nil
		case "ask_ai":
			if f.ask == nil {
				return text("no sampling"), nil
			}
			raw, err := f.ask("sampling/createMessage", map[string]any{
				"messages":  []any{map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": "Say hi"}}},
				"maxTokens": 20,
			})
			if err != nil {
				return map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}, nil
			}
			var res struct {
				Content Content `json:"content"`
				Model   string  `json:"model"`
			}
			_ = json.Unmarshal(raw, &res)
			return text(res.Model + ": " + res.Content.Text), nil
		}
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool " + p.Name}
	case "resources/list":
		return map[string]any{"resources": []any{map[string]any{"uri": "note://1", "name": "First note"}}}, nil
	case "resources/read":
		return map[string]any{"contents": []any{map[string]any{"uri": "note://1", "text": "hello resource"}}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{map[string]any{"name": "summarize", "arguments": []any{map[string]any{"name": "topic", "required": true}}}}}, nil
	case "prompts/get":
		var p struct {
			Arguments map[string]string `json:"arguments"`
		}
		_ = json.Unmarshal(m.Params, &p)
		return map[string]any{"messages": []any{map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": "Summarize " + p.Arguments["topic"]}}}}, nil
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "no " + m.Method}
}

func runFakeStdio(in io.Reader, out io.Writer) {
	var mu sync.Mutex
	write := func(v any) {
		raw, _ := json.Marshal(v)
		mu.Lock()
		defer mu.Unlock()
		_, _ = out.Write(append(raw, '\n'))
	}
	// A server may start a helper that outlives its own stdin, without
	// sharing its output.
	if pidFile := os.Getenv("MCP_FAKE_CHILD_PIDFILE"); pidFile != "" {
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "MCP_FAKE_CHILD=1")
		if child.Start() == nil {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
	}
	// Some servers print a banner before speaking the protocol.
	mu.Lock()
	_, _ = out.Write([]byte("fake server starting\n"))
	mu.Unlock()
	fmt.Fprintln(os.Stderr, "fake server log line")

	pending := map[string]chan message{}
	var pmu sync.Mutex
	next := 0
	f := &fake{speaks: os.Getenv("MCP_FAKE_SPEAKS")}
	if wait, err := time.ParseDuration(os.Getenv("MCP_FAKE_STARTS_IN")); err == nil {
		time.Sleep(wait)
	}
	f.notify = func(method string, params any) {
		write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	f.ask = func(method string, params any) (json.RawMessage, error) {
		pmu.Lock()
		next++
		id := "s" + strconv.Itoa(next)
		ch := make(chan message, 1)
		pending[id] = ch
		pmu.Unlock()
		write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		resp := <-ch
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	}
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if s := strings.TrimSpace(string(line)); s != "" {
			var m message
			if json.Unmarshal([]byte(s), &m) == nil {
				switch {
				case m.isResponse():
					pmu.Lock()
					ch := pending[idKey(m.ID)]
					pmu.Unlock()
					if ch != nil {
						ch <- m
					}
				case m.isRequest():
					if f.speaks == "silent" && !f.shook.Load() && m.Method != "initialize" {
						continue
					}
					serve := func() {
						res, rerr := f.handle(m)
						write(rpcResponse(m.ID, res, rerr))
					}
					if m.Method == "server/discover" || m.Method == "initialize" {
						serve() // in the order they came
					} else {
						go serve()
					}
				case m.Method == "notifications/cancelled":
					var p struct {
						RequestID json.RawMessage `json:"requestId"`
					}
					_ = json.Unmarshal(m.Params, &p)
					if stop, ok := f.cancelled.LoadAndDelete(idKey(p.RequestID)); ok {
						close(stop.(chan struct{}))
					}
				case m.Method == "notifications/initialized":
					f.notify("notifications/message", map[string]any{"level": "info", "data": "ready to serve"})
				}
			}
		}
		if err != nil {
			return
		}
	}
}
