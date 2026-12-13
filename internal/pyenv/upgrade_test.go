package pyenv

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
)

// Newer packages are installed beside the environment, kept only when
// their check passes, and the old folder goes at the next Prune (#1574).
func TestTryUpgrade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake uv is a shell script")
	}
	srv := uvRelease(t, fakeUV, false)
	defer srv.Close()
	m := New(t.TempDir())
	m.ReleaseBase = srv.URL
	ctx := context.Background()
	spec := Spec{Name: "code", Requirements: []string{"numpy==2.1.3"}}
	if err := m.TryUpgrade(ctx, spec, []string{"numpy==2.2.0"}, nil); err == nil {
		t.Fatal("upgraded an environment that isn't installed")
	}
	old, err := m.Ensure(ctx, spec, nil)
	if err != nil {
		t.Fatal(err)
	}

	fail := func(context.Context, string) error { return errors.New("import numpy failed") }
	if err := m.TryUpgrade(ctx, spec, []string{"numpy==9.0.0"}, fail); !errors.Is(err, ErrUpgradeCheck) {
		t.Fatalf("a failing check: %v", err)
	}
	if st := m.Status(spec); !st.Installed || st.Python != old {
		t.Fatalf("the old environment stays: %+v", st)
	}
	if _, err := os.Stat(m.envDir(upgradeName("code", []string{"numpy==9.0.0"}))); !os.IsNotExist(err) {
		t.Fatalf("the failed one was kept: %v", err)
	}

	var checked string
	pass := func(_ context.Context, py string) error { checked = py; return nil }
	if err := m.TryUpgrade(ctx, spec, []string{"numpy==2.2.0"}, pass); err != nil {
		t.Fatal(err)
	}
	st := m.Status(spec)
	if !st.Installed || st.Python != checked || st.Python == old || !strings.Contains(st.Python, "code-up-") {
		t.Fatalf("the newer environment is in use: %+v (checked %s)", st, checked)
	}
	if py, err := m.Ensure(ctx, spec, nil); err != nil || py != checked {
		t.Fatalf("Ensure: %s %v", py, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("the old environment stays until Prune: %v", err)
	}
	m.Prune("code")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("Prune left the old environment: %v", err)
	}
	if _, err := os.Stat(checked); err != nil {
		t.Fatalf("Prune removed the one in use: %v", err)
	}
	if m.TryUpgrade(ctx, Spec{Name: "ocr", Requirements: []string{"a==1"}, Pinned: true}, []string{"a==2"}, pass) == nil {
		t.Fatal("upgraded a pinned environment")
	}
}
