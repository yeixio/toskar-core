package contracts

import "time"

// StoreModel is a model on a shelf of the model store (#593): where it can be
// installed from, what people on Hugging Face make of it, and how it fits this
// computer.
type StoreModel struct {
	BrowseModel
	Likes     int       `json:"likes,omitempty"`
	CreatedAt time.Time `json:"created_at,omitzero"`
	// License is the license Hugging Face lists, such as apache-2.0, or empty.
	License string `json:"license,omitempty"`
	// Commercial is whether a business may use it: CommercialYes,
	// CommercialLimited, or CommercialNo, from the catalog's checked license
	// or from a license Hugging Face lists that says. Empty is unknown
	// (#593, contract 1.102).
	Commercial string `json:"commercial,omitempty"`
	// LicenseKind is LicenseFree or LicenseConditions, or empty when the
	// license is unknown.
	LicenseKind string `json:"license_kind,omitempty"`
	// DetailsURL is the model's page.
	DetailsURL string    `json:"details_url,omitempty"`
	Fit        *ModelFit `json:"fit,omitempty"`
	// CatalogID is its entry in Toskar's catalog, which has been tested with
	// Toskar and installs by that ID. Empty for everything else.
	CatalogID string `json:"catalog_id,omitempty"`
	Installed bool   `json:"installed,omitempty"`
}

// StoreShelf is a row of the store. ID says what it's for: picks, popular, top_rated,
// new, everyday, code, sees, uncensored, small, or tested; others may be added.
type StoreShelf struct {
	ID     string       `json:"id"`
	Models []StoreModel `json:"models"`
}

// ModelStore is the store's front page. Live says Hugging Face answered: when
// it didn't, only models Toskar already knows are there.
type ModelStore struct {
	Shelves []StoreShelf `json:"shelves"`
	Live    bool         `json:"live"`
}

// QualityScore is how many cases a set passed.
type QualityScore struct {
	Passed int `json:"passed"`
	Of     int `json:"of"`
}

// QualityResult is one model, on one computer, on one date, as measured.
type QualityResult struct {
	Model         string                  `json:"model"`
	Name          string                  `json:"name"`
	Date          string                  `json:"date"`
	Hardware      string                  `json:"hardware"`
	MethodVersion int                     `json:"method_version"`
	Submitted     bool                    `json:"submitted,omitempty"`
	SubmittedBy   string                  `json:"submitted_by,omitempty"`
	Source        string                  `json:"source,omitempty"`
	Scores        map[string]QualityScore `json:"scores"`
	// Areas are how many cases it passed of each thing the Quality and
	// Reasoning sets ask for, such as lookup or math (#1825, contract 1.220).
	Areas              map[string]QualityScore `json:"areas,omitempty"`
	SecondsPerQuestion float64                 `json:"seconds_per_question,omitempty"`
	// Runs is how the model ran on that computer: full, partial, cpu, or no, when
	// the row has no scores; Why says why it's short of full (contract 1.82).
	Runs string `json:"runs,omitempty"`
	Why  string `json:"why,omitempty"`
	// Performance is how the model ran on that computer, for rows measured
	// that way (contract 1.81). It's never part of a score.
	Performance *QualityPerformance `json:"performance,omitempty"`
}

// QualityPerformance is how a model ran, from a long prompt new each run.
type QualityPerformance struct {
	PromptTokens             int     `json:"prompt_tokens"`
	PromptTokensPerSecond    float64 `json:"prompt_tokens_per_second"`
	TokensPerSecond          float64 `json:"tokens_per_second"`
	FirstTokenMs             float64 `json:"first_token_ms"`
	EffectiveTokensPerSecond float64 `json:"effective_tokens_per_second"`
	Backend                  string  `json:"backend,omitempty"`
	GPULayers                int     `json:"gpu_layers"`
	GPULayersTotal           int     `json:"gpu_layers_total"`
	GPUMemoryBytes           uint64  `json:"gpu_memory_bytes,omitempty"`
	ContextWindow            int     `json:"context_window,omitempty"`
	Quantization             string  `json:"quantization,omitempty"`
	// What it ran on in more detail, and the same model at longer windows
	// (contracts 1.89 to 1.91). They were dropped here until 1.220.
	LlamaCpp          string                      `json:"llama_cpp,omitempty"`
	Speculation       string                      `json:"speculation,omitempty"`
	DraftAccepted     float64                     `json:"draft_accepted,omitempty"`
	Devices           []string                    `json:"devices,omitempty"`
	SystemMemoryBytes uint64                      `json:"system_memory_bytes,omitempty"`
	Contexts          []QualityContextPerformance `json:"contexts,omitempty"`
}

// QualityContextPerformance is a model with its window set to Context tokens
// and a prompt filling about three quarters of it (#1066). Runs is no, with
// Why, at a size it doesn't take or that doesn't fit.
type QualityContextPerformance struct {
	Context                  int     `json:"context"`
	Runs                     string  `json:"runs"`
	Why                      string  `json:"why,omitempty"`
	PromptTokens             int     `json:"prompt_tokens,omitempty"`
	PromptTokensPerSecond    float64 `json:"prompt_tokens_per_second,omitempty"`
	TokensPerSecond          float64 `json:"tokens_per_second,omitempty"`
	FirstTokenMs             float64 `json:"first_token_ms,omitempty"`
	EffectiveTokensPerSecond float64 `json:"effective_tokens_per_second,omitempty"`
	GPULayers                int     `json:"gpu_layers,omitempty"`
	GPULayersTotal           int     `json:"gpu_layers_total,omitempty"`
	GPUMemoryBytes           uint64  `json:"gpu_memory_bytes,omitempty"`
	SystemMemoryBytes        uint64  `json:"system_memory_bytes,omitempty"`
}

// QualityResults are Toskar's public quality results (#593). They draw no
// conclusions. Live says they could be read: when not, Results is empty.
type QualityResults struct {
	Live bool `json:"live"`
	// Off says the person turned quality results off in Settings, so
	// nothing was asked for (#1415, contract 1.124).
	Off     bool              `json:"off,omitempty"`
	Note    string            `json:"note,omitempty"`
	Method  string            `json:"method,omitempty"`
	Suites  map[string]string `json:"suites,omitempty"`
	Results []QualityResult   `json:"results"`
}
