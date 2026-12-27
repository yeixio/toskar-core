package models

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Manager coordinates catalog, downloads, and installed state.
type Manager struct {
	catalog    *Catalog
	storage    *Storage
	downloader *Downloader
	bus        *events.Bus
	presets    []PurposePreset

	// Resolve, when set, reads the repository behind a download address:
	// the model file's size and SHA-256, and a vision model's projector, or
	// nil (#191). An error leaves the install as it was asked for.
	Resolve func(ctx context.Context, sourceURL string) (ModelFile, *ModelFile, error)
	// ResolveMLX reads the MLX model behind a repository's page (#1709):
	// hfclient.ErrNotMLX when it has none. Nil can't download MLX models.
	ResolveMLX func(ctx context.Context, repoURL string) (hfclient.MLXRepo, error)
	// FreeDisk is the space left on a folder's volume, for a download's
	// preview (#611); nil leaves it unknown.
	FreeDisk func(path string) (uint64, error)
	// MLXUnavailable is why models in Apple's MLX format (#72) can't run on
	// this computer, as an error code, or empty when they can. Unset, they
	// need a Mac.
	MLXUnavailable func() string
	// Home is the folder FindOtherApps looks in; empty is the user's.
	Home string

	mu          sync.Mutex
	downloading map[string]struct{}
	thinkers    thinksCache
}

// NewManager constructs a model manager.
func NewManager(catalog *Catalog, storage *Storage, downloader *Downloader, bus *events.Bus) *Manager {
	return &Manager{
		catalog:     catalog,
		storage:     storage,
		downloader:  downloader,
		bus:         bus,
		downloading: make(map[string]struct{}),
	}
}

// SetPresets attaches purpose presets for recommendation ordering.
func (m *Manager) SetPresets(presets []PurposePreset) {
	m.presets = presets
}

// Presets returns purpose presets.
func (m *Manager) Presets() []PurposePreset { return m.presets }

// Catalog returns the underlying catalog.
func (m *Manager) Catalog() *Catalog { return m.catalog }

// Storage returns persistence helpers.
func (m *Manager) Storage() *Storage { return m.storage }

// SyncDynamic merges DB catalog rows into the in-memory catalog (HF installs).
func (m *Manager) SyncDynamic(ctx context.Context) {
	entries, err := m.storage.ListDynamicCatalog(ctx)
	if err != nil {
		return
	}
	for _, e := range entries {
		if _, ok := m.catalog.Get(e.ID); ok && !e.Dynamic {
			continue
		}
		m.catalog.Upsert(e)
	}
}

// List returns catalog models with installation status.
func (m *Manager) List(ctx context.Context) ([]contracts.Model, error) {
	m.SyncDynamic(ctx)
	installed, err := m.storage.ListInstalled(ctx)
	if err != nil {
		return nil, err
	}
	lastUsed, _ := m.storage.ListLastUsed(ctx)
	entries := m.catalog.List()
	newer := Newer(entries)
	var out []contracts.Model
	for _, e := range entries {
		path, ok := installed[e.ID]
		e.Capabilities.Thinks = m.thinks(e, path)
		e.Capabilities.AnswersFirst = e.Thinking == ThinkingWhenAsked
		status := "available"
		if m.isDownloading(e.ID) {
			status = "downloading"
		} else if ok {
			status = "installed"
		}
		model := m.storage.ToContract(e, ok, status)
		// An installed model with a newer one in its line that isn't
		// installed says which (#593).
		if next, has := newer[e.ID]; ok && has {
			if _, got := installed[next]; !got {
				model.Newer = next
			}
		}
		if t, ok := lastUsed[e.ID]; ok {
			tt := t
			model.LastUsedAt = &tt
		}
		out = append(out, model)
	}
	return out, nil
}

// Recommend wraps the recommendation engine with presets.
func (m *Manager) Recommend(ctx context.Context, purpose string, hw contracts.HardwareInventory, community map[string]CommunitySignal) (contracts.Recommendation, error) {
	in := RecommendInput{Purpose: purpose, Hardware: hw, Community: community}
	rec, err := Recommend(m.catalog, in)
	if len(m.presets) > 0 {
		rec, err = RecommendWithPresets(m.catalog, m.presets, in)
	}
	if err != nil {
		return rec, err
	}
	// A recommended model already here says so, and isn't counted as a
	// download.
	for i, model := range rec.Models {
		if installed, _, _ := m.storage.IsInstalled(ctx, model.ID); installed {
			rec.Models[i].Installed = true
			rec.StorageBytes -= min(rec.StorageBytes, model.SizeBytes)
		}
	}
	return rec, nil
}

