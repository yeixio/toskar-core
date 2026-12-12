package models

import (
	"github.com/yeixio/toskar-core/internal/taxonomy"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// CatalogEntry is a model in the curated manifest.
type CatalogEntry struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Summary     string `json:"summary,omitempty"`
	Family      string `json:"family,omitempty"`
	Variant     string `json:"variant,omitempty"`
	Parameters  string `json:"parameters,omitempty"`
	// ActiveParameters is a mixture-of-experts model's parameters used for
	// each token, such as 3.6B of gpt-oss-20b's 21B (#1140). Its cache and
	// its speed follow these: each token reads only the experts it picks.
	// Empty is a dense model, which uses all of Parameters.
	ActiveParameters  string `json:"active_parameters,omitempty"`
	SizeBytes         uint64 `json:"size_bytes,omitempty"`
	MemoryNeededBytes uint64 `json:"memory_needed_bytes,omitempty"`
	// LazyBytes is the part of the file llama.cpp reads from disk as it
	// needs it instead of holding in memory, such as Qwen4's n-gram table
	// (per_layer_token_embd). It counts toward the download, not the fit.
	LazyBytes    uint64                      `json:"lazy_bytes,omitempty"`
	Context      int                         `json:"context,omitempty"`
	Capabilities contracts.ModelCapabilities `json:"capabilities"`
	Source       contracts.ModelSource       `json:"source"`
	// NoSystemRole marks a model whose chat template has no system role,
	// such as Gemma's: Toskar's instructions go in the first user message,
	// marked as instructions, instead of a system message.
	NoSystemRole bool `json:"no_system_role,omitempty"`
	// Projector is a vision model's image encoder (llama.cpp's mmproj),
	// downloaded with it. Without it the model reads text only (#191).
	Projector *ModelFile `json:"projector,omitempty"`
	// Draft is a small model of the same family, downloaded with it, that
	// guesses ahead for it to check: the same answers, faster (#835).
	Draft *ModelFile `json:"draft,omitempty"`
	// Parts are a model split into several files (-00001-of-00003.gguf),
	// after the first, which is Source (#1529). They're downloaded into one
	// folder, and llama.cpp opens the first and reads the rest beside it.
	Parts            []ModelFile `json:"parts,omitempty"`
	Purpose          []string    `json:"purpose,omitempty"`
	Tags             []string    `json:"tags,omitempty"`
	Runtime          []string    `json:"runtime,omitempty"`
	RecommendedRoles []string    `json:"recommended_roles,omitempty"`
	Dynamic          bool        `json:"dynamic,omitempty"`
	// HeaderRead marks a dynamic entry whose installed file's header Core
	// has read for what its address didn't say: family, window, size, and
	// whether it calls tools or thinks. The header is read once.
	HeaderRead bool `json:"header_read,omitempty"`
	// SupportRole marks an embedding, reranker, or classifier model.
	SupportRole string `json:"support_role,omitempty"`
	// Training is set when the model can be specialized with LoRA training.
	Training *TrainingInfo `json:"training,omitempty"`
	// Languages are how well the model writes each language it has a level
	// for (multilingual spec §13–14), with confidence and sources.
	Languages []contracts.LanguageCapability `json:"languages,omitempty"`
	// Generation is the model's release in its family, such as 2.5 in qwen
	// (#593). Supersedes names the entries of the same family that this one
	// replaces, size for size.
	Generation string   `json:"generation,omitempty"`
	Supersedes []string `json:"supersedes,omitempty"`
	// License is what the model's license allows, checked by hand (#593).
	// Every curated entry has one; a dynamic entry may not.
	License *contracts.ModelLicense `json:"license,omitempty"`
	// Profile is what the model does, for browsing the store (#593),
	// checked against categories.json.
	taxonomy.Profile
	// Thinking "when_asked" is a model that thinks before it answers but
	// answers first unless the turn asks it to think (#593): a long think
	// leaves a small model's window no room for the answer. Empty leaves
	// the model as its chat template makes it.
	Thinking string `json:"thinking,omitempty"`
	// FullAttentionInterval is for a model whose layers are mostly
	// recurrent (linear attention) and keep a fixed state, with every Nth
	// a full attention layer that keeps a cache for the whole window, as in
	// Qwen 3.5 and 3.8 (4; #962). Its cache costs 1/N of a model's of its
	// size, so a long window fits. 0 or 1 is every layer.
	FullAttentionInterval int `json:"full_attention_interval,omitempty"`
}

// ThinkingWhenAsked is CatalogEntry.Thinking for a model that answers
// without thinking unless the turn asks it to.
const ThinkingWhenAsked = "when_asked"

// Supporting reports an embedding, reranker, or classifier model. It serves
// Yggdrasil and never chats, so it is never recommended for chat.
func (e CatalogEntry) Supporting() bool { return e.SupportRole != "" }

// chatEntries leaves supporting models out.
func chatEntries(list []CatalogEntry) []CatalogEntry {
	out := make([]CatalogEntry, 0, len(list))
	for _, e := range list {
		if !e.Supporting() {
			out = append(out, e)
		}
	}
	return out
}

// ModelFile is a file a model needs besides its weights.
type ModelFile struct {
	URL       string `json:"url"`
	SHA256    string `json:"sha256,omitempty"`
	SizeBytes uint64 `json:"size_bytes,omitempty"`
}

// TrainingInfo describes the trainable weights behind a catalog GGUF.
type TrainingInfo struct {
	// BaseRepo is the Hugging Face repository the GGUF was converted from.
	// LoRA training reads these weights; the adapter then applies to the GGUF.
	BaseRepo string `json:"base_repo"`
	// QuantizedRepo is a 4-bit MLX copy of the same weights, used for QLoRA.
	QuantizedRepo  string `json:"quantized_repo,omitempty"`
	Architecture   string `json:"architecture"`
	License        string `json:"license"`
	LicenseNote    string `json:"license_note,omitempty"`
	HiddenSize     int    `json:"hidden_size"`
	Layers         int    `json:"layers"`
	VocabSize      int    `json:"vocab_size"`
	BaseBytes      uint64 `json:"base_bytes"`
	QuantizedBytes uint64 `json:"quantized_bytes,omitempty"`
}

// PurposePreset describes a use-case preset.
type PurposePreset struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	PreferredModels []string `json:"preferred_models"`
}

// DownloadState tracks an in-progress download.
type DownloadState struct {
	ID              string
	ModelID         string
	Status          string
	BytesDownloaded uint64
	BytesTotal      uint64
	TempPath        string
	Error           string
}
