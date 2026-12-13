package repositories_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestConversationDeleteAndModel(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	repo := repositories.NewConversationRepo(db.SQL)
	ctx := context.Background()

	created, err := repo.Create(ctx, "Hello", "general-assistant", "model-a")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ModelID != "model-a" {
		t.Fatalf("model_id = %q", created.ModelID)
	}

	_, err = repo.AddMessage(ctx, created.ID, "user", "hi")
	if err != nil {
		t.Fatalf("add message: %v", err)
	}

	modelB := "model-b"
	updated, err := repo.Update(ctx, created.ID, repositories.ConversationPatch{ModelID: &modelB})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.ModelID != "model-b" {
		t.Fatalf("updated model_id = %q", updated.ModelID)
	}
	if updated.ProfileID != "general-assistant" {
		t.Fatalf("profile should be unchanged, got %q", updated.ProfileID)
	}

	msgs, err := repo.ListMessages(ctx, created.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages before delete: %v len=%d", err, len(msgs))
	}

	if err := repo.Delete(ctx, created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	msgs, err = repo.ListMessages(ctx, created.ID)
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected cascade delete of messages, got %d", len(msgs))
	}
	if _, err := repo.Get(ctx, created.ID); err == nil {
		t.Fatal("expected get after delete to fail")
	}
}

func TestMessageMetaRoundTrip(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	repo := repositories.NewConversationRepo(db.SQL)
	conv, err := repo.Create(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	meta := &contracts.MessageMeta{
		Sources: []contracts.Citation{{Kind: "web", Title: "PSI guide", URL: "https://example.com/psi"}},
		Steps:   []contracts.ActivityStep{{Kind: "search", Text: "Searched the web for “psi”"}},
	}
	if _, err := repo.AddMessage(ctx, conv.ID, "user", "psi?"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddMessageWithMeta(ctx, conv.ID, "assistant", "Use the door sticker.", meta); err != nil {
		t.Fatal(err)
	}
	msgs, err := repo.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if msgs[0].Meta != nil || msgs[1].Meta == nil || msgs[1].Meta.Sources[0].URL != "https://example.com/psi" || msgs[1].Meta.Steps[0].Kind != "search" {
		t.Fatalf("messages = %+v", msgs)
	}
}

// Messages come back in the order they were added, even when their stored
// timestamps would sort the other way as text.
func TestListMessagesKeepsInsertionOrder(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	repo := repositories.NewConversationRepo(db.SQL)
	ctx := context.Background()
	conv, err := repo.Create(ctx, "Order", "", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, m := range []struct{ id, role, at string }{
		{"a", "user", "2026-10-05T12:00:05.12Z"},
		{"b", "assistant", "2026-10-05T12:00:05.123Z"},
		{"c", "user", "2026-10-05T12:00:06Z"},
		{"d", "assistant", "2026-10-05T12:00:06Z"},
	} {
		if _, err := db.SQL.ExecContext(ctx, `INSERT INTO messages (id, conversation_id, role, content, created_at) VALUES (?, ?, ?, '', ?)`, m.id, conv.ID, m.role, m.at); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	msgs, err := repo.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var got string
	for _, m := range msgs {
		got += m.ID
	}
	if got != "abcd" {
		t.Fatalf("order %q, want abcd", got)
	}
}

func TestImportChatKeepsDatesAndRemovesInOneStep(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := repositories.NewConversationRepo(db.SQL)
	created := time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)
	id, err := repo.ImportChat(ctx, "chatgpt", "Old chat", "", created, created.Add(time.Hour), []repositories.ImportedMessage{
		{Role: "user", Content: "hi", CreatedAt: created},
		{Role: "assistant", Content: "hello"},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.Get(ctx, id)
	if err != nil || c.ImportedFrom != "chatgpt" || !c.CreatedAt.Equal(created) {
		t.Fatalf("%+v %v", c, err)
	}
	msgs, err := repo.ListMessages(ctx, id)
	if err != nil || len(msgs) != 2 || msgs[1].Content != "hello" || !msgs[1].CreatedAt.After(msgs[0].CreatedAt) {
		t.Fatalf("%+v %v", msgs, err)
	}
	if _, err := repo.Create(ctx, "mine", "", ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := repo.ImportedCount(ctx); n != 1 {
		t.Errorf("imported %d", n)
	}
	if chats, err := repo.ImportedChats(ctx, 10); err != nil || len(chats) != 1 || chats[0].ID != id || chats[0].Title != "Old chat" {
		t.Errorf("imported chats %+v %v", chats, err)
	}
	if n, err := repo.DeleteImported(ctx, ""); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	if list, _ := repo.List(ctx); len(list) != 1 || list[0].Title != "mine" {
		t.Errorf("own chats stay: %+v", list)
	}
}

func TestSearchFindsChatsByWhatWasSaid(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := repositories.NewConversationRepo(db.SQL)
	ctx := context.Background()

	trip, _ := repo.Create(ctx, "Trip", "", "")
	_, _ = repo.AddMessage(ctx, trip.ID, "user", "Plan a three-day trip to Juneau in June")
	_, _ = repo.AddMessage(ctx, trip.ID, "assistant", "Day one: the Mendenhall Glacier. Day two: whale watching near Juneau.")
	other, _ := repo.Create(ctx, "Bread", "", "")
	_, _ = repo.AddMessage(ctx, other.ID, "user", "How long does sourdough take to rise? 100% hydration")

	got, err := repo.Search(ctx, "juneau", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ConversationID != trip.ID || got[0].Title != "Trip" {
		t.Fatalf("one chat, once: %+v", got)
	}
	if got[0].Role != "assistant" {
		t.Fatalf("the newest matching message: %+v", got[0])
	}
	if got, _ := repo.Search(ctx, "100%", 10); len(got) != 1 || got[0].ConversationID != other.ID {
		t.Fatalf("a literal %%: %+v", got)
	}
	if got, _ := repo.Search(ctx, "10_%", 10); len(got) != 0 {
		t.Fatalf("_ is not a wildcard: %+v", got)
	}
}

func TestRecentQuestionsLeaveOutTheChat(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := repositories.NewConversationRepo(db.SQL)
	ctx := context.Background()

	here, _ := repo.Create(ctx, "Here", "", "")
	_, _ = repo.AddMessage(ctx, here.ID, "user", "I moved to Seattle")
	other, _ := repo.Create(ctx, "Other", "", "")
	_, _ = repo.AddMessage(ctx, other.ID, "user", "What's the weather in Juneau?")
	_, _ = repo.AddMessage(ctx, other.ID, "assistant", "Rainy.")

	got, err := repo.RecentQuestions(ctx, here.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "What's the weather in Juneau?" {
		t.Fatalf("only the person's words in other chats: %q", got)
	}
}