// Fit builds hardware fit + winners for a node.
func (m *Manager) Fit(hw contracts.HardwareInventory, nodeID, nodeName string, opts FitOptions) contracts.ModelsFitResponse {
	return BuildFitResponse(m.catalog, hw, nodeID, nodeName, m.presets, opts)
}

// Install starts downloading a model by ID.
// When wait is true, the call blocks until the download finishes or ctx is cancelled.
func (m *Manager) Install(ctx context.Context, modelID string, wait bool) error {
	entry, ok := m.catalog.Get(modelID)
	if !ok {
		m.SyncDynamic(ctx)
		entry, ok = m.catalog.Get(modelID)
	}
	if !ok {
		return fmt.Errorf("model %q not in catalog", modelID)
	}
	if installed, _, err := m.storage.IsInstalled(ctx, modelID); err != nil {
		return err
	} else if installed && m.hasFiles(entry) {
		m.readHeader(ctx, modelID)
		return nil
	}
	if err := m.storage.UpsertCatalogEntry(ctx, entry); err != nil {
		return err
	}
	m.mu.Lock()
	if _, ok := m.downloading[modelID]; ok {
		m.mu.Unlock()
		if !wait {
			return nil
		}
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
				if !m.isDownloading(modelID) {
					if installed, _, _ := m.storage.IsInstalled(ctx, modelID); installed && m.hasFiles(entry) {
						return nil
					}
					return fmt.Errorf("download of %q ended without installing", modelID)
				}
			}
		}
	}
	m.downloading[modelID] = struct{}{}
	m.mu.Unlock()

	if wait {
		defer func() {
			m.mu.Lock()
			delete(m.downloading, modelID)
			m.mu.Unlock()
		}()
		if err := m.downloader.Download(ctx, entry); err != nil {
			return err
		}
		m.readHeader(ctx, modelID)
		return nil
	}

	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.downloading, modelID)
			m.mu.Unlock()
		}()
		if m.downloader.Download(context.Background(), entry) == nil {
			m.readHeader(context.Background(), modelID)
		}
	}()
	return nil
}

var nonID = regexp.MustCompile(`[^a-z0-9-]+`)

var splitSuffix = regexp.MustCompile(`-\d{5}-of-\d{5}$`)

// errLink is an address that isn't a model's.
func errLink() error {
	return contracts.Errorf("MODEL_LINK_UNSUPPORTED", nil, "this link isn't to a .gguf file or a Hugging Face model repository")
}

// InstallFromURL registers a dynamic catalog entry and starts download.
func (m *Manager) InstallFromURL(ctx context.Context, req contracts.InstallFromURLRequest, wait bool) (string, error) {
	src := strings.TrimSpace(req.SourceURL)
	if src == "" {
		return "", fmt.Errorf("source_url required")
	}
	if _, _, ok := hfclient.ParseRepoURL(src); ok {
		return m.installMLX(ctx, req, src, wait)
	}
	if !strings.Contains(strings.ToLower(src), ".gguf") {
		return "", errLink()
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = deriveIDFromURL(src, req.Filename, req.Variant)
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" {
		name = id
	}
	filename := req.Filename
	if filename == "" {
		if u, err := url.Parse(src); err == nil {
			filename = path.Base(u.Path)
		}
	}
	entry := CatalogEntry{
		ID:                id,
		DisplayName:       name,
		Summary:           "Installed from Hugging Face browse",
		Variant:           req.Variant,
		Parameters:        req.Parameters,
		SizeBytes:         req.SizeBytes,
		MemoryNeededBytes: estimateMemory(req.SizeBytes),
		Capabilities:      contracts.ModelCapabilities{},
		Source:            contracts.ModelSource{URL: src, Format: "gguf"},
		Purpose:           []string{"general", "assistant"},
		Tags:              req.Tags,
		Runtime:           []string{"llamacpp"},
		Dynamic:           true,
	}
	if len(entry.Tags) == 0 {
		entry.Tags = []string{"general"}
	}
	// A model split into files: the first's address names the rest (#1529).
	for _, part := range SplitParts(src) {
		entry.Parts = append(entry.Parts, ModelFile{URL: part})
	}
	m.resolveFiles(ctx, &entry)
	m.catalog.Upsert(entry)
	if err := m.storage.UpsertCatalogEntry(ctx, entry); err != nil {
		return "", err
	}
	_ = filename
	if err := m.Install(ctx, id, wait); err != nil {
		return id, err
	}
	return id, nil
}

