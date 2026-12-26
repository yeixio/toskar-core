package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/codeexec"
	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/training"
)

// settingPythonUpgrades keeps the newer package versions an update put in
// place, by environment, as JSON (#1574).
const settingPythonUpgrades = "python_upgrades"

// pythonReleasesURL is PyPI's page for a package, %s its name.
var pythonReleasesURL = "https://pypi.org/pypi/%s/json"

// upgradableEnvs are the environments whose packages update between Toskar
// releases: listening and Piper/Kokoro voices, code runs, and Mac
// training. Kitten has its own check; OCR's list is complete and exact, so
// it stays with Toskar.
func upgradableEnvs() []pyenv.Spec {
	return []pyenv.Spec{speech.Spec(), codeexec.Spec(), training.MLX{}.Environment()}
}

// importNames are packages imported under another name.
var importNames = map[string]string{"piper-tts": "piper", "huggingface-hub": "huggingface_hub"}

func importName(pkg string) string {
	if n, ok := importNames[pkg]; ok {
		return n
	}
	return strings.ReplaceAll(pkg, "-", "_")
}

// pinnedParts splits name==version.
func pinnedParts(req string) (string, string, bool) {
	name, version, ok := strings.Cut(req, "==")
	if !ok || strings.ContainsAny(name, " @;[") {
		return "", "", false
	}
	return strings.TrimSpace(name), strings.TrimSpace(version), true
}

// newerRequirements is reqs with each name==version moved to the newest
// release that latest finds, and whether any moved.
func newerRequirements(ctx context.Context, reqs []string, latest func(context.Context, string) (string, error)) ([]string, bool, error) {
	out := append([]string(nil), reqs...)
	moved := false
	for i, r := range out {
		name, version, ok := pinnedParts(r)
		if !ok {
			continue
		}
		v, err := latest(ctx, name)
		if err != nil {
			return nil, false, err
		}
		if newerVersion(v, version) {
			out[i], moved = name+"=="+v, true
		}
	}
	return out, moved, nil
}

// latestPython is a package's newest release on PyPI.
func latestPython(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(pythonReleasesURL, name), nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("PyPI answered %s for %s", res.Status, name)
	}
	var body struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", err
	}
	return strings.TrimSpace(body.Info.Version), nil
}

// importCheck imports each of reqs' packages with python, the check a
// newer set must pass.
func importCheck(reqs []string) func(context.Context, string) error {
	var mods []string
	for _, r := range reqs {
		if name, _, ok := pinnedParts(r); ok {
			mods = append(mods, importName(name))
		}
	}
	return func(ctx context.Context, python string) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, python, "-c", "import "+strings.Join(mods, ", ")).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, lastLine(string(out)))
		}
		return nil
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// loadPythonUpgrades puts saved newer packages in place, leaving out any a
// Toskar update has since caught up with, then removes the environments
// no longer used.
func (a *App) loadPythonUpgrades(ctx context.Context) {
	if a.python == nil {
		return
	}
	saved := map[string][]string{}
	if a.Settings != nil {
		if raw, ok, err := a.Settings.Get(ctx, settingPythonUpgrades); err == nil && ok {
			_ = json.Unmarshal([]byte(raw), &saved)
		}
	}
	for _, spec := range upgradableEnvs() {
		if reqs := saved[spec.Name]; reqs != nil && aheadOf(reqs, spec.Requirements) {
			a.python.SetUpgrade(spec.Name, reqs)
		}
		a.python.Prune(spec.Name)
	}
}

// aheadOf reports whether reqs are the same packages as pinned, none older
// and one newer.
func aheadOf(reqs, pinned []string) bool {
	if len(reqs) != len(pinned) {
		return false
	}
	ahead := false
	for i := range reqs {
		n1, v1, ok1 := pinnedParts(reqs[i])
		n2, v2, ok2 := pinnedParts(pinned[i])
		switch {
		case !ok1 && !ok2:
			if reqs[i] != pinned[i] {
				return false
			}
		case !ok1 || !ok2 || n1 != n2 || newerVersion(v2, v1):
			return false
		case newerVersion(v1, v2):
			ahead = true
		}
	}
	return ahead
}

// pythonInstalledHere reports whether any upgradable environment is
// installed by Toskar here.
func (a *App) pythonInstalledHere() bool {
	if a.python == nil {
		return false
	}
	for _, spec := range upgradableEnvs() {
		if st := a.python.Status(spec); st.Installed && !st.Bundled {
			return true
		}
	}
	return false
}

// updatePython moves each installed environment to its packages' newest
// releases when they import, and says whether any moved.
func (a *App) updatePython(ctx context.Context) (bool, error) {
	if !a.pythonInstalledHere() {
		return false, nil
	}
	moved := false
	var problems []string
	for _, spec := range upgradableEnvs() {
		if st := a.python.Status(spec); !st.Installed || st.Bundled {
			continue
		}
		current := spec.Requirements
		if up := a.python.Upgrade(spec.Name); len(up) > 0 {
			current = up
		}
		next, changed, err := newerRequirements(ctx, current, latestPython)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if !changed {
			continue
		}
		if err := a.python.TryUpgrade(ctx, spec, next, importCheck(next)); err != nil {
			problems = append(problems, spec.Name+": "+err.Error())
			continue
		}
		moved = true
		if a.Logger != nil {
			a.Logger.InfoContext(ctx, "python packages updated", "environment", spec.Name, "requirements", next)
		}
	}
	if moved {
		a.savePythonUpgrades(ctx)
	}
	if len(problems) > 0 {
		return moved, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return moved, nil
}

func (a *App) savePythonUpgrades(ctx context.Context) {
	if a.Settings == nil {
		return
	}
	saved := map[string][]string{}
	for _, spec := range upgradableEnvs() {
		if up := a.python.Upgrade(spec.Name); len(up) > 0 {
			saved[spec.Name] = up
		}
	}
	raw, _ := json.Marshal(saved)
	_ = a.Settings.Set(context.WithoutCancel(ctx), settingPythonUpgrades, string(raw))
}
