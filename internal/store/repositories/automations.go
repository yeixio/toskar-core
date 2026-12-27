package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/yeixio/toskar-core/internal/locale"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// AutomationRepo persists scheduled prompts.
type AutomationRepo struct {
	db *sql.DB
}

func NewAutomationRepo(db *sql.DB) *AutomationRepo {
	return &AutomationRepo{db: db}
}

const automationSelect = `
	SELECT id, name, enabled, schedule_json, time_zone, prompt,
		COALESCE(profile_id, ''), COALESCE(model_id, ''), tools_json, notification_json,
		created_at, updated_at, next_run_at, last_run_at,
		consecutive_failures, COALESCE(last_error, ''), COALESCE(last_error_code, ''), COALESCE(last_error_details, ''), COALESCE(response_language, ''),
		COALESCE(conversation_id, ''), COALESCE(draft_id, ''), COALESCE(save_folder, ''),
		COALESCE(trigger_json, ''), COALESCE(watch_state, ''), last_checked_at, COALESCE(hook_hash, ''), person_id,
		COALESCE(camera_json, ''), COALESCE(action_json, ''), COALESCE(say_json, ''), COALESCE(alert_json, '')
	FROM automations`

// mine narrows a query to the request's person's automations (#206); the
// scheduler, working for everyone, sees all. where is the clause's
// keyword: "WHERE" or "AND".
func mine(ctx context.Context, where string) (string, []any) {
	person, everyone := auth.Scope(ctx)
	if everyone {
		return "", nil
	}
	return " " + where + " person_id = ?", []any{person}
}

