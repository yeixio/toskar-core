package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/tools"
)

func lockApp(t *testing.T) (*App, context.Context) {
	t.Helper()
	a, _ := memoryApp(t)
	a.Egress = egress.New(a.DB.SQL)
	a.Tools = tools.NewRegistry(t.TempDir(), a.Bus)
	a.Tools.SetObserver(a.recordToolEgress)
	a.Tools.SetBlocked(a.toolGoesOnline)
	a.health = newHealthNotices()
	a.watchReached()
	t.Cleanup(outbound.Open)
	return a, auth.AsPerson(context.Background(), auth.Person{ID: auth.OwnerID, Name: "Ada", Role: auth.RoleOwner})
}

func TestNothingLeaves(t *testing.T) {
	a, ctx := lockApp(t)
	if n, err := a.NothingLeaves(ctx); err != nil || n.On || len(n.Allowed) != 0 {
		t.Fatalf("to begin with: %+v %v", n, err)
	}
	if err := a.Tools.SetEnabled("git.diff", false); err != nil {
		t.Fatal(err)
	}
	n, err := a.SetNothingLeaves(ctx, true, []string{"http://NAS.local:5000/", "nas.local", " ", "10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if !n.On || n.By != "Ada" || n.At == nil || strings.Join(n.Allowed, " ") != "nas.local 10.0.0.0/8" {
		t.Fatalf("turned on: %+v", n)
	}
	if outbound.Check("example.com") == nil || outbound.Check("nas.local:443") != nil {
		t.Error("the gate isn't as set")
	}

	// Tools that go online aren't offered or run, and an Admin's own choices
	// stay apart from them.
	off := a.Tools.Disabled()
	for _, id := range []string{"internet.search", "browser.open", "terminal", "git.push", "maps.route", "news.read", "git.diff"} {
		if _, ok := off[id]; !ok {
			t.Errorf("%s is offered", id)
		}
	}
	if _, ok := off["code.execute"]; ok {
		t.Error("code.execute has no network, but isn't offered")
	}
	if got := a.Tools.TurnedOff(); len(got) != 1 {
		t.Errorf("turned off by an Admin: %v", got)
	}
	if _, err := a.Tools.Execute(ctx, "internet.search", map[string]any{"query": "the weather"}, tools.PolicyAllow, "", nil); !outbound.Is(err) {
		t.Errorf("a web search: %v", err)
	}
	// What was refused isn't in What left this computer.
	a.Egress.Add(ctx, egress.WebSearch, "DuckDuckGo", "the weather")
	if list, _ := a.Egress.List(ctx, egress.Filter{}); len(list) != 0 {
		t.Errorf("recorded without leaving: %+v", list)
	}
	// A paired computer that can't be reached now isn't news.
	if _, ok := a.healthNotice(ctx, events.New(events.NodeOffline, map[string]any{"node_id": "n1", "name": "Den"})); ok {
		t.Error("told that a paired computer is offline")
	}

	// It's kept, and closes the gate at the next start.
	outbound.Open()
	if err := restoreNothingLeaves(ctx, a.Settings); err != nil || outbound.Check("example.com") == nil {
		t.Errorf("after a restart: %v", err)
	}
	if n, err = a.SetNothingLeaves(ctx, false, n.Allowed); err != nil || n.On || len(n.Allowed) != 2 || outbound.On() {
		t.Errorf("turned off: %+v %v", n, err)
	}
	if _, err := a.SetNothingLeaves(ctx, true, []string{"*"}); err == nil || outbound.On() {
		t.Error("took * for an address")
	}
}

// An allowed address that's reached is listed once a minute, by its host.
func TestNothingLeavesListsAllowedAddresses(t *testing.T) {
	a, ctx := lockApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	if _, err := a.SetNothingLeaves(ctx, true, []string{"nas.local"}); err != nil {
		t.Fatal(err)
	}
	a.Egress.AddReached(ctx, "nas.local")
	a.Egress.AddReached(ctx, "nas.local")
	// This computer itself isn't listed.
	c := &http.Client{Transport: outbound.Transport(&http.Transport{DisableKeepAlives: true}), Timeout: 5 * time.Second}
	res, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	list, err := a.Egress.List(ctx, egress.Filter{})
	if err != nil || len(list) != 1 || list[0].Kind != egress.Allowed || list[0].Destination != "nas.local" {
		t.Errorf("listed %+v, %v", list, err)
	}
}

func TestNothingLeavesSetByTheDeployment(t *testing.T) {
	a, ctx := lockApp(t)
	t.Setenv("TOSKAR_NOTHING_LEAVES", "1")
	t.Setenv("TOSKAR_ALLOWED_ADDRESSES", "mail.clinic.example, 10.1.0.0/16")
	if err := restoreNothingLeaves(ctx, a.Settings); err != nil {
		t.Fatal(err)
	}
	if outbound.Check("example.com") == nil || outbound.Check("10.1.2.3:25") != nil || outbound.Check("mail.clinic.example:993") != nil {
		t.Error("the gate isn't as deployed")
	}
	if n, err := a.NothingLeaves(ctx); err != nil || !n.On || !n.Fixed {
		t.Errorf("shown as %+v %v", n, err)
	}
	if _, err := a.SetNothingLeaves(ctx, false, nil); !errors.Is(err, api.ErrNothingLeavesFixed) {
		t.Errorf("turned off in Settings: %v", err)
	}
}

// A shared chat's link needs no sign-in, so it opens on no other computer.
func TestNothingLeavesClosesSharedChats(t *testing.T) {
	a, ctx := lockApp(t)
	a.People = auth.NewPeople(a.DB.SQL)
	c, err := a.Conversations.Create(ctx, "Intake", "", "")
	if err != nil {
		t.Fatal(err)
	}
	share, err := a.ShareChat(ctx, c.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetNothingLeaves(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "192.168.7.9:5000"
	if _, err := a.SharedChat(ctx, share.Token, r); !outbound.Is(err) {
		t.Errorf("opened elsewhere: %v", err)
	}
	r.RemoteAddr = "127.0.0.1:5000"
	if _, err := a.SharedChat(ctx, share.Token, r); err != nil {
		t.Errorf("opened here: %v", err)
	}
}
