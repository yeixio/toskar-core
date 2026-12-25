package app

import (
	"context"
	"math"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// settingSignOut is how many minutes a signed-in browser may go unused
// before it's signed out (#232); 0 never signs out.
const settingSignOut = "sign_out_minutes"

func (a *App) signOutMinutes(ctx context.Context) int {
	n, _ := a.Settings.GetInt(ctx, settingSignOut, 0)
	return n
}

// restoreSignOut goes on signing out as it was set when Toskar stopped.
func (a *App) restoreSignOut(ctx context.Context) {
	a.sessions.SetIdle(time.Duration(a.signOutMinutes(ctx)) * time.Minute)
}

func (a *App) setSignOutMinutes(ctx context.Context, v any) error {
	n, ok := v.(float64)
	if !ok || n != math.Trunc(n) || (n != 0 && (n < 5 || n > 720)) {
		return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingSignOut, "value": v}, "sign_out_minutes is 5 to 720, or 0 to stay signed in")
	}
	if err := a.Settings.SetInt(ctx, settingSignOut, int(n)); err != nil {
		return err
	}
	a.restoreSignOut(ctx)
	return nil
}
