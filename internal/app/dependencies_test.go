package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/speech"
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
	want := []string{"llamacpp", "sdcpp", "kitten", "python", "reolink-cli"}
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
	if k := got.Dependencies[2]; k.Wanted == "" || k.Updates != "automatic" || k.CanUpdate {
		t.Errorf("Kitten updates by itself once installed (#1574): %+v", k)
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
	for id, code := range map[string]string{"nope": "DEPENDENCY_UNKNOWN"} {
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

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.9.9", "0.9.8", true}, {"1.0", "0.9.8", true}, {"0.9.8", "0.9.8", false}, {"0.9.8.1", "0.9.8", true},
		{"0.10.0", "0.9.8", true}, {"0.9.7", "0.9.8", false}, {"1.0rc1", "0.9.8", false}, {"", "0.9.8", false}} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestLatestKittenReadsPyPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"info":{"version":"0.9.9"},"releases":{}}`))
	}))
	defer srv.Close()
	was := kittenReleasesURL
	kittenReleasesURL = srv.URL
	t.Cleanup(func() { kittenReleasesURL = was })
	if v, err := latestKitten(context.Background()); err != nil || v != "0.9.9" {
		t.Fatalf("latest: %q %v", v, err)
	}
	// Without Kitten installed there's nothing to update.
	if did, err := (&App{}).updateKitten(context.Background()); did || err != nil {
		t.Fatalf("no Kitten: %v %v", did, err)
	}
}

func TestKittenVersionKeptAcrossRestarts(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Cleanup(func() { speech.SetKittenVersion("") })
	ctx := context.Background()
	a := &App{Settings: repositories.NewSettingsRepo(db.SQL)}
	a.loadKittenVersion(ctx)
	if speech.KittenVersion() != speech.KittenPinned() {
		t.Fatalf("nothing saved: %s", speech.KittenVersion())
	}
	_ = a.Settings.Set(ctx, settingKittenVersion, "0.0.1")
	a.loadKittenVersion(ctx)
	if speech.KittenVersion() != speech.KittenPinned() {
		t.Fatalf("an older saved version than this Toskar's is ignored: %s", speech.KittenVersion())
	}
	_ = a.Settings.Set(ctx, settingKittenVersion, "99.0.0")
	a.loadKittenVersion(ctx)
	if speech.KittenVersion() != "99.0.0" {
		t.Fatalf("the updated version comes back: %s", speech.KittenVersion())
	}
}

func TestImagesReleaseKeptAcrossRestarts(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Cleanup(func() { imagegen.SetRelease("", nil) })
	ctx := context.Background()
	a := &App{Settings: repositories.NewSettingsRepo(db.SQL)}
	_ = a.Settings.Set(ctx, settingImagesRelease, `{"name":"master-1-aaaaaaa","archives":[{"Name":"a.zip","Build":"cpu"}]}`)
	a.loadImagesRelease(ctx)
	if imagegen.ActiveRelease() != imagegen.Release {
		t.Fatalf("an older saved release than this Toskar's is ignored: %s", imagegen.ActiveRelease())
	}
	_ = a.Settings.Set(ctx, settingImagesRelease, `{"name":"master-99999-aaaaaaa","archives":[{"Name":"a.zip","Build":"cpu"}]}`)
	a.loadImagesRelease(ctx)
	if imagegen.ActiveRelease() != "master-99999-aaaaaaa" {
		t.Fatalf("the updated release comes back: %s", imagegen.ActiveRelease())
	}
	if d := a.imagesDependency(); d.Updates != "automatic" || d.Wanted != "master-99999-aaaaaaa" || d.CanUpdate {
		t.Fatalf("dependency: %+v", d)
	}
	if did, err := a.updateImages(ctx); did || err != nil {
		t.Fatalf("pictures aren't set up: %v %v", did, err)
	}
}

func TestNewerRequirements(t *testing.T) {
	latest := func(_ context.Context, name string) (string, error) {
		return map[string]string{"numpy": "2.2.0", "pandas": "2.2.3", "av": "17.0.0"}[name], nil
	}
	got, moved, err := newerRequirements(context.Background(), []string{"numpy==2.1.3", "pandas==2.2.3", "av==18.0.0", "x @ https://e/x.whl"}, latest)
	if err != nil || !moved {
		t.Fatalf("moved %v %v", moved, err)
	}
	if want := []string{"numpy==2.2.0", "pandas==2.2.3", "av==18.0.0", "x @ https://e/x.whl"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v", got)
	}
	if !aheadOf(got, []string{"numpy==2.1.3", "pandas==2.2.3", "av==18.0.0", "x @ https://e/x.whl"}) {
		t.Error("an upgrade is ahead of its pins")
	}
	if aheadOf(got, []string{"numpy==2.3.0", "pandas==2.2.3", "av==18.0.0", "x @ https://e/x.whl"}) {
		t.Error("a Toskar that pins newer has caught up")
	}
	if importName("piper-tts") != "piper" || importName("faster-whisper") != "faster_whisper" {
		t.Error("import names")
	}
}

func TestImportCheck(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	if err := importCheck([]string{"json==1.0"})(context.Background(), py); err != nil {
		t.Fatalf("json imports: %v", err)
	}
	if err := importCheck([]string{"no-such-package-here==1.0"})(context.Background(), py); err == nil || !strings.Contains(err.Error(), "No module named") {
		t.Fatalf("a missing package fails: %v", err)
	}
}
