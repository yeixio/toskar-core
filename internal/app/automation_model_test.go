package app

import (
	"context"
	"testing"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// An automation on Auto runs with the model a chat on Auto uses: its
// profile's main model, or else the one chats use. The cameras answered with
// a second, slower model that had to load while a visitor waited.
func TestAutomationOnAutoUsesTheMainModel(t *testing.T) {
	a, _, _ := pictureApp(t, true)
	ctx := context.Background()
	usual, err := a.Profiles.Get(ctx, a.defaultProfileID(ctx))
	if err != nil {
		t.Fatal(err)
	}
	with := func(role, id string) profiles.Profile {
		return profiles.Profile{Name: "Front door", Roles: []contracts.ModelRole{{Role: role, ModelID: id}}}
	}
	fact := automations.Automation{Prompt: "Tell me a fun fact about otters"}
	door := automations.Automation{Prompt: "Fix the code that greets visitors and research who they are", Say: &automations.Say{Listen: true}}

	for _, main := range []string{"see-model", "text-model"} {
		usual.Roles = with(profiles.RolePrimary, main).Roles
		if err := a.Profiles.Update(ctx, usual); err != nil {
			t.Fatal(err)
		}
		for name, automation := range map[string]automations.Automation{"task": fact, "door": door} {
			id, err := a.automationAutoModel(ctx, automation, profiles.Profile{Name: "Front door"})
			if err != nil || id != main {
				t.Errorf("%s on a profile without a model: got %q, %v; want the main model %q", name, id, err, main)
			}
			own := "text-model"
			if main == own {
				own = "see-model"
			}
			if id, err := a.automationAutoModel(ctx, automation, with(profiles.RolePrimary, own)); err != nil || id != own {
				t.Errorf("%s on a profile with its own model: got %q, %v; want %q", name, id, err, own)
			}
		}
	}

	// A door is a quick conversation, whatever its task mentions.
	coding := with(profiles.RolePrimary, "text-model")
	coding.Roles = append(coding.Roles, contracts.ModelRole{Role: profiles.RoleCoding, ModelID: "see-model"})
	if id, err := a.automationAutoModel(ctx, door, coding); err != nil || id != "text-model" {
		t.Errorf("door: got %q, %v; want the main model", id, err)
	}

	usual.Roles = nil
	if err := a.Profiles.Update(ctx, usual); err != nil {
		t.Fatal(err)
	}
	if id, err := a.automationAutoModel(ctx, fact, profiles.Profile{}); err != nil || id == "" {
		t.Errorf("no main model: got %q, %v; want Auto's choice", id, err)
	}
}
