package app

import (
	"context"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestMainFits(t *testing.T) {
	const gb = 1 << 30
	cases := []struct {
		need, total uint64
		want        bool
	}{
		{4 * gb, 16 * gb, true},
		{8 * gb, 16 * gb, true},
		{9 * gb, 16 * gb, false},
		{4 * gb, 0, false},
		{0, 16 * gb, false},
	}
	for _, c := range cases {
		if got := mainFits(c.need, c.total); got != c.want {
			t.Errorf("mainFits(%d, %d) = %v, want %v", c.need, c.total, got, c.want)
		}
	}
}

// Until someone chooses, Toskar keeps the main chat model ready while it
// fits; "always" keeps it running, and "managed" lets that go again (#1472).
func TestMainModelReadyChoice(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	a.mainModel.id, a.mainModel.at = "text-model", time.Now()
	a.memTotal.Store(16 << 30)

	if a.mainReadyChoice(ctx) != "" {
		t.Fatal("a choice before anyone chose")
	}
	if !a.keptAsMain(ctx, "text-model") {
		t.Fatal("the main chat model, which fits, isn't kept ready")
	}
	if a.keptAsMain(ctx, "see-model") {
		t.Fatal("another model is kept as the main one")
	}

	if err := a.applySettingsPatch(ctx, map[string]any{"main_model_ready": "always"}); err != nil {
		t.Fatal(err)
	}
	if a.mainReadyChoice(ctx) != "always" || !a.alwaysRunning(ctx, "text-model") {
		t.Fatal("always didn't keep the main chat model running")
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"main_model_ready": "managed"}); err != nil {
		t.Fatal(err)
	}
	if a.mainReadyChoice(ctx) != "managed" || a.alwaysRunning(ctx, "text-model") {
		t.Fatal("managed didn't let the model always kept running go")
	}
	if !a.keptAsMain(ctx, "text-model") {
		t.Fatal("managed doesn't keep the main chat model ready while it fits")
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"main_model_ready": "sometimes"}); err == nil {
		t.Fatal("an unknown choice was saved")
	}

	// A model someone keeps running on the Models page stays so.
	if _, err := a.setAlwaysRunning(ctx, "see-model", true); err != nil {
		t.Fatal(err)
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"main_model_ready": "managed"}); err != nil {
		t.Fatal(err)
	}
	if !a.alwaysRunning(ctx, "see-model") {
		t.Fatal("managed let go of a model the person kept running")
	}
}

// Choosing the main model sets the model of the profile new chats use, and
// "" gives the choice back to Auto (#1490). A model for quick questions that
// was the main model before (#1481) goes; one chosen apart from it stays.
func TestMainChatModelChoice(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	role := func(r string) string {
		p, err := a.Profiles.Get(ctx, a.defaultProfileID(ctx))
		if err != nil {
			t.Fatal(err)
		}
		return profiles.RoleModel(p, r)
	}
	setRoles := func(roles ...contracts.ModelRole) {
		p, err := a.Profiles.Get(ctx, a.defaultProfileID(ctx))
		if err != nil {
			t.Fatal(err)
		}
		p.Roles = roles
		if err := a.Profiles.Update(ctx, p); err != nil {
			t.Fatal(err)
		}
		a.mainModel.at = time.Time{}
	}

	// As an earlier version left it: the Fast model was the main one.
	setRoles(contracts.ModelRole{Role: profiles.RoleFast, ModelID: "see-model"})
	if a.mainChatModelID(ctx) != "see-model" {
		t.Fatalf("main = %q, want the earlier Fast choice", a.mainChatModelID(ctx))
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"main_chat_model": "text-model"}); err != nil {
		t.Fatal(err)
	}
	if role(profiles.RolePrimary) != "text-model" || role(profiles.RoleFast) != "" || a.mainChatModelID(ctx) != "text-model" {
		t.Fatalf("main role = %q, fast = %q, main = %q", role(profiles.RolePrimary), role(profiles.RoleFast), a.mainChatModelID(ctx))
	}

	// A small model for quick questions chosen in Advanced stays.
	setRoles(contracts.ModelRole{Role: profiles.RolePrimary, ModelID: "text-model"}, contracts.ModelRole{Role: profiles.RoleFast, ModelID: "see-model"})
	if err := a.applySettingsPatch(ctx, map[string]any{"main_chat_model": "text-model"}); err != nil {
		t.Fatal(err)
	}
	if role(profiles.RoleFast) != "see-model" {
		t.Fatal("choosing the main model dropped the Advanced fast model")
	}

	if err := a.applySettingsPatch(ctx, map[string]any{"main_chat_model": "no-such-model"}); err == nil {
		t.Fatal("a model that isn't installed was chosen")
	}
	if err := a.applySettingsPatch(ctx, map[string]any{"main_chat_model": ""}); err != nil {
		t.Fatal(err)
	}
	if role(profiles.RolePrimary) != "" {
		t.Fatalf("Auto didn't clear the main model: %q", role(profiles.RolePrimary))
	}
}

// On Auto the main model answers everything: research, web look-ups and code
// too, unless Advanced set a model for that kind (#1490).
func TestMainModelAnswersEverything(t *testing.T) {
	a, _, _ := pictureApp(t, false)
	ctx := context.Background()
	p := profiles.Profile{Name: "General", Roles: []contracts.ModelRole{{Role: profiles.RolePrimary, ModelID: "text-model"}}}
	for _, msg := range []string{"hi there", "Compare three approaches to pricing a SaaS product and write a detailed plan", "What's the weather in Anchorage today?", "Fix this Go function that panics on nil"} {
		id, _, ok := a.profileRoleModel(ctx, "en", p, msg, false)
		if !ok || id != "text-model" {
			t.Errorf("%q: got %q, %v; want the main model", msg, id, ok)
		}
	}
	p.Roles = append(p.Roles, contracts.ModelRole{Role: profiles.RoleFast, ModelID: "see-model"})
	if id, _, _ := a.profileRoleModel(ctx, "en", p, "hi there", false); id != "see-model" {
		t.Errorf("a quick question went to %q, not the Advanced fast model", id)
	}
	if id, _, _ := a.profileRoleModel(ctx, "en", p, "Compare three approaches to pricing a SaaS product and write a detailed plan", false); id != "text-model" {
		t.Errorf("research went to %q, not the main model", id)
	}
}
