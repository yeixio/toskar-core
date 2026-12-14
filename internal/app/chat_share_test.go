package app

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestShareChatOnTheNetwork(t *testing.T) {
	a, _ := memoryApp(t)
	a.People = auth.NewPeople(a.DB.SQL)
	a.Egress = egress.New(a.DB.SQL)
	owner := auth.AsPerson(context.Background(), auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner})
	sam := auth.AsPerson(context.Background(), auth.Person{ID: "sam", Role: auth.RoleMember})

	c, err := a.Conversations.Create(owner, "Trip plan", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = a.Conversations.AddMessage(owner, c.ID, "user", "Where should we stay?")
	_, _ = a.Conversations.AddMessage(owner, c.ID, "assistant", "Near the old town.")

	share, err := a.ShareChat(owner, c.ID)
	if err != nil || share.Token == "" || share.Path != "/s/"+share.Token {
		t.Fatalf("share: %+v %v", share, err)
	}
	if again, _ := a.ShareChat(owner, c.ID); again.Token != share.Token {
		t.Errorf("sharing again made a new link: %s then %s", share.Token, again.Token)
	}
	// Someone else's chat isn't theirs to share, and Members share only
	// when an Admin allows it.
	if _, err := a.ShareChat(sam, c.ID); err == nil {
		t.Error("a Member shared without share_chats")
	} else if code, _ := contracts.ErrorCode(err); code != "CAPABILITY_OFF" {
		t.Errorf("Member refused with %q", code)
	}
	if err := a.People.SetRoleCapabilities(owner, auth.RoleMember, map[auth.Capability]bool{auth.CapShareChats: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ShareChat(sam, c.ID); err == nil {
		t.Error("a Member shared someone else's chat")
	}

	// Another computer opens it: the messages, recorded as having left.
	r := httptest.NewRequest("GET", "/api/v1/shared/"+share.Token, nil)
	r.RemoteAddr = "192.168.1.20:5555"
	got, err := a.SharedChat(context.Background(), share.Token, r)
	if err != nil || got.Title != "Trip plan" || len(got.Messages) != 2 || got.Messages[1].Content != "Near the old town." {
		t.Fatalf("shared: %+v %v", got, err)
	}
	recs, _ := a.Egress.List(owner, egress.Filter{})
	if len(recs) != 1 || recs[0].Kind != egress.SharedChat || recs[0].Destination != "192.168.1.20" {
		t.Errorf("egress: %+v", recs)
	}

	// Switched off, the link opens nothing.
	if err := a.StopSharingChat(owner, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SharedChat(context.Background(), share.Token, r); err == nil {
		t.Error("a switched-off link still opened")
	}
	if now, _ := a.ChatShareOf(owner, c.ID); now.Token != "" {
		t.Errorf("still shared: %+v", now)
	}
}
