package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
)

// accessKey is the setting for the access record (#232): an
// api.AccessSettings as JSON.
const accessKey = "access_record"

// accessKeepDays is how long entries are kept until someone chooses: six
// years, which some workplaces have to keep such records.
const accessKeepDays = 6 * 365

// AccessSettings is whether the access record is on, and how long it's kept.
func (a *App) AccessSettings(ctx context.Context) (api.AccessSettings, error) {
	out := api.AccessSettings{KeepDays: accessKeepDays}
	raw, ok, err := a.Settings.Get(ctx, accessKey)
	if err != nil || !ok || raw == "" {
		return out, err
	}
	err = json.Unmarshal([]byte(raw), &out)
	return out, err
}

// restoreAccessRecord goes on recording as it was when Toskar stopped.
func (a *App) restoreAccessRecord(ctx context.Context) error {
	s, err := a.AccessSettings(ctx)
	if err != nil {
		return err
	}
	a.recording.Store(s.On)
	return nil
}

// Recording is whether the access record is on.
func (a *App) Recording() bool { return a.recording.Load() }

// AddAccess adds e to the access record.
func (a *App) AddAccess(ctx context.Context, e access.Entry) {
	if err := a.Access.Add(ctx, e); err != nil && a.Logger != nil {
		a.Logger.ErrorContext(ctx, "access record", "action", e.Action, "error", err)
	}
}

// ListAccess is a page of the access record.
func (a *App) ListAccess(ctx context.Context, f access.Filter) ([]access.Entry, error) {
	return a.Access.List(ctx, f)
}

// SetAccessSettings turns the access record on or off, and sets how long
// it's kept. The change is an entry itself, also when it turns the record
// off, and nothing is changed when it can't be written.
func (a *App) SetAccessSettings(ctx context.Context, on bool, keepDays int, address string) (api.AccessSettings, error) {
	if keepDays != 0 && (keepDays < 30 || keepDays > 3650) {
		return api.AccessSettings{}, fmt.Errorf("the access record is kept 30 to 3650 days, or 0 to keep it all")
	}
	p := auth.PrincipalFrom(ctx)
	now := time.Now().UTC().Truncate(time.Second)
	next := api.AccessSettings{On: on, KeepDays: keepDays, By: p.Person.Name, At: &now}
	raw, err := json.Marshal(next)
	if err != nil {
		return api.AccessSettings{}, err
	}
	target := "off"
	if on {
		target = "on"
	}
	if err := a.Access.Add(ctx, access.Entry{
		PersonID: p.Person.ID, Person: p.Person.Name, Via: p.Via, Address: address,
		Action: access.RecordChanged, Target: fmt.Sprintf("%s, keep_days %d", target, keepDays),
	}); err != nil {
		return api.AccessSettings{}, err
	}
	if err := a.Settings.Set(ctx, accessKey, string(raw)); err != nil {
		return api.AccessSettings{}, err
	}
	a.recording.Store(on)
	a.sweepAccessRecord(ctx)
	return next, nil
}

// sweepAccessRecord removes entries older than the record is kept, whether
// it's on or not.
func (a *App) sweepAccessRecord(ctx context.Context) {
	s, err := a.AccessSettings(ctx)
	if err == nil && s.KeepDays > 0 {
		_, err = a.Access.Sweep(ctx, time.Now().AddDate(0, 0, -s.KeepDays))
	}
	if err != nil && ctx.Err() == nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "access record retention failed", "error", err)
	}
}
