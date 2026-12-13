package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestDependenciesListsEachProgram(t *testing.T) {
	a := &App{}
	got := a.Dependencies(context.Background())
	if !got.AutomaticUpdates {
		t.Error("automatic updates are on by default")
	}
	want := []string{"llamacpp", "sdcpp", "kitten", "reolink-cli"}
	if len(got.Dependencies) != len(want) {
		t.Fatalf("got %d dependencies, want %d", len(got.Dependencies), len(want))
	}
	for i, d := range got.Dependencies {
		if d.ID != want[i] {
			t.Errorf("dependency %d is %s, want %s", i, d.ID, want[i])
		}
		if d.Installed || d.State != "not_installed" {
			t.Errorf("%s: nothing is installed here, got %+v", d.ID, d)
		}
	}
	if k := got.Dependencies[2]; k.Wanted == "" || k.Updates != "with_toskar" {
		t.Errorf("Kitten is pinned and updates with Toskar: %+v", k)
	}
}

func TestDependencyUpdatesForcedOff(t *testing.T) {
	t.Setenv("TOSKAR_RUNTIME_UPDATES", "off")
	a := &App{}
	got := a.Dependencies(context.Background())
	if got.AutomaticUpdates || !got.ForcedOff {
		t.Errorf("TOSKAR_RUNTIME_UPDATES=off: got automatic %v, forced off %v", got.AutomaticUpdates, got.ForcedOff)
	}
}

func TestUpdateDependencyRefusesPinnedAndUnknown(t *testing.T) {
	a := &App{}
	for id, code := range map[string]string{"kitten": "DEPENDENCY_NOT_UPDATABLE", "sdcpp": "DEPENDENCY_NOT_UPDATABLE", "llamacpp": "DEPENDENCY_NOT_UPDATABLE", "nope": "DEPENDENCY_UNKNOWN"} {
		_, err := a.UpdateDependency(context.Background(), id)
		if got, _ := contracts.ErrorCode(err); got != code {
			t.Errorf("%s: got %v, want %s", id, err, code)
		}
	}
}

func TestDependencyStateShowsFailureAndUpdating(t *testing.T) {
	var s dependencyState
	s.note("llamacpp", true, false, errors.New("offline"))
	d := contracts.Dependency{ID: "llamacpp", State: "current"}
	s.fill(&d)
	if d.State != "failed" || d.Problem != "offline" || d.CheckedAt == nil {
		t.Errorf("a failed check shows: %+v", d)
	}
	if !s.begin("llamacpp") || s.begin("llamacpp") {
		t.Error("one update at a time")
	}
	d = contracts.Dependency{ID: "llamacpp", State: "current", CanUpdate: true}
	s.fill(&d)
	if d.State != "updating" || d.CanUpdate {
		t.Errorf("while updating: %+v", d)
	}
	s.end("llamacpp")
	s.note("llamacpp", true, true, nil)
	d = contracts.Dependency{ID: "llamacpp", State: "current"}
	s.fill(&d)
	if d.State != "current" || d.UpdatedAt == nil {
		t.Errorf("after an update: %+v", d)
	}
}

// Automatic updates turn off for one dependency only, and the times it was
// checked and updated come back after a restart (#1574).
func TestDependencyUpdatesForOneAndSavedTimes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	settings := repositories.NewSettingsRepo(db.SQL)
	a := &App{Settings: settings}

	if _, err := a.SetDependencyUpdates(ctx, "llamacpp", "off"); err != nil {
		t.Fatal(err)
	}
	if a.dependencyUpdatesOn(ctx, "llamacpp") || !a.dependencyUpdatesOn(ctx, "reolink-cli") {
		t.Error("off for llama.cpp only")
	}
	byID := map[string]contracts.Dependency{}
	for _, d := range a.Dependencies(ctx).Dependencies {
		byID[d.ID] = d
	}
	if byID["llamacpp"].Updates != "off" || byID["reolink-cli"].Updates != "automatic" {
		t.Errorf("updates: llama.cpp %q, reolink-cli %q", byID["llamacpp"].Updates, byID["reolink-cli"].Updates)
	}
	for id, code := range map[string]string{"kitten": "DEPENDENCY_NOT_UPDATABLE", "nope": "DEPENDENCY_UNKNOWN"} {
		if _, err := a.SetDependencyUpdates(ctx, id, "off"); func() string { c, _ := contracts.ErrorCode(err); return c }() != code {
			t.Errorf("%s: %v, want %s", id, err, code)
		}
	}
	if _, err := a.SetDependencyUpdates(ctx, "llamacpp", "sometimes"); func() string { c, _ := contracts.ErrorCode(err); return c }() != "DEPENDENCY_UPDATES_INVALID" {
		t.Errorf("bad value: %v", err)
	}
	if _, err := a.SetDependencyUpdates(ctx, "llamacpp", "automatic"); err != nil || !a.dependencyUpdatesOn(ctx, "llamacpp") {
		t.Errorf("back on: %v", err)
	}

	a.noteDependency(ctx, "reolink-cli", true, true, nil)
	restarted := &App{Settings: settings}
	for _, d := range restarted.Dependencies(ctx).Dependencies {
		if d.ID == "reolink-cli" && (d.CheckedAt == nil || d.UpdatedAt == nil) {
			t.Errorf("times after a restart: %+v", d)
		}
		if d.ID == "llamacpp" && d.CheckedAt != nil {
			t.Errorf("llama.cpp was never checked: %+v", d)
		}
	}
}
