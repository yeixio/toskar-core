package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/personal"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// The unhinged tone is a person's own choice, for their own chats, and an
// Admin's to allow (#1368).
func TestUnhingedToneIsOnesOwn(t *testing.T) {
	a, _ := memoryApp(t)
	a.People = auth.NewPeople(a.DB.SQL)
	as := func(p auth.Person, via string) context.Context {
		return auth.WithPrincipal(context.Background(), auth.Principal{Person: p, Via: via})
	}
	add := func(name string, role auth.Role) auth.Person {
		t.Helper()
		p, err := a.People.Create(context.Background(), name, role)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	owner := auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner}
	ownerCtx := as(owner, auth.ViaThisComputer)
	crude := personal.Style{Tone: personal.ToneUnhinged}
	instructions := func(ctx context.Context, env *chatExecEnv) bool {
		env.app = a
		return strings.Contains(env.TurnInstructions(ctx, "What should I cook?"), "unhinged")
	}

	// A phone can't turn it on, and keeps it once it's on.
	phone := as(owner, auth.ViaAPIKey)
	if _, err := a.SetPersonalStyle(phone, crude); err == nil {
		t.Error("a phone turned it on")
	} else if code, _ := contracts.ErrorCode(err); code != "TONE_BROWSER_ONLY" {
		t.Errorf("a phone: %v", err)
	}
	if _, err := a.SetPersonalStyle(ownerCtx, crude); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetPersonalStyle(phone, personal.Style{Tone: personal.ToneUnhinged, Units: "metric"}); err != nil {
		t.Errorf("a phone changing the units: %v", err)
	}
	if !instructions(ownerCtx, &chatExecEnv{}) {
		t.Error("the owner's own chat isn't unhinged")
	}

	// Not where others read or hear it.
	if instructions(ownerCtx, &chatExecEnv{profile: profiles.Profile{Audience: contracts.AudiencePublic}}) {
		t.Error("a stranger got it")
	}
	if instructions(ownerCtx, &chatExecEnv{sharedProject: true}) {
		t.Error("a shared project got it")
	}
	if instructions(auth.AsPerson(context.Background(), owner), &chatExecEnv{}) {
		t.Error("an automation got it")
	}

	// Someone who hasn't chosen a style starts from the Owner's, without it.
	wren := add("Wren", auth.RoleMember)
	wrenCtx := as(wren, auth.ViaSession)
	if s, _ := a.PersonalStyle(wrenCtx); s.Tone != "" || s.Units != "metric" {
		t.Errorf("a member starts from %+v", s)
	}
	if instructions(wrenCtx, &chatExecEnv{}) {
		t.Error("a member got the owner's")
	}
	if _, err := a.SetPersonalStyle(wrenCtx, crude); err == nil {
		t.Error("a member chose it before an Admin allowed it")
	} else if code, _ := contracts.ErrorCode(err); code != "CAPABILITY_OFF" {
		t.Errorf("a member: %v", err)
	}
	allow := func(v bool) {
		t.Helper()
		if err := a.People.SetPersonCapabilities(context.Background(), wren.ID, map[auth.Capability]*bool{auth.CapCrudeTone: &v}); err != nil {
			t.Fatal(err)
		}
	}
	allow(true)
	if _, err := a.SetPersonalStyle(wrenCtx, crude); err != nil {
		t.Fatal(err)
	}
	if !instructions(wrenCtx, &chatExecEnv{}) {
		t.Error("a member who chose it doesn't have it")
	}
	allow(false)
	if instructions(wrenCtx, &chatExecEnv{}) {
		t.Error("an Admin took it away, and it stayed")
	}
}
