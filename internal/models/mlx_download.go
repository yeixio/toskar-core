package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Downloading models in Apple's MLX format (#1709). One is a repository of
// files, so its link is the repository's page, its Source.URL that page, and
// its Parts every file. They download beside the models folder's own and
// move into <id>.mlx together, once all are here and checked.

// isMLX reports a model in Apple's MLX format.
func (e CatalogEntry) isMLX() bool { return e.Source.Format == "mlx" }

// mlxRepo reads the MLX model behind a repository's page, and refuses one
// that can't run on this computer, before anything downloads.
func (m *Manager) mlxRepo(ctx context.Context, src string) (hfclient.MLXRepo, error) {
	if m.ResolveMLX == nil {
		return hfclient.MLXRepo{}, errLink()
	}
	repo, err := m.ResolveMLX(ctx, src)
	switch {
	case errors.Is(err, hfclient.ErrNotMLX):
		return repo, contracts.Errorf("MLX_NOT_IN_REPO", nil, "%v; link to one of its .gguf files instead", err)
	case errors.Is(err, mlxmodel.ErrOwnCode):
		return repo, contracts.Errorf("MODEL_FILE_INVALID", map[string]any{"detail": err.Error()}, "this isn't a model Toskar can use: %v", err)
	case err != nil:
		return repo, contracts.Errorf("MODEL_REPO_UNREADABLE", nil, "Toskar couldn't read this repository: %v", err)
	}
	if why := m.mlxUnsupported(repo.Details.Architecture); why != "" {
		return repo, contracts.Errorf(why, map[string]any{"architecture": repo.Details.Architecture},
			"this MLX model can't run here (%s, %s)", why, repo.Details.Architecture)
	}
	return repo, nil
}

// mlxID is a model ID from a repository's name, never one the same model as
// a GGUF file would get.
func mlxID(name string) string {
	id := deriveIDFromURL("", name, "")
	if !strings.Contains(id, "mlx") {
		id += "-mlx"
	}
	return id
}

func (m *Manager) installMLX(ctx context.Context, req contracts.InstallFromURLRequest, src string, wait bool) (string, error) {
	repo, err := m.mlxRepo(ctx, src)
	if err != nil {
		return "", err
	}
	// The ID names a folder.
	id := deriveIDFromURL("", req.ID, "")
	if id == "" {
		id = mlxID(repo.Name)
	}
	page, _, _ := hfclient.ParseRepoURL(src)
	entry := CatalogEntry{
		ID:          id,
		DisplayName: strings.TrimSpace(req.DisplayName),
		Summary:     "Installed from Hugging Face browse",
		Family:      repo.Details.Architecture,
		Variant:     repo.Details.Quantization,
		Parameters:  mlxmodel.SizeLabel(repo.Name),
		Context:     int(min(repo.Details.ContextLength, 1<<31-1)),
		Source:      contracts.ModelSource{URL: hfclient.RepoURL(page), Format: "mlx"},
		Purpose:     []string{"general", "assistant"},
		Tags:        req.Tags,
		Runtime:     []string{"mlx"},
		Dynamic:     true,
	}
	if entry.DisplayName == "" {
		entry.DisplayName = repo.Name
	}
	if len(entry.Tags) == 0 {
		entry.Tags = []string{"general"}
	}
	for _, f := range repo.Files {
		entry.Parts = append(entry.Parts, ModelFile{URL: f.URL, SHA256: f.SHA256, SizeBytes: f.Size})
		entry.SizeBytes += f.Size
	}
	entry.MemoryNeededBytes = estimateMemory(entry.SizeBytes)
	m.catalog.Upsert(entry)
	if err := m.storage.UpsertCatalogEntry(ctx, entry); err != nil {
		return "", err
	}
	return id, m.Install(ctx, id, wait)
}

