package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// chats lists, searches, and exports a chat by id or title (#1585).
func TestChatsCommand(t *testing.T) {
	day := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	list := []contracts.Conversation{
		{ID: "c1", Title: "Trip to Juneau", CreatedAt: day, UpdatedAt: day},
		{ID: "c2", Title: "Taxes", CreatedAt: day, UpdatedAt: day},
		{ID: "c3", Title: "taxes", CreatedAt: day, UpdatedAt: day},
	}
	var searched string
	c := fakeDaemon(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"GET /api/v1/conversations": reply(200, list),
		"GET /api/v1/conversations/search": func(w http.ResponseWriter, r *http.Request) {
			searched = r.URL.Query().Get("q")
			reply(200, []contracts.ChatMatch{{ConversationID: "c1", Title: "Trip to Juneau", Snippet: "the ferry\nleaves at 7"}})(w, r)
		},
		"GET /api/v1/conversations/c1/messages": reply(200, []contracts.Message{
			{ID: "m1", Role: "user", Content: "When is the ferry?"},
			{ID: "m2", Role: "assistant", Content: "At 7. ", Meta: &contracts.MessageMeta{Sources: []contracts.Citation{{Title: "Ferry", URL: "https://example.com/ferry"}}}},
		}),
	})

	var out bytes.Buffer
	if err := chatsCommand(nil, c, &out); err != nil || !strings.Contains(out.String(), "c1") || !strings.Contains(out.String(), "Trip to Juneau") {
		t.Fatalf("list: %v %q", err, out.String())
	}
	out.Reset()
	if err := chatsCommand([]string{"search", "ferry", "times"}, c, &out); err != nil || searched != "ferry times" || !strings.Contains(out.String(), "the ferry leaves at 7") {
		t.Fatalf("search %q: %v %q", searched, err, out.String())
	}
	out.Reset()
	if err := chatsCommand([]string{"export", "trip", "to", "juneau"}, c, &out); err != nil {
		t.Fatal(err)
	}
	want := "# Trip to Juneau\n\n_2026-05-01_\n\n## You\n\nWhen is the ferry?\n\n## Toskar\n\nAt 7.\n\n1. [Ferry](https://example.com/ferry)\n"
	if out.String() != want {
		t.Errorf("markdown:\n%s\nwant:\n%s", out.String(), want)
	}
	file := filepath.Join(t.TempDir(), "trip.json")
	out.Reset()
	if err := chatsCommand([]string{"export", "c1", "--format", "json", "--out", file}, c, &out); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `"conversation"`) || !strings.Contains(string(raw), `"When is the ferry?"`) {
		t.Errorf("json file: %s", raw)
	}
	if err := chatsCommand([]string{"export", "Taxes"}, c, &out); err == nil || !strings.Contains(err.Error(), "use its id: c2, c3") {
		t.Errorf("two named so: %v", err)
	}
	if err := chatsCommand([]string{"export", "Garden"}, c, &out); err == nil || !strings.Contains(err.Error(), "toskarctl chats") {
		t.Errorf("unknown: %v", err)
	}
	if err := chatsCommand([]string{"export", "c1", "--format", "pdf"}, c, &out); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("bad format: %v", err)
	}
}
