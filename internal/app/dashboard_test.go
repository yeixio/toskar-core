package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/runlog"
)

func countsApp(t *testing.T) *App {
	t.Helper()
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	return a
}

// The dashboard adds the daily counts up over a range, beside the days
// before it, and names what they came from (#344).
func TestDashboardAddsUpARange(t *testing.T) {
	a := countsApp(t)
	ctx := auth.WithSystem(context.Background())
	key, _, err := a.APIKeys.Create(ctx, "VS Code")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Local()
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	add := func(id, source, status, keyID string, daysAgo int, models ...runlog.ModelUse) {
		t.Helper()
		at := noon.AddDate(0, 0, -daysAgo)
		end := at.Add(time.Second)
		r := runlog.Run{ID: id, Source: source, Status: status, StartedAt: at, CompletedAt: &end, Models: models}
		if err := a.Usage.Add(ctx, r, keyID); err != nil {
			t.Fatal(err)
		}
	}
	use := func(tokens int, speed float64) runlog.ModelUse {
		return runlog.ModelUse{ModelID: "qwen", Role: "answer", Calls: 1, CompletionTokens: tokens, TokPerSec: speed, FirstTokenMs: 500}
	}
	a.Egress.Add(egress.WithRun(ctx, egress.Run{TaskID: "a"}), egress.WebSearch, "example.com", "words")
	add("a", egress.SourceChat, runlog.StatusCompleted, "", 0, use(100, 40))
	add("b", egress.SourceAPI, runlog.StatusCompleted, key.ID, 1, use(50, 60))
	add("c", egress.SourceAPI, runlog.StatusCompleted, "gone", 1)
	add("d", egress.SourceAutomation, runlog.StatusFailed, "", 6)
	add("e", egress.SourcePortal, runlog.StatusCompleted, "", 6)
	add("f", egress.SourceChat, runlog.StatusCompleted, "", 7, use(10, 20))

	week, err := a.dashboardAt(ctx, "7d", now)
	if err != nil {
		t.Fatal(err)
	}
	if got := week.Totals; got.Requests != 5 || got.Failed != 1 || got.Online != 1 || got.External != 0 ||
		got.CompletionTokens != 150 || got.TokPerSec != 50 || got.FirstTokenMs != 500 {
		t.Errorf("totals %+v", got)
	}
	// The counts began in the middle of the week before, so there is
	// nothing fair to compare with.
	if week.Before != nil {
		t.Errorf("before %+v", week.Before)
	}
	if len(week.Days) != 7 || week.Days[0].Automations != 1 || week.Days[0].Portals != 1 || week.Days[5].Apps != 2 || week.Days[6].Chat != 1 || week.Days[6].Day != week.To {
		t.Errorf("days %+v", week.Days)
	}
	if len(week.Models) != 1 || week.Models[0].Requests != 2 || week.Models[0].TokPerSec != 50 {
		t.Errorf("models %+v", week.Models)
	}
	names := map[string]string{}
	for _, app := range week.Apps {
		names[app.ID] = app.Name
	}
	if len(names) != 2 || names[key.ID] != "VS Code" || names["gone"] != "" {
		t.Errorf("apps %+v", week.Apps)
	}
	if week.Automations.Runs != 1 || week.Automations.Failed != 1 {
		t.Errorf("automations %+v", week.Automations)
	}

	// Today still shows a week of days, and compares with yesterday.
	today, err := a.dashboardAt(ctx, "today", now)
	if err != nil {
		t.Fatal(err)
	}
	if today.Totals.Requests != 1 || len(today.Days) != 7 || today.Before == nil || today.Before.Requests != 2 || today.Before.TokPerSec != 60 {
		t.Errorf("today %+v, before %+v", today.Totals, today.Before)
	}

	add("g", egress.SourceChat, runlog.StatusCompleted, "", 13)
	if week, err = a.dashboardAt(ctx, "7d", now); err != nil || week.Before == nil || week.Before.Requests != 2 {
		t.Errorf("the week before is %+v, %v", week.Before, err)
	}
}

// What runs next and what failed are the asking person's own automations.
func TestDashboardAutomationsAreOnes(t *testing.T) {
	a := countsApp(t)
	ctx := auth.WithSystem(context.Background())
	made, err := a.Automations.Create(ctx, automations.CreateInput{
		Name: "Morning news", Prompt: "News", ModelID: "m", Schedule: automations.Schedule{Kind: automations.KindDaily, TimeZone: "UTC", Hour: 8},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.dashboard(ctx, "7d")
	if err != nil {
		t.Fatal(err)
	}
	if n := got.Automations.Next; len(n) != 1 || n[0].ID != made.ID || n[0].NextRunAt == nil || len(got.Automations.Failing) != 0 {
		t.Fatalf("automations %+v", got.Automations)
	}
}