func (m *Manager) previewMLX(ctx context.Context, src string) (URLPreview, error) {
	repo, err := m.mlxRepo(ctx, src)
	if err != nil {
		return URLPreview{}, err
	}
	p := URLPreview{ModelID: mlxID(repo.Name), Filename: repo.Name, Format: "mlx"}
	var weights uint64
	for _, f := range repo.Files {
		p.SizeBytes += f.Size
		if strings.HasSuffix(f.Path, ".safetensors") {
			weights += f.Size
		}
	}
	m.previewHere(ctx, &p, func(f FoundModel) bool {
		return f.Format == "mlx" && f.SizeBytes == weights && strings.EqualFold(f.Name, repo.Name)
	})
	return p, nil
}

// fetchMLX downloads an MLX model's files and puts them in place together.
// It returns the model's folder and size.
func (d *Downloader) fetchMLX(ctx, dctx context.Context, entry CatalogEntry, need uint64) (string, uint64, error) {
	dir, tmp := d.storage.MLXDir(entry.ID), d.storage.MLXTempDir(entry.ID)
	// A folder already there is this model when another Toskar sharing the
	// models folder put it there (#1395). Anything else isn't replaced.
	if _, err := os.Lstat(dir); err == nil {
		if n, ok := sameParts(dir, entry.Parts); ok {
			return dir, n, nil
		}
		return "", 0, fmt.Errorf("there's already something else at %s; move it away first", dir)
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", 0, err
	}
	var done uint64
	for _, part := range entry.Parts {
		name := partName(part.URL)
		if !mlxmodel.Needed(name) {
			return "", 0, fmt.Errorf("%q isn't a model's file", name)
		}
		to := filepath.Join(tmp, name)
		// A file an earlier try finished isn't downloaded again.
		if part.SHA256 != "" {
			if n, ok := fileHasSum(to, part.SHA256); ok {
				done += n
				d.emitProgress(entry.ID, "", done, need)
				continue
			}
		}
		if part.SHA256 == "" {
			// Nothing would tell that half a small file is an older one's.
			_ = os.Remove(to + ".part")
		}
		_, n, err := d.fetchAny(ctx, dctx, entry.ID, part.URL, part.SHA256, to+".part", to, done, need)
		if err != nil {
			return "", 0, err
		}
		done += n
	}
	if err := keepOnly(tmp, entry.Parts); err != nil {
		return "", 0, err
	}
	if _, err := mlxmodel.Inspect(tmp); err != nil {
		return "", 0, contracts.Errorf("MODEL_FILE_INVALID", map[string]any{"detail": err.Error()}, "this isn't a model Toskar can use: %v", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", 0, err
	}
	return dir, done, nil
}

// keepOnly removes files an earlier try left in dir that aren't parts, as
// after the repository changed: mlx-lm loads every weights file it finds.
func keepOnly(dir string, parts []ModelFile) error {
	wanted := map[string]bool{}
	for _, p := range parts {
		wanted[partName(p.URL)] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !wanted[e.Name()] {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// sameParts reports a folder that has every part, by checksum where there
// is one, and their size.
func sameParts(dir string, parts []ModelFile) (size uint64, ok bool) {
	for _, p := range parts {
		at := filepath.Join(dir, partName(p.URL))
		if p.SHA256 != "" {
			n, ok := fileHasSum(at, p.SHA256)
			if !ok {
				return 0, false
			}
			size += n
			continue
		}
		st, err := os.Stat(at)
		if err != nil || !st.Mode().IsRegular() || (p.SizeBytes > 0 && uint64(st.Size()) != p.SizeBytes) {
			return 0, false
		}
		size += uint64(st.Size())
	}
	return size, len(parts) > 0
}

// fileHasSum reports a file whose SHA-256 is sum, and its size.
func fileHasSum(path, sum string) (uint64, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return 0, false
	}
	h := sha256.New()
	if err := hashFile(h, path); err != nil {
		return 0, false
	}
	return uint64(st.Size()), strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sum)
}
