package chatimport

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

const chatGPTExport = `[{"title":"Go help","create_time":1700000000.5,"update_time":1700000100,"current_node":"c","gizmo_id":"g-p-abc123",
 "mapping":{
  "root":{"parent":null,"message":null},
  "s":{"parent":"root","message":{"author":{"role":"system"},"content":{"content_type":"text","parts":["hidden"]},"metadata":{"is_visually_hidden_from_conversation":true}}},
  "a":{"parent":"s","message":{"author":{"role":"user"},"create_time":1700000001,"content":{"content_type":"text","parts":["How do I sort a slice?"]}}},
  "old":{"parent":"a","message":{"author":{"role":"assistant"},"create_time":1700000002,"content":{"content_type":"text","parts":["an older answer"]}}},
  "b":{"parent":"a","message":{"author":{"role":"assistant"},"create_time":1700000003,"content":{"content_type":"text","parts":["Use slices.Sort."]}}},
  "t":{"parent":"b","message":{"author":{"role":"tool"},"content":{"content_type":"text","parts":["tool output"]}}},
  "c":{"parent":"t","message":{"author":{"role":"user"},"create_time":1700000004,"content":{"content_type":"multimodal_text","parts":[{"asset_pointer":"file-1"},"Thanks"]}}}
 }}]`

func TestChatGPT(t *testing.T) {
	ex, err := Parse([]byte(chatGPTExport))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Source != SourceChatGPT || len(ex.Chats) != 1 {
		t.Fatalf("%+v", ex)
	}
	c := ex.Chats[0]
	// The branch shown last, without hidden, tool, or picture-only turns.
	want := []string{"user:How do I sort a slice?", "assistant:Use slices.Sort.", "user:Thanks"}
	if len(c.Messages) != len(want) {
		t.Fatalf("messages %+v", c.Messages)
	}
	for i, m := range c.Messages {
		if m.Role+":"+m.Content != want[i] {
			t.Errorf("message %d: %s:%s", i, m.Role, m.Content)
		}
	}
	if c.Group != "g-p-abc123" {
		t.Errorf("the project it was in: %q", c.Group)
	}
	if c.Title != "Go help" || c.CreatedAt.Unix() != 1700000000 || c.Messages[0].CreatedAt.Unix() != 1700000001 {
		t.Errorf("%s %v %v", c.Title, c.CreatedAt, c.Messages[0].CreatedAt)
	}
}

func TestClaudeInAZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("data-2026/conversations.json")
	_, _ = f.Write([]byte(`[{"name":"","created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T04:00:00Z","chat_messages":[
	 {"sender":"human","text":"My dog is Max.\nHe's a beagle.","created_at":"2026-01-02T03:04:05Z"},
	 {"sender":"assistant","text":"","content":[{"type":"text","text":"Hi Max!"}],"created_at":"2026-01-02T03:04:09Z"}]},
	 {"name":"empty","chat_messages":[]}]`))
	f, _ = zw.Create("data-2026/projects.json")
	_, _ = f.Write([]byte(`[{"name":"How to use Claude","is_starter_project":true},
	 {"name":" Garden ","description":"Plans for the yard","prompt_template":"Answer as a gardener.","is_starter_project":false}]`))
	_ = zw.Close()
	ex, err := Read(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Source != SourceClaude || len(ex.Chats) != 1 {
		t.Fatalf("%+v", ex)
	}
	c := ex.Chats[0]
	// Its projects, without the starter one (#1578).
	if len(ex.Projects) != 1 || ex.Projects[0] != (Project{Name: "Garden", Description: "Plans for the yard", Instructions: "Answer as a gardener."}) {
		t.Errorf("projects %+v", ex.Projects)
	}
	if c.Title != "My dog is Max." || len(c.Messages) != 2 || c.Messages[1].Content != "Hi Max!" || c.Messages[1].Role != "assistant" {
		t.Errorf("%+v", c)
	}
}

func TestOpenWebUI(t *testing.T) {
	ex, err := Parse([]byte(`[{"title":"Recipes","created_at":1735689600,"updated_at":1735693200,"chat":{"messages":[
	 {"role":"user","content":"Soup?","timestamp":1735689601},{"role":"assistant","content":"Yes.","timestamp":1735689602}]}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Source != SourceOpenWebUI || len(ex.Chats) != 1 || len(ex.Chats[0].Messages) != 2 || ex.Chats[0].UpdatedAt.Unix() != 1735693200 {
		t.Fatalf("%+v", ex)
	}
}

func TestUnknownFormat(t *testing.T) {
	for _, b := range []string{`{}`, `[{"x":1}]`, `not json`} {
		if _, err := Parse([]byte(b)); !errors.Is(err, ErrUnknownFormat) {
			t.Errorf("%s: %v", b, err)
		}
	}
}
