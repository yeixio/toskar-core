package profiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Manager handles profile CRUD in SQLite.
type Manager struct {
	db *sql.DB
}

func NewManager(db *sql.DB) *Manager {
	return &Manager{db: db}
}

// EnsurePresets seeds built-in presets if missing.
// Also soft-migrates Programming from prefer_local → automatic so paired
// computers work without manual role pins.
func (m *Manager) EnsurePresets(ctx context.Context) error {
	for _, p := range BuiltInPresets() {
		var exists int
		_ = m.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM profiles WHERE id = ?`, p.ID).Scan(&exists)
		if exists == 0 {
			if _, err := m.Create(ctx, p); err != nil {
				return err
			}
			continue
		}
		if p.ID == PresetProgramming {
			existing, err := m.Get(ctx, p.ID)
			if err != nil {
				return err
			}
			if shippedTeam(existing) {
				existing.Orchestration.Strategy = p.Orchestration.Strategy
				existing.Roles = p.Roles
				if err := m.Update(ctx, existing); err != nil {
					return err
				}
			}
			if existing.NodePolicy.Mode == "prefer_local" {
				existing.NodePolicy.Mode = "automatic"
				if err := m.Update(ctx, existing); err != nil {
					return err
				}
			}
			continue
		}
		if p.ID == PresetCustom {
			existing, err := m.Get(ctx, p.ID)
			if err != nil {
				return err
			}
			if len(existing.Roles) == 0 {
				existing.Roles = []contracts.ModelRole{{Role: "assistant", Required: false}}
				if err := m.Update(ctx, existing); err != nil {
					return err
				}
			}
		}
	}
	if err := m.migrateTeamProfiles(ctx); err != nil {
		return err
	}
	if err := m.renameDuplicates(ctx); err != nil {
		return err
	}
	return m.mergeBuiltinTools(ctx)
}

// nameFree refuses a name another profile has, ignoring case and spaces at
// the ends: two profiles called General Assistant left people unsure which
// one a chat used.
func (m *Manager) nameFree(ctx context.Context, name, id string) error {
	var other string
	err := m.db.QueryRowContext(ctx, `SELECT id FROM profiles WHERE lower(trim(name)) = lower(trim(?)) AND id != ? LIMIT 1`, name, id).Scan(&other)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return contracts.Errorf("PROFILE_NAME_TAKEN", map[string]any{"name": strings.TrimSpace(name)}, "a profile is already called %q; choose another name", strings.TrimSpace(name))
}

// renameDuplicates gives each profile that shares a name with another a name
// of its own, as "General Assistant (2)": setup used to copy the built-in
// profile under its name. Built-in profiles keep theirs, then the oldest
// does. Nothing is deleted, since chats belong to these profiles.
func (m *Manager) renameDuplicates(ctx context.Context) error {
	rows, err := m.db.QueryContext(ctx, `SELECT id, name FROM profiles ORDER BY created_at, rowid`)
	if err != nil {
		return err
	}
	type named struct{ id, name string }
	var all []named
	for rows.Next() {
		var n named
		if err := rows.Scan(&n.id, &n.name); err != nil {
			rows.Close()
			return err
		}
		all = append(all, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	key := func(name string) string { return strings.ToLower(strings.TrimSpace(name)) }
	taken := map[string]bool{}
	var later []named
	for _, n := range all {
		if IsPreset(n.id) {
			taken[key(n.name)] = true
		}
	}
	for _, n := range all {
		if IsPreset(n.id) {
			continue
		}
		if taken[key(n.name)] {
			later = append(later, n)
			continue
		}
		taken[key(n.name)] = true
	}
	for _, n := range later {
		base := strings.TrimSpace(n.name)
		name := base
		for i := 2; taken[key(name)]; i++ {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
		taken[key(name)] = true
		if _, err := m.db.ExecContext(ctx, `UPDATE profiles SET name = ?, updated_at = datetime('now') WHERE id = ?`, name, n.id); err != nil {
			return err
		}
	}
	return nil
}

// migrateTeamProfiles rewrites profiles saved for the old Team orchestrator,
// and roles with older names, onto the main pipeline (§37). Normalize does
// the mapping; this stores the result once.
func (m *Manager) migrateTeamProfiles(ctx context.Context) error {
	list, err := m.List(ctx)
	if err != nil {
		return err
	}
	for _, p := range list {
		if !needsNormalize(p) {
			continue
		}
		if err := m.Update(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// shippedTeam says Programming is still Team as it shipped before #1208:
// the planner, worker, and reviewer, none pinned to a model. It moves to
// one model once; a Team someone chose since, or pinned models, stay.
func shippedTeam(p Profile) bool {
	if p.Orchestration.Strategy != StrategyTeam || len(p.Roles) != 3 {
		return false
	}
	want := map[string]bool{RolePlanner: true, RoleWorker: true, RoleReviewer: true}
	for _, r := range p.Roles {
		if !want[r.Role] || r.ModelID != "" || r.NodeID != "" {
			return false
		}
		delete(want, r.Role)
	}
	return len(want) == 0
}

func needsNormalize(p Profile) bool {
	if p.OrchestratorID == legacyOrchestrator {
		return true
	}
	for _, r := range p.Roles {
		if _, ok := legacyRoles[r.Role]; ok {
			return true
		}
	}
	return false
}

// localContained are the policies for tools that stay on this computer and
// can't change anything outside Toskar's store: no web, browser, or
// connected service, and nothing that writes or runs.
func localContained(policies []contracts.ToolPolicy) []contracts.ToolPolicy {
	var out []contracts.ToolPolicy
	for _, p := range policies {
		def, ok := tools.Lookup(p.ToolID)
		if !ok || !tools.Contained(def.Risk) || def.Source != "builtin" || def.Capability == tools.CapInternet || def.Capability == tools.CapBrowser {
			continue
		}
		out = append(out, p)
	}
	return out
}

func usesBrowser(policies []contracts.ToolPolicy) bool {
	for _, p := range policies {
		if tools.Canonical(p.ToolID) == "browser.open" {
			return p.Policy != tools.PolicyDeny
		}
	}
	return false
}

// mergeBuiltinTools adds newly shipped tools without changing policies the user already saved.
func (m *Manager) mergeBuiltinTools(ctx context.Context) error {
	byID := map[string]Profile{}
	for _, preset := range BuiltInPresets() {
		byID[preset.ID] = preset
	}
	list, err := m.List(ctx)
	if err != nil {
		return err
	}
	for _, existing := range list {
		preset, ok := byID[existing.ID]
		if !ok {
			// A profile with no tools at all is one with none; it stays so.
			if len(existing.Tools) == 0 {
				continue
			}
			// A profile someone made doesn't list tools shipped since. Those
			// that stay on this computer and only read or make files in
			// Toskar's store, such as making pictures, are added at their
			// default; one turned off is saved as deny and stays off.
			merged := tools.MergeMissingTools(existing.Tools, localContained(generalToolPolicies()))
			// Asking for someone to take over goes with opening pages (#1370).
			if usesBrowser(existing.Tools) {
				merged = tools.MergeMissingTools(merged, []contracts.ToolPolicy{{ToolID: "browser.handover", Policy: tools.PolicyAllow}})
			}
			if samePolicies(merged, existing.Tools) {
				continue
			}
			existing.Tools = merged
			if err := m.Update(ctx, existing); err != nil {
				return err
			}
			continue
		}
		merged := tools.MergeMissingTools(existing.Tools, preset.Tools)
		switch existing.ID {
		case PresetGeneral:
			merged = UpgradeGeneralTools(existing.Tools)
		case PresetProgramming:
			merged = upgradeIfUntouched(existing.Tools, preset.Tools, programmingStockSnapshots()...)
		case PresetResearch:
			merged = upgradeIfUntouched(existing.Tools, preset.Tools, researchStockSnapshots()...)
		}
		if samePolicies(merged, existing.Tools) {
			continue
		}
		existing.Tools = merged
		if err := m.Update(ctx, existing); err != nil {
			return err
		}
	}
	return nil
}

// List returns all profiles.
// Roles are loaded after the profiles cursor is closed so we never nest queries
// on the shared SQLite pool (MaxOpenConns=1), which would deadlock.
func (m *Manager) List(ctx context.Context) ([]Profile, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT id, name, purpose, orchestrator_id, node_policy_json, tools_json, COALESCE(knowledge_json, ''), COALESCE(orchestration_json, ''), COALESCE(topics_json, ''), COALESCE(audience, ''), COALESCE(practice, '')
		FROM profiles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	for i := range out {
		roles, err := m.loadRoles(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Roles = roles
	}
	if out == nil {
		out = []Profile{}
	}
	return out, nil
}

// Get returns a profile by ID.
func (m *Manager) Get(ctx context.Context, id string) (Profile, error) {
	row := m.db.QueryRowContext(ctx, `
		SELECT id, name, purpose, orchestrator_id, node_policy_json, tools_json, COALESCE(knowledge_json, ''), COALESCE(orchestration_json, ''), COALESCE(topics_json, ''), COALESCE(audience, ''), COALESCE(practice, '')
		FROM profiles WHERE id = ?`, id)
	p, err := scanProfile(row)
	if err == sql.ErrNoRows {
		return Profile{}, fmt.Errorf("profile %q not found", id)
	}
	if err != nil {
		return Profile{}, err
	}
	p.Roles, err = m.loadRoles(ctx, id)
	return p, err
}

// Create inserts a new profile and returns it with a generated ID when needed.
func (m *Manager) Create(ctx context.Context, p Profile) (Profile, error) {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	p = Normalize(p)
	if err := Validate(p); err != nil {
		return Profile{}, err
	}
	if !IsPreset(p.ID) {
		if err := m.nameFree(ctx, p.Name, p.ID); err != nil {
			return Profile{}, err
		}
	}
	nodePolicy, _ := json.Marshal(p.NodePolicy)
	tools, _ := json.Marshal(p.Tools)
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO profiles (id, name, purpose, orchestrator_id, node_policy_json, tools_json, knowledge_json, orchestration_json, topics_json, audience, practice)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Purpose, p.OrchestratorID, string(nodePolicy), string(tools), knowledgeJSON(p.KnowledgeSources), orchestrationJSON(p.Orchestration), topicsJSON(p.Topics), p.Audience, p.Practice); err != nil {
		return Profile{}, err
	}
	if err := m.saveRolesTx(ctx, tx, p.ID, p.Roles); err != nil {
		return Profile{}, err
	}
	if err := tx.Commit(); err != nil {
		return Profile{}, err
	}
	return m.Get(ctx, p.ID)
}

// Update replaces an existing profile.
func (m *Manager) Update(ctx context.Context, p Profile) error {
	p = Normalize(p)
	if err := Validate(p); err != nil {
		return err
	}
	if err := m.nameFree(ctx, p.Name, p.ID); err != nil {
		return err
	}
	nodePolicy, _ := json.Marshal(p.NodePolicy)
	tools, _ := json.Marshal(p.Tools)
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE profiles SET name=?, purpose=?, orchestrator_id=?, node_policy_json=?, tools_json=?, knowledge_json=?, orchestration_json=?, topics_json=?, audience=?, practice=?, updated_at=datetime('now')
		WHERE id=?`,
		p.Name, p.Purpose, p.OrchestratorID, string(nodePolicy), string(tools), knowledgeJSON(p.KnowledgeSources), orchestrationJSON(p.Orchestration), topicsJSON(p.Topics), p.Audience, p.Practice, p.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("profile %q not found", p.ID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_roles WHERE profile_id = ?`, p.ID); err != nil {
		return err
	}
	if err := m.saveRolesTx(ctx, tx, p.ID, p.Roles); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes a profile. Built-in presets cannot be deleted (duplicate instead).
func (m *Manager) Delete(ctx context.Context, id string) error {
	if IsPreset(id) {
		return fmt.Errorf("built-in profile %q cannot be deleted; duplicate it to customize", id)
	}
	res, err := m.db.ExecContext(ctx, `DELETE FROM profiles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("profile %q not found", id)
	}
	return nil
}

// ResetPreset puts one built-in profile back to how Yggdrasil ships it
// (spec §24). Other profiles cannot be reset; duplicate a built-in instead.
func (m *Manager) ResetPreset(ctx context.Context, id string) (Profile, error) {
	for _, preset := range BuiltInPresets() {
		if preset.ID != id {
			continue
		}
		if _, err := m.Get(ctx, id); err != nil {
			return m.Create(ctx, preset)
		}
		if err := m.Update(ctx, preset); err != nil {
			return Profile{}, err
		}
		return m.Get(ctx, id)
	}
	return Profile{}, fmt.Errorf("only built-in profiles can be reset to defaults")
}

// ResetToDefaults removes user-created profiles and restores built-in presets.
func (m *Manager) ResetToDefaults(ctx context.Context) error {
	items, err := m.List(ctx)
	if err != nil {
		return err
	}
	for _, p := range items {
		if IsPreset(p.ID) {
			continue
		}
		if err := m.Delete(ctx, p.ID); err != nil {
			return err
		}
	}
	for _, preset := range BuiltInPresets() {
		if _, err := m.Get(ctx, preset.ID); err != nil {
			if _, err := m.Create(ctx, preset); err != nil {
				return err
			}
			continue
		}
		if err := m.Update(ctx, preset); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) loadRoles(ctx context.Context, profileID string) ([]contracts.ModelRole, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT role, COALESCE(model_id,''), COALESCE(node_id,''), required
		FROM profile_roles WHERE profile_id = ?`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []contracts.ModelRole{}
	for rows.Next() {
		var r contracts.ModelRole
		var req int
		if err := rows.Scan(&r.Role, &r.ModelID, &r.NodeID, &req); err != nil {
			return nil, err
		}
		r.Required = req != 0
		roles = append(roles, r)
	}
	return roles, rows.Err()
}

func (m *Manager) saveRolesTx(ctx context.Context, tx *sql.Tx, profileID string, roles []contracts.ModelRole) error {
	for _, r := range roles {
		req := 0
		if r.Required {
			req = 1
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO profile_roles (id, profile_id, role, model_id, node_id, required)
			VALUES (?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), profileID, r.Role, nullStr(r.ModelID), nullStr(r.NodeID), req)
		if err != nil {
			return err
		}
	}
	return nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanProfile(row scannable) (Profile, error) {
	var p Profile
	var nodePolicyJSON, toolsJSON, knowledge, orchestration, topics string
	if err := row.Scan(&p.ID, &p.Name, &p.Purpose, &p.OrchestratorID, &nodePolicyJSON, &toolsJSON, &knowledge, &orchestration, &topics, &p.Audience, &p.Practice); err != nil {
		return Profile{}, err
	}
	decodeProfileMeta(&p, nodePolicyJSON, toolsJSON)
	if knowledge != "" {
		_ = json.Unmarshal([]byte(knowledge), &p.KnowledgeSources)
	}
	if orchestration != "" {
		_ = json.Unmarshal([]byte(orchestration), &p.Orchestration)
	}
	if topics != "" {
		var t contracts.TopicPolicy
		if json.Unmarshal([]byte(topics), &t) == nil && t.StaysOn != "" {
			p.Topics = &t
		}
	}
	return p, nil
}

// topicsJSON stores a profile's topic controls, or NULL when it has none.
func topicsJSON(t *contracts.TopicPolicy) any {
	if t == nil || t.StaysOn == "" {
		return nil
	}
	b, _ := json.Marshal(t)
	return string(b)
}

// orchestrationJSON stores a profile's advanced controls, or NULL when it
// keeps every default.
func orchestrationJSON(o contracts.OrchestrationPolicy) any {
	b, _ := json.Marshal(o)
	if string(b) == "{}" {
		return nil
	}
	return string(b)
}

// knowledgeJSON stores connected knowledge source ids, or NULL when there are none.
func knowledgeJSON(ids []string) any {
	if len(ids) == 0 {
		return nil
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func decodeProfileMeta(p *Profile, nodePolicyJSON, toolsJSON string) {
	_ = json.Unmarshal([]byte(nodePolicyJSON), &p.NodePolicy)
	_ = json.Unmarshal([]byte(toolsJSON), &p.Tools)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