// ReadHeaders reads, once, the header of each installed model added from an
// address before Core read it there, so one that calls tools says so.
func (m *Manager) ReadHeaders(ctx context.Context) {
	for _, e := range m.catalog.List() {
		if e.Dynamic && !e.HeaderRead {
			m.readHeader(ctx, e.ID)
		}
	}
}

// readHeader fills what a model installed from an address lacks from its
// file's header: family, window, size, and whether it calls tools or
// thinks. What the catalog or the request set stays; a curated entry is
// left alone. Only the header is read, never the whole file.
func (m *Manager) readHeader(ctx context.Context, modelID string) {
	e, ok := m.catalog.Get(modelID)
	if !ok || !e.Dynamic || e.HeaderRead {
		return
	}
	installed, path, err := m.storage.IsInstalled(ctx, modelID)
	if err != nil || !installed {
		return
	}
	d, err := inspectModel(path)
	if err != nil {
		return
	}
	if e.Family == "" {
		e.Family = d.Architecture
	}
	if e.Context == 0 {
		e.Context = int(min(d.ContextLength, 1<<31-1))
	}
	if e.Parameters == "" {
		e.Parameters = headerParameters(d)
	}
	e.Capabilities.ToolCalling = e.Capabilities.ToolCalling || d.Tools
	e.Capabilities.Thinks = e.Capabilities.Thinks || d.Thinks
	e.HeaderRead = true
	if err := m.storage.UpsertCatalogEntry(ctx, e); err != nil {
		return
	}
	m.catalog.Upsert(e)
}

// resolveFiles fills in what the repository says about a model installed
// from an address: its size and SHA-256, and the projector that lets a
// vision model see pictures.
func (m *Manager) resolveFiles(ctx context.Context, entry *CatalogEntry) {
	if m.Resolve == nil {
		return
	}
	model, projector, err := m.Resolve(ctx, entry.Source.URL)
	if err != nil {
		return
	}
	if entry.Source.SHA256 == "" {
		entry.Source.SHA256 = model.SHA256
	}
	if model.SizeBytes > 0 {
		entry.SizeBytes = model.SizeBytes
	}
	// Each later part of a split model, its checksum and size too.
	for i := range entry.Parts {
		part, _, err := m.Resolve(ctx, entry.Parts[i].URL)
		if err != nil {
			continue
		}
		entry.Parts[i].SHA256, entry.Parts[i].SizeBytes = part.SHA256, part.SizeBytes
		if model.SizeBytes > 0 {
			entry.SizeBytes += part.SizeBytes
		}
	}
	if projector != nil {
		entry.Projector = projector
		entry.Capabilities.Vision = true
		entry.SizeBytes += projector.SizeBytes
		if !slices.Contains(entry.Tags, "vision") {
			entry.Tags = append(entry.Tags, "vision")
		}
	}
	entry.MemoryNeededBytes = estimateMemory(entry.SizeBytes)
}

func deriveIDFromURL(src, filename, variant string) string {
	base := filename
	if base == "" {
		if u, err := url.Parse(src); err == nil {
			base = path.Base(u.Path)
		}
	}
	base = strings.TrimSuffix(strings.ToLower(base), ".gguf")
	// A split model's first part names the model, not the part (#1529).
	base = splitSuffix.ReplaceAllString(base, "")
	if variant != "" {
		base = base + "-" + strings.ToLower(variant)
	}
	base = strings.ReplaceAll(base, "_", "-")
	base = nonID.ReplaceAllString(base, "-")
	for strings.Contains(base, "--") {
		base = strings.ReplaceAll(base, "--", "-")
	}
	return strings.Trim(base, "-")
}

func estimateMemory(sizeBytes uint64) uint64 {
	if sizeBytes == 0 {
		return 4 * 1024 * 1024 * 1024
	}
	return sizeBytes * 2
}

// Delete removes an installed model.
func (m *Manager) Delete(ctx context.Context, modelID string) error {
	m.downloader.Cancel(modelID)
	return m.storage.DeleteInstalled(ctx, modelID)
}

// Path returns the on-disk path for an installed model.
func (m *Manager) Path(ctx context.Context, modelID string) (string, error) {
	ok, path, err := m.storage.IsInstalled(ctx, modelID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", contracts.Errorf("MODEL_NOT_INSTALLED", map[string]any{"model_id": modelID}, "model %q not installed", modelID)
	}
	return path, nil
}

