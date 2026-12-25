package app

import (
	"testing"

	"github.com/yeixio/toskar-core/internal/access"
)

func TestAccessRecordSettings(t *testing.T) {
	a, ctx := lockApp(t)
	a.Access = access.New(a.DB.SQL)
	s, err := a.AccessSettings(ctx)
	if err != nil || s.On || s.KeepDays != accessKeepDays {
		t.Fatalf("to begin with: %+v %v", s, err)
	}
	for _, days := range []int{-1, 1, 29, 3651} {
		if _, err := a.SetAccessSettings(ctx, true, days, "127.0.0.1"); err == nil {
			t.Errorf("%d days was taken", days)
		}
	}
	if s, err = a.SetAccessSettings(ctx, true, 365, "127.0.0.1"); err != nil || !s.On || s.By != "Ada" || !a.Recording() {
		t.Fatalf("on: %+v %v", s, err)
	}
	// It goes on after a restart.
	a.recording.Store(false)
	if err := a.restoreAccessRecord(ctx); err != nil || !a.Recording() {
		t.Fatalf("after a restart: %v", err)
	}
	// Turning it off is the last thing in it.
	if _, err := a.SetAccessSettings(ctx, false, 0, "127.0.0.1"); err != nil || a.Recording() {
		t.Fatalf("off: %v", err)
	}
	list, err := a.ListAccess(ctx, access.Filter{})
	if err != nil || len(list) != 2 || list[0].Target != "off, keep_days 0" || list[1].Target != "on, keep_days 365" || list[0].Person != "Ada" || list[0].Address != "127.0.0.1" {
		t.Fatalf("entries: %+v %v", list, err)
	}
}
