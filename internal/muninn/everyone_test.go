package muninn

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
)

// A memory for everyone reaches every Member's chats, and no Visitor's, and
// is never listed as a person's own (#1364).
func TestMemoryForEveryone(t *testing.T) {
	s := newStore(t)
	owner, sam := as(auth.OwnerID), as("sam")
	vee := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "vee", Role: auth.RoleVisitor}, Via: auth.ViaSession})

	m, _, err := s.Add(owner, "The recycling goes out on Tuesday", "", SourceManual, "")
	if err != nil {
		t.Fatal(err)
	}
	const ask = "when does the recycling go out?"
	if got, _ := s.Relevant(sam, ask, ""); len(got) != 0 {
		t.Fatalf("before sharing, sam got %+v", got)
	}
	shared, err := s.Share(owner, m.ID)
	if err != nil || !shared.Everyone || shared.ID != m.ID {
		t.Fatalf("share = %+v %v", shared, err)
	}
	for _, ctx := range []context.Context{owner, sam} {
		got, err := s.Relevant(ctx, ask, "")
		if err != nil || len(got) != 1 || !got[0].Everyone {
			t.Fatalf("%s got %+v %v", auth.PersonID(ctx), got, err)
		}
		if own, _ := s.List(ctx); len(own) != 0 {
			t.Fatalf("%s lists it as their own: %+v", auth.PersonID(ctx), own)
		}
		if all, _ := s.ListEveryone(ctx); len(all) != 1 {
			t.Fatalf("%s sees %+v for everyone", auth.PersonID(ctx), all)
		}
	}
	for name, ctx := range map[string]context.Context{"visitor": vee, "anonymous": auth.WithPrincipal(context.Background(), auth.Anonymous())} {
		if got, _ := s.Relevant(ctx, ask, ""); len(got) != 0 {
			t.Errorf("a %s got %+v", name, got)
		}
		if all, _ := s.ListEveryone(ctx); len(all) != 0 {
			t.Errorf("a %s sees %+v", name, all)
		}
	}
	// A Member can't change it through the calls for their own.
	if err := s.Delete(sam, m.ID); err == nil {
		t.Fatal("sam deleted it")
	}
	if _, err := s.Unshare(ForEveryone(sam), "nope"); err == nil {
		t.Fatal("moved a memory that isn't there")
	}

	// Paused, it's kept and not used.
	off := false
	if _, err := s.Update(ForEveryone(owner), m.ID, Patch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Relevant(sam, ask, ""); len(got) != 0 {
		t.Fatalf("paused, sam got %+v", got)
	}

	// Sharing the same fact again keeps the one there is.
	again, _, _ := s.Add(owner, "The recycling goes out on Tuesday!", "", SourceManual, "")
	if kept, err := s.Share(owner, again.ID); err != nil || kept.ID != m.ID {
		t.Fatalf("sharing a copy = %+v %v", kept, err)
	}
	if own, _ := s.List(owner); len(own) != 0 {
		t.Fatalf("the copy stayed: %+v", own)
	}

	mine, err := s.Unshare(owner, m.ID)
	if err != nil || mine.Everyone {
		t.Fatalf("unshare = %+v %v", mine, err)
	}
	if all, _ := s.ListEveryone(sam); len(all) != 0 {
		t.Fatalf("sam still sees %+v", all)
	}
}

// It isn't told to the model as something the user asked for.
func TestBlockForEveryone(t *testing.T) {
	b := Block([]Memory{{Content: "I like tea"}, {Content: "Bins go out on Tuesday", Everyone: true}})
	own, everyone, ok := strings.Cut(b, "What an admin saved")
	if !ok || !strings.Contains(own, "I like tea") || strings.Contains(own, "Bins") || !strings.Contains(everyone, "Bins") {
		t.Fatalf("block = %q", b)
	}
}