// Create stores an automation and computes its first next run.
// now is the creation time, so tests can pin the clock.
func (r *AutomationRepo) Create(ctx context.Context, in automations.CreateInput, now time.Time) (automations.Automation, error) {
	now = clock(now)
	if in.DraftID != "" {
		if existing, err := r.byDraft(ctx, in.DraftID); err == nil {
			return existing, nil
		}
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	a := automations.Automation{
		ID:       uuid.NewString(),
		Name:     in.Name,
		Enabled:  enabled,
		Schedule: in.Schedule,
		// Only the task: the server adds a condition's instruction at run
		// time, and drops one an older client wrote into the prompt (#204).
		Prompt:           automations.TaskPrompt(in.Prompt),
		ProfileID:        in.ProfileID,
		ModelID:          in.ModelID,
		Tools:            in.Tools,
		Notification:     in.Notification,
		ResponseLanguage: in.ResponseLanguage,
		ConversationID:   in.ConversationID,
		DraftID:          in.DraftID,
		SaveFolder:       in.SaveFolder,
		Trigger:          in.Trigger,
		Cameras:          in.Cameras,
		Actions:          in.Actions,
		Say:              in.Say,
		Alert:            in.Alert,
		CreatedAt:        now,
		UpdatedAt:        now,
		PersonID:         auth.PersonID(ctx),
	}
	if err := prepareAutomation(&a); err != nil {
		return automations.Automation{}, err
	}
	if err := r.checkChain(ctx, a); err != nil {
		return automations.Automation{}, err
	}
	if err := a.SetNextRun(now); err != nil {
		return automations.Automation{}, err
	}
	if err := r.insert(ctx, a); err != nil {
		return automations.Automation{}, err
	}
	return a, nil
}

// byDraft is the automation a chat's draft made.
func (r *AutomationRepo) byDraft(ctx context.Context, draftID string) (automations.Automation, error) {
	clause, args := mine(ctx, "AND")
	return scanAutomation(r.db.QueryRowContext(ctx, automationSelect+` WHERE draft_id = ?`+clause, append([]any{draftID}, args...)...))
}

// Get loads one automation by id.
func (r *AutomationRepo) Get(ctx context.Context, id string) (automations.Automation, error) {
	clause, args := mine(ctx, "AND")
	row := r.db.QueryRowContext(ctx, automationSelect+` WHERE id = ?`+clause, append([]any{id}, args...)...)
	a, err := scanAutomation(row)
	if err == sql.ErrNoRows {
		return automations.Automation{}, fmt.Errorf("automation %q not found", id)
	}
	return a, err
}

// List returns every automation, soonest next run first.
func (r *AutomationRepo) List(ctx context.Context) ([]automations.Automation, error) {
	clause, args := mine(ctx, "WHERE")
	rows, err := r.db.QueryContext(ctx, automationSelect+clause+`
		ORDER BY (next_run_at IS NULL), next_run_at, name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanAutomations(rows)
	if err != nil {
		return nil, err
	}
	if err := r.attachLatest(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

// Due returns enabled automations whose next run is at or before now.
func (r *AutomationRepo) Due(ctx context.Context, now time.Time) ([]automations.Automation, error) {
	rows, err := r.db.QueryContext(ctx, automationSelect+`
		WHERE enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
		ORDER BY next_run_at, name`, formatTime(clock(now)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAutomations(rows)
}

// Update applies a partial change and recomputes the next run.
func (r *AutomationRepo) Update(ctx context.Context, id string, patch automations.Patch, now time.Time) (automations.Automation, error) {
	existing, err := r.Get(ctx, id)
	if err != nil {
		return automations.Automation{}, err
	}
	if patch.Name != nil {
		existing.Name = *patch.Name
	}
	if patch.Enabled != nil {
		existing.Enabled = *patch.Enabled
	}
	if patch.Schedule != nil {
		existing.Schedule = *patch.Schedule
	}
	if patch.Prompt != nil {
		existing.Prompt = automations.TaskPrompt(*patch.Prompt)
	}
	if patch.ProfileID != nil {
		existing.ProfileID = *patch.ProfileID
	}
	if patch.ModelID != nil {
		existing.ModelID = *patch.ModelID
	}
	if patch.Tools != nil {
		existing.Tools = *patch.Tools
	}
	if patch.SaveFolder != nil {
		existing.SaveFolder = *patch.SaveFolder
	}
	if patch.Trigger != nil {
		next := patch.Trigger
		if next.Kind == "" {
			next = nil
		}
		// Watching something else starts from a fresh look at it.
		if !sameTrigger(existing.Trigger, next) {
			existing.WatchState, existing.LastCheckedAt = nil, nil
		}
		existing.Trigger = next
		// A link only works while the automation has a webhook trigger.
		if next == nil || next.Kind != automations.TriggerWebhook {
			existing.HookHash = ""
		}
	}
	if patch.Cameras != nil {
		existing.Cameras = *patch.Cameras
	}
	if patch.Actions != nil {
		existing.Actions = *patch.Actions
	}
	if patch.Say != nil {
		existing.Say = patch.Say
		if strings.TrimSpace(patch.Say.Connector) == "" {
			existing.Say = nil
		}
	}
	if patch.Alert != nil {
		existing.Alert = patch.Alert
	}
	if patch.ResponseLanguage != nil {
		existing.ResponseLanguage = *patch.ResponseLanguage
	}
	if patch.Notification != nil {
		existing.Notification = *patch.Notification
	}
	existing.UpdatedAt = clock(now)
	if err := prepareAutomation(&existing); err != nil {
		return automations.Automation{}, err
	}
	if err := r.checkChain(ctx, existing); err != nil {
		return automations.Automation{}, err
	}
	if err := existing.SetNextRun(existing.UpdatedAt); err != nil {
		return automations.Automation{}, err
	}
	if err := r.updateRow(ctx, existing); err != nil {
		return automations.Automation{}, err
	}
	return existing, nil
}

// SetLastRun records when an occurrence finished and advances the next run.
func (r *AutomationRepo) SetLastRun(ctx context.Context, id string, finishedAt, now time.Time) (automations.Automation, error) {
	if finishedAt.IsZero() {
		return automations.Automation{}, fmt.Errorf("finished time is required")
	}
	existing, err := r.Get(ctx, id)
	if err != nil {
		return automations.Automation{}, err
	}
	finished := clock(finishedAt)
	existing.LastRunAt = &finished
	existing.UpdatedAt = clock(now)
	if err := existing.SetNextRun(existing.UpdatedAt); err != nil {
		return automations.Automation{}, err
	}
	if err := r.updateRow(ctx, existing); err != nil {
		return automations.Automation{}, err
	}
	return existing, nil
}

// RefreshNextRuns recomputes every next run from the missed-occurrence rule.
// Call this when the daemon starts, before reading Due.
func (r *AutomationRepo) RefreshNextRuns(ctx context.Context, now time.Time) error {
	all, err := r.List(ctx)
	if err != nil {
		return err
	}
	now = clock(now)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, a := range all {
		previous := formatTimePtr(a.NextRunAt)
		if err := a.SetNextRun(now); err != nil {
			return err
		}
		if previous == formatTimePtr(a.NextRunAt) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE automations SET next_run_at = ? WHERE id = ?`, formatTimePtr(a.NextRunAt), a.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Delete removes an automation and its run rows.
func (r *AutomationRepo) Delete(ctx context.Context, id string) error {
	clause, args := mine(ctx, "AND")
	res, err := r.db.ExecContext(ctx, `DELETE FROM automations WHERE id = ?`+clause, append([]any{id}, args...)...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("automation %q not found", id)
	}
	return nil
}

func (r *AutomationRepo) insert(ctx context.Context, a automations.Automation) error {
	sched, tools, note, err := marshalAutomation(a)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO automations (
			id, name, enabled, schedule_json, time_zone, prompt, profile_id, model_id,
			tools_json, notification_json, created_at, updated_at, next_run_at, last_run_at,
			consecutive_failures, last_error, last_error_code, last_error_details, response_language, conversation_id, draft_id, save_folder,
			trigger_json, watch_state, last_checked_at, person_id, camera_json, action_json, say_json, alert_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Name, boolInt(a.Enabled), sched, a.Schedule.TimeZone, a.Prompt, nullIfEmpty(a.ProfileID), nullIfEmpty(a.ModelID),
		tools, note, formatTime(a.CreatedAt), formatTime(a.UpdatedAt), formatTimePtr(a.NextRunAt), formatTimePtr(a.LastRunAt),
		a.ConsecutiveFailures, nullIfEmpty(a.LastError), lastFailure(a).CodeColumn(), lastFailure(a).DetailsColumn(), nullIfEmpty(a.ResponseLanguage),
		nullIfEmpty(a.ConversationID), nullIfEmpty(a.DraftID), nullIfEmpty(a.SaveFolder),
		triggerJSON(a.Trigger), nullIfEmpty(string(a.WatchState)), formatTimePtr(a.LastCheckedAt), a.PersonID, cameraJSON(a.Cameras), actionJSON(a.Actions), sayJSON(a.Say), alertJSON(a.Alert))
	return err
}

func (r *AutomationRepo) updateRow(ctx context.Context, a automations.Automation) error {
	return updateAutomation(ctx, r.db, a)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func updateAutomation(ctx context.Context, db execer, a automations.Automation) error {
	sched, tools, note, err := marshalAutomation(a)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `
		UPDATE automations SET
			name = ?, enabled = ?, schedule_json = ?, time_zone = ?, prompt = ?, profile_id = ?, model_id = ?,
			tools_json = ?, notification_json = ?, updated_at = ?, next_run_at = ?, last_run_at = ?,
			consecutive_failures = ?, last_error = ?, last_error_code = ?, last_error_details = ?, response_language = ?, save_folder = ?,
			trigger_json = ?, watch_state = ?, last_checked_at = ?, hook_hash = ?, camera_json = ?, action_json = ?, say_json = ?, alert_json = ?
		WHERE id = ?`,
		a.Name, boolInt(a.Enabled), sched, a.Schedule.TimeZone, a.Prompt, nullIfEmpty(a.ProfileID), nullIfEmpty(a.ModelID),
		tools, note, formatTime(a.UpdatedAt), formatTimePtr(a.NextRunAt), formatTimePtr(a.LastRunAt),
		a.ConsecutiveFailures, nullIfEmpty(a.LastError), lastFailure(a).CodeColumn(), lastFailure(a).DetailsColumn(), nullIfEmpty(a.ResponseLanguage), nullIfEmpty(a.SaveFolder),
		triggerJSON(a.Trigger), nullIfEmpty(string(a.WatchState)), formatTimePtr(a.LastCheckedAt), nullIfEmpty(a.HookHash), cameraJSON(a.Cameras), actionJSON(a.Actions), sayJSON(a.Say), alertJSON(a.Alert), a.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("automation %q not found", a.ID)
	}
	return nil
}

func prepareAutomation(a *automations.Automation) error {
	a.Name = strings.TrimSpace(a.Name)
	a.Prompt = strings.TrimSpace(a.Prompt)
	a.ProfileID = strings.TrimSpace(a.ProfileID)
	a.ModelID = strings.TrimSpace(a.ModelID)
	a.ResponseLanguage = strings.TrimSpace(a.ResponseLanguage)
	if a.ResponseLanguage == automations.ResponseAccount {
		a.ResponseLanguage = ""
	}
	if !automations.ValidResponseLanguage(a.ResponseLanguage) {
		return fmt.Errorf("response_language must be account, app, auto, or a language tag such as de")
	}
	if a.Tools == nil {
		a.Tools = []string{}
	}
	cleaned := make([]string, len(a.Tools))
	for i, id := range a.Tools {
		cleaned[i] = strings.TrimSpace(id)
	}
	a.Tools = cleaned
	if a.Trigger != nil {
		a.Trigger.URL = strings.TrimSpace(a.Trigger.URL)
		a.Trigger.Path = strings.TrimSpace(a.Trigger.Path)
	}
	if err := a.Trigger.Validate(); err != nil {
		return err
	}
	for i := range a.Cameras {
		a.Cameras[i].Connector = strings.TrimSpace(a.Cameras[i].Connector)
		a.Cameras[i].Device = strings.TrimSpace(a.Cameras[i].Device)
	}
	if err := automations.ValidateCameras(a.Cameras); err != nil {
		return err
	}
	for i := range a.Actions {
		a.Actions[i] = a.Actions[i].Clean()
	}
	if err := automations.ValidateActions(a.Actions); err != nil {
		return err
	}
	a.Say.Clean()
	if err := a.Say.Validate(); err != nil {
		return err
	}
	a.Alert.Clean()
	if err := a.Alert.Validate(a.Cameras, a.Trigger); err != nil {
		return err
	}
	a.SaveFolder = strings.TrimSpace(a.SaveFolder)
	if _, err := automations.SaveFolderPath(a.SaveFolder); err != nil {
		return err
	}
	// Both the lists and the single values older clients read (#204).
	a.Schedule.Cron = strings.TrimSpace(a.Schedule.Cron)
	a.Schedule = a.Schedule.Normalized()
	a.Notification.Normalize()
	return automations.ValidateDraft(a.Name, a.Prompt, a.ModelID, a.Tools, a.Notification, a.Schedule)
}

func marshalAutomation(a automations.Automation) (schedule, tools, notification string, err error) {
	sb, err := json.Marshal(a.Schedule)
	if err != nil {
		return "", "", "", err
	}
	if a.Tools == nil {
		a.Tools = []string{}
	}
	tb, err := json.Marshal(a.Tools)
	if err != nil {
		return "", "", "", err
	}
	nb, err := json.Marshal(a.Notification)
	if err != nil {
		return "", "", "", err
	}
	return string(sb), string(tb), string(nb), nil
}

type automationScanner interface {
	Scan(dest ...any) error
}

func scanAutomation(s automationScanner) (automations.Automation, error) {
	var a automations.Automation
	var enabled int
	var sched, zone, tools, note, created, updated string
	var next, last, checked sql.NullString
	var trigger, watchState, lastErrorDetails, camera, action, say, alert string
	if err := s.Scan(
		&a.ID, &a.Name, &enabled, &sched, &zone, &a.Prompt, &a.ProfileID, &a.ModelID, &tools, &note,
		&created, &updated, &next, &last, &a.ConsecutiveFailures, &a.LastError, &a.LastErrorCode, &lastErrorDetails, &a.ResponseLanguage,
		&a.ConversationID, &a.DraftID, &a.SaveFolder, &trigger, &watchState, &checked, &a.HookHash, &a.PersonID,
		&camera, &action, &say, &alert,
	); err != nil {
		return automations.Automation{}, err
	}
	a.LastErrorDetails = contracts.ParseErrorDetails(lastErrorDetails)
	if err := json.Unmarshal([]byte(sched), &a.Schedule); err != nil {
		return automations.Automation{}, fmt.Errorf("schedule: %w", err)
	}
	if a.Schedule.TimeZone == "" {
		a.Schedule.TimeZone = zone
	}
	// Saved before SystemZone, as Go's "Local", which clients can't read.
	if a.Schedule.TimeZone == "Local" {
		a.Schedule.TimeZone = locale.SystemZone()
	}
	if err := json.Unmarshal([]byte(tools), &a.Tools); err != nil {
		return automations.Automation{}, fmt.Errorf("tools: %w", err)
	}
	if a.Tools == nil {
		a.Tools = []string{}
	}
	if err := json.Unmarshal([]byte(note), &a.Notification); err != nil {
		return automations.Automation{}, fmt.Errorf("notification: %w", err)
	}
	a.Enabled = enabled != 0
	a.CreatedAt = parseTime(created)
	a.UpdatedAt = parseTime(updated)
	a.NextRunAt = parseTimePtr(next)
	a.LastRunAt = parseTimePtr(last)
	a.LastCheckedAt = parseTimePtr(checked)
	a.HookSet = a.HookHash != ""
	if trigger != "" {
		var t automations.Trigger
		if err := json.Unmarshal([]byte(trigger), &t); err != nil {
			return automations.Automation{}, fmt.Errorf("trigger: %w", err)
		}
		a.Trigger = &t
	}
	if camera != "" {
		if err := json.Unmarshal([]byte(camera), &a.Cameras); err != nil {
			return automations.Automation{}, fmt.Errorf("cameras: %w", err)
		}
	}
	if action != "" {
		if err := json.Unmarshal([]byte(action), &a.Actions); err != nil {
			return automations.Automation{}, fmt.Errorf("actions: %w", err)
		}
	}
	if say != "" {
		var v automations.Say
		if err := json.Unmarshal([]byte(say), &v); err != nil {
			return automations.Automation{}, fmt.Errorf("say: %w", err)
		}
		a.Say = &v
	}
	if alert != "" {
		var v automations.Alert
		if err := json.Unmarshal([]byte(alert), &v); err != nil {
			return automations.Automation{}, fmt.Errorf("alert: %w", err)
		}
		a.Alert = &v
	}
	if watchState != "" {
		a.WatchState = []byte(watchState)
	}
	return a, nil
}

func triggerJSON(t *automations.Trigger) any {
	if t == nil || t.Kind == "" {
		return nil
	}
	b, _ := json.Marshal(t)
	return string(b)
}

func actionJSON(list []automations.Action) any {
	if len(list) == 0 {
		return nil
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func sayJSON(s *automations.Say) any {
	if s == nil {
		return nil
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func alertJSON(v *automations.Alert) any {
	if v == nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func cameraJSON(cams []automations.Camera) any {
	if len(cams) == 0 {
		return nil
	}
	b, _ := json.Marshal(cams)
	return string(b)
}

func sameTrigger(a, b *automations.Trigger) bool {
	if a == nil || b == nil {
		return a == b
	}
	return reflect.DeepEqual(*a, *b)
}

// Checked records a trigger's check that found nothing new, which counts
// as the occurrence: its state, when it was, and the next check (#204).
func (r *AutomationRepo) Checked(ctx context.Context, id string, state []byte, checkedAt, now time.Time) error {
	a, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	checkedAt = clock(checkedAt)
	a.WatchState, a.LastCheckedAt = state, &checkedAt
	if err := a.SetNextRun(clock(now)); err != nil {
		return err
	}
	return r.updateRow(ctx, a)
}

// Followers are the automations with an after trigger on id (#204).
func (r *AutomationRepo) Followers(ctx context.Context, id string) ([]automations.Automation, error) {
	clause, args := mine(ctx, "AND")
	rows, err := r.db.QueryContext(ctx, automationSelect+` WHERE trigger_json IS NOT NULL`+clause+` ORDER BY name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all, err := scanAutomations(rows)
	if err != nil {
		return nil, err
	}
	var out []automations.Automation
	for _, a := range all {
		if a.Trigger != nil && a.Trigger.Kind == automations.TriggerAfter && a.Trigger.AutomationID == id {
			out = append(out, a)
		}
	}
	return out, nil
}

// DeviceTriggered are the enabled automations a device change runs (#586).
func (r *AutomationRepo) DeviceTriggered(ctx context.Context) ([]automations.Automation, error) {
	clause, args := mine(ctx, "AND")
	rows, err := r.db.QueryContext(ctx, automationSelect+` WHERE trigger_json IS NOT NULL AND enabled = 1`+clause+` ORDER BY name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all, err := scanAutomations(rows)
	if err != nil {
		return nil, err
	}
	var out []automations.Automation
	for _, a := range all {
		if a.Trigger != nil && a.Trigger.Kind == automations.TriggerDevice {
			out = append(out, a)
		}
	}
	return out, nil
}

// checkChain refuses an after trigger on an automation that doesn't exist,
// or one that would come back around to a, so finishing never loops
// (#204).
func (r *AutomationRepo) checkChain(ctx context.Context, a automations.Automation) error {
	if a.Trigger == nil || a.Trigger.Kind != automations.TriggerAfter {
		return nil
	}
	next := a.Trigger.AutomationID
	for steps := 0; steps < 100; steps++ {
		if next == a.ID {
			return fmt.Errorf("an automation can't follow itself, even through others")
		}
		prev, err := r.Get(ctx, next)
		if err != nil {
			if steps == 0 {
				return fmt.Errorf("the automation it follows doesn't exist")
			}
			return nil
		}
		if prev.Trigger == nil || prev.Trigger.Kind != automations.TriggerAfter {
			return nil
		}
		next = prev.Trigger.AutomationID
	}
	return fmt.Errorf("that chain of automations is too long")
}

// SetHookHash keeps the hash of a webhook trigger's new token, which
// replaces the old link.
func (r *AutomationRepo) SetHookHash(ctx context.Context, id, hash string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE automations SET hook_hash = ? WHERE id = ?`, nullIfEmpty(hash), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("automation %q not found", id)
	}
	return nil
}

// ByHookHash is the automation a webhook link starts.
func (r *AutomationRepo) ByHookHash(ctx context.Context, hash string) (automations.Automation, error) {
	if hash == "" {
		return automations.Automation{}, sql.ErrNoRows
	}
	return scanAutomation(r.db.QueryRowContext(ctx, automationSelect+` WHERE hook_hash = ?`, hash))
}

// SetWatchState keeps what a trigger's check found, before the run it
// starts.
func (r *AutomationRepo) SetWatchState(ctx context.Context, id string, state []byte) error {
	_, err := r.db.ExecContext(ctx, `UPDATE automations SET watch_state = ? WHERE id = ?`, nullIfEmpty(string(state)), id)
	return err
}

func scanAutomations(rows *sql.Rows) ([]automations.Automation, error) {
	var out []automations.Automation
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []automations.Automation{}
	}
	return out, rows.Err()
}

func clock(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC().Truncate(time.Second)
	}
	return t.UTC().Truncate(time.Second)
}

func formatTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return formatTime(*t)
}

func parseTimePtr(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseTime(ns.String)
	if t.IsZero() {
		return nil
	}
	return &t
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// lastFailure is a's most recent failure, for its columns.
func lastFailure(a automations.Automation) contracts.Failure {
	return contracts.Failure{Text: a.LastError, Code: a.LastErrorCode, Details: a.LastErrorDetails}
}
