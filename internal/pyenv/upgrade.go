package pyenv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Between Toskar releases an environment's packages can move to newer
// versions (#1574). The newer set is installed as an environment of its
// own beside the one in use, checked, and only then put in place; the one
// before is removed the next time Toskar starts (Prune), so a program
// still running from it isn't pulled from under it.

// ErrUpgradeCheck is a newer set of packages that failed its check, so the
// environment before stays.
var ErrUpgradeCheck = errors.New("the newer packages failed their check")

// upgradeName is the folder of spec's environment with newer requirements.
func upgradeName(name string, reqs []string) string {
	key := requirementsKey(Spec{Requirements: reqs})
	h := sha256.Sum256([]byte(key))
	return name + "-up-" + hex.EncodeToString(h[:4])
}

// resolve is spec with the newer requirements an update put in place for
// it, in their own folder, or spec unchanged.
func (m *Manager) resolve(spec Spec) Spec {
	m.upgradeMu.Lock()
	reqs := m.upgrades[spec.Name]
	m.upgradeMu.Unlock()
	if reqs == nil {
		return spec
	}
	spec.Name = upgradeName(spec.Name, reqs)
	spec.Requirements = append([]string(nil), reqs...)
	return spec
}

// SetUpgrade puts newer requirements in place for the environment name;
// nil goes back to its own.
func (m *Manager) SetUpgrade(name string, reqs []string) {
	m.upgradeMu.Lock()
	defer m.upgradeMu.Unlock()
	if m.upgrades == nil {
		m.upgrades = map[string][]string{}
	}
	if reqs == nil {
		delete(m.upgrades, name)
		return
	}
	m.upgrades[name] = append([]string(nil), reqs...)
}

// Upgrade is the newer requirements in place for name, or nil.
func (m *Manager) Upgrade(name string) []string {
	m.upgradeMu.Lock()
	defer m.upgradeMu.Unlock()
	return append([]string(nil), m.upgrades[name]...)
}

// TryUpgrade installs spec with reqs beside the environment in use and
// runs check with its interpreter. When check passes the newer packages are
// put in place; when it fails their environment is removed and the one in
// use stays. Bundled and pinned environments aren't upgraded.
func (m *Manager) TryUpgrade(ctx context.Context, spec Spec, reqs []string, check func(ctx context.Context, python string) error) error {
	if spec.Pinned {
		return errors.New("a pinned environment isn't upgraded")
	}
	if st := m.Status(spec); st.Bundled || !st.Installed {
		return errors.New("only an environment Toskar installed here is upgraded")
	}
	next := spec
	next.Name, next.Requirements = upgradeName(spec.Name, reqs), append([]string(nil), reqs...)
	if m.resolve(spec).Name == next.Name {
		return nil
	}
	py, err := m.Ensure(ctx, next, nil)
	if err != nil {
		_ = os.RemoveAll(m.envDir(next.Name))
		return fmt.Errorf("install %s: %w", strings.Join(reqs, ", "), err)
	}
	if err := check(ctx, py); err != nil {
		_ = os.RemoveAll(m.envDir(next.Name))
		return fmt.Errorf("%w: %v", ErrUpgradeCheck, err)
	}
	m.SetUpgrade(spec.Name, reqs)
	return nil
}

// Prune removes the environments of name that aren't in use: its own
// folder after an upgrade, and earlier upgrades' folders.
func (m *Manager) Prune(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := m.resolve(Spec{Name: name}).Name
	entries, _ := os.ReadDir(filepath.Join(m.Root, "envs"))
	for _, e := range entries {
		n := e.Name()
		if n != keep && (n == name && keep != name || strings.HasPrefix(n, name+"-up-")) {
			_ = os.RemoveAll(m.envDir(n))
		}
	}
}
