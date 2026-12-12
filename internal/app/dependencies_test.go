package app

import (
	"context"
	"errors"
	"testing"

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