// InstalledFile is an installed model's recorded checksum, empty until it
// has been worked out, and its size.
func (m *Manager) InstalledFile(ctx context.Context, modelID string) (string, uint64, error) {
	return m.storage.InstalledFile(ctx, modelID)
}

// ProjectorPath returns an installed vision model's projector, or "" when
// the model has none here, so it reads text only.
func (m *Manager) ProjectorPath(modelID string) string {
	entry, ok := m.catalog.Get(modelID)
	if !ok || entry.Projector == nil || !m.storage.HasProjector(modelID) {
		return ""
	}
	return m.storage.ProjectorPath(modelID)
}

// DraftPath returns an installed model's draft, or "" when it has none
// here.
func (m *Manager) DraftPath(modelID string) string {
	entry, ok := m.catalog.Get(modelID)
	if !ok || entry.Draft == nil || !m.storage.HasDraft(modelID) {
		return ""
	}
	return m.storage.DraftPath(modelID)
}

// hasFiles reports that the files a model needs besides its weights, its
// projector and draft, are here.
func (m *Manager) hasFiles(entry CatalogEntry) bool {
	return (entry.Projector == nil || m.storage.HasProjector(entry.ID)) &&
		(entry.Draft == nil || m.storage.HasDraft(entry.ID))
}

// SeesImages reports an installed model that can see pictures here: a vision
// model with its projector.
func (m *Manager) SeesImages(modelID string) bool {
	return m.ProjectorPath(modelID) != ""
}

// NoSystemRole reports a model whose chat template has no system role: one
// the catalog marks, or a Gemma model installed from Hugging Face.
func (m *Manager) NoSystemRole(modelID string) bool {
	entry, ok := m.catalog.Get(modelID)
	if ok && entry.NoSystemRole {
		return true
	}
	name := strings.ToLower(modelID + " " + entry.Family)
	return strings.Contains(name, "gemma")
}

// StubModelID is the fake model used when TOSKAR_STUB_INFERENCE is enabled.
const StubModelID = "stub-team"

// EnsureStubModel registers and marks a tiny placeholder model as installed.
// Used by Docker cluster e2e so Team chat can run without downloading a GGUF.
func (m *Manager) EnsureStubModel(ctx context.Context) error {
	entry := CatalogEntry{
		ID:                StubModelID,
		DisplayName:       "Stub Team Model",
		Summary:           "CI/e2e placeholder — not a real GGUF",
		Family:            "stub",
		Variant:           "e2e",
		SizeBytes:         4,
		MemoryNeededBytes: 1,
		Context:           2048,
		// The stub says whatever a test scripts, including tool calls.
		Capabilities: contracts.ModelCapabilities{ToolCalling: true, ToolCallSupport: "compatible"},
		Purpose:      []string{"coding", "general"},
		Runtime:      []string{"llamacpp"},
		Dynamic:      true,
	}
	m.catalog.Upsert(entry)
	if err := m.storage.UpsertCatalogEntry(ctx, entry); err != nil {
		return err
	}
	path := m.storage.ModelPath(StubModelID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte("stub"), 0o644); err != nil {
		return err
	}
	return m.storage.MarkInstalled(ctx, StubModelID, path, "stub", 4)
}

// TouchLastUsed records activity for lifecycle and Installed tab.
func (m *Manager) TouchLastUsed(ctx context.Context, modelID string) {
	if entry, ok := m.catalog.Get(modelID); ok {
		_ = m.storage.UpsertCatalogEntry(ctx, entry)
	}
	_ = m.storage.TouchLastUsed(ctx, modelID, time.Now().UTC())
}

// Get returns a single model.
func (m *Manager) Get(ctx context.Context, modelID string) (contracts.Model, error) {
	m.SyncDynamic(ctx)
	entry, ok := m.catalog.Get(modelID)
	if !ok {
		return contracts.Model{}, fmt.Errorf("model %q not found", modelID)
	}
	installed, _, err := m.storage.IsInstalled(ctx, modelID)
	if err != nil {
		return contracts.Model{}, err
	}
	status := "available"
	if m.isDownloading(modelID) {
		status = "downloading"
	} else if installed {
		status = "installed"
	}
	return m.storage.ToContract(entry, installed, status), nil
}

func (m *Manager) isDownloading(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.downloading[id]
	return ok
}
