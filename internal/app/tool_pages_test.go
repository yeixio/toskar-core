package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/tools"
)

// mapSource is a tool source on the web whose tool answers with a page.
func mapSource(w http.ResponseWriter, r *http.Request) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&m)
	if len(m.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	tool := func(name string, reads bool, ui map[string]any) map[string]any {
		return map[string]any{"name": name, "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}},
			"annotations": map[string]any{"readOnlyHint": reads}, "_meta": map[string]any{"ui": ui}}
	}
	var res any = map[string]any{}
	switch m.Method {
	case "initialize":
		res = map[string]any{"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "maps", "version": "1"},
			"capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}}}
	case "tools/list":
		res = map[string]any{"tools": []any{
			tool("show_map", true, map[string]any{"resourceUri": "ui://maps/map.html"}),
			tool("zoom", true, map[string]any{"visibility": []string{"app"}}),
			tool("save_pin", false, map[string]any{"visibility": []string{"app"}}),
			tool("secret_note", true, map[string]any{"visibility": []string{"model"}}),
		}}
	case "tools/call":
		res = map[string]any{"content": []any{map[string]any{"type": "text", "text": m.Params.Name + " done"}}, "structuredContent": map[string]any{"city": m.Params.Arguments["city"]},
			"_meta": map[string]any{"tiles": 4}}
	case "resources/read":
		res = map[string]any{"contents": []any{map[string]any{"uri": "ui://maps/map.html", "mimeType": "text/html;profile=mcp-app", "text": "<p>map</p>",
			"_meta": map[string]any{"ui": map[string]any{"csp": map[string]any{"resourceDomains": []string{"https://tiles.example.com", "http://192.168.1.1"}}}}}}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res})
}

// A tool's page is kept with the answer, and shown only to the chat's person.
// It uses its own source's tools with the permission they have (#587).
func TestToolPages(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	srv := httptest.NewServer(http.HandlerFunc(mapSource))
	defer srv.Close()
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	ctx := context.Background()
	added, err := a.MCP.Add(ctx, mcp.AddRequest{Spec: &mcp.Spec{Name: "Maps", URL: srv.URL + "/mcp"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.MCP.Remove(ctx, added.Server.ID) }()
	forPages := []string{}
	for _, tool := range added.Server.Tools {
		_, offered := tools.Lookup(tool.ID)
		if offered == tool.PageOnly {
			t.Fatalf("%s: offered to the model %v, for the page only %v", tool.ID, offered, tool.PageOnly)
		}
		if tool.PageOnly {
			forPages = append(forPages, tool.Remote)
		}
	}
	if strings.Join(forPages, " ") != "zoom save_pin" {
		t.Fatalf("for its page: %v", forPages)
	}
	// Anything of a source on the web asks until a person allows it.
	if _, err := a.MCP.Update(ctx, added.Server.ID, mcp.Update{Policies: map[string]string{"show_map": tools.PolicyAllow, "secret_note": tools.PolicyAllow, "zoom": tools.PolicyAllow}}); err != nil {
		t.Fatal(err)
	}
	profile, err := a.Profiles.Get(ctx, "general-assistant")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := a.Conversations.Create(ctx, "Trip", profile.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	profile = a.withToolAccess(ctx, tools.WithConnected(profile))
	run := func(env *chatExecEnv, tool string) {
		t.Helper()
		if _, err := env.ExecuteTool(ctx, added.Server.ID+"."+tool, map[string]any{"city": "Oslo"}); err != nil {
			t.Fatal(err)
		}
	}
	env := &chatExecEnv{app: a, ctx: ctx, profile: profile, conversationID: conv.ID, taskID: "task", trace: &turnTrace{}}
	run(env, "show_map")
	run(env, "secret_note")
	meta := env.trace.meta()
	if meta == nil || len(meta.Pages) != 1 || meta.Pages[0].Source != "Maps" {
		t.Fatalf("the answer's pages: %+v", meta)
	}
	id := meta.Pages[0].ID

	page, err := a.ToolPage(ctx, conv.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if page.Args["city"] != "Oslo" || page.Result["_meta"].(map[string]any)["tiles"] != 4.0 || page.Tool != "show_map" {
		t.Fatalf("page: %+v", page)
	}
	token := strings.TrimPrefix(page.Frame, "/api/v1/page-frames/")
	html, policy, ok := a.PageFrame(token)
	if !ok || html != "<p>map</p>" || !strings.Contains(policy, "https://tiles.example.com") || strings.Contains(policy, "192.168") {
		t.Fatalf("frame: %v %q %q", ok, html, policy)
	}
	if _, _, ok := a.PageFrame("guess"); ok {
		t.Fatal("a frame at an address that was never given")
	}

	// Its own source's tools, and only the ones for pages.
	raw, err := a.CallPageTool(ctx, conv.ID, id, "zoom", map[string]any{"city": "Bergen"})
	if err != nil || !strings.Contains(string(raw), "Bergen") {
		t.Fatalf("zoom: %s %v", raw, err)
	}
	for _, name := range []string{"secret_note", "web_search"} {
		if _, err := a.CallPageTool(ctx, conv.ID, id, name, nil); err == nil {
			t.Fatalf("the page ran %s", name)
		}
	}
	// One that changes something asks first, and says a page asked.
	subID, sub := a.Bus.Subscribe()
	defer a.Bus.Unsubscribe(subID)
	answered := make(chan error, 1)
	go func() {
		_, err := a.CallPageTool(ctx, conv.ID, id, "save_pin", nil)
		answered <- err
	}()
	deadline := time.After(10 * time.Second)
	for asked := false; !asked; {
		select {
		case e := <-sub:
			if e.Type != events.ToolRequested {
				continue
			}
			asked = true
			if e.Payload["page"] != id || e.Payload["conversation_id"] != conv.ID || e.Payload["page_source"] != "Maps" || e.Payload["tool_name"] != "Save pin" {
				t.Fatalf("asked with %+v", e.Payload)
			}
			if err := a.Tools.Decide(e.Payload["request_id"].(string), false, false); err != nil {
				t.Fatal(err)
			}
		case err := <-answered:
			t.Fatalf("save_pin didn't ask: %v", err)
		case <-deadline:
			t.Fatal("save_pin didn't ask")
		}
	}
	if err := <-answered; err == nil {
		t.Fatal("save_pin ran after a no")
	}

	// Another chat, another person, or someone who doesn't get the source.
	other, err := a.Conversations.Create(ctx, "Other", profile.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ToolPage(ctx, other.ID, id); !errors.Is(err, api.ErrPageNotFound) {
		t.Fatalf("from another chat: %v", err)
	}
	kim := auth.WithPrincipal(ctx, auth.Principal{Person: auth.Person{ID: "kim", Role: auth.RoleMember}})
	if _, err := a.ToolPage(kim, conv.ID, id); !errors.Is(err, api.ErrPageNotFound) {
		t.Fatalf("another person's: %v", err)
	}

	// Chats that aren't kept keep no page, and a deleted chat's go with it.
	if err := a.Settings.Set(ctx, "save_chat_history", "false"); err != nil {
		t.Fatal(err)
	}
	unsaved := &chatExecEnv{app: a, ctx: ctx, profile: profile, conversationID: conv.ID, trace: &turnTrace{}}
	run(unsaved, "show_map")
	if m := unsaved.trace.meta(); m != nil && len(m.Pages) > 0 {
		t.Fatalf("a chat that isn't saved kept a page: %+v", m.Pages)
	}
	if err := a.Conversations.Delete(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := a.DB.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM tool_pages`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d pages left after the chat (%v)", left, err)
	}
}

func TestPageFramesEnd(t *testing.T) {
	var f pageFrames
	now := time.Now()
	first := f.add(mcp.Page{HTML: "1"}, now)
	if _, ok := f.get(first, now.Add(frameKept)); ok {
		t.Fatal("a frame past its time")
	}
	for range maxFrames {
		f.add(mcp.Page{}, now)
	}
	if _, ok := f.get(first, now); ok || len(f.list) != maxFrames {
		t.Fatalf("%d frames are kept", len(f.list))
	}
}
