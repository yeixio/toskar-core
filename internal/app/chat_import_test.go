package app

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/projects"
)

// An export's projects become the person's (#1578): Claude's by name with
// their instructions, ChatGPT's with the chats that were in them.
func TestImportMakesTheExportsProjects(t *testing.T) {
	a, _ := memoryApp(t)
	a.Projects = &projects.Service{Store: projects.NewStore(a.DB.SQL)}
	ctx := auth.AsPerson(context.Background(), auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner})

	chatGPT := []byte(`[
	 {"title":"Seeds","create_time":1700000300,"current_node":"a","gizmo_id":"g-p-garden","mapping":{"a":{"message":{"author":{"role":"user"},"create_time":1700000300,"content":{"content_type":"text","parts":["Tomatoes?"]}}}}},
	 {"title":"Soil","create_time":1700000200,"current_node":"a","gizmo_id":"g-p-garden","mapping":{"a":{"message":{"author":{"role":"user"},"create_time":1700000200,"content":{"content_type":"text","parts":["Compost?"]}}}}},
	 {"title":"Alone","create_time":1700000100,"current_node":"a","mapping":{"a":{"message":{"author":{"role":"user"},"create_time":1700000100,"content":{"content_type":"text","parts":["Hi"]}}}}}]`)
	r := bytes.NewReader(chatGPT)
	preview, err := a.previewChatImport(ctx, r, int64(len(chatGPT)))
	if err != nil || len(preview.Projects) != 1 || preview.Projects[0].Name != "ChatGPT project 1" || preview.Projects[0].Chats != 2 || preview.Chats[0].Project != "ChatGPT project 1" {
		t.Fatalf("preview %+v %v", preview, err)
	}
	got, err := a.importChats(ctx, r, int64(len(chatGPT)), nil, "", true)
	if err != nil || got.Imported != 3 || got.Projects != 1 {
		t.Fatalf("import %+v %v", got, err)
	}
	list, _ := a.Projects.List(ctx)
	if len(list) != 1 {
		t.Fatalf("projects %+v", list)
	}
	convs, _ := a.Conversations.List(ctx)
	in := 0
	for _, c := range convs {
		if c.ProjectID == list[0].ID {
			in++
		}
	}
	if in != 2 {
		t.Errorf("%d chats in the project, want 2", in)
	}

	// Claude's projects.json: named, with instructions; one already there is reused.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("conversations.json")
	_, _ = f.Write([]byte(`[{"name":"Hi","created_at":"2026-01-02T03:04:05Z","chat_messages":[{"sender":"human","text":"Hello","created_at":"2026-01-02T03:04:05Z"}]}]`))
	f, _ = zw.Create("projects.json")
	_, _ = f.Write([]byte(`[{"name":"Writing","description":"My novel","prompt_template":"Be brief."},{"name":"chatgpt project 1"}]`))
	_ = zw.Close()
	zr := bytes.NewReader(buf.Bytes())
	got, err = a.importChats(ctx, zr, int64(buf.Len()), nil, "", true)
	if err != nil || got.Projects != 1 {
		t.Fatalf("claude import %+v %v", got, err)
	}
	list, _ = a.Projects.List(ctx)
	var writing string
	for _, p := range list {
		if p.Name == "Writing" {
			writing = p.Instructions
		}
	}
	if len(list) != 2 || writing != "My novel\n\nBe brief." {
		t.Errorf("projects %+v", list)
	}
}
