package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/profiles"
)

// Whoever may not use a knowledge source can't list, read, search, or query
// it, and their chats don't look in it (#1364).
func TestKnowledgeAccess(t *testing.T) {
	a, _ := backupApp(t)
	a.Mimir = mimir.NewStore(a.DB.SQL, filepath.Join(t.TempDir(), "knowledge"))
	a.Mimir.MayUse = a.mayUseKnowledge
	as := func(id string, role auth.Role) context.Context {
		return auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: id, Role: role}})
	}
	admin, sam, kim := as("boss", auth.RoleAdmin), as("sam", auth.RoleMember), as("kim", auth.RoleMember)
	pay, err := a.Mimir.Create(admin, mimir.CreateInput{Kind: mimir.KindText, Filename: "Payroll.csv", Text: "Employee,Salary\nZebediah,91234\n"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := a.Mimir.Create(admin, mimir.CreateInput{Kind: mimir.KindText, Filename: "Manual.txt", Text: "Zebediah wrote the boiler manual."})
	if err != nil {
		t.Fatal(err)
	}
	set := func(rule api.ToolAccess) {
		t.Helper()
		if _, err := a.SetToolAccess(admin, "knowledge:"+pay.ID, rule); err != nil {
			t.Fatal(err)
		}
	}
	// sees checks every way in at once, so none is left open.
	sees := func(ctx context.Context, name string, want bool) {
		t.Helper()
		check := func(how string, got bool) {
			t.Helper()
			if got != want {
				t.Errorf("%s: %s = %v, want %v", name, how, got, want)
			}
		}
		list, err := a.Mimir.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		listed, others := false, false
		for _, s := range list {
			listed = listed || s.ID == pay.ID
			others = others || s.ID == open.ID
		}
		check("list", listed)
		if !others {
			t.Errorf("%s: the source without a rule isn't listed", name)
		}
		_, err = a.Mimir.Get(ctx, pay.ID)
		check("get", err == nil)
		if err != nil && !errors.Is(err, mimir.ErrNotFound) {
			t.Errorf("%s: get says %v, not that there's none", name, err)
		}
		_, err = a.Mimir.Content(ctx, pay.ID)
		check("content", err == nil)
		check("link to a project", a.Mimir.Linkable(ctx, pay.ID) == nil)
		if conn, err := a.Mimir.OpenData(ctx, pay.ID); err == nil {
			_ = conn.Close()
			check("query", true)
		} else {
			check("query", false)
		}
		for how, ids := range map[string][]string{"search all": nil, "search by id": {pay.ID, open.ID}} {
			hits, err := a.Mimir.Search(ctx, mimir.SearchInput{Query: "Zebediah", SourceIDs: ids})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, h := range hits {
				found = found || h.SourceID == pay.ID
			}
			check(how, found)
		}
	}
	sees(kim, "no rule", true)

	set(api.ToolAccess{Who: "admins"})
	sees(admin, "Admin", true)
	sees(context.Background(), "Toskar itself", true)
	sees(sam, "Member, Admins only", false)
	sees(as("guest", auth.RoleVisitor), "Visitor, Admins only", false)

	set(api.ToolAccess{Who: "chosen", People: []string{"sam"}, Profiles: []string{"finance"}})
	sees(sam, "chosen Member", true)
	sees(kim, "other Member", false)
	sees(withChatProfile(kim, "finance"), "other Member in the chosen profile", true)
	sees(withChatProfile(kim, "general"), "other Member in another profile", false)

	block := func(ctx context.Context, profile string) string {
		e := &chatExecEnv{app: a, profile: profiles.Profile{ID: profile, KnowledgeSources: []string{pay.ID}}}
		return e.knowledgeBlock(ctx, "What does Zebediah earn?")
	}
	if block(kim, "general") != "" {
		t.Error("a chat used a source its person may not")
	}
	if block(kim, "finance") == "" {
		t.Error("a chat in the chosen profile didn't use the source")
	}

	// Rules that can't be read hide every source from Members.
	if err := a.Settings.Set(admin, settingToolAccess, "{"); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.Mimir.List(sam); len(list) != 0 {
		t.Errorf("unreadable rules show %d sources", len(list))
	}
}
