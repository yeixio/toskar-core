package usage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/retention"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/store"
)

func usageStore(t *testing.T) (*Store, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := New(db.SQL)
	s.loc = time.FixedZone("Juneau", -9*3600)
	return s, db
}

func run(id, source, status string, at time.Time, models ...runlog.ModelUse) runlog.Run {
	end := at.Add(time.Minute)
	return runlog.Run{ID: id, Source: source, Client: "web", Status: status, StartedAt: at, CompletedAt: &end, Models: models}
}

// Runs are counted on this computer's day, by where they came from, with
// what went online and how fast each model was (#344).
func TestUsageCountsRuns(t *testing.T) {
	s, db := usageStore(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour) // the evening before in Juneau
	log := egress.New(db.SQL)
	log.Add(egress.WithRun(ctx, egress.Run{TaskID: "a"}), egress.WebSearch, "example.com", "secret words")
	log.Add(egress.WithRun(ctx, egress.Run{TaskID: "a"}), egress.ExternalServer, "ai.example.com", "prompt")
	log.Add(egress.WithRun(ctx, egress.Run{TaskID: "b"}), egress.PairedComputer, "Office", "prompt")
	log.Add(egress.WithRun(ctx, egress.Run{TaskID: "automation:x"}), egress.WebPage, "example.com", "page")
	qwen := runlog.ModelUse{ModelID: "qwen", Role: "answer", Calls: 1, CompletionTokens: 100, PromptTokens: 10, TokPerSec: 40, FirstTokenMs: 500}
	plan := runlog.ModelUse{ModelID: "qwen", Role: "plan", Calls: 1, CompletionTokens: 20, TokPerSec: 60}
	now := time.Now().UTC()
	for _, r := range []runlog.Run{
		run("a", egress.SourceChat, runlog.StatusCompleted, at, qwen, plan),
		run("b", egress.SourceChat, runlog.StatusFailed, at, runlog.ModelUse{ModelID: "idle"}),
		run("c", egress.SourceAutomation, runlog.StatusCompleted, now.Add(-30*time.Second)),
		run("d", egress.SourceAutomation, runlog.StatusCompleted, now.Add(-time.Hour)),
	} {
		if err := s.Add(ctx, r, ""); err != nil {
			t.Fatal(err)
		}
	}
	days, err := s.Between(ctx, at.Add(-48*time.Hour), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var chat, auto Day
	for _, d := range days {
		into := &chat
		if d.Source == egress.SourceAutomation {
			into = &auto
		} else if want := at.Add(-24 * time.Hour).Format(dayFormat); d.Day != want {
			t.Errorf("counted on %s, want %s", d.Day, want)
		}
		into.Requests, into.Failed, into.Online = into.Requests+d.Requests, into.Failed+d.Failed, into.Online+d.Online
		into.External += d.External
	}
	if chat.Requests != 2 || chat.Failed != 1 || chat.Online != 1 || chat.External != 1 {
		t.Errorf("chat %+v", chat)
	}
	if auto.Requests != 2 || auto.Online != 1 {
		t.Errorf("automations %+v", auto)
	}
	models, err := s.ModelsBetween(ctx, at.Add(-48*time.Hour), at)
	if err != nil || len(models) != 1 {
		t.Fatalf("%+v %v", models, err)
	}
	if m := models[0]; m.Requests != 1 || m.CompletionTokens != 120 || m.SpeedSum != 100 || m.SpeedCount != 2 || m.FirstMsSum != 500 || m.FirstMsCount != 1 {
		t.Errorf("model %+v", m)
	}
}

// Runs from before this version are counted once, and the counts outlive
// run records that expire but not ones the person deletes.
func TestUsageBackfillsAndIsDeletedWithRunRecords(t *testing.T) {
	s, db := usageStore(t)
	ctx := context.Background()
	old := run("a", egress.SourceChat, runlog.StatusCompleted, time.Now().Add(-10*24*time.Hour))
	if err := runlog.NewStore(db.SQL).Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	total := func() (n int) {
		t.Helper()
		days, err := s.Between(ctx, time.Now().Add(-30*24*time.Hour), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range days {
			n += d.Requests
		}
		return n
	}
	for range 2 {
		if err := s.Backfill(ctx); err != nil {
			t.Fatal(err)
		}
		if n := total(); n != 1 {
			t.Fatalf("%d counted", n)
		}
	}
	if _, err := retention.Before(ctx, db.SQL, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := total(); n != 1 {
		t.Fatalf("%d left after the run records expired", n)
	}
	if err := s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if n := total(); n != 0 {
		t.Fatalf("%d left after deleting", n)
	}
}
