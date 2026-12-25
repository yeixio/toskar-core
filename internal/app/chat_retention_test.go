package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
)

func TestOldChatsAreDeleted(t *testing.T) {
	a := newStubApp(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := a.DB.SQL.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO people (id, name, role) VALUES ('sam', 'Sam', 'member')`)
	now := time.Now()
	chat := func(person string, used time.Time) (id, file string) {
		t.Helper()
		as := auth.AsPerson(ctx, auth.Person{ID: person})
		c, err := a.Conversations.Create(as, "chat", "general-assistant", "")
		if err != nil {
			t.Fatal(err)
		}
		f, err := a.Artifacts.Save(as, artifacts.Input{ConversationID: c.ID, Name: "notes.txt", Producer: "assistant", Data: []byte("notes")})
		if err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE conversations SET updated_at = ? WHERE id = ?`, used.UTC().Format(time.RFC3339Nano), c.ID)
		return c.ID, f.ID
	}
	has := func(id string) bool {
		var n int
		_ = a.DB.SQL.QueryRow(`SELECT COUNT(*) FROM conversations WHERE id = ?`, id).Scan(&n)
		return n == 1
	}
	old, oldFile := chat(auth.OwnerID, now.AddDate(0, 0, -40))
	sams, _ := chat("sam", now.AddDate(0, 0, -31))
	recent, _ := chat("sam", now.AddDate(0, 0, -20))
	sweep := func(at time.Time) {
		t.Helper()
		if err := a.sweepOldChats(ctx, at); err != nil {
			t.Fatal(err)
		}
	}

	// Kept until an Admin chooses, and a day after that.
	sweep(now.AddDate(5, 0, 0))
	for _, bad := range []any{3.0, 30.5, 9999.0, "30"} {
		if a.setChatKeepDays(ctx, bad) == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	if err := a.setChatKeepDays(ctx, 30.0); err != nil {
		t.Fatal(err)
	}
	sweep(now.Add(23 * time.Hour))
	if !has(old) || !has(sams) {
		t.Fatal("deleted before the day was up")
	}
	a.recording.Store(true)
	sweep(now.Add(25 * time.Hour))
	if has(old) || has(sams) || !has(recent) {
		t.Fatalf("old %v, Sam's old %v, recent %v", has(old), has(sams), has(recent))
	}
	if _, err := a.Artifacts.Get(ctx, oldFile); err == nil {
		t.Error("its file was left")
	}
	list, err := a.ListAccess(ctx, access.Filter{})
	if err != nil || len(list) != 1 || list[0].Person != "Toskar" || list[0].Target != "2, chat_keep_days 30" {
		t.Errorf("recorded: %+v %v", list, err)
	}

	// Keeping them longer needs no wait; a shorter time does again.
	_, from := a.chatRetention(ctx)
	if err := a.setChatKeepDays(ctx, 90.0); err != nil {
		t.Fatal(err)
	}
	if _, same := a.chatRetention(ctx); !same.Equal(*from) {
		t.Error("a longer time moved the start")
	}
	if err := a.setChatKeepDays(ctx, 0.0); err != nil {
		t.Fatal(err)
	}
	if days, from := a.chatRetention(ctx); days != 0 || from != nil {
		t.Errorf("kept again: %d %v", days, from)
	}
}

func TestPortalChatsHaveTheirOwnTime(t *testing.T) {
	a := newStubApp(t)
	ctx := context.Background()
	if _, err := a.DB.SQL.Exec(`INSERT INTO people (id, name, role, portal_id) VALUES ('guest', 'Guest', 'visitor', 'p1');
		INSERT INTO conversations (id, title, person_id, updated_at) VALUES ('g', 'x', 'guest', '2020-01-01T00:00:00Z'), ('o', 'x', 'owner', '2020-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	stale, err := a.Conversations.UnusedSince(ctx, time.Now())
	if err != nil || len(stale) != 1 || len(stale[auth.OwnerID]) != 1 {
		t.Fatalf("stale: %v %v", stale, err)
	}
}

func newStubApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	return a
}
