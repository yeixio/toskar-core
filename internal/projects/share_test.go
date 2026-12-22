package projects

import (
	"context"
	"errors"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// household is ana, who makes projects, with sam and bo to share with, and
// vee, a Visitor.
func household(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	if _, err := f.svc.Store.db.Exec(`INSERT INTO people (id, name, role) VALUES
		('ana', 'Ana', 'member'), ('sam', 'Sam', 'member'), ('bo', 'Bo', 'member'), ('vee', 'Vee', 'visitor')`); err != nil {
		t.Fatal(err)
	}
	f.svc.People = auth.NewPeople(f.svc.Store.db)
	f.svc.ReadChat = func(ctx context.Context, id string) (contracts.SharedChat, error) {
		c, err := f.chats.Get(ctx, id)
		return contracts.SharedChat{Title: c.Title}, err
	}
	return f
}

func (f *fixture) chatIn(t *testing.T, person, title, project string) string {
	t.Helper()
	c, err := f.chats.Create(as(person), title, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.chats.SetProjectID(as(person), c.ID, project); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func member(id, access string) contracts.ProjectMember {
	return contracts.ProjectMember{PersonID: id, Access: access}
}

func TestSharedProject(t *testing.T) {
	f := household(t)
	ana, sam, bo := as("ana"), as("sam"), as("bo")
	vee := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "vee", Role: auth.RoleVisitor}})
	p, err := f.svc.Create(ana, Fields{Name: ptr("Trip"), Instructions: ptr("Plan by train."), Folder: ptr("/home/ana/trip")})
	if err != nil {
		t.Fatal(err)
	}
	anas := f.chatIn(t, "ana", "Trains", p.ID)

	// Nobody else reaches it until it's shared.
	if _, err := f.svc.Get(sam, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before sharing, sam's get = %v", err)
	}
	if _, err := f.svc.Chat(sam, p.ID, anas); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before sharing, sam read a chat: %v", err)
	}
	if can, err := f.svc.ShareWith(ana, p.ID); err != nil || len(can) != 3 {
		t.Fatalf("ana can share with %+v %v, want the owner, sam and bo", can, err)
	}

	changes, err := f.svc.Share(ana, p.ID, []contracts.ProjectMember{member("sam", "chat"), member("bo", "view")})
	if err != nil || len(changes) != 2 {
		t.Fatalf("share = %+v %v", changes, err)
	}
	got, err := f.svc.Get(sam, p.ID)
	if err != nil || got.Access != "chat" || got.OwnerName != "Ana" || got.Instructions != "Plan by train." || len(got.Members) != 2 {
		t.Fatalf("sam's = %+v %v", got, err)
	}
	if got.Folder != "" {
		t.Fatalf("sam sees ana's folder %q", got.Folder)
	}
	if list, _ := f.svc.List(sam); len(list) != 1 {
		t.Fatalf("sam lists %+v", list)
	}
	if own, _ := f.svc.Get(ana, p.ID); own.Access != "" || own.Folder == "" {
		t.Fatalf("ana's own = %+v", own)
	}

	// Sam chats in it, Bo only reads.
	if _, err := f.svc.CanChat(sam, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CanChat(bo, p.ID); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("bo's CanChat = %v", err)
	}
	sams := f.chatIn(t, "sam", "Hotels", p.ID)
	for name, ctx := range map[string]context.Context{"ana": ana, "sam": sam, "bo": bo} {
		chats, err := f.svc.Chats(ctx, p.ID)
		if err != nil || len(chats) != 2 {
			t.Fatalf("%s's chats = %+v %v", name, chats, err)
		}
		for _, c := range chats {
			if c.Mine != ((name == "ana" && c.ID == anas) || (name == "sam" && c.ID == sams)) {
				t.Errorf("%s: %+v", name, c)
			}
		}
	}
	if c, err := f.svc.Chat(bo, p.ID, sams); err != nil || c.Title != "Hotels" || c.PersonName != "Sam" || c.Mine {
		t.Fatalf("bo reads %+v %v", c, err)
	}
	// A chat that isn't in the project stays private.
	private := f.chatIn(t, "ana", "Private", "")
	if _, err := f.svc.Chat(sam, p.ID, private); !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("sam read a chat outside the project: %v", err)
	}

	// Only Ana changes it.
	if _, err := f.svc.Update(sam, p.ID, Fields{Instructions: ptr("Mine now")}); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("sam's update = %v", err)
	}
	if err := f.svc.Delete(sam, p.ID, true); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("sam's delete = %v", err)
	}
	if _, err := f.svc.AddFile(sam, p.ID, "a.md", []byte("x")); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("sam's file = %v", err)
	}
	if _, err := f.svc.Share(sam, p.ID, nil); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("sam's share = %v", err)
	}
	if _, err := f.svc.Update(as("cy"), p.ID, Fields{Name: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a stranger's update = %v", err)
	}

	// Not with a Visitor, a stranger, or a made-up access.
	for _, m := range []contracts.ProjectMember{member("vee", "view"), member("nobody", "view"), member("ana", "view"), member("sam", "edit")} {
		if _, err := f.svc.Share(ana, p.ID, []contracts.ProjectMember{m}); err == nil {
			t.Errorf("shared with %+v", m)
		}
	}
	if got, _ := f.svc.Get(ana, p.ID); len(got.Members) != 2 {
		t.Fatalf("a refused share changed the members: %+v", got.Members)
	}
	// Someone made a Visitor since loses it.
	if _, err := f.svc.Store.db.Exec(`INSERT INTO project_members VALUES (?, 'vee', 'chat', '')`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(vee, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a Visitor's get = %v", err)
	}
	if list, _ := f.svc.List(vee); len(list) != 0 {
		t.Errorf("a Visitor lists %+v", list)
	}

	// Taken out, Sam keeps the chat and it leaves the project.
	if _, err := f.svc.Share(ana, p.ID, []contracts.ProjectMember{member("bo", "view")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(sam, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sam still opens it: %v", err)
	}
	if c, err := f.chats.Get(sam, sams); err != nil || c.ProjectID != "" {
		t.Fatalf("sam's chat = %+v %v", c, err)
	}
	if c, _ := f.chats.Get(ana, anas); c.ProjectID != p.ID {
		t.Fatalf("ana's chat left too: %+v", c)
	}
	if err := f.svc.Leave(bo, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(bo, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bo left and still opens it: %v", err)
	}
}

// Deleting a shared project with its chats deletes the maker's alone.
func TestDeleteSharedProjectKeepsOthersChats(t *testing.T) {
	f := household(t)
	ana, sam := as("ana"), as("sam")
	p, _ := f.svc.Create(ana, Fields{Name: ptr("Trip")})
	if _, err := f.svc.Share(ana, p.ID, []contracts.ProjectMember{member("sam", "chat")}); err != nil {
		t.Fatal(err)
	}
	anas, sams := f.chatIn(t, "ana", "Trains", p.ID), f.chatIn(t, "sam", "Hotels", p.ID)
	if err := f.svc.Delete(ana, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(f.deleted) != 1 || f.deleted[0] != anas {
		t.Fatalf("deleted %v", f.deleted)
	}
	if c, err := f.chats.Get(sam, sams); err != nil || c.ProjectID != "" {
		t.Fatalf("sam's chat = %+v %v", c, err)
	}
	if list, _ := f.svc.List(sam); len(list) != 0 {
		t.Fatalf("sam lists %+v", list)
	}
}
