package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/notes"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A typed note is summarized for its person, who can then ask about it, and
// it goes when they do.
func TestNoteFromTextToChat(t *testing.T) {
	p := newProjectTurns(t)
	if _, err := p.DB.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('kim', 'Kim', 'member')`); err != nil {
		t.Fatal(err)
	}
	kim := auth.AsPerson(context.Background(), auth.Person{ID: "kim", Role: auth.RoleMember})
	var asked string
	p.StubReply = func(_ string, messages []pluginapi.ChatMessage) string {
		asked = messages[len(messages)-1].Content
		return `{"title": "Plumber", "summary": "The sink leaks.", "key_points": ["It drips"], "action_items": ["Call the plumber"]}`
	}
	service := &noteService{app: p.App}
	n, err := service.Create(kim, "", "The sink leaks. Call the plumber.")
	if err != nil {
		t.Fatal(err)
	}
	if n, err = service.Summarize(kim, n.ID); err != nil || n.Status != contracts.NoteWaiting {
		t.Fatalf("queued %+v, %v", n, err)
	}
	if !p.nextNote(context.Background()) {
		t.Fatal("no note was worked on")
	}
	n, err = service.Get(kim, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n.Status != "" || n.Title != "Plumber" || n.Summary != "The sink leaks." || len(n.ActionItems) != 1 || n.Error != nil {
		t.Fatalf("summarized %+v (error %+v)", n, n.Error)
	}
	if !strings.Contains(asked, "Call the plumber.") {
		t.Errorf("the model read %q", asked)
	}

	conv, err := service.Chat(kim, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := p.Conversations.ListMessages(kim, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.Title != "Plumber" || len(messages) != 2 || !strings.Contains(messages[0].Content, "The sink leaks.") || messages[1].Role != "assistant" {
		t.Errorf("chat %q %+v", conv.Title, messages)
	}
	owner := auth.AsPerson(context.Background(), auth.Person{ID: "owner", Role: auth.RoleOwner})
	if _, err := service.Chat(owner, n.ID); err == nil {
		t.Error("the Owner opened a chat about Kim's note")
	}
}

// A recording is kept while its note is, and one that belongs to a chat or
// isn't audio is refused.
func TestNoteRecording(t *testing.T) {
	p := newProjectTurns(t)
	ctx := auth.AsPerson(context.Background(), auth.Person{ID: "owner", Role: auth.RoleOwner})
	service := &noteService{app: p.App}
	n, err := service.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := p.Conversations.Create(ctx, "Chat", "", "")
	if err != nil {
		t.Fatal(err)
	}
	save := func(name, conversation string) string {
		t.Helper()
		art, err := p.Artifacts.Save(ctx, artifacts.Input{Name: name, ConversationID: conversation, Producer: artifacts.ProducerUser, Data: []byte("sound")})
		if err != nil {
			t.Fatal(err)
		}
		return art.ID
	}
	for _, id := range []string{save("plan.txt", ""), save("talk.mp3", conv.ID)} {
		if _, err := service.Record(ctx, n.ID, id); err != notes.ErrNotAudio {
			t.Errorf("recording %s: %v", id, err)
		}
	}
	recording := save("note.webm", "")
	if _, err := service.Record(ctx, n.ID, recording); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Artifacts.Get(ctx, recording); err == nil {
		t.Error("the recording outlived its note")
	}
}
