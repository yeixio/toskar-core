package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeTools is the part of the daemon toskarctl tools calls.
type fakeTools struct {
	added   []map[string]any
	tested  []string
	deleted []string
}

func (f *fakeTools) serve(t *testing.T) daemonClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tools":
			_, _ = w.Write([]byte(`[
				{"id":"notes.search","name":"Search","description":"Finds notes.","source":"mcp:notes","risk":"read","health":"ok","profiles":["general-assistant"],
				 "input_schema":{"type":"object","properties":{"query":{"type":"string","description":"words to find"},"limit":{"type":"integer"}},"required":["query"]}},
				{"id":"automations.results","name":"Automation results","summary":"Reads automation results.","source":"builtin","risk":"read","health":"ok"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/mcp/servers":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.added = append(f.added, body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"server":{"id":"notes","name":"notes","status":"ready","tools":[
				{"id":"notes.search","risk":"read","policy":"allow"},{"id":"notes.add","risk":"write","policy":"ask"}]}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/test"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, _ := json.Marshal(body["args"])
			f.tested = append(f.tested, r.URL.Path+" "+string(raw))
			if strings.Contains(r.URL.Path, "notes.add") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":"TOOL_TEST_FAILED","message":"this tool changes data, so test it from a chat approval instead"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"text":"2 notes"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/mcp/servers":
			_, _ = w.Write([]byte(`[{"id":"notes","name":"Notes","tools":[{"id":"notes.search"}]}]`))
		case r.Method == http.MethodDelete:
			f.deleted = append(f.deleted, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return daemonClient{base: srv.URL, client: srv.Client()}
}

func TestToolsList(t *testing.T) {
	f := &fakeTools{}
	var out bytes.Buffer
	if err := toolsCommand(nil, f.serve(t), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "automations.results") || !strings.Contains(lines[1], "built in") || !strings.Contains(lines[2], "notes") {
		t.Errorf("list:\n%s", out.String())
	}
	out.Reset()
	if err := toolsCommand([]string{"show", "notes.search"}, f.serve(t), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"notes.search: Search", "Finds notes.", "From: notes", "limit (integer)", "query (string), needed: words to find"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("show lacks %q:\n%s", want, out.String())
		}
	}
	if err := toolsCommand([]string{"show", "nope"}, f.serve(t), &out); err == nil || !strings.Contains(err.Error(), "toskarctl tools") {
		t.Errorf("unknown tool: %v", err)
	}
}

// add takes a command, with flags before it and the command's own flags
// after, or a web address (#1593).
func TestToolsAdd(t *testing.T) {
	f := &fakeTools{}
	c := f.serve(t)
	var out bytes.Buffer
	if err := toolsCommand([]string{"add", "--env", "NOTES_DIR=/srv/notes", "python3", "notes_server.py", "--verbose"}, c, &out); err != nil {
		t.Fatal(err)
	}
	spec := f.added[0]["spec"].(map[string]any)
	if spec["name"] != "notes_server" || spec["command"] != "python3" || len(spec["args"].([]any)) != 2 || spec["env"].(map[string]any)["NOTES_DIR"] != "/srv/notes" {
		t.Errorf("spec %v", spec)
	}
	for _, want := range []string{"Added notes (notes) with 2 tools.", "notes.add", "asks you first", "toskarctl tools test notes.search"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("add lacks %q:\n%s", want, out.String())
		}
	}
	if err := toolsCommand([]string{"add", "--name", "Linear", "--header", "Authorization=Bearer x", "https://mcp.linear.app/sse"}, c, &out); err != nil {
		t.Fatal(err)
	}
	spec = f.added[1]["spec"].(map[string]any)
	if spec["name"] != "Linear" || spec["url"] != "https://mcp.linear.app/sse" || spec["headers"].(map[string]any)["Authorization"] != "Bearer x" {
		t.Errorf("spec %v", spec)
	}
	for _, bad := range [][]string{{"add"}, {"add", "--header", "A=b", "python3", "x.py"}, {"add", "--env", "A=b", "https://x.example"}, {"add", "--env", "novalue", "x"}} {
		if err := toolsCommand(bad, c, &out); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}

func TestSourceName(t *testing.T) {
	for want, rest := range map[string][]string{
		"notes_server":  {"python3", "/home/me/notes_server.py"},
		"server-github": {"npx", "-y", "@modelcontextprotocol/server-github"},
		"linear":        {"https://mcp.linear.app/sse"},
		"weather":       {"./weather"},
		"tasks":         {"uv", "run", "tasks.py"},
	} {
		if got := sourceName(rest); got != want {
			t.Errorf("%v: %q, want %q", rest, got, want)
		}
	}
}

func TestToolsTestAndRemove(t *testing.T) {
	f := &fakeTools{}
	c := f.serve(t)
	var out bytes.Buffer
	if err := toolsCommand([]string{"test", "notes.search", `{"query":"milk"}`}, c, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"text": "2 notes"`) || f.tested[0] != `/api/v1/tools/notes.search/test {"query":"milk"}` {
		t.Errorf("test: %s %v", out.String(), f.tested)
	}
	if err := toolsCommand([]string{"test", "notes.search"}, c, &out); err != nil || f.tested[1] != "/api/v1/tools/notes.search/test {}" {
		t.Errorf("no args: %v %v", err, f.tested)
	}
	if err := toolsCommand([]string{"test", "notes.add", "{}"}, c, &out); err == nil || !strings.Contains(err.Error(), "chat approval") {
		t.Errorf("write tool: %v", err)
	}
	if err := toolsCommand([]string{"test", "notes.search", "milk"}, c, &out); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Errorf("bad args: %v", err)
	}
	out.Reset()
	if err := toolsCommand([]string{"remove", "notes"}, c, &out); err != nil || len(f.deleted) != 1 || f.deleted[0] != "/api/v1/mcp/servers/notes" || !strings.Contains(out.String(), "Removed Notes and its 1 tool.") {
		t.Errorf("remove: %v %v %s", err, f.deleted, out.String())
	}
	if err := toolsCommand([]string{"remove", "gone"}, c, &out); err == nil {
		t.Error("remove unknown: no error")
	}
}
