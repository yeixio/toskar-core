package app

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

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

	share, err := a.ShareChat(owner, c.ID, nil)
	if err != nil || share.Token == "" || share.Path != "/s/"+share.Token {
		t.Fatalf("share: %+v %v", share, err)
	}
	if again, _ := a.ShareChat(owner, c.ID, nil); again.Token != share.Token {
		t.Errorf("sharing again made a new link: %s then %s", share.Token, again.Token)
	}
	// Someone else's chat isn't theirs to share, and Members share only
	// when an Admin allows it.
	if _, err := a.ShareChat(sam, c.ID, nil); err == nil {
		t.Error("a Member shared without share_chats")
	} else if code, _ := contracts.ErrorCode(err); code != "CAPABILITY_OFF" {
		t.Errorf("Member refused with %q", code)
	}
	if err := a.People.SetRoleCapabilities(owner, auth.RoleMember, map[auth.Capability]bool{auth.CapShareChats: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ShareChat(sam, c.ID, nil); err == nil {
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

// A link stops by itself, the list shows only the ones that still open, and
// turning sharing off for someone closes the links they have (#1824).
func TestSharedChatLinksEnd(t *testing.T) {
	a, _ := memoryApp(t)
	a.People = auth.NewPeople(a.DB.SQL)
	a.Egress = egress.New(a.DB.SQL)
	ctx := context.Background()
	owner := auth.AsPerson(ctx, auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner})
	c, err := a.Conversations.Create(owner, "Trip plan", "", "")
	if err != nil {
		t.Fatal(err)
	}
	week, forever := 7, 0
	share, err := a.ShareChat(owner, c.ID, &week)
	if left := time.Until(share.ExpiresAt); err != nil || left < 6*24*time.Hour || left > 8*24*time.Hour {
		t.Fatalf("a week's link: %+v %v", share, err)
	}
	if same, _ := a.ShareChat(owner, c.ID, nil); same.Token != share.Token || !same.ExpiresAt.Equal(share.ExpiresAt) {
		t.Errorf("asking for the link changed it: %+v", same)
	}
	if open, _ := a.ShareChat(owner, c.ID, &forever); open.Token != share.Token || !open.ExpiresAt.IsZero() {
		t.Errorf("until switched off: %+v", open)
	}
	list, err := a.SharedChats(owner)
	if err != nil || len(list) != 1 || list[0].ConversationID != c.ID || list[0].Title != "Trip plan" || list[0].Token != share.Token {
		t.Errorf("list: %+v %v", list, err)
	}

	if _, err := a.DB.SQL.Exec(`UPDATE chat_shares SET expires_at = datetime('now', '-1 minute')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SharedChat(ctx, share.Token, nil); err == nil {
		t.Error("a link opened after its time was up")
	}
	if list, _ := a.SharedChats(owner); len(list) != 0 {
		t.Errorf("an ended link is still listed: %+v", list)
	}
	if again, err := a.ShareChat(owner, c.ID, &week); err != nil || again.Token == "" || again.Token == share.Token {
		t.Errorf("sharing again must make a new link: %+v %v", again, err)
	}

	sam, err := a.People.Create(ctx, "Sam", auth.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	as := auth.AsPerson(ctx, sam)
	allow := func(on bool) {
		if err := a.People.SetRoleCapabilities(ctx, auth.RoleMember, map[auth.Capability]bool{auth.CapShareChats: on}); err != nil {
			t.Fatal(err)
		}
	}
	allow(true)
	theirs, err := a.Conversations.Create(as, "Recipes", "", "")
	if err != nil {
		t.Fatal(err)
	}
	link, err := a.ShareChat(as, theirs.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := a.SharedChats(as); len(list) != 1 || list[0].Title != "Recipes" {
		t.Errorf("Sam's list: %+v", list)
	}
	if _, err := a.SharedChat(ctx, link.Token, nil); err != nil {
		t.Errorf("Sam's link: %v", err)
	}
	allow(false)
	if _, err := a.SharedChat(ctx, link.Token, nil); err == nil {
		t.Error("the link opened after an Admin turned sharing off")
	}
}
