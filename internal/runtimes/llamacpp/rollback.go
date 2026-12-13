package llamacpp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Rolling back (#1574): an update keeps the build it replaces beside the
// install, and the release each model last started on. When a model that
// started on that build no longer loads after an update, Toskar puts the
// build back, keeps the new release from coming back, and starts the model
// again.

// startedFile records, by model file, the release it last started on.
const startedFile = "llamacpp-started.json"

// heldFile names a release that broke a model here, so updates skip it.
const heldFile = ".held"

var startedMu sync.Mutex

// previousDir is where an update keeps the build it replaced.
func (r *Runtime) previousDir() string { return r.installDir() + ".previous" }

// keepPrevious copies the installed build to previousDir, replacing any
// older copy. Only files at the top of the install are kept, which is
// where install puts llama-server and its libraries.
func (r *Runtime) keepPrevious() error {
	src := r.installDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	tmp := r.previousDir() + ".new"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "download-") {
			continue
		}
		if err := copyFile(filepath.Join(src, e.Name()), filepath.Join(tmp, e.Name())); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
	}
	_ = os.RemoveAll(r.previousDir())
	return os.Rename(tmp, r.previousDir())
}

func copyFile(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// previousVersion is the release kept in previousDir, or empty.
func (r *Runtime) previousVersion() string {
	raw, err := os.ReadFile(filepath.Join(r.previousDir(), versionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// heldRelease is a release that broke a model here, or empty.
func (r *Runtime) heldRelease() string {
	raw, err := os.ReadFile(filepath.Join(r.installDir(), heldFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func (r *Runtime) readStarted() map[string]string {
	out := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(r.runtimesDir, startedFile)); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// noteStarted records that modelPath started on release tag.
func (r *Runtime) noteStarted(modelPath, tag string) {
	if tag == "" || modelPath == "" {
		return
	}
	startedMu.Lock()
	defer startedMu.Unlock()
	started := r.readStarted()
	if started[modelPath] == tag {
		return
	}
	started[modelPath] = tag
	if raw, err := json.Marshal(started); err == nil {
		_ = os.WriteFile(filepath.Join(r.runtimesDir, startedFile), raw, 0o644)
	}
}

// shouldRollBack reports whether a model that didn't load started on the
// build an update replaced, so that build should come back.
func (r *Runtime) shouldRollBack(modelPath string, err error) bool {
	if !errors.Is(err, pluginapi.ErrLoadFailed) || bundledLlamaServer() != "" {
		return false
	}
	prev := r.previousVersion()
	if prev == "" || prev == readVersion(r.binaryPath()) {
		return false
	}
	startedMu.Lock()
	defer startedMu.Unlock()
	return r.readStarted()[modelPath] == prev
}

// rollBack puts the kept build back and holds the release it replaces.
func (r *Runtime) rollBack(ctx context.Context) (from, to string, err error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	if running, err := r.ListRunning(ctx); err != nil || len(running) > 0 {
		// Another model runs on the new build: leave it as it is.
		return "", "", err
	}
	dest, prev := r.installDir(), r.previousDir()
	from, to = readVersion(r.binaryPath()), r.previousVersion()
	entries, err := os.ReadDir(prev)
	if err != nil {
		return "", "", err
	}
	if err := removeBackendLibs(dest); err != nil {
		return "", "", err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		target := filepath.Join(dest, e.Name())
		_ = os.Remove(target)
		if err := copyFile(filepath.Join(prev, e.Name()), target); err != nil {
			return "", "", err
		}
	}
	_ = os.WriteFile(filepath.Join(dest, heldFile), []byte(from+"\n"), 0o644)
	slog.Warn("llama.cpp rolled back: a model that started before didn't load on the new release", "from", from, "to", to)
	return from, to, nil
}
