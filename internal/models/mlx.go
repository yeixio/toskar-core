package models

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeixio/toskar-core/internal/gguf"
	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Models in Apple's MLX format (#72) are folders another app downloaded,
// such as LM Studio's, which are used where they are and never copied, or
// ones Toskar downloads (mlx_download.go).

// Why an MLX model can't run on this computer, as error codes.
const (
	// MLXNeedsMac is a computer without Apple silicon.
	MLXNeedsMac = "MLX_NEEDS_MAC"
	// MLXSandboxed is the Mac App Store's copy of Toskar, which can't set
	// up MLX's Python packages.
	MLXSandboxed = "MLX_SANDBOXED"
	// MLXArchitecture is a kind of model mlx-lm doesn't run yet.
	MLXArchitecture = "MLX_ARCHITECTURE"
)

// mlxUnsupported is why a model of the architecture can't run here, or "".
func (m *Manager) mlxUnsupported(architecture string) string {
	why := MLXNeedsMac
	if m.MLXUnavailable != nil {
		why = m.MLXUnavailable()
	}
	if why == "" && !mlxmodel.Supported(architecture) {
		why = MLXArchitecture
	}
	return why
}

// RunsMLX reports a computer that runs models in Apple's MLX format.
func (m *Manager) RunsMLX() bool { return m.MLXUnavailable != nil && m.MLXUnavailable() == "" }

// inspectModel is what a model's own files say about it: a GGUF file's
// header, or an MLX folder.
func inspectModel(path string) (gguf.Details, error) {
	if !mlxmodel.Is(path) {
		return gguf.Inspect(path)
	}
	d, err := mlxmodel.Inspect(path)
	if err != nil {
		return gguf.Details{}, err
	}
	return mlxDetails(d), nil
}

func mlxDetails(d mlxmodel.Details) gguf.Details {
	out := gguf.Details{
		Name: d.Name, Architecture: d.Architecture, SizeLabel: mlxmodel.SizeLabel(d.Name), Parameters: d.Parameters,
		ContextLength: d.ContextLength, Quantization: d.Quantization,
	}
	out.ReadTemplate(d.Template)
	return out
}

// importMLX adds an MLX folder as a model, used where it is.
func (m *Manager) importMLX(ctx context.Context, req ImportRequest, dir string) (Imported, error) {
	d, err := mlxmodel.Inspect(dir)
	if err != nil {
		return Imported{}, contracts.Errorf("MODEL_FILE_INVALID", map[string]any{"detail": err.Error()}, "this isn't a model Toskar can use: %v", err)
	}
	if why := m.mlxUnsupported(d.Architecture); why != "" {
		return Imported{}, contracts.Errorf(why, map[string]any{"architecture": d.Architecture}, "this MLX model can't run here (%s, %s)", why, d.Architecture)
	}
	details := mlxDetails(d)
	entry := importEntry(req, details, d.Name, d.SizeBytes)
	entry.Source = contracts.ModelSource{Format: "mlx"}
	entry.Runtime = []string{"mlx"}
	entry.ID = m.freeID(ctx, entry.ID, dir)
	m.catalog.Upsert(entry)
	if err := m.storage.UpsertCatalogEntry(ctx, entry); err != nil {
		return Imported{}, err
	}
	if err := m.storage.MarkInstalled(ctx, entry.ID, dir, "", d.SizeBytes); err != nil {
		return Imported{}, err
	}
	return Imported{ID: entry.ID, Details: details}, nil
}

// huggingFaceCache is where Hugging Face's own tools, and mlx-lm, keep what
// they download.
func huggingFaceCache(home string, env func(string) string) string {
	if dir := env("HF_HUB_CACHE"); dir != "" {
		return dir
	}
	if dir := env("HF_HOME"); dir != "" {
		return filepath.Join(dir, "hub")
	}
	if dir := env("XDG_CACHE_HOME"); dir != "" {
		return filepath.Join(dir, "huggingface", "hub")
	}
	return filepath.Join(home, ".cache", "huggingface", "hub")
}

// huggingFaceSnapshots is each model repository's current folder in the
// cache: the revision its main branch was at, or the only one there.
func huggingFaceSnapshots(cache string) []string {
	repos, _ := filepath.Glob(filepath.Join(cache, "models--*"))
	var out []string
	for _, repo := range repos {
		snapshots := filepath.Join(repo, "snapshots")
		if rev, err := os.ReadFile(filepath.Join(repo, "refs", "main")); err == nil {
			if dir := filepath.Join(snapshots, filepath.Base(strings.TrimSpace(string(rev)))); mlxmodel.Is(dir) {
				out = append(out, dir)
				continue
			}
		}
		entries, _ := os.ReadDir(snapshots)
		if len(entries) == 1 && entries[0].Type()&fs.ModeSymlink == 0 {
			out = append(out, filepath.Join(snapshots, entries[0].Name()))
		}
	}
	return out
}
