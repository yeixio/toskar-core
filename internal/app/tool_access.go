package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// settingToolAccess is who gets each connected source's tools (#1593): an
// MCP server's or a web API's, by tool source; and who may use a knowledge
// source (#1364), by knowledge:<id>.
const settingToolAccess = "tool_access"

// sourceKnowledgePrefix names a knowledge source among the access rules.
const sourceKnowledgePrefix = "knowledge:"

// Who may use a source's tools.
const (
	accessEveryone = "everyone"
	accessAdmins   = "admins"
	// accessChosen is Admins and the people and profiles chosen.
	accessChosen = "chosen"
)

func (a *App) toolAccessRules(ctx context.Context) map[string]api.ToolAccess {
	raw, _ := a.Settings.GetString(ctx, settingToolAccess, "")
	out := map[string]api.ToolAccess{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// ToolAccess is who gets each connected source's tools; a source not
// listed is everyone's.
func (a *App) ToolAccess(ctx context.Context) (api.ToolAccessList, error) {
	return api.ToolAccessList{Sources: a.toolAccessRules(ctx)}, nil
}

// SetToolAccess sets who gets one source's tools.
func (a *App) SetToolAccess(ctx context.Context, source string, in api.ToolAccess) (api.ToolAccessList, error) {
	source = strings.TrimSpace(source)
	if !strings.Contains(source, ":") || strings.HasPrefix(source, tools.SourceClientPrefix) {
		return api.ToolAccessList{}, fmt.Errorf("%q isn't a connected tool source, such as webapi:<id>, mcp:<id> or knowledge:<id>", source)
	}
	switch in.Who {
	case "", accessEveryone, accessAdmins, accessChosen:
	default:
		return api.ToolAccessList{}, fmt.Errorf("who is everyone, admins or chosen, not %q", in.Who)
	}
	rules := a.toolAccessRules(ctx)
	if in.Who == "" || in.Who == accessEveryone {
		delete(rules, source)
	} else {
		in.People, in.Profiles = compactIDs(in.People), compactIDs(in.Profiles)
		in.ChangedBy, in.ChangedAt = auth.PersonID(ctx), time.Now().UTC()
		rules[source] = in
	}
	raw, err := json.Marshal(rules)
	if err != nil {
		return api.ToolAccessList{}, err
	}
	if err := a.Settings.Set(ctx, settingToolAccess, string(raw)); err != nil {
		return api.ToolAccessList{}, err
	}
	return api.ToolAccessList{Sources: rules}, nil
}

func compactIDs(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// mayUseSource reports whether the person asking, in this profile, gets a
// source's tools.
func mayUseSource(rule api.ToolAccess, p auth.Principal, profileID string) bool {
	if rule.Who == "" || rule.Who == accessEveryone {
		return true
	}
	if p.Person.Role.AtLeast(auth.RoleAdmin) {
		return true
	}
	if rule.Who != accessChosen {
		return false
	}
	return (p.Person.ID != "" && slices.Contains(rule.People, p.Person.ID)) || slices.Contains(rule.Profiles, profileID)
}

// mayUseKnowledge is which knowledge sources whoever asks may use (#1364), in
// the profile they chat with. Work of Toskar's own, such as indexing, has no
// one asking and is the Owner's.
func (a *App) mayUseKnowledge(ctx context.Context) func(string) bool {
	p := auth.PrincipalFrom(ctx)
	if a.Settings == nil || p.Person.Role.AtLeast(auth.RoleAdmin) {
		return nil
	}
	raw, err := a.Settings.GetString(ctx, settingToolAccess, "")
	rules := map[string]api.ToolAccess{}
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &rules)
	}
	if err != nil {
		// Which sources are limited isn't known, so none are used.
		return func(string) bool { return false }
	}
	profileID := chatProfileFrom(ctx)
	return func(id string) bool { return mayUseSource(rules[sourceKnowledgePrefix+id], p, profileID) }
}

// withToolAccess leaves out the connected tools the person asking doesn't
// get (#1593). It only removes tools.
func (a *App) withToolAccess(ctx context.Context, profile profiles.Profile) profiles.Profile {
	if a.Settings == nil {
		return profile
	}
	rules := a.toolAccessRules(ctx)
	if len(rules) == 0 {
		return profile
	}
	p := auth.PrincipalFrom(ctx)
	out := profile
	out.Tools = make([]contracts.ToolPolicy, 0, len(profile.Tools))
	for _, t := range profile.Tools {
		if def, ok := tools.Lookup(tools.Canonical(t.ToolID)); ok {
			if rule, limited := rules[def.Source]; limited && !mayUseSource(rule, p, profile.ID) {
				continue
			}
		}
		out.Tools = append(out.Tools, t)
	}
	return out
}
