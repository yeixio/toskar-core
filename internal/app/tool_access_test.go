package app

import (
	"context"
	"testing"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// An Admin gives a company tool to some people or profiles; everyone else's
// chats don't see it (#1593).
func TestToolAccessLeavesOutWhoDoesntGetIt(t *testing.T) {
	a, _ := backupApp(t)
	tools.SetConnected("webapi:crm", []tools.Definition{{ID: "api.crm.find", Name: "CRM: find", Source: "webapi:crm", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow}})
	t.Cleanup(func() { tools.SetConnected("webapi:crm", nil) })
	admin := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "boss", Role: auth.RoleAdmin}})
	sales := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "sam", Role: auth.RoleMember}})
	other := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "kim", Role: auth.RoleMember}})
	base := tools.WithConnected(profiles.Profile{ID: "general-assistant", Tools: []contracts.ToolPolicy{{ToolID: "web_search", Policy: tools.PolicyAllow}}})
	has := func(ctx context.Context, p profiles.Profile) bool {
		for _, tp := range a.withToolAccess(ctx, p).Tools {
			if tp.ToolID == "api.crm.find" {
				return true
			}
		}
		return false
	}
	if !has(other, base) {
		t.Fatal("with no rule, everyone gets it")
	}
	if _, err := a.SetToolAccess(admin, "webapi:crm", api.ToolAccess{Who: "chosen", People: []string{"sam", "sam", " "}}); err != nil {
		t.Fatal(err)
	}
	if !has(admin, base) || !has(sales, base) || has(other, base) {
		t.Fatal("chosen: the Admin and Sam get it, Kim doesn't")
	}
	sales2 := base
	sales2.ID = "sales"
	if _, err := a.SetToolAccess(admin, "webapi:crm", api.ToolAccess{Who: "chosen", Profiles: []string{"sales"}}); err != nil {
		t.Fatal(err)
	}
	if !has(other, sales2) || has(other, base) {
		t.Fatal("a chosen profile gets it for anyone using it")
	}
	if _, err := a.SetToolAccess(admin, "webapi:crm", api.ToolAccess{Who: "admins"}); err != nil {
		t.Fatal(err)
	}
	if has(sales, base) || !has(admin, base) {
		t.Fatal("admins only")
	}
	list, _ := a.ToolAccess(admin)
	if r := list.Sources["webapi:crm"]; r.Who != "admins" || r.ChangedBy != "boss" {
		t.Fatalf("rule %+v", r)
	}
	if _, err := a.SetToolAccess(admin, "webapi:crm", api.ToolAccess{Who: "everyone"}); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.ToolAccess(admin); len(list.Sources) != 0 {
		t.Fatalf("everyone removes the rule: %+v", list)
	}
	if _, err := a.SetToolAccess(admin, "web_search", api.ToolAccess{Who: "admins"}); err == nil {
		t.Fatal("a built-in tool isn't a source")
	}
	if _, err := a.SetToolAccess(admin, "webapi:crm", api.ToolAccess{Who: "some"}); err == nil {
		t.Fatal("an unknown who was taken")
	}
}
