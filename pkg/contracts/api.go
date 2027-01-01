package contracts

import (
	"encoding/json"
	"strings"
	"time"
)

// ErrorBody is the standard public API error envelope.
type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// APIError wraps ErrorBody for JSON responses.
type APIError struct {
	Error ErrorBody `json:"error"`
}

// HealthResponse is returned by GET /api/v1/health.
type HealthResponse struct {
	Status  string `json:"status"`
	Product string `json:"product"`
	Version string `json:"version"`
	// Acceleration sums up where the loaded models run: gpu, partial, cpu,
	// cpu_expected, or idle (#317). It never changes Status: a computer
	// without a GPU is healthy.
	Acceleration string `json:"acceleration,omitempty"`
}

// VersionResponse is returned by GET /api/v1/version.
type VersionResponse struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	Product   string `json:"product"`
	License   string `json:"license"`
	Source    string `json:"source"`
	// Contract is the client contract this build speaks (§68).
	Contract ContractInfo `json:"contract"`
}

// CPUInfo describes the host CPU.
type CPUInfo struct {
	Model   string `json:"model"`
	Cores   int    `json:"cores"`
	Threads int    `json:"threads,omitempty"`
}

// MemoryInfo describes system memory.
type MemoryInfo struct {
	TotalBytes     uint64 `json:"total_bytes"`
	AvailableBytes uint64 `json:"available_bytes,omitempty"`
	// Swap is a degraded fallback. It is not added to normal capacity.
	SwapTotalBytes uint64 `json:"swap_total_bytes,omitempty"`
	SwapUsedBytes  uint64 `json:"swap_used_bytes,omitempty"`
}

// DiskInfo describes available disk for models/runtimes.
type DiskInfo struct {
	Path           string `json:"path"`
	TotalBytes     uint64 `json:"total_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}

// Accelerator describes a GPU or other accelerator.
type Accelerator struct {
	ID            string   `json:"id"`
	Vendor        string   `json:"vendor"`
	Model         string   `json:"model"`
	Kind          string   `json:"kind"`
	DedicatedVRAM uint64   `json:"dedicated_vram_bytes,omitempty"`
	UnifiedMemory uint64   `json:"unified_memory_bytes,omitempty"`
	Backends      []string `json:"backends,omitempty"`
}

// HardwareInventory is the full hardware snapshot for a node.
type HardwareInventory struct {
	OS           string        `json:"os"`
	Arch         string        `json:"arch"`
	Hostname     string        `json:"hostname,omitempty"`
	CPU          CPUInfo       `json:"cpu"`
	Memory       MemoryInfo    `json:"memory"`
	Disk         DiskInfo      `json:"disk"`
	Accelerators []Accelerator `json:"accelerators"`
	DetectedAt   time.Time     `json:"detected_at"`
}

// NodeStatus enumerates node liveness.
type NodeStatus string

const (
	NodeStatusOnline  NodeStatus = "online"
	NodeStatusOffline NodeStatus = "offline"
	NodeStatusUnknown NodeStatus = "unknown"
)

// NodeWake is waking a paired computer that sleeps, over the local network.
type NodeWake struct {
	Enabled bool `json:"enabled"`
	// Known is false until the computer has been reached while it was on
	// with a Toskar that says how to wake it.
	Known bool `json:"known"`
	// Ready is "on" when its network card is set to wake it, "off" when it
	// isn't, and "" when its system doesn't say.
	Ready string `json:"ready,omitempty"`
	// Wired is false for a computer on Wi-Fi only, which often can't be
	// woken.
	Wired bool `json:"wired"`
}

// NodePatch changes a paired computer; unset fields stay as they are.
type NodePatch struct {
	WakeWhenNeeded *bool `json:"wake_when_needed,omitempty"`
}

// Node is a cluster member.
type Node struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	OS         string             `json:"os"`
	Arch       string             `json:"arch"`
	Status     NodeStatus         `json:"status"`
	IsLocal    bool               `json:"is_local"`
	Paired     bool               `json:"paired"`
	Hardware   *HardwareInventory `json:"hardware,omitempty"`
	LastSeenAt *time.Time         `json:"last_seen_at,omitempty"`
	Address    string             `json:"address,omitempty"`
	// Training is true while the computer is training an AI, so placement
	// sends work elsewhere when it can (#111).
	Training bool `json:"training,omitempty"`
	// SteppingAside is true while another program, such as a game, is using
	// the computer's graphics card and Toskar leaves it alone, so placement
	// sends work elsewhere when it can (contract 1.163, #1363).
	SteppingAside bool `json:"stepping_aside,omitempty"`
	// Wake is whether Toskar wakes this paired computer when it sleeps
	// and is needed (contract 1.164, #1362).
	Wake *NodeWake `json:"wake,omitempty"`
	// Encryption is how this computer last reached a paired one: "tls", or
	// "plain" when its Toskar predates TLS; empty before it was reached
	// (contract 1.15, #175).
	Encryption string `json:"encryption,omitempty"`
}

// ModelCapabilities describes model features.
type ModelCapabilities struct {
	ToolCalling     bool   `json:"tool_calling"`
	ToolCallSupport string `json:"tool_call_support,omitempty"` // native | compatible | limited | unsupported
	Vision          bool   `json:"vision"`
	Coding          bool   `json:"coding"`
	// Thinks is set for a model that thinks before it answers (#840), such
	// as Qwen 3, DeepSeek R1's distills, or gpt-oss: its answer needs room
	// for the thinking too, and a request can turn the thinking off.
	Thinks bool `json:"thinks,omitempty"`
	// AnswersFirst is set for a model that thinks only when a chat asks it
	// to (#593, contract 1.68), such as Qwen 3.5: a long think leaves a
	// small model's window no room for the answer.
	AnswersFirst bool `json:"answers_first,omitempty"`
}

// LanguageCapability is how well a model writes a language (multilingual
// spec §13–14, §31). Levels are coarse on purpose: they don't imply
// precision the sources don't have. A language a model has no level for is
// unknown, and is left out.
type LanguageCapability struct {
	// Language is a BCP 47 tag, such as "de" or "zh-Hans".
	Language string `json:"language"`
	// Level is "limited", "fair", "good", or "excellent".
	Level string `json:"level"`
	// Confidence in the level: "low", "medium", or "high".
	Confidence string `json:"confidence"`
	// Sources the level comes from: "model_card", "maintainer",
	// "benchmark", "provider", "community", or "local_evaluation".
	Sources []string `json:"sources"`
}

// Language capability levels, confidences, and sources.
var (
	LanguageLevels      = []string{"limited", "fair", "good", "excellent"}
	LanguageConfidences = []string{"low", "medium", "high"}
	LanguageSources     = []string{"model_card", "maintainer", "benchmark", "provider", "community", "local_evaluation"}
)

// ModelSource describes where a model artifact comes from.
type ModelSource struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256,omitempty"`
	Format string `json:"format,omitempty"`
}

// What a business may do with a model under its license (#593).
const (
	// CommercialYes is any use, a business's included.
	CommercialYes = "yes"
	// CommercialLimited is business use within limits, such as Llama's
	// above 700 million monthly users.
	CommercialLimited = "limited"
	// CommercialNo is personal, research, or other non-commercial use only.
	CommercialNo = "no"
)

// The kinds of model in the store, by license (#593).
const (
	// LicenseFree is an open license for any use, a business's included,
	// with nothing to accept or credit.
	LicenseFree = "free"
	// LicenseConditions is free, with terms: a license to accept, limits
	// on business use, credit to give, or non-commercial use only.
	LicenseConditions = "conditions"
)

// ModelLicense is a model's license and what it allows (#593). It's
// checked by hand for every catalog model.
type ModelLicense struct {
	// ID is the license's SPDX identifier where it has one, such as
	// apache-2.0, or its own short name, such as llama3.2.
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// Commercial is CommercialYes, CommercialLimited, or CommercialNo.
	Commercial string `json:"commercial"`
	// Attribution is a license that has apps or published work built with
	// the model credit it, such as "Built with Llama".
	Attribution bool `json:"attribution,omitempty"`
	// Accept is a license the person agrees to before they use the model,
	// such as Gemma's terms or Llama's acceptable use policy.
	Accept bool   `json:"accept,omitempty"`
	Notes  string `json:"notes,omitempty"`
	// Kind is LicenseFree or LicenseConditions, from the fields above.
	Kind string `json:"kind,omitempty"`
	// AcceptedAt is when the person asking accepted its terms in Toskar,
	// for a license to accept; absent before they have (contract 1.103).
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
}

// LicenseAcceptance is someone accepting a model's license terms in
// Toskar (#593, contract 1.103).
type LicenseAcceptance struct {
	ModelID     string    `json:"model_id"`
	LicenseID   string    `json:"license_id"`
	LicenseName string    `json:"license_name"`
	LicenseURL  string    `json:"license_url"`
	PersonID    string    `json:"person_id"`
	PersonName  string    `json:"person_name,omitempty"`
	AcceptedAt  time.Time `json:"accepted_at"`
}

// KindOf says whether the license is free or free with conditions.
func (l ModelLicense) KindOf() string {
	if l.Commercial == CommercialYes && !l.Attribution && !l.Accept {
		return LicenseFree
	}
	return LicenseConditions
}

// ForBusiness says a business may use the model.
func (l ModelLicense) ForBusiness() bool {
	return l.Commercial == CommercialYes || l.Commercial == CommercialLimited
}

// Model is a catalog or installed model.
type Model struct {
	ID           string `json:"id"`
	DisplayName  string `json:"display_name"`
	Summary      string `json:"summary,omitempty"`
	Family       string `json:"family,omitempty"`
	Variant      string `json:"variant,omitempty"`
	Parameters   string `json:"parameters,omitempty"` // e.g. "14B"
	SizeBytes    uint64 `json:"size_bytes,omitempty"`
	MemoryNeeded uint64 `json:"memory_needed_bytes,omitempty"`
	// DownloadBytes is everything an install downloads: the model file and,
	// for one that sees pictures, its vision projector. Every screen shows
	// this one figure as the download (#1343, contract 1.117).
	DownloadBytes uint64            `json:"download_bytes,omitempty"`
	Context       int               `json:"context,omitempty"`
	Capabilities  ModelCapabilities `json:"capabilities"`
	Source        ModelSource       `json:"source,omitempty"`
	Purpose       []string          `json:"purpose,omitempty"`
	Tags          []string          `json:"tags,omitempty"` // coding, general, reasoning, vision, fast, large
	Runtime       []string          `json:"runtime,omitempty"`
	Roles         []string          `json:"recommended_roles,omitempty"`
	Installed     bool              `json:"installed"`
	InstalledOn   []ModelOnNode     `json:"installed_on,omitempty"`
	Status        string            `json:"status,omitempty"` // available|downloading|installed|loading|running|stopping|error
	LastUsedAt    *time.Time        `json:"last_used_at,omitempty"`
	Fit           *ModelFit         `json:"fit,omitempty"`
	Dynamic       bool              `json:"dynamic,omitempty"` // installed from browse-all / URL
	// SupportRole marks a model that serves Yggdrasil instead of chatting:
	// SupportEmbedding, SupportReranker, or SupportClassifier. Empty for chat models.
	SupportRole string `json:"support_role,omitempty"`
	// Languages are how well the model writes each language it has a level
	// for (§13–14, §31), best first.
	Languages []LanguageCapability `json:"languages,omitempty"`
	// License is what the model's license allows, for a catalog model
	// (#593, contract 1.102). Nil is unknown, as for a model added from
	// a link.
	License *ModelLicense `json:"license,omitempty"`
	// PrimaryCategory is what the model does first, for browsing the store,
	// such as chat_coding, retrieval, or creative; uncategorized for a model
	// nobody has checked. Categories are all of them, and Tasks what it
	// does in them, such as code_generation or text_embedding. Input and
	// output modalities are what it takes and gives, such as text and
	// image. None of these says Toskar can run it; Runtime does (#593,
	// contract 1.104).
	PrimaryCategory  string   `json:"primary_category,omitempty"`
	Categories       []string `json:"categories,omitempty"`
	Tasks            []string `json:"tasks,omitempty"`
	InputModalities  []string `json:"input_modalities,omitempty"`
	OutputModalities []string `json:"output_modalities,omitempty"`
	// Speculation is auto or off for a chat model installed on this
	// computer: whether it guesses the next words ahead and checks several
	// at once (#835, contract 1.67). Empty for other models.
	Speculation string `json:"speculation,omitempty"`
	// AlwaysRunning is a chat model installed on this computer that is kept
	// loaded: loaded when Toskar starts and again if it stops, and never
	// unloaded when idle or for a picture (#966, contract 1.94).
	AlwaysRunning bool `json:"always_running,omitempty"`
	// ContextWindow is the window a chat model installed on this computer
	// starts with, in tokens; ContextChoice the size the person chose for
	// it, 0 for Auto; ContextOptions the sizes it can take, up to its own
	// window, with how well it fits at each (#962, contract 1.69).
	ContextWindow  int             `json:"context_window,omitempty"`
	ContextChoice  int             `json:"context_choice,omitempty"`
	ContextOptions []ContextOption `json:"context_options,omitempty"`
	// Slots is how many requests a chat model installed on this computer
	// answers at once, from 1 to 4, so a swarm can run that many agents on
	// it together (#1135, contract 1.88). Each keeps the whole context
	// window. Absent for other models.
	Slots int `json:"slots,omitempty"`
	// Newer is the catalog model that replaces an installed one, size for
	// size, such as Qwen 3.5 4B for Qwen 2.5 3B, when it isn't installed
	// too (#593, contract 1.107).
	Newer string `json:"newer,omitempty"`
}

// ContextOption is a context window a model can take, and how well the model
// fits this computer at it (#962).
type ContextOption struct {
	Tokens int      `json:"tokens"`
	Fit    FitLabel `json:"fit"`
}

// Supporting model roles (spec §61).
const (
	SupportEmbedding  = "embedding"
	SupportReranker   = "reranker"
	SupportClassifier = "classifier"
)

// SupportRoleOf names a supporting model's job, or "" for a chat model. A
// catalog entry says so; a model installed by URL or from Hugging Face is
// recognized by its name, purpose, or tags.
func SupportRoleOf(m Model) string {
	if m.SupportRole != "" {
		return m.SupportRole
	}
	text := strings.ToLower(m.ID + " " + m.DisplayName + " " + strings.Join(m.Purpose, " ") + " " + strings.Join(m.Tags, " "))
	switch {
	case strings.Contains(text, "rerank"):
		return SupportReranker
	case strings.Contains(text, "embed"):
		return SupportEmbedding
	}
	for _, v := range append(append([]string{}, m.Purpose...), m.Tags...) {
		if strings.EqualFold(v, SupportClassifier) {
			return SupportClassifier
		}
	}
	return ""
}

// ModelOnNode records that a model file is present on a computer.
type ModelOnNode struct {
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
}

// FitLabel is a hardware suitability grade for a model on a node.
type FitLabel string

const (
	FitExcellent   FitLabel = "excellent"
	FitGood        FitLabel = "good"
	FitTight       FitLabel = "tight"
	FitHeavy       FitLabel = "heavy"
	FitUnsupported FitLabel = "unsupported"
	// FitTooLarge is the old binary rejection. New estimates use heavy or unsupported.
	FitTooLarge FitLabel = "too_large"
)

// ModelFit describes how well a model fits a node's hardware.
type ModelFit struct {
	ModelID             string   `json:"model_id"`
	NodeID              string   `json:"node_id,omitempty"`
	NodeName            string   `json:"node_name,omitempty"`
	Label               FitLabel `json:"label"`
	ExpectedMemoryBytes uint64   `json:"expected_memory_bytes"`
	Reason              string   `json:"reason,omitempty"`
	EstTokPerSec        float64  `json:"est_tok_per_sec,omitempty"`
	TokPerSecMeasured   bool     `json:"tok_per_sec_measured,omitempty"`
	// TokPerSecPeople is how many people with similar hardware shared the
	// speed EstTokPerSec is the median of; 0 when it's from elsewhere
	// (contract 1.200, #964).
	TokPerSecPeople int `json:"tok_per_sec_people,omitempty"`
	// RuntimeMemoryLowBytes and RuntimeMemoryHighBytes are a conservative range
	// for weights, KV cache, and runtime buffers. They are not the file size alone.
	RuntimeMemoryLowBytes  uint64   `json:"runtime_memory_low_bytes,omitempty"`
	RuntimeMemoryHighBytes uint64   `json:"runtime_memory_high_bytes,omitempty"`
	WeightBytes            uint64   `json:"weight_bytes,omitempty"`
	Quantization           string   `json:"quantization,omitempty"`
	Approximate            bool     `json:"approximate,omitempty"`
	ContextTokens          int      `json:"context_tokens,omitempty"`
	TotalMemoryBytes       uint64   `json:"total_memory_bytes,omitempty"`
	AvailableMemoryBytes   uint64   `json:"available_memory_bytes,omitempty"`
	MemoryKind             string   `json:"memory_kind,omitempty"` // unified | system
	Headroom               float64  `json:"headroom,omitempty"`
	InstallAllowed         bool     `json:"install_allowed"`
	RuntimeWarning         string   `json:"runtime_warning,omitempty"`
	Recommendations        []string `json:"recommendations,omitempty"`
	GPUNote                string   `json:"gpu_note,omitempty"`
	KnownToRun             bool     `json:"known_to_run,omitempty"`
	// Short is what a model is short of when that holds it back: "shared"
	// on Apple silicon, where the graphics may use only part of memory, with
	// NeedBytes what it needs and HaveBytes what the graphics may use
	// (contract 1.46, #751); "graphics" when it needs more than the graphics
	// card has, with HaveBytes the card's memory (#932).
	Short     string `json:"short,omitempty"`
	NeedBytes uint64 `json:"need_bytes,omitempty"`
	HaveBytes uint64 `json:"have_bytes,omitempty"`
}

// CategoryWinner is a recommendation badge for Discover.
type CategoryWinner struct {
	Category string `json:"category"` // best_overall|fastest|best_quality|lowest_memory|coding|general|reasoning|vision
	Label    string `json:"label"`    // human label e.g. "Best coding"
	ModelID  string `json:"model_id"`
	// CommunityChosen is true when community ratings from hardware like
	// this computer's moved this model ahead of the curated first choice.
	CommunityChosen bool `json:"community_chosen,omitempty"`
}

// ModelsFitResponse is returned by GET /models/fit.
type ModelsFitResponse struct {
	NodeID      string           `json:"node_id,omitempty"`
	NodeName    string           `json:"node_name,omitempty"`
	MemoryBytes uint64           `json:"memory_bytes"`
	Fits        []ModelFit       `json:"fits"`
	Winners     []CategoryWinner `json:"winners"`
}

// RunningModelView is a loaded model instance for the Running tab.
type RunningModelView struct {
	ModelID        string     `json:"model_id"`
	DisplayName    string     `json:"display_name"`
	InstanceID     string     `json:"instance_id"`
	NodeID         string     `json:"node_id"`
	NodeName       string     `json:"node_name"`
	Status         string     `json:"status"`
	MemoryBytes    uint64     `json:"memory_bytes,omitempty"`
	Endpoint       string     `json:"endpoint,omitempty"`
	SpeedTokPerSec float64    `json:"speed_tok_per_sec,omitempty"`
	UsedByProfiles []string   `json:"used_by_profiles,omitempty"`
	Accelerator    string     `json:"accelerator,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	// AlwaysRunning is a model kept loaded on its computer (#966, contract
	// 1.96).
	AlwaysRunning bool `json:"always_running,omitempty"`
	// Mode is "embedding" or "reranking" for a supporting model serving
	// knowledge search, and empty for a chat model.
	Mode string `json:"mode,omitempty"`
	// Acceleration is where the model runs, from the runtime's own report;
	// absent when that is not known.
	Acceleration *Acceleration `json:"acceleration,omitempty"`
	// ResidentBytes is the system memory the model's process holds,
	// measured a few seconds ago at most (contract 1.90, #1066), beside
	// MemoryBytes, the catalog's estimate; on Linux, what it allocated,
	// without the model file it maps. Absent when it couldn't be measured.
	ResidentBytes uint64 `json:"resident_bytes,omitempty"`
}

// Acceleration states.
const (
	// AccelerationGPU: every layer is on a GPU.
	AccelerationGPU = "gpu"
	// AccelerationPartial: some layers are on a GPU, the rest on the CPU.
	AccelerationPartial = "partial"
	// AccelerationCPU: on the CPU although this computer has a GPU.
	AccelerationCPU = "cpu"
	// AccelerationCPUExpected: on the CPU, and there is no GPU to use.
	AccelerationCPUExpected = "cpu_expected"
	// AccelerationIdle: no model is loaded (health only).
	AccelerationIdle = "idle"
)

// Acceleration reasons, for a state short of "gpu".
const (
	// AccelerationReasonCPUBuild: the CPU-only runtime build is installed
	// while a GPU build would run here.
	AccelerationReasonCPUBuild = "cpu_build"
	// AccelerationReasonGPUMemory: the model doesn't fit in GPU memory.
	AccelerationReasonGPUMemory = "gpu_memory"
	// AccelerationReasonGPUUnavailable: a GPU build found no GPU it could
	// use, such as without a graphics driver or Vulkan.
	AccelerationReasonGPUUnavailable = "gpu_unavailable"
	// AccelerationReasonNoGPU: this computer has no GPU.
	AccelerationReasonNoGPU = "no_gpu"
)

// Acceleration is where a running model runs (#317).
type Acceleration struct {
	// State is gpu, partial, cpu, or cpu_expected (Acceleration* constants).
	State string `json:"state"`
	// Reason says why for a state short of gpu (AccelerationReason*).
	Reason string `json:"reason,omitempty"`
	// Backend is metal, vulkan, cuda, rocm, sycl, or cpu.
	Backend string `json:"backend"`
	// Devices are the GPUs the model is on.
	Devices         []string `json:"devices,omitempty"`
	LayersOffloaded int      `json:"layers_offloaded"`
	LayersTotal     int      `json:"layers_total"`
	// GPUMemoryBytes is what the model takes on its GPUs.
	GPUMemoryBytes uint64 `json:"gpu_memory_bytes,omitempty"`
}

// GPU setup problems, from GET /api/v1/diagnostics/gpu (#317).
const (
	// GPUProblemVulkanLoader: the Vulkan loader (libvulkan) isn't installed.
	GPUProblemVulkanLoader = "vulkan_loader_missing"
	// GPUProblemVulkanDriver: Vulkan is installed but finds no GPU, such as
	// without Mesa's Vulkan drivers.
	GPUProblemVulkanDriver = "vulkan_driver_missing"
	// GPUProblemRenderAccess: Toskar may not open the card's render device.
	GPUProblemRenderAccess = "render_access_denied"
	// GPUProblemNVIDIADriver: an NVIDIA card without NVIDIA's driver.
	GPUProblemNVIDIADriver = "nvidia_driver_missing"
	// GPUProblemWindowsDriver: a Windows graphics card without its maker's
	// driver, so without Vulkan.
	GPUProblemWindowsDriver = "windows_driver_missing"
	// GPUProblemCPUBuild: the CPU-only llama.cpp is installed where the GPU
	// build would run.
	GPUProblemCPUBuild = "cpu_build"
)

// GPUSetup is what stands between this computer's graphics card and
// Toskar using it: nothing when the GPU is ready or there is none.
type GPUSetup struct {
	// GPU names the card found, or is empty when there is none.
	GPU      string       `json:"gpu,omitempty"`
	Problems []GPUProblem `json:"problems"`
}

// GPUProblem is one missing piece and how to fix it on this computer.
type GPUProblem struct {
	// Code is a GPUProblem* constant.
	Code string `json:"code"`
	// Command fixes it in a terminal, written for this computer (its
	// package manager, its user), when a command can.
	Command string `json:"command,omitempty"`
	// URL is where to get what's missing, such as a driver download.
	URL string `json:"url,omitempty"`
}

// LiveFigures are a computer's live CPU, memory, and GPU figures, now and
// over the last hour and day (#317).
type LiveFigures struct {
	NodeID   string     `json:"node_id"`
	NodeName string     `json:"node_name"`
	Current  LiveSample `json:"current"`
	// Recent are samples every few seconds while a model is loaded (every
	// minute otherwise) over the last hour; Day are per-minute averages
	// over the last day.
	Recent []LiveSample `json:"recent"`
	Day    []LiveSample `json:"day"`
}

// LiveSample is one reading. A figure this computer can't give is left
// out, never reported as 0.
type LiveSample struct {
	At               time.Time   `json:"at"`
	CPUPercent       *float64    `json:"cpu_percent,omitempty"`
	MemoryUsedBytes  *uint64     `json:"memory_used_bytes,omitempty"`
	MemoryTotalBytes *uint64     `json:"memory_total_bytes,omitempty"`
	GPUs             []GPUSample `json:"gpus,omitempty"`
}

// GPUSample is one graphics card's reading. On Apple silicon the GPU shares
// system memory, so its memory figures are the memory the GPU is using.
type GPUSample struct {
	Name             string   `json:"name"`
	BusyPercent      *float64 `json:"busy_percent,omitempty"`
	MemoryUsedBytes  *uint64  `json:"memory_used_bytes,omitempty"`
	MemoryTotalBytes *uint64  `json:"memory_total_bytes,omitempty"`
	TemperatureC     *float64 `json:"temperature_c,omitempty"`
	PowerWatts       *float64 `json:"power_watts,omitempty"`
}

// BrowseModel is a Hugging Face browse-all hit (GGUF filtered).
type BrowseModel struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Summary     string `json:"summary,omitempty"`
	RepoID      string `json:"repo_id"`
	Filename    string `json:"filename"`
	SourceURL   string `json:"source_url"`
	// Format is mlx for a model in Apple's MLX format, whose SourceURL is
	// its repository's page (#1709, contract 1.201); empty for a GGUF file.
	Format     string   `json:"format,omitempty"`
	SizeBytes  uint64   `json:"size_bytes,omitempty"`
	Parameters string   `json:"parameters,omitempty"`
	Variant    string   `json:"variant,omitempty"`
	Downloads  int      `json:"downloads,omitempty"`
	Tags       []string `json:"tags,omitempty"`
}

// InstallFromURLRequest installs a model from a direct GGUF URL
// (browse-all), or an MLX model from its repository's page (#1709).
type InstallFromURLRequest struct {
	SourceURL   string   `json:"source_url"`
	DisplayName string   `json:"display_name,omitempty"`
	ID          string   `json:"id,omitempty"`
	Filename    string   `json:"filename,omitempty"`
	SizeBytes   uint64   `json:"size_bytes,omitempty"`
	Parameters  string   `json:"parameters,omitempty"`
	Variant     string   `json:"variant,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	NodeID      string   `json:"node_id,omitempty"`
}

// ModelStartRequest starts a loaded instance.
type ModelStartRequest struct {
	NodeID string `json:"node_id,omitempty"`
}

// ModelWarmRequest asks this computer to load the model a chat would use,
// before the question arrives (#498): a device sends it when someone starts
// asking. model_id empty or "auto" means the model Auto would pick for a
// chat on profile_id (empty: the default profile).
type ModelWarmRequest struct {
	ProfileID string `json:"profile_id,omitempty"`
	ModelID   string `json:"model_id,omitempty"`
}

// ModelWarmResponse says what a warm-up did. Status is loading (started
// now, or already starting), loaded (ready), busy (a model is answering, so
// nothing new loads), no_room (it wouldn't fit beside the loaded models),
// not_local (not installed on this computer), or none (nothing to load).
type ModelWarmResponse struct {
	ModelID string `json:"model_id,omitempty"`
	Status  string `json:"status"`
}

// MainModelView is the main chat model and what keeping it ready costs
// (#1472, contract 1.132). Fits says Toskar keeps it ready when it manages
// it: it needs at most half of this computer's memory. AlwaysRunning says
// it's kept running.
type MainModelView struct {
	ModelID          string `json:"model_id"`
	Name             string `json:"name"`
	MemoryBytes      uint64 `json:"memory_bytes"`
	MemoryTotalBytes uint64 `json:"memory_total_bytes"`
	Fits             bool   `json:"fits"`
	AlwaysRunning    bool   `json:"always_running"`
	// Chosen says someone chose it (the Fast model of ProfileID, the
	// profile new chats use); otherwise Auto picked it. Set it with
	// main_chat_model (#1481, contract 1.134).
	Chosen      bool   `json:"chosen"`
	ProfileID   string `json:"profile_id,omitempty"`
	ProfileName string `json:"profile_name,omitempty"`
}

// ModelStopRequest stops a loaded instance.
type ModelStopRequest struct {
	NodeID     string `json:"node_id,omitempty"`
	InstanceID string `json:"instance_id,omitempty"`
}

// ModelRole assignment within a profile.
type ModelRole struct {
	Role     string `json:"role"`
	ModelID  string `json:"model_id"`
	NodeID   string `json:"node_id,omitempty"`
	Required bool   `json:"required"`
}

// ToolPolicy for a profile tool.
type ToolPolicy struct {
	ToolID string `json:"tool_id"`
	Policy string `json:"policy"` // deny | ask | allow-for-session | allow
}

// NodePolicy controls placement preferences (spec §20, Execution).
type NodePolicy struct {
	Mode string `json:"mode"` // automatic | prefer_local | manual
	// PreferredNodes are computers placement favors when they can run the model.
	PreferredNodes []string `json:"preferred_nodes,omitempty"`
	// DeniedNodes are computers this profile never runs on.
	DeniedNodes []string `json:"denied_nodes,omitempty"`
	// Remote is off to keep every turn on this computer.
	Remote string `json:"remote,omitempty"`
}

// AIProfile is the user-facing AI configuration.
type AIProfile struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Purpose        string       `json:"purpose"`
	OrchestratorID string       `json:"orchestrator_id"`
	Roles          []ModelRole  `json:"roles"`
	Tools          []ToolPolicy `json:"tools,omitempty"`
	NodePolicy     NodePolicy   `json:"node_policy"`
	// KnowledgeSources are Mimir source ids searched on every turn.
	KnowledgeSources []string `json:"knowledge_sources,omitempty"`
	// Orchestration is how this profile works through a request (§40).
	// Empty fields keep Yggdrasil's defaults.
	Orchestration OrchestrationPolicy `json:"orchestration,omitzero"`
	// Topics keep the assistant on the subject its people came for (#345):
	// an administrator's rules that a person's messages, style, memories,
	// and an API caller's instructions can't change.
	Topics *TopicPolicy `json:"topics,omitempty"`
	// Audience is public when the people talking to it are strangers, such
	// as visitors at a front door, a shop counter, or a reception kiosk
	// (#667). Nothing about the owner reaches the model then: not their
	// style, location, or memories, and not what Toskar knows about its
	// computers. Built-in rules keep it from saying whether anyone is home
	// or acting on a stranger's word, and only tools that change nothing
	// outside Toskar run. Empty is the owner and the people they share
	// Toskar with.
	Audience string `json:"audience,omitempty"`
	// Practice is medical or legal when the profile helps with that work
	// (#232). Its answers name the documents they come from and say when the
	// connected material doesn't cover a question, and each one carries a
	// standing note: not a substitute for clinical judgment, or not legal
	// advice. Empty is any other work.
	Practice string `json:"practice,omitempty"`
	// ModelCallsNoTools is set for a turn whose model cannot call tools,
	// such as Gemma 2: it is not shown the tool protocol, but the look-ups
	// Toskar runs itself (web, places, connected services) still run and
	// reach it as reference material. Never stored or sent.
	ModelCallsNoTools bool `json:"-"`
}

// AudiencePublic is a profile that talks with strangers (#667).
const AudiencePublic = "public"

// What a profile's Practice may be (#232).
const (
	PracticeMedical = "medical"
	PracticeLegal   = "legal"
)

// TopicPolicy is a profile's topic controls (#345).
type TopicPolicy struct {
	// StaysOn says what the assistant is for, in plain words, such as
	// "Tires, wheels, alignment, and Dana's Tire Shop: hours, prices,
	// bookings".
	StaysOn string `json:"stays_on"`
	// Examples are questions it's for.
	Examples []string `json:"examples,omitempty"`
	// NeverDiscuss are subjects always off limits, even when they look
	// related.
	NeverDiscuss []string `json:"never_discuss,omitempty"`
	// OffTopicReply is the answer to anything else; empty is Toskar's,
	// in the person's language.
	OffTopicReply string `json:"off_topic_reply,omitempty"`
	// Strictness is guide (the rules only) or enforce (checked before and
	// after answering); empty is guide.
	Strictness string `json:"strictness,omitempty"`
	// WebSites are the only sites web search and opening pages reach, such
	// as "danastires.com", with their subdomains; empty is any site.
	WebSites []string `json:"web_sites,omitempty"`
	// WebKeywords are added to every web search, such as "tires".
	WebKeywords []string `json:"web_keywords,omitempty"`
}

// Topic strictness levels (#345).
const (
	TopicsGuide   = "guide"
	TopicsEnforce = "enforce"
)

// What makes a profile's new pictures and clips (#1308).
const (
	MakerBuiltIn = "built_in"
	MakerComfyUI = "comfyui:"
)

// OrchestrationPolicy is a profile's advanced controls (spec §40, §56).
// Every field is optional; empty keeps the default, which follows the
// effort a chat chooses.
type OrchestrationPolicy struct {
	// Strategy is how a request is worked through: single (one model, no
	// plan), planned (a plan when the request has several parts), or team
	// (a planner splits the request, workers do the parts, and a reviewer
	// checks the answer). Empty is Auto.
	Strategy string `json:"strategy,omitempty"`
	// Effort is the profile's effort when a chat leaves it on Auto:
	// fast, balanced, or thorough.
	Effort string `json:"effort,omitempty"`
	// Planning is on, off, or always: on works through a request with
	// several parts in parts, and always also asks the planner model to
	// split a request that has no obvious parts.
	Planning string `json:"planning,omitempty"`
	// MaxWorkers caps how many parts a plan has (2–8).
	MaxWorkers int `json:"max_workers,omitempty"`
	// Parallel is on or off: whether independent parts are looked up side
	// by side.
	Parallel string `json:"parallel,omitempty"`
	// Verification is off (no checks), check (report only), correct (one
	// correction pass), or thorough (two).
	Verification string `json:"verification,omitempty"`
	// MaxToolCalls caps tool calls in one turn (1–50).
	MaxToolCalls int `json:"max_tool_calls,omitempty"`
	// Memory is off to keep persistent memory out of this profile's chats.
	Memory string `json:"memory,omitempty"`
	// ContextShare is the most of the model's window earlier messages may
	// use, from 0.1 to 0.9.
	ContextShare float64 `json:"context_share,omitempty"`
	// Deliberate is never, always, or auto: whether a turn's answer is
	// drafted independently several times and compared (#459,
	// docs/deliberate.md). Empty is never; auto behaves like never until
	// the quality run shows where it helps.
	Deliberate string `json:"deliberate,omitempty"`
	// MediaQuality is the quality pictures and clips are made at when a
	// request doesn't ask for one: fast, balanced, or best (#549). Empty
	// uses the model set up as the computer's picture or clip model.
	MediaQuality string `json:"media_quality,omitempty"`
	// PictureMaker and ClipMaker are what makes new pictures and clips
	// (#1308): built_in, or comfyui: and the name of a saved ComfyUI
	// workflow. Empty is the Admin's choice for everyone.
	PictureMaker string `json:"picture_maker,omitempty"`
	ClipMaker    string `json:"clip_maker,omitempty"`
	// Fallback is off to show a failure instead of quietly answering on
	// another model, or wait to wait for the model and try it again
	// (contract 1.180).
	Fallback string `json:"fallback,omitempty"`
	// FallbackModels are tried in order when the answering model fails,
	// before Yggdrasil picks another installed model.
	FallbackModels []string `json:"fallback_models,omitempty"`
	// Retries is how many times a turn that fails before showing anything
	// is tried again (1–3, default 1): first the same model on another
	// computer, then another model.
	Retries int `json:"retries,omitempty"`
	// TimeoutSeconds stops a turn that runs longer (10–3600).
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// Swarm is how the swarm strategy works: its mode, a race's models,
	// and its budgets (contract 1.88, #1135).
	Swarm *SwarmPolicy `json:"swarm,omitempty"`
}

// SwarmPolicy is a profile's swarm controls (contract 1.88, #1135). Every
// field is optional; empty keeps the default.
type SwarmPolicy struct {
	// Mode is split (a coordinator splits the job into parts and agents do
	// them at once) or race (agents on different models each do the whole
	// request, and the best answer wins or they're merged). Empty is split.
	Mode string `json:"mode,omitempty"`
	// Models are a race's models, one agent each, in order. A split's
	// agents take them in turn.
	Models []string `json:"models,omitempty"`
	// Agents caps how many agents a swarm has (2–8). Empty is the profile's
	// max_workers, or 4.
	Agents int `json:"agents,omitempty"`
	// Tokens is the most the whole swarm may use (10,000–4,000,000).
	// Empty is 400,000.
	Tokens int `json:"tokens,omitempty"`
	// Minutes is the most a swarm may run (1–240). Empty is 5 for a
	// question and 30 for a task.
	Minutes int `json:"minutes,omitempty"`
}

// FolderList is the folders in a folder on this computer (#1581, contract
// 1.154), for choosing one without typing its path. Parent is "" at the
// top; More says there were more than were listed.
type FolderList struct {
	Path    string   `json:"path"`
	Parent  string   `json:"parent,omitempty"`
	Home    string   `json:"home,omitempty"`
	Folders []Folder `json:"folders"`
	More    bool     `json:"more,omitempty"`
}

// Folder is one folder in a FolderList.
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// ChatShare is a chat's read-only page on the home network (#1585,
// contract 1.153). Path is where it opens on this computer, such as
// /s/<token>; an empty Token is a chat that isn't shared.
type ChatShare struct {
	Token     string    `json:"token,omitempty"`
	Path      string    `json:"path,omitempty"`
	CreatedAt time.Time `json:"created_at,omitzero"`
	// ExpiresAt is when the link stops by itself (#1824, contract 1.221);
	// none is a link that lasts until it's switched off.
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	// URL is the link others on the network open, such as
	// http://192.168.1.20:7331/s/<token>; Reachable is false while this
	// computer answers only itself, so the link opens nowhere else yet.
	URL       string `json:"url,omitempty"`
	Reachable bool   `json:"reachable"`
}

// SharedChatLink is one of the person's chats that is shared now (#1824,
// contract 1.221).
type SharedChatLink struct {
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title"`
	ChatShare
}

// SharedChat is what a share link shows: the chat's title and its
// messages as shown, without anything else about the person.
type SharedChat struct {
	Title    string          `json:"title"`
	Messages []SharedMessage `json:"messages"`
}

// SharedMessage is one message of a shared chat.
type SharedMessage struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// Conversation is a chat thread.
type Conversation struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ProfileID string `json:"profile_id,omitempty"`
	ModelID   string `json:"model_id,omitempty"`
	// MemoryOff keeps persistent memory out of this conversation.
	MemoryOff bool `json:"memory_off"`
	// CompactOff keeps this conversation verbatim: auto-compact never
	// sends its older messages as a summary (contract 1.35, #342).
	CompactOff bool `json:"compact_off"`
	// Project is the folder on the Toskar computer this chat works in, where
	// work asked for goes on until it's done (contract 1.85, #1017).
	Project string `json:"project,omitempty"`
	// ProjectID is the project the chat is in, if any: a chat is in one
	// project at most (contract 1.87, #1136).
	ProjectID string `json:"project_id,omitempty"`
	// SwarmID is the swarm the chat belongs to: its coordinator's chat, or
	// one of its agents' (contract 1.88, #1135).
	SwarmID string `json:"swarm_id,omitempty"`
	// SwarmRole is agent:N for an agent's chat, and empty for the
	// coordinator's or a chat in no swarm.
	SwarmRole string `json:"swarm_role,omitempty"`
	// ImportedFrom is chatgpt, claude, or openwebui for a chat brought in
	// from that assistant's export (#1359, contract 1.145), else empty.
	ImportedFrom string    `json:"imported_from,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Swarm is several agents working at once on one request, each in a chat of
// its own in the coordinator chat's project (contract 1.88, #1135). It
// belongs to the person who started it.
type Swarm struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	// ConversationID is the coordinator's chat, where the merged answer goes.
	ConversationID string `json:"conversation_id"`
	// Mode is split or race.
	Mode string `json:"mode"`
	// Status is running, merging, done, stopped, or failed.
	Status  string `json:"status"`
	Request string `json:"request"`
	// Budget is what the swarm may use.
	Budget SwarmBudget `json:"budget"`
	// Agents are the swarm's agents, in order. Empty until the coordinator
	// has planned the parts.
	Agents []SwarmAgent `json:"agents"`
	// Winner is a race's winning agent, 0 when the answers were merged or
	// it's not a race.
	Winner int `json:"winner,omitempty"`
	// Note says why the swarm ran differently than asked, such as running as
	// one agent.
	Note string `json:"note,omitempty"`
	// Tokens and Seconds are the whole swarm's totals so far.
	Tokens  int     `json:"tokens"`
	Seconds float64 `json:"seconds"`
	// Folder is the folder a task swarm worked in. In a Git repository each
	// agent worked on a branch of its own, which is kept for 7 days or
	// until the swarm is deleted.
	Folder string `json:"folder,omitempty"`
	// Branch has a task swarm's result: the agents' work merged, or a race
	// winner's. Empty for a question, or a folder that isn't in Git.
	Branch string `json:"branch,omitempty"`
	// Checks is how the project's checks went on the result: passed or
	// failed. Empty when none ran.
	Checks string `json:"checks,omitempty"`
	// Conflicts are agents' changes that couldn't be merged, each still on
	// its agent's branch.
	Conflicts []SwarmConflict `json:"conflicts,omitempty"`
	// Applied says the result is in the person's folder as uncommitted
	// changes, after they allowed it.
	Applied bool `json:"applied,omitempty"`
	// Waiting is each tool.requested from its agents still waiting for an
	// answer, each with its agent, for clients to group them by.
	Waiting    []map[string]any `json:"waiting,omitempty"`
	CreatedAt  time.Time        `json:"created_at"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`
}

// SwarmBudget is what a swarm may use (contract 1.88, #1135).
type SwarmBudget struct {
	// Agents is the most agents it has.
	Agents int `json:"agents"`
	// Tokens is the most the whole swarm may use.
	Tokens int `json:"tokens"`
	// Minutes is the most it may run.
	Minutes int `json:"minutes"`
}

// SwarmAgent is one agent in a swarm: its part, where it runs, and how it
// went (contract 1.88, #1135).
type SwarmAgent struct {
	// Agent is its number, from 1.
	Agent int `json:"agent"`
	// ConversationID is the agent's own chat, which can be opened and
	// continued.
	ConversationID string `json:"conversation_id"`
	// Role is agent:N.
	Role string `json:"role"`
	// Part is what it was asked to do: its part, or in a race the whole
	// request.
	Part    string `json:"part"`
	ModelID string `json:"model_id,omitempty"`
	NodeID  string `json:"node_id,omitempty"`
	// Status is queued, running, done, failed, stopped, or out_of_budget.
	Status string `json:"status"`
	// Summary is the start of its answer.
	Summary string  `json:"summary,omitempty"`
	Tokens  int     `json:"tokens"`
	Seconds float64 `json:"seconds"`
	// Paths are the files or folders a task's part expects to change.
	Paths []string `json:"paths,omitempty"`
	// Branch is a task agent's own branch, with its work committed.
	Branch string `json:"branch,omitempty"`
	// Checks is how the project's checks went on its branch in a race:
	// passed or failed. Empty when none ran.
	Checks string `json:"checks,omitempty"`
}

// SwarmConflict is an agent's change that couldn't be merged with the
// others', even by a fix-up agent (contract 1.88, #1135).
type SwarmConflict struct {
	// Agent is the agent whose change wasn't merged.
	Agent int `json:"agent"`
	// Branch has its change.
	Branch string `json:"branch"`
	// Files are the files that conflicted.
	Files []string `json:"files"`
}

// Project keeps related chats together with what they share: instructions,
// files, a folder on the Toskar computer, a default profile and model, and a
// memory of its own (contract 1.87, #1136). It belongs to the person who
// made it, who may share it (#1364).
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Instructions are the person's own for every chat in the project. They
	// come after a profile's and before the person's style.
	Instructions string `json:"instructions"`
	// Folder is where the project's chats work on the Toskar computer, unless
	// a chat names its own. Only an Admin sets it.
	Folder    string `json:"folder,omitempty"`
	ProfileID string `json:"profile_id,omitempty"`
	ModelID   string `json:"model_id,omitempty"`
	// MemoryOff keeps the project's chats from saving or reading the
	// project's own memory. The person's memory follows each chat's Memory
	// control.
	MemoryOff bool `json:"memory_off"`
	// Knowledge are the ids of knowledge sources linked to the project, which
	// its chats search as well as its files.
	Knowledge []string `json:"knowledge"`
	// Files are the files added to the project's knowledge.
	Files []ProjectFile `json:"files"`
	// ChatCount is how many chats are in the project.
	ChatCount int       `json:"chat_count"`
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the project's last activity: a change to it, or to one of
	// its chats.
	UpdatedAt time.Time `json:"updated_at"`
	// Access is what someone else's project is shared with the caller for,
	// "view" or "chat", and empty for their own (contract 1.174, #1364).
	Access string `json:"access,omitempty"`
	// OwnerName is who made a project shared with the caller.
	OwnerName string `json:"owner_name,omitempty"`
	// Members are who the project is shared with. Everyone in a shared
	// project reads all its chats.
	Members []ProjectMember `json:"members,omitempty"`
}

// What a shared project lets a person do: open it and read its chats, or
// chat in it too.
const (
	ProjectView     = "view"
	ProjectChatting = "chat"
)

// A note's status while its recording is written out and summarized.
const (
	NoteWaiting      = "waiting"
	NoteTranscribing = "transcribing"
	NoteSummarizing  = "summarizing"
	NoteFailed       = "failed"
)

// Note is something a person typed or recorded, with the transcript,
// summary, key points, and action items a model on their own computers
// wrote (contract 1.223).
type Note struct {
	ID string `json:"id"`
	// Title is the person's, or the model's until they write one. It can be
	// empty.
	Title string `json:"title"`
	// Text is what the person typed. A list of notes has only its start.
	Text string `json:"text"`
	// Summary, KeyPoints, and ActionItems are what the model wrote.
	Summary     string           `json:"summary"`
	KeyPoints   []string         `json:"key_points"`
	ActionItems []NoteActionItem `json:"action_items"`
	// Transcript is what the recording says. A list of notes leaves it out.
	Transcript []NoteParagraph `json:"transcript,omitempty"`
	// Speakers are the names of the people heard in the recording, in the
	// order they're first heard. One is empty until the person names them,
	// and there are none unless several were told apart (1.224).
	Speakers []string `json:"speakers,omitempty"`
	// RecordingID is the recording's file, for /artifacts/{id}/content, and
	// empty without one.
	RecordingID string `json:"recording_id,omitempty"`
	// Seconds is how long the recording is, once that's known.
	Seconds float64 `json:"seconds,omitempty"`
	// Language is the one spoken in the recording, such as en.
	Language string `json:"language,omitempty"`
	// Status is empty when nothing is being done, or waiting, transcribing,
	// summarizing, or failed.
	Status string `json:"status"`
	// Progress is how much of the recording is written out, 0 to 1.
	Progress float64 `json:"progress,omitempty"`
	// Error is why the last try failed. What was done before it is kept.
	Error     *ErrorBody `json:"error,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// NoteParagraph is part of a transcript, and where in the recording it
// starts, in seconds.
type NoteParagraph struct {
	Start float64 `json:"start"`
	Text  string  `json:"text"`
	// Speaker is who says it, a place in the note's Speakers counted from
	// 1, and 0 when that isn't known (1.224).
	Speaker int `json:"speaker,omitempty"`
}

// NoteActionItem is something a note says is to be done.
type NoteActionItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// NotePatch changes what's given of a note.
type NotePatch struct {
	Title       *string           `json:"title,omitempty"`
	Text        *string           `json:"text,omitempty"`
	ActionItems *[]NoteActionItem `json:"action_items,omitempty"`
	// Speakers names the people heard, in the order of Note.Speakers. Their
	// names change in the summary, key points, and action items too (1.224).
	Speakers *[]string `json:"speakers,omitempty"`
}

// SharedList is a list every Member can read and change, such as the
// shopping list (contract 1.175, #1364).
type SharedList struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Shopping marks the built-in shopping list, which clients name in the
	// App language and which can't be deleted.
	Shopping bool `json:"shopping"`
	// CanDelete is true for the person who made it, and for an Admin.
	CanDelete bool `json:"can_delete"`
	// Items still to do come first, then what was checked off.
	Items     []SharedListItem `json:"items"`
	CreatedAt time.Time        `json:"created_at"`
}

// SharedListItem is one thing on a shared list.
type SharedListItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
	// AddedBy and DoneBy are people's names, empty for someone who is no
	// longer on this Toskar.
	AddedBy   string    `json:"added_by"`
	DoneBy    string    `json:"done_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SharedListItemPatch rewords an item, checks it off, or puts it back.
type SharedListItemPatch struct {
	Text *string `json:"text,omitempty"`
	Done *bool   `json:"done,omitempty"`
}

// ProjectMember is one person a project is shared with (contract 1.174,
// #1364).
type ProjectMember struct {
	PersonID string `json:"person_id"`
	Name     string `json:"name"`
	// Access is "view", or "chat" for viewing and chatting. It is empty for
	// someone the project could be shared with and isn't.
	Access string `json:"access"`
}

// ProjectChat is one chat in a project, whoever's it is (contract 1.174).
type ProjectChat struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	PersonName string `json:"person_name"`
	// Mine is the caller's own chat, which they can go on with. Others'
	// are to read.
	Mine      bool      `json:"mine"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ProjectChatView is a chat in a project, to read (contract 1.174).
type ProjectChatView struct {
	Title      string          `json:"title"`
	PersonName string          `json:"person_name"`
	Mine       bool            `json:"mine"`
	Messages   []SharedMessage `json:"messages"`
}

// ProjectFile is one file in a project's knowledge.
type ProjectFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// ChatTurn is what a chat's turn has done so far, for an app that opens the
// chat while it's running (contract 1.86, #1017). Events carry it on from
// here. Not running, the rest is empty: the saved messages have it all.
type ChatTurn struct {
	Running   bool       `json:"running"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Steps     []TurnStep `json:"steps,omitempty"`
	// Output is the end of what the running command has written, which can
	// hold terminal control codes.
	Output string `json:"output,omitempty"`
	// Text is the answer written so far.
	Text string `json:"text,omitempty"`
	// Waiting is each tool.requested still waiting for an answer.
	Waiting []map[string]any `json:"waiting,omitempty"`
}

// TurnStep is one tool call in a turn.
type TurnStep struct {
	ToolID  string `json:"tool_id"`
	Summary string `json:"summary,omitempty"`
	// Status is running, completed, or failed.
	Status string `json:"status"`
}

// ConversationsDeleteRequest is POST /api/v1/conversations/delete: chats to
// delete at once (#452, contract 1.25).
type ConversationsDeleteRequest struct {
	IDs []string `json:"ids"`
}

// ConversationsDeleted is what a bulk delete removed, and what it left and
// why.
type ConversationsDeleted struct {
	Deleted []string              `json:"deleted"`
	Skipped []ConversationSkipped `json:"skipped"`
}

// ConversationSkipped is a chat a bulk delete left. Reason is not_found:
// there's no such chat, or it's someone else's.
type ConversationSkipped struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Citation is a source an answer drew on. The product renders citations;
// the model is not asked to invent citation syntax.
type Citation struct {
	// Kind is web, knowledge, or file.
	Kind  string `json:"kind"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	// Source is the knowledge source name or the file path.
	Source  string `json:"source,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	// ArtifactID is the chat file a file citation names, so a client can
	// offer it for download (contract 1.9).
	ArtifactID string `json:"artifact_id,omitempty"`
}

// ActivityStep is one thing the assistant did for an answer, in plain language.
type ActivityStep struct {
	// Kind is knowledge, memory, search, read, file, write, create, command,
	// git, route, or recover.
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// LinkCheck is what asking each linked site found (#209).
type LinkCheck struct {
	// Dead links are pages that are gone, or sites that don't exist.
	Dead []string `json:"dead,omitempty"`
	// Unknown links couldn't be judged, such as a page asking for a
	// sign-in or a site that took too long.
	Unknown []string `json:"unknown,omitempty"`
}

// MessageMeta is what an assistant answer used and did.
type MessageMeta struct {
	Sources []Citation     `json:"sources,omitempty"`
	Steps   []ActivityStep `json:"steps,omitempty"`
	// Notice tells the user something changed that may affect the answer,
	// such as a smaller model answering after the chosen one failed.
	Notice string `json:"notice,omitempty"`
	// LinkCheck is the answer's links that didn't open, or couldn't be
	// judged, when Check links in answers is on (#209, contract 1.97). It's
	// added after the answer is saved, and chat.links_checked says so.
	LinkCheck *LinkCheck `json:"link_check,omitempty"`
	// Files are attached to a question or produced with an answer.
	Files []FileRef `json:"files,omitempty"`
	// RunID names the run trace behind the answer (§35), at
	// GET /api/v1/runs/{id}.
	RunID string `json:"run_id,omitempty"`
	// Contract is the client contract the metadata was written in (§68).
	// Metadata saved before the contract existed has none, and reads as 1.0.
	Contract string `json:"contract,omitempty"`
	// Setup offers to install what the request needed (Gungnir §29).
	Setup *SetupOffer `json:"setup,omitempty"`
	// Context is how full the model's window was for this answer, so a
	// client can show the context gauge when it opens the chat again
	// (contract 1.6). Answers saved before then have none.
	Context *ContextUsage `json:"context,omitempty"`
	// Backend and Device ran the answer, such as vulkan and "AMD Radeon RX
	// 7900 XTX", or cpu and "" (#317, contract 1.8), so a client such as
	// the iPhone app can say whether it came from the GPU. Empty when not
	// known, such as when a step ran on a paired computer.
	Backend string `json:"backend,omitempty"`
	Device  string `json:"device,omitempty"`
	// Model and Computer name what answered and where, such as "Llama 3.2
	// 1B" and "Studio", so a client can say so under the answer
	// (toskar-apps#447, contract 1.109). Computer is empty when the turn's
	// steps ran on more than one computer.
	Model    string `json:"model,omitempty"`
	Computer string `json:"computer,omitempty"`
	// Automation is an automation the answer drafted, for the person to
	// confirm (#204, contract 1.10). Nothing is scheduled until they do.
	Automation *AutomationDraft `json:"automation,omitempty"`
	// AutomationRun marks a message an automation posted to the chat it
	// was made from: its result (#204, contract 1.11).
	AutomationRun *AutomationRunRef `json:"automation_run,omitempty"`
	// Deliberation is how the answer was reached when its profile
	// deliberates: the drafts compared and the outcome (#459, contract
	// 1.23).
	Deliberation *Deliberation `json:"deliberation,omitempty"`
	// Reasoning is how long a reasoning model thought before it answered,
	// and what it thought (#701, contract 1.43).
	Reasoning *Reasoning `json:"reasoning,omitempty"`
	// Private marks a question and answer about the person's private notes
	// (#453, contract 1.188).
	Private *PrivateRef `json:"private,omitempty"`
	// Pages are what a plugin or tool source shows for its tools' answers,
	// to open with GET /api/v1/conversations/{id}/pages/{page} (#587,
	// contract 1.216).
	Pages []AnswerPage `json:"pages,omitempty"`
}

// AnswerPage is a page a tool answered with.
type AnswerPage struct {
	ID string `json:"id"`
	// Title is the tool's, and Source who the page is from.
	Title  string `json:"title"`
	Source string `json:"source"`
}

// ToolPage is an AnswerPage to show in a frame, with what its tool was asked
// and answered (#587, contract 1.216).
type ToolPage struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Tool   string `json:"tool"`
	Title  string `json:"title"`
	// Args are the tool's arguments, and Result its answer as MCP has it.
	Args   map[string]any `json:"args"`
	Result map[string]any `json:"result"`
	// Frame is the page's address, good for ten minutes. It holds code from
	// the source, so show it only in a frame with sandbox="allow-scripts
	// allow-forms".
	Frame string `json:"frame"`
	// Border is set when the page asks for a border, or for none.
	Border *bool `json:"border,omitempty"`
}

// PrivateRef is what a chat keeps of a request about private notes: which
// they were, never what they say. The question's words aren't kept either.
type PrivateRef struct {
	// IDs are the items to show, read from /api/v1/private/items while
	// they're unlocked. A question has none.
	IDs []string `json:"ids,omitempty"`
	// Delete is a request to delete them, which the person confirms.
	Delete bool `json:"delete,omitempty"`
}

// Reasoning is a reasoning model's thinking before an answer (#701).
type Reasoning struct {
	// Ms is how long it thought, in milliseconds.
	Ms int64 `json:"ms"`
	// Text is what it thought, cut at 20,000 characters; empty when the
	// model didn't say.
	Text string `json:"text,omitempty"`
}

// Deliberation is Deliberate's record of one answer (#459).
type Deliberation struct {
	// Outcome is agreed (every draft gave the same short final answer),
	// majority (most did), disagreed (no answer had a majority), or long
	// (the answers weren't short, so there was nothing to compare).
	Outcome string `json:"outcome"`
	// Final is the final answer kept, when there was one.
	Final  string              `json:"final,omitempty"`
	Drafts []DeliberationDraft `json:"drafts"`
	// Critiques are each draft checked by another drafter, when the drafts
	// disagreed or were too long to compare (contract 1.24).
	Critiques []DeliberationCritique `json:"critiques,omitempty"`
	// Judge wrote the answer from the drafts and critiques, when it did
	// (contract 1.24). Then no draft is chosen.
	Judge *DeliberationJudge `json:"judge,omitempty"`
}

// DeliberationCritique is one draft checked against the others.
type DeliberationCritique struct {
	// Draft is the index of the draft checked; Critic the drafter's role.
	Draft         int      `json:"draft"`
	Critic        string   `json:"critic"`
	Claims        []string `json:"claims,omitempty"`
	Disagreements []string `json:"disagreements,omitempty"`
	LikelyErrors  []string `json:"likely_errors,omitempty"`
	Failed        bool     `json:"failed,omitempty"`
}

// DeliberationJudge is the model that reconciled the drafts.
type DeliberationJudge struct {
	Role     string `json:"role"`
	ModelID  string `json:"model_id,omitempty"`
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
}

// DeliberationDraft is one independent draft.
type DeliberationDraft struct {
	// Role is the turn's own role for the first draft, then drafter:2…
	Role    string `json:"role"`
	ModelID string `json:"model_id,omitempty"`
	NodeID  string `json:"node_id,omitempty"`
	// NodeName is the computer it ran on, for people.
	NodeName string `json:"node_name,omitempty"`
	// Final is its short final answer, when it gave one.
	Final string `json:"final,omitempty"`
	// Text is the draft, cut to a few thousand characters.
	Text   string `json:"text,omitempty"`
	Chosen bool   `json:"chosen,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

// AutomationRunRef is the automation run a chat message came from.
type AutomationRunRef struct {
	AutomationID string `json:"automation_id"`
	RunID        string `json:"run_id"`
	// Name is the automation's name when it ran.
	Name string `json:"name"`
}

// AutomationDraft is an automation a chat drafted from a request. A client
// shows it and, when the person confirms, creates it with POST
// /api/v1/automations, passing ID as draft_id and the conversation as
// conversation_id; creating the same draft again returns that automation.
type AutomationDraft struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	// Schedule and Notification are the automation's, as POST
	// /api/v1/automations takes them.
	Schedule     json.RawMessage `json:"schedule"`
	Notification json.RawMessage `json:"notification"`
	// ProfileID is the chat's profile, which runs it.
	ProfileID string `json:"profile_id,omitempty"`
	// Notes say what was assumed, such as a time the request didn't give,
	// in the App language.
	Notes []string `json:"notes,omitempty"`
}

// The kinds of private item (#453).
const (
	PrivateNote      = "note"
	PrivateChecklist = "checklist"
	// PrivateTable is contract 1.204.
	PrivateTable = "table"
)

// PrivateItem is one of a person's own encrypted notes, checklists, or
// tables (#453, contract 1.188). Only they can read it.
type PrivateItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Title may be empty; the text or the entries then speak for it.
	Title string `json:"title"`
	// Text is a note's Markdown, or a line about a checklist.
	Text    string         `json:"text,omitempty"`
	Entries []PrivateEntry `json:"entries"`
	Pinned  bool           `json:"pinned"`
	Tags    []string       `json:"tags"`
	// Rows are a table's, all as long as the first, which names the columns.
	Rows      [][]string `json:"rows,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// PrivateEntry is one line of a checklist.
type PrivateEntry struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// PrivateItemInput is a private item to keep, or what one becomes.
type PrivateItemInput struct {
	Kind    string         `json:"kind"`
	Title   string         `json:"title,omitempty"`
	Text    string         `json:"text,omitempty"`
	Entries []PrivateEntry `json:"entries,omitempty"`
	Pinned  bool           `json:"pinned,omitempty"`
	// Tags are the words to sort it by. Left out, a changed item keeps the
	// ones it has, as an app from before contract 1.203 doesn't send them.
	Tags []string `json:"tags,omitempty"`
	// Rows are a table's, the first naming the columns. Left out, a changed
	// table keeps its own, as an app from before contract 1.204 can still
	// pin or rename one.
	Rows [][]string `json:"rows,omitempty"`
}

// PrivateStatus says whether a passphrase locks a person's private items,
// and whether they are locked now.
type PrivateStatus struct {
	Passphrase bool `json:"passphrase"`
	Locked     bool `json:"locked"`
}

// PrivateRecovery is the code that opens private items when their passphrase
// is lost. It is shown once.
type PrivateRecovery struct {
	RecoveryCode string `json:"recovery_code"`
}

// PrivateDeleted is how many private items were deleted.
type PrivateDeleted struct {
	Deleted int `json:"deleted"`
}

// Dashboard is what Toskar did over a range of days (#344, contract 1.187):
// counts and speeds, never what was asked. What the computers do right now
// is GET /performance/live and /nodes.
type Dashboard struct {
	// Range is today, 7d, 30d, or 90d, and From and To its first and last
	// day, as this computer counts days.
	Range string `json:"range"`
	From  string `json:"from"`
	To    string `json:"to"`
	// Totals are the range's, and Before those of as many days before it,
	// absent when Toskar hadn't counted all of them.
	Totals DashboardTotals  `json:"totals"`
	Before *DashboardTotals `json:"before,omitempty"`
	// Days are the range's days in order, those with nothing included, and
	// the last 7 for today.
	Days   []DashboardDay   `json:"days"`
	Models []DashboardModel `json:"models"`
	// Apps are the API keys other apps asked with.
	Apps        []DashboardApp       `json:"apps"`
	Automations DashboardAutomations `json:"automations"`
}

// DashboardTotals are counts over some days.
type DashboardTotals struct {
	Requests int `json:"requests"`
	Failed   int `json:"failed"`
	// Online are the requests that sent something off the person's own
	// computers, such as a web search, and External those among them that a
	// server outside Toskar answered, such as another company's AI.
	Online   int `json:"online"`
	External int `json:"external"`
	// CompletionTokens are the tokens written.
	CompletionTokens int `json:"completion_tokens"`
	// TokPerSec and FirstTokenMs are averages; absent when none was
	// measured.
	TokPerSec    float64 `json:"tok_per_sec,omitempty"`
	FirstTokenMs float64 `json:"first_token_ms,omitempty"`
}

// DashboardDay is one day: its requests by where they came from.
type DashboardDay struct {
	Day         string `json:"day"`
	Chat        int    `json:"chat"`
	Automations int    `json:"automations"`
	// Apps are the requests of other apps over the API, and Portals those
	// of a chat portal's visitors.
	Apps             int     `json:"apps"`
	Portals          int     `json:"portals"`
	CompletionTokens int     `json:"completion_tokens"`
	TokPerSec        float64 `json:"tok_per_sec,omitempty"`
	FirstTokenMs     float64 `json:"first_token_ms,omitempty"`
}

// DashboardModel is how much a model was used, most first.
type DashboardModel struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Requests         int     `json:"requests"`
	CompletionTokens int     `json:"completion_tokens"`
	TokPerSec        float64 `json:"tok_per_sec,omitempty"`
}

// DashboardApp is how much an API key asked, most first. Name is absent for
// a key that is gone.
type DashboardApp struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Requests int    `json:"requests"`
}

// DashboardAutomations are everyone's runs in the range, and the asking
// person's own automations that run next or need a look.
type DashboardAutomations struct {
	Runs    int                   `json:"runs"`
	Failed  int                   `json:"failed"`
	Next    []DashboardAutomation `json:"next"`
	Failing []DashboardAutomation `json:"failing"`
}

// DashboardAutomation is one automation.
type DashboardAutomation struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
	// Error is why the last run failed, in English, with its code and
	// values for the apps' own words.
	Error        string         `json:"error,omitempty"`
	ErrorCode    string         `json:"error_code,omitempty"`
	ErrorDetails map[string]any `json:"error_details,omitempty"`
}

// AnimalAlerts are the cameras that can tell about animals they see
// (#1508, contract 1.165).
type AnimalAlerts struct {
	// Cameras are the connected ones that say when they notice motion.
	Cameras []AnimalCamera `json:"cameras"`
	// Animals are the ones an alert can be for, besides any, and Default
	// those a new one is for.
	Animals []string `json:"animals"`
	Default []string `json:"default"`
	// Model is the one that looks at the pictures. Absent with no cameras.
	Model *AnimalModel `json:"model,omitempty"`
}

// AnimalCamera is a camera, and its alert.
type AnimalCamera struct {
	Connector string   `json:"connector"`
	Device    string   `json:"device"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	Animals   []string `json:"animals"`
	// AutomationID is the alert's automation, once it has been turned on.
	AutomationID string `json:"automation_id,omitempty"`
}

// AnimalModel is the model that looks for animals. State is ready, missing
// (turning an alert on downloads it), downloading, or none, when no model
// that can see fits this computer.
type AnimalModel struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	State     string `json:"state"`
}

// AnimalAlertSet turns a camera's alert on or off. Animals left out stay as
// they are, or the default ones for a new alert.
type AnimalAlertSet struct {
	Connector string   `json:"connector"`
	Device    string   `json:"device"`
	Enabled   bool     `json:"enabled"`
	Animals   []string `json:"animals,omitempty"`
}

// ContextUsage is how a turn used the model's context window, in tokens.
type ContextUsage struct {
	PromptTokens int  `json:"prompt_tokens"`
	Limit        int  `json:"limit"`
	Instructions int  `json:"instructions"`
	Tools        int  `json:"tools"`
	Conversation int  `json:"conversation"`
	ToolResults  int  `json:"tool_results"`
	Estimated    bool `json:"estimated,omitempty"`
	// SummarizedMessages are older messages the model saw as a summary.
	SummarizedMessages int `json:"summarized_messages,omitempty"`
	// MemoryBytes is about how much memory the window reserves, when the
	// model ran on this computer.
	MemoryBytes int64 `json:"memory_bytes,omitempty"`
}

// SetupOffer offers to install a missing ability, such as image generation,
// and to finish the request once it is ready.
type SetupOffer struct {
	// Ability is the inventory ability, such as image_generation.
	Ability string `json:"ability"`
	Label   string `json:"label"`
	// Option is what to install: for image_generation, the model id for
	// POST /api/v1/images/setup.
	Option    string `json:"option"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	NodeID    string `json:"node_id,omitempty"`
	NodeName  string `json:"node_name,omitempty"`
	// Request is the message to send again once it is set up; empty for a
	// question about the ability.
	Request string `json:"request,omitempty"`
	// Slow says the computer it runs on has no GPU acceleration for it, so
	// each picture takes minutes and a clip can take most of an hour
	// (contract 1.12).
	Slow bool `json:"slow,omitempty"`
	// TightMemory says the computer has less memory than the model is
	// comfortable with, so it may be slow or fail (contract 1.12).
	TightMemory bool `json:"tight_memory,omitempty"`
	// Verdict is works, tight (set up only when the person agrees), or
	// unsupported; for tight, Short is what it's short of (memory,
	// graphics for a card's own memory, or shared for the share of memory
	// Apple silicon's graphics may use), NeedBytes what the model needs of
	// it, and HaveBytes what the computer has (contract 1.34, #550).
	Verdict   string `json:"verdict,omitempty"`
	Short     string `json:"short,omitempty"`
	NeedBytes int64  `json:"need_bytes,omitempty"`
	HaveBytes int64  `json:"have_bytes,omitempty"`
	// Remote says NodeID is a paired computer, not this one, and FreeBytes
	// is its free disk space when known (contract 1.14, #153). The app sets
	// it up there with ?node_id= on the setup routes.
	Remote    bool   `json:"remote,omitempty"`
	FreeBytes uint64 `json:"free_bytes,omitempty"`
	// Attachments are the files to send again with Request, such as the
	// pictures a vision model is set up to look at (contract 1.28, #529).
	// For ability "vision", Option is the model id for
	// POST /api/v1/models/{id}/install.
	Attachments []string `json:"attachments,omitempty"`
	// Reason and Fit are for a model offer (#707, contract 1.45; ability
	// model): why the model would answer this kind of request better
	// (coding, data, language, reasoning, or context), and how well it fits
	// this computer (excellent or good). Request is then answered again
	// with Option.
	Reason string `json:"reason,omitempty"`
	Fit    string `json:"fit,omitempty"`
}

// FileRef points at a stored file (an artifact). Its bytes are at
// GET /api/v1/artifacts/{id}/content.
type FileRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	// Kind is document, spreadsheet, pdf, image, code, or other.
	Kind string `json:"kind"`
	Size int64  `json:"size_bytes"`
	// Producer is user for an attachment, assistant for a produced file.
	Producer string `json:"producer"`
	// Details are how a made file was made, such as a picture's model,
	// quality, seed, size, and prompt (contract 1.29, #553).
	Details map[string]any `json:"details,omitempty"`
}

// Message is a chat message.
type Message struct {
	ID             string       `json:"id"`
	ConversationID string       `json:"conversation_id"`
	Role           string       `json:"role"`
	Content        string       `json:"content"`
	CreatedAt      time.Time    `json:"created_at"`
	Meta           *MessageMeta `json:"meta,omitempty"`
	// ParentID is the message this one follows (#447), or "" for the
	// chat's first.
	ParentID string `json:"parent_id,omitempty"`
	// Versions are the versions of this point in the chat, when a retry or
	// an edit made more than one.
	Versions *MessageVersions `json:"versions,omitempty"`
}

// MessageVersions are the versions of one point in a chat (#447): the
// messages with the same parent, oldest first, and which one this is.
type MessageVersions struct {
	// Index is this one's place, from 1.
	Index int      `json:"index"`
	Count int      `json:"count"`
	IDs   []string `json:"ids"`
}

// GenerationMetrics is per-turn inference performance.
type GenerationMetrics struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	TTFTMs           float64 `json:"ttft_ms"`
	PromptMs         float64 `json:"prompt_ms"`
	EvalMs           float64 `json:"eval_ms"`
	TotalMs          float64 `json:"total_ms"`
	PromptTokPerSec  float64 `json:"prompt_tok_per_sec"`
	EvalTokPerSec    float64 `json:"eval_tok_per_sec"`
	// CachedTokens are prompt tokens reused from the model's cache instead
	// of processed again, when the runtime reports them.
	CachedTokens int `json:"cached_tokens,omitempty"`
	// DraftTokens are tokens guessed ahead by speculative decoding, and
	// DraftAccepted the ones the model kept (contract 1.64, #835); zero
	// when nothing was guessed.
	DraftTokens   int `json:"draft_tokens,omitempty"`
	DraftAccepted int `json:"draft_accepted,omitempty"`
	// FinishReason is why the model stopped (contract 1.58, #832): stop, or
	// length when it reached its token limit, so a cut-off answer can be
	// told from a finished one. Empty when the runtime didn't say.
	FinishReason string `json:"finish_reason,omitempty"`
	// ReasoningTokens are the tokens a reasoning model thought before it
	// answered, part of CompletionTokens (contract 1.58).
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
}

// ChatAnswer is POST /api/v1/chat's answer when it isn't streamed: the
// whole reply, and how the model did when the runtime said.
type ChatAnswer struct {
	Content string             `json:"content"`
	Metrics *GenerationMetrics `json:"metrics,omitempty"`
}

// A streamed chat is server-sent events (#588): token events with the
// answer as it's written, then done when it finished, or error_code (an
// ErrorBody) and error (its message as plain text) when it failed. Every
// stream ends with done or error, so a client can tell an answer that was
// cut off from one that finished.

// ChatToken is a token event: the next piece of the answer.
type ChatToken struct {
	Content string `json:"content"`
}

// ClientTool is a function of the app asking, offered to the model for this
// turn only (#1593, contract 1.147). The app runs it: a streamed chat sends
// a tool_call event (ClientToolCall) when the model calls it, and the turn
// waits for POST /chat/tool-results (ClientToolResult).
type ClientTool struct {
	// Name is letters, digits, and _, starting with a letter; at most 64.
	Name        string `json:"name"`
	Description string `json:"description"`
	// Parameters is the JSON Schema of its arguments, an object.
	Parameters map[string]any `json:"parameters,omitempty"`
	// ReadOnly says it only reads; one that doesn't is counted as a change.
	ReadOnly bool `json:"read_only,omitempty"`
}

// ClientToolCall is a tool_call event: run Name with Arguments, then send
// the result with CallID.
type ClientToolCall struct {
	CallID    string         `json:"call_id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// ClientToolResult answers a tool_call: Result, or Error when it failed.
type ClientToolResult struct {
	CallID string `json:"call_id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ChatDone is the done event: the answer is finished and saved.
type ChatDone struct {
	Metrics *GenerationMetrics `json:"metrics,omitempty"`
}

// GenerationRoleStep is one orchestrator role's metrics on a specific node.
type GenerationRoleStep struct {
	Role             string  `json:"role"`
	NodeID           string  `json:"node_id,omitempty"`
	NodeName         string  `json:"node_name,omitempty"`
	ModelID          string  `json:"model_id,omitempty"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	TTFTMs           float64 `json:"ttft_ms"`
	PromptMs         float64 `json:"prompt_ms"`
	EvalMs           float64 `json:"eval_ms"`
	TotalMs          float64 `json:"total_ms"`
	PromptTokPerSec  float64 `json:"prompt_tok_per_sec"`
	EvalTokPerSec    float64 `json:"eval_tok_per_sec"`
}

// GenerationRun is a stored performance sample for the Performance tab.
type GenerationRun struct {
	ID                string               `json:"id"`
	ConversationID    string               `json:"conversation_id,omitempty"`
	ConversationTitle string               `json:"conversation_title,omitempty"`
	MessageID         string               `json:"message_id,omitempty"`
	ProfileID         string               `json:"profile_id,omitempty"`
	ProfileName       string               `json:"profile_name,omitempty"`
	ModelID           string               `json:"model_id"`
	RuntimeID         string               `json:"runtime_id"`
	PromptTokens      int                  `json:"prompt_tokens"`
	CompletionTokens  int                  `json:"completion_tokens"`
	TotalTokens       int                  `json:"total_tokens"`
	TTFTMs            float64              `json:"ttft_ms"`
	PromptMs          float64              `json:"prompt_ms"`
	EvalMs            float64              `json:"eval_ms"`
	TotalMs           float64              `json:"total_ms"`
	PromptTokPerSec   float64              `json:"prompt_tok_per_sec"`
	EvalTokPerSec     float64              `json:"eval_tok_per_sec"`
	RoleSteps         []GenerationRoleStep `json:"role_steps,omitempty"`
	CrossMachine      bool                 `json:"cross_machine"`
	NodeCount         int                  `json:"node_count,omitempty"`
	CreatedAt         time.Time            `json:"created_at"`
	// Backend and Device produced the reply, such as vulkan and "AMD Radeon
	// RX 7900 XTX", or cpu and "" (#317); empty when not known, such as for
	// a reply from a paired computer.
	Backend string `json:"backend,omitempty"`
	Device  string `json:"device,omitempty"`
	// DraftTokens are tokens speculative decoding guessed ahead for the
	// reply, and DraftAccepted the ones the model kept (#835, contract 1.66).
	DraftTokens   int `json:"draft_tokens,omitempty"`
	DraftAccepted int `json:"draft_accepted,omitempty"`
}

// BenchmarkPrompt is one prompt inside a workload category.
type BenchmarkPrompt struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

// BenchmarkWorkload groups prompts by use-case category.
type BenchmarkWorkload struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Prompts     []BenchmarkPrompt `json:"prompts"`
}

// BenchmarkRequest starts a multi-model comparison.
type BenchmarkRequest struct {
	ModelIDs    []string `json:"model_ids"`
	WorkloadIDs []string `json:"workload_ids"`
	Runs        int      `json:"runs,omitempty"` // measured runs per prompt (default 2)
	// Sweep, when set, also measures each model answering several requests
	// at once (contract 1.167, #837). With a sweep, no workload_ids means
	// none, not all.
	Sweep *BenchmarkSweep `json:"sweep,omitempty"`
	// Session, when set, also measures each model through one long chat
	// (contract 1.180, #1337). As with a sweep, no workload_ids means none.
	Session *BenchmarkSession `json:"session,omitempty"`
	// Guessing also measures each model with guessing ahead (speculative
	// decoding) on and off (contract 1.181, #1337). As with a sweep, no
	// workload_ids means none.
	Guessing bool `json:"guessing,omitempty"`
	// Offload also measures each model with less and less of it on the
	// graphics card (contract 1.182, #1337). As with a sweep, no
	// workload_ids means none.
	Offload bool `json:"offload,omitempty"`
	// Extras also measures what Toskar's tools, and a picture, add to a
	// question (contract 1.183, #1337). As with a sweep, no workload_ids
	// means none.
	Extras bool `json:"extras,omitempty"`
	// Answers also counts how many questions with one right answer each
	// model gets right (contract 1.219, #1819). As with a sweep, no
	// workload_ids means none.
	Answers bool `json:"answers,omitempty"`
	// Together also measures this computer and the paired ones that have the
	// model, each alone and all together (contract 1.185, #1337). As with a
	// sweep, no workload_ids means none.
	Together bool `json:"together,omitempty"`
}

// BenchmarkSession is one conversation that grows message by message.
type BenchmarkSession struct {
	// Turns is how many messages the person sends: 24 when 0, 4 to 100.
	Turns int `json:"turns,omitempty"`
}

// BenchmarkSweep measures every number of requests at once with every prompt
// length.
type BenchmarkSweep struct {
	// Concurrency is how many requests run at once: 1, 2, 4, and 8 when
	// empty.
	Concurrency []int `json:"concurrency,omitempty"`
	// PromptTokens is about how long each prompt is: 512, 4096, and 16384 when
	// empty.
	PromptTokens []int `json:"prompt_tokens,omitempty"`
}

// Why a BenchmarkPoint has no speeds.
const (
	// BenchmarkPointWindow: the prompt doesn't fit the model's window.
	BenchmarkPointWindow = "window"
	// BenchmarkPointLoad: the model didn't start with a window that long.
	BenchmarkPointLoad = "load"
	// BenchmarkPointFailed: a request failed.
	BenchmarkPointFailed = "failed"
	// BenchmarkPointShort: the answers were too short to overlap.
	BenchmarkPointShort = "short"
	// BenchmarkPointNoGuessing: the model doesn't guess ahead here, so there
	// is nothing to compare (contract 1.181).
	BenchmarkPointNoGuessing = "no_guessing"
	// BenchmarkPointNoCard: the model doesn't run on a graphics card here, or
	// its runtime can't split it (contract 1.182).
	BenchmarkPointNoCard = "no_card"
	// BenchmarkPointNoTools and BenchmarkPointNoPictures: the model can't
	// call tools, or see pictures (contract 1.183).
	BenchmarkPointNoTools    = "no_tools"
	BenchmarkPointNoPictures = "no_pictures"
	// BenchmarkPointNoOthers: no paired computer that is on has the model
	// (contract 1.185).
	BenchmarkPointNoOthers = "no_others"
)

// What a BenchmarkGuess wrote.
const (
	// BenchmarkGuessNew is new text, where little can be guessed.
	BenchmarkGuessNew = "new_text"
	// BenchmarkGuessEdit is a pasted letter written again, corrected.
	BenchmarkGuessEdit = "edit_text"
	// BenchmarkGuessCode is pasted code written again with a change.
	BenchmarkGuessCode = "edit_code"
)

// BenchmarkGuess is one model's speed at one kind of writing, with guessing
// ahead on or off (contract 1.181, #1337).
type BenchmarkGuess struct {
	ModelID     string `json:"model_id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// Task is a BenchmarkGuess* constant; empty when the model wasn't
	// measured at all.
	Task string `json:"task,omitempty"`
	// Guessing is whether it guessed ahead, and With what with: draft (a
	// small second model), mtp (the model's own prediction head), or chat
	// (text already in the chat).
	Guessing bool   `json:"guessing"`
	With     string `json:"with,omitempty"`
	// TokPerSec is what the answers were written at.
	TokPerSec float64 `json:"tok_per_sec"`
	// DraftTokens are the tokens it guessed, and DraftAccepted the ones it
	// kept.
	DraftTokens   int `json:"draft_tokens,omitempty"`
	DraftAccepted int `json:"draft_accepted,omitempty"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkPoint is one model's speed with a number of requests at once and
// a prompt length (contract 1.167, #837). Speeds count only the time when as
// many requests as the model takes at once are being answered.
type BenchmarkPoint struct {
	ModelID string `json:"model_id"`
	// Fingerprint is the id of the setup it was measured with, in the job's
	// Fingerprints. Points with different ones aren't comparable.
	Fingerprint string `json:"fingerprint,omitempty"`
	// PromptTokens is the length asked for, and MeasuredPromptTokens the
	// length the model counted.
	PromptTokens         int `json:"prompt_tokens"`
	MeasuredPromptTokens int `json:"measured_prompt_tokens,omitempty"`
	Concurrency          int `json:"concurrency"`
	// Slots is how many requests the model took at once. More requests than
	// that wait their turn.
	Slots    int `json:"slots,omitempty"`
	Requests int `json:"requests,omitempty"`
	// TokPerSec is what all requests together were written at, and
	// UserTokPerSec what each one was.
	TokPerSec     float64 `json:"tok_per_sec"`
	UserTokPerSec float64 `json:"user_tok_per_sec"`
	// PromptTokPerSec is what all prompts together were read at.
	PromptTokPerSec float64 `json:"prompt_tok_per_sec"`
	// WaitMs is the usual wait for a request's first word.
	WaitMs float64 `json:"wait_ms"`
	// CardWatts is what the graphics cards drew on average, idle draw
	// included, and CardJoulesPerToken the energy they took for each token
	// written, reading the prompts included (contract 1.184, #1337). Both
	// are 0 when no card says; the rest of the computer isn't counted.
	CardWatts          float64 `json:"card_watts,omitempty"`
	CardJoulesPerToken float64 `json:"card_joules_per_token,omitempty"`
	// MemoryBytes is all the memory the model took, with a window for each
	// slot, when its runtime says (contract 1.197, #964).
	MemoryBytes uint64 `json:"memory_bytes,omitempty"`
	// Reason is why there are no speeds (BenchmarkPoint* constants), and
	// Error what the runtime said.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkTurn is one message of a long chat (contract 1.180, #1337).
type BenchmarkTurn struct {
	ModelID     string `json:"model_id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// Turn is the message's place in the chat, from 1.
	Turn int `json:"turn"`
	// PromptTokens is the whole chat so far, and CachedTokens how many of
	// them the model remembered instead of reading again, when the runtime
	// says.
	PromptTokens int `json:"prompt_tokens"`
	CachedTokens int `json:"cached_tokens,omitempty"`
	// TokPerSec is what the answer was written at, and WaitMs the wait for
	// its first word.
	TokPerSec float64 `json:"tok_per_sec"`
	WaitMs    float64 `json:"wait_ms"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkOffload is one model's speed with part of it on the graphics card
// and the rest on the processor (contract 1.182, #1337).
type BenchmarkOffload struct {
	ModelID     string `json:"model_id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// Layers of LayersTotal are on the card. The first result has as many as
	// fit, and the last none.
	Layers      int `json:"layers"`
	LayersTotal int `json:"layers_total,omitempty"`
	// GPUMemoryBytes is what it takes on the card, when the runtime says.
	GPUMemoryBytes uint64 `json:"gpu_memory_bytes,omitempty"`
	// TokPerSec is what answers were written at, PromptTokPerSec what
	// prompts were read at, and WaitMs the wait for the first word.
	TokPerSec       float64 `json:"tok_per_sec"`
	PromptTokPerSec float64 `json:"prompt_tok_per_sec"`
	WaitMs          float64 `json:"wait_ms"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// What a BenchmarkExtra's question came with.
const (
	BenchmarkExtraPlain   = "plain"
	BenchmarkExtraTools   = "tools"   // what a chat tells the model about Toskar's tools
	BenchmarkExtraPicture = "picture" // one picture
)

// BenchmarkExtra is how a model answers a question on its own, with tools,
// or with a picture (contract 1.183, #1337).
type BenchmarkExtra struct {
	ModelID     string `json:"model_id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// With is a BenchmarkExtra* constant; empty when the model wasn't
	// measured at all.
	With string `json:"with,omitempty"`
	// PromptTokens is what the model had to read before the first answer.
	PromptTokens int `json:"prompt_tokens,omitempty"`
	// WaitMs is the wait for the first answer's first word, with nothing of
	// it read before, and NextWaitMs the wait after the next message.
	WaitMs     float64 `json:"wait_ms"`
	NextWaitMs float64 `json:"next_wait_ms"`
	// TokPerSec is what the answers were written at.
	TokPerSec float64 `json:"tok_per_sec"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkAnswers is how many questions with one right answer a model got
// right, without tools (contract 1.219, #1819).
type BenchmarkAnswers struct {
	ModelID     string `json:"model_id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Right       int    `json:"right"`
	Of          int    `json:"of"`
	// Kinds are the counts for each kind of question.
	Kinds []BenchmarkAnswerKind `json:"kinds,omitempty"`
	// Wrong are the ones it got wrong.
	Wrong []BenchmarkWrongAnswer `json:"wrong,omitempty"`
	// Seconds is how long all the answers took.
	Seconds float64 `json:"seconds"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkAnswerKind is a BenchmarkAnswers' count for one kind of question:
// math, logic, multihop, or trick.
type BenchmarkAnswerKind struct {
	Kind  string `json:"kind"`
	Right int    `json:"right"`
	Of    int    `json:"of"`
}

// BenchmarkWrongAnswer is a question a model got wrong. Answer is empty when
// it never got to one.
type BenchmarkWrongAnswer struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Solution string `json:"solution"`
}

// BenchmarkComputer is one computer of a BenchmarkTogether.
type BenchmarkComputer struct {
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
	// Answers is how many of the questions it answered.
	Answers int `json:"answers"`
}

// BenchmarkTogether is how fast computers with the same model answer a pile
// of questions, each computer one at a time (contract 1.185, #1337). The
// questions are shared out; the model isn't split.
type BenchmarkTogether struct {
	ModelID string `json:"model_id"`
	// Fingerprint is this computer's setup. The paired ones ran the model
	// with their own settings.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Computers is one computer on its own, or all that answered together;
	// empty when the model wasn't measured at all.
	Computers []BenchmarkComputer `json:"computers,omitempty"`
	// Answers were written in Seconds, reading the questions included, and
	// TokPerSec is all their tokens over that time.
	Answers   int     `json:"answers"`
	Seconds   float64 `json:"seconds"`
	TokPerSec float64 `json:"tok_per_sec"`
	// Reason and Error are as for BenchmarkPoint.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BenchmarkFingerprint is the setup a speed was measured with (contract
// 1.167, #837). Two results compare only when every field is the same, which
// the same ID says.
type BenchmarkFingerprint struct {
	ID           string `json:"id"`
	ModelID      string `json:"model_id"`
	ModelSHA256  string `json:"model_sha256,omitempty"`
	ModelBytes   uint64 `json:"model_bytes,omitempty"`
	Quantization string `json:"quantization,omitempty"`
	// ToskarVersion is part of it because Toskar chooses the runtime's
	// flags.
	ToskarVersion   string   `json:"toskar_version,omitempty"`
	Runtime         string   `json:"runtime,omitempty"`
	RuntimeVersion  string   `json:"runtime_version,omitempty"`
	Backend         string   `json:"backend,omitempty"`
	Devices         []string `json:"devices,omitempty"`
	LayersOffloaded int      `json:"layers_offloaded,omitempty"`
	LayersTotal     int      `json:"layers_total,omitempty"`
	// Window is the chat window of each slot.
	Window int `json:"window,omitempty"`
	Slots  int `json:"slots,omitempty"`
	// Speculation is off when the model doesn't guess ahead, draft when a
	// second model guesses for it, mtp when its own prediction head does,
	// and empty when it guesses from the chat alone.
	Speculation string   `json:"speculation,omitempty"`
	Adapters    []string `json:"adapters,omitempty"`
	OS          string   `json:"os,omitempty"`
	Arch        string   `json:"arch,omitempty"`
	Processor   string   `json:"processor,omitempty"`
	MemoryBytes uint64   `json:"memory_bytes,omitempty"`
}

// BenchmarkStatus enumerates job lifecycle.
type BenchmarkStatus string

const (
	BenchmarkPending   BenchmarkStatus = "pending"
	BenchmarkRunning   BenchmarkStatus = "running"
	BenchmarkCompleted BenchmarkStatus = "completed"
	BenchmarkFailed    BenchmarkStatus = "failed"
	BenchmarkCancelled BenchmarkStatus = "cancelled"
)

// BenchmarkProgress is live progress for the UI.
type BenchmarkProgress struct {
	Percent         int    `json:"percent"`
	Phase           string `json:"phase"`
	CurrentModel    string `json:"current_model,omitempty"`
	CurrentWorkload string `json:"current_workload,omitempty"`
	CurrentPrompt   string `json:"current_prompt,omitempty"`
	CompletedSteps  int    `json:"completed_steps"`
	TotalSteps      int    `json:"total_steps"`
	Message         string `json:"message,omitempty"`
}

// BenchmarkSample is one measured generation during a job.
type BenchmarkSample struct {
	ModelID          string  `json:"model_id"`
	WorkloadID       string  `json:"workload_id"`
	PromptID         string  `json:"prompt_id"`
	RunIndex         int     `json:"run_index"`
	Warmup           bool    `json:"warmup"`
	LoadMs           float64 `json:"load_ms,omitempty"`
	TTFTMs           float64 `json:"ttft_ms"`
	PromptMs         float64 `json:"prompt_ms"`
	EvalMs           float64 `json:"eval_ms"`
	TotalMs          float64 `json:"total_ms"`
	PromptTokPerSec  float64 `json:"prompt_tok_per_sec"`
	EvalTokPerSec    float64 `json:"eval_tok_per_sec"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Error            string  `json:"error,omitempty"`
	// Backend and Device ran the sample (#317).
	Backend string `json:"backend,omitempty"`
	Device  string `json:"device,omitempty"`
	// DraftTokens are tokens a draft guessed ahead, and DraftAccepted the
	// ones the model kept (contract 1.89, #1066); zero when nothing was
	// guessed.
	DraftTokens   int `json:"draft_tokens,omitempty"`
	DraftAccepted int `json:"draft_accepted,omitempty"`
	// Fingerprint is the id of the setup it was measured with, in the job's
	// Fingerprints (contract 1.167, #837).
	Fingerprint string `json:"fingerprint,omitempty"`
	// MemoryBytes is all the memory the model took, on the graphics card and
	// beside it, when its runtime says (contract 1.197, #964).
	MemoryBytes uint64 `json:"memory_bytes,omitempty"`
}

// BenchmarkModelSummary aggregates measured samples for one model × workload.
type BenchmarkModelSummary struct {
	ModelID            string  `json:"model_id"`
	WorkloadID         string  `json:"workload_id"`
	Samples            int     `json:"samples"`
	AvgTTFTMs          float64 `json:"avg_ttft_ms"`
	AvgPromptMs        float64 `json:"avg_prompt_ms"`
	AvgEvalMs          float64 `json:"avg_eval_ms"`
	AvgTotalMs         float64 `json:"avg_total_ms"`
	AvgPromptTokPerSec float64 `json:"avg_prompt_tok_per_sec"`
	AvgEvalTokPerSec   float64 `json:"avg_eval_tok_per_sec"`
	LoadMs             float64 `json:"load_ms,omitempty"`
	MemoryBytes        uint64  `json:"memory_bytes,omitempty"`
	WinnerScore        float64 `json:"winner_score"` // higher = better (eval tok/s weighted with TTFT)
}

// BenchmarkJob is a full comparison run.
type BenchmarkJob struct {
	ID        string                  `json:"id"`
	Status    BenchmarkStatus         `json:"status"`
	Request   BenchmarkRequest        `json:"request"`
	Progress  BenchmarkProgress       `json:"progress"`
	Samples   []BenchmarkSample       `json:"samples"`
	Summaries []BenchmarkModelSummary `json:"summaries"`
	Winners   map[string]string       `json:"winners"` // workload_id -> model_id
	// Points are the sweep's results, and Fingerprints the setups its
	// points and samples were measured with, by id (contract 1.167, #837).
	Points       []BenchmarkPoint                `json:"points,omitempty"`
	Fingerprints map[string]BenchmarkFingerprint `json:"fingerprints,omitempty"`
	// Turns are the long chat's results, in order (contract 1.180, #1337). A
	// chat that would pass the model's window has fewer than asked for.
	Turns []BenchmarkTurn `json:"turns,omitempty"`
	// Guesses are the speeds with guessing ahead on and off (contract
	// 1.181, #1337).
	Guesses []BenchmarkGuess `json:"guesses,omitempty"`
	// Offloads are the speeds with less and less of a model on the graphics
	// card, most first (contract 1.182, #1337).
	Offloads []BenchmarkOffload `json:"offloads,omitempty"`
	// Extras are the speeds with tools and pictures (contract 1.183, #1337).
	Extras []BenchmarkExtra `json:"extras,omitempty"`
	// Answers are how many questions each model got right (contract 1.219,
	// #1819).
	Answers []BenchmarkAnswers `json:"answers,omitempty"`
	// Together are the speeds of each computer alone, and of all together
	// (contract 1.185, #1337).
	Together    []BenchmarkTogether `json:"together,omitempty"`
	Error       string              `json:"error,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
	StartedAt   *time.Time          `json:"started_at,omitempty"`
	CompletedAt *time.Time          `json:"completed_at,omitempty"`
}

// TaskStatus enumerates task lifecycle.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskCancelled TaskStatus = "cancelled"
)

// Task is an orchestration unit of work.
type Task struct {
	ID             string     `json:"id"`
	ProfileID      string     `json:"profile_id"`
	ConversationID string     `json:"conversation_id,omitempty"`
	Prompt         string     `json:"prompt"`
	Status         TaskStatus `json:"status"`
	Result         string     `json:"result,omitempty"`
	Error          string     `json:"error,omitempty"`
	// ErrorCode and ErrorDetails are Error's stable code and values (#588).
	ErrorCode    string         `json:"error_code,omitempty"`
	ErrorDetails map[string]any `json:"error_details,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// SettingsView is the user-visible settings payload.
// NetworkAccess counts who could use Toskar from another computer (#711).
// Network access can be turned on when any of these is above zero, or a
// sign-in service is set up.
type NetworkAccess struct {
	// People is everyone who signs in with a username and password, or
	// still has a link to choose them: everyone but an Owner without one.
	People int `json:"people"`
	// Devices is phones, tablets, watches, and TVs connected with a code.
	Devices int `json:"devices"`
	// StaleDevices is how many of Devices are likely left over: never used
	// a day after pairing, or not used for 90 days (#1266, contract 1.109).
	// They can still connect until they're removed.
	StaleDevices int `json:"stale_devices,omitempty"`
	// Keys is API keys made in API Access, for apps and scripts.
	Keys int `json:"keys"`
	// SignInService is a trusted proxy or OpenID Connect provider that
	// signs people in.
	SignInService bool `json:"sign_in_service"`
}

// Anyone reports whether anyone at all could connect.
func (n NetworkAccess) Anyone() bool {
	return n.People > 0 || n.Devices > 0 || n.Keys > 0 || n.SignInService
}

type SettingsView struct {
	// NothingLeaves is whether Toskar refuses to connect to any other
	// computer but the ones an Admin allowed (#232, contract 1.189).
	NothingLeaves bool `json:"nothing_leaves"`
	// SignOutMinutes signs a browser out after that long without use; 0
	// never does (#232, contract 1.191).
	SignOutMinutes int `json:"sign_out_minutes"`
	// ChatKeepDays deletes a chat that long after its last use; 0 keeps
	// chats. ChatKeepFrom is when deleting begins (#232, contract 1.192).
	ChatKeepDays  int        `json:"chat_keep_days"`
	ChatKeepFrom  *time.Time `json:"chat_keep_from,omitempty"`
	DataDir       string     `json:"data_dir"`
	ModelsDir     string     `json:"models_dir"`
	RuntimesDir   string     `json:"runtimes_dir"`
	LogsDir       string     `json:"logs_dir"`
	APIHost       string     `json:"api_host"`
	APIPort       int        `json:"api_port"`
	LANAPIEnabled bool       `json:"lan_api_enabled"`
	// NetworkAccess is who could use Toskar from another computer (#711,
	// contract 1.42). Settings show it so an Admin knows that people sign in
	// with a password, devices with a code, and apps with an API key.
	NetworkAccess *NetworkAccess `json:"network_access,omitempty"`
	// RemoteAccessEnabled, RemoteAccessPort, and RemoteAccessAddress are
	// access from anywhere (#456): the listener for paired devices outside
	// the home network, its port, and the address a forwarded port is
	// reached at.
	RemoteAccessEnabled bool   `json:"remote_access_enabled"`
	RemoteAccessPort    int    `json:"remote_access_port"`
	RemoteAccessAddress string `json:"remote_access_address,omitempty"`
	// RemoteAccessPortMapping is whether Toskar asks the router to open a
	// port for it; on unless turned off.
	RemoteAccessPortMapping bool `json:"remote_access_port_mapping"`
	// RemoteAccessRelay is an organization's own relay, or "" for Toskar's;
	// RemoteAccessRelayEnrolled is whether its enrollment secret is set
	// (the secret itself is never shown).
	RemoteAccessRelay         string `json:"remote_access_relay,omitempty"`
	RemoteAccessRelayEnrolled bool   `json:"remote_access_relay_enrolled"`
	// HuggingFaceTokenSet is whether the person's Hugging Face token is
	// set, for picture and clip models behind a license (#551); the token
	// itself is never shown, and is set with huggingface_token.
	HuggingFaceTokenSet bool `json:"huggingface_token_set"`
	// OllamaPortEnabled also serves Ollama's API on port 11434, for apps
	// that assume Ollama's port; off by default. Other devices reach it
	// with a key while LANAPIEnabled is on (#1463).
	// OllamaPortListening is whether it is, and OllamaPortError why not:
	// in_use when another program, usually Ollama, has the port (#1396,
	// contract 1.127).
	OllamaPortEnabled   bool   `json:"ollama_port_enabled"`
	OllamaPortListening bool   `json:"ollama_port_listening"`
	OllamaPortError     string `json:"ollama_port_error,omitempty"`
	WebUIEnabled        bool   `json:"web_ui_enabled"`
	DiscoveryEnabled    bool   `json:"discovery_enabled"`
	NodeName            string `json:"node_name"`
	NodeID              string `json:"node_id"`
	AdvancedMode        bool   `json:"advanced_mode"`
	ModelLifecycle      string `json:"model_lifecycle"`     // automatic | manual
	IdleUnloadMinutes   int    `json:"idle_unload_minutes"` // 0 = never
	// KeepRunningInBackground keeps the local daemon (and desktop tray) alive
	// when the main window is closed. Default false. A saved schedule turns it on,
	// because the scheduler stops when the daemon stops.
	KeepRunningInBackground bool `json:"keep_running_in_background"`

	// DefaultProfileID is the preferred Chat profile when starting a new conversation.
	DefaultProfileID string `json:"default_profile_id,omitempty"`
	// DefaultExecution: automatic | local | ask
	DefaultExecution string `json:"default_execution"`
	// DownloadBehavior: ask | automatic
	DownloadBehavior string `json:"download_behavior"`
	// VoiceHearing is how voice mode and the door hear: fast (Whisper base,
	// the default) or accurate (Whisper small, better in noise and with a
	// far microphone; #1330, contract 1.122).
	VoiceHearing string `json:"voice_hearing"`
	// VoiceSmartTurn: Smart Turn hears whether a paused turn sounds
	// finished, in voice mode and at the door; off by default (#1460,
	// contract 1.131).
	VoiceSmartTurn bool `json:"voice_smart_turn"`
	// MainModelReady is how the main chat model stays ready: "" until an
	// Admin chooses (Toskar keeps it ready while it fits), "always" (kept
	// running), or "managed" (#1472, contract 1.132).
	MainModelReady string `json:"main_model_ready"`
	// MainModel is the main chat model, for Admins choosing MainModelReady:
	// the model a new chat on the default profile uses, when it's on this
	// computer.
	MainModel *MainModelView `json:"main_model,omitempty"`
	// VoiceLanguage is the one language voice mode and the door hear, such
	// as de, for a household that always speaks it; "" detects each turn's
	// (#1405, contract 1.123).
	VoiceLanguage string `json:"voice_language"`
	// VoiceLanguages is the languages a household speaks, such as "en,es":
	// voice detects each turn's language among them only; "" detects any
	// (#1494, contract 1.142).
	VoiceLanguages string `json:"voice_languages"`
	// ModelStorageLimitGB is 0 for unlimited.
	ModelStorageLimitGB int  `json:"model_storage_limit_gb"`
	SaveChatHistory     bool `json:"save_chat_history"`
	// MemoryEnabled turns persistent memory on for chats by default.
	MemoryEnabled bool `json:"memory_enabled"`
	// MemoryLearnDefault is whether Learn from conversations starts on for
	// someone who hasn't chosen (#1589, contract 1.148).
	MemoryLearnDefault bool `json:"memory_learn_default"`
	// CompactAt is when auto-compact starts sending a long chat's older
	// messages as a summary: early (40% of the model's window), normal
	// (50%), or late (70%) (contract 1.35, #342).
	CompactAt         string `json:"compact_at"`
	SaveTaskHistory   bool   `json:"save_task_history"`
	NotifyTaskFinish  bool   `json:"notify_task_finish"`
	NotifyPeerOffline bool   `json:"notify_peer_offline"`
	// NotifyNewerModels tells Admins once per new generation that an
	// installed model has a newer one (#593, contract 1.107).
	NotifyNewerModels bool `json:"notify_newer_models"`
	// StepAside unloads models from this computer's graphics card while a
	// game or another program is using it (#1363, contract 1.163). On by
	// default. StepAsideAvailable says this computer has a card it can
	// watch: not a Mac's.
	StepAside          bool `json:"step_aside"`
	StepAsideAvailable bool `json:"step_aside_available"`
	// NearbyDownloads copies a model from a joined computer on the local
	// network that has it, and lets those computers copy this one's
	// (#1084, contract 1.170). On by default.
	NearbyDownloads bool `json:"nearby_downloads"`
	// CommunityRatings shows community model ratings, downloading the
	// public summary once a day while models are browsed (#37).
	CommunityRatings bool `json:"community_ratings"`
	// QualityResults reads the public quality results from GitHub when
	// Models › Results is opened (#1415, contract 1.124). On by default.
	QualityResults bool `json:"quality_results"`
	// UpdateCheck looks at toskar.ai once a day for a newer version, and
	// says so in the app. Builds that update themselves don't check.
	UpdateCheck bool `json:"update_check"`
	// DependencyUpdates keeps the programs Toskar installs, such as
	// llama.cpp and reolink-cli, up to date by themselves (#1564, contract
	// 1.144). On by default; admins only. TOSKAR_RUNTIME_UPDATES=off turns
	// it off whatever it says.
	DependencyUpdates bool `json:"dependency_updates"`
	// AINews reads the AI news toskar.ai publishes when News is opened,
	// at most every six hours (#750).
	AINews bool `json:"ai_news"`
	// CheckLinks asks each site linked in an answer whether the page opens,
	// after the answer is written (#209, contract 1.97). Off by default:
	// it contacts every linked site.
	CheckLinks bool `json:"check_links"`
	// ProblemReports lets Report this send to Toskar's report service
	// (#588); off, reports aren't sent, and the sheet says so.
	ProblemReports bool `json:"problem_reports"`
	// RatingsPrompts asks for a rating after a model has been used a while.
	RatingsPrompts bool `json:"ratings_prompts"`
	// ShareBenchmarks shares every benchmark's speeds with the community
	// once it's done (contract 1.194, #964). Off by default.
	ShareBenchmarks bool `json:"share_benchmarks"`
	// Tool defaults: deny | ask | allow | allow-for-session
	ToolTerminal   string `json:"tool_terminal"`
	ToolFileWrites string `json:"tool_file_writes"`
	ToolGit        string `json:"tool_git"`
	// LaunchAtLogin starts Yggdrasil when the user signs in (desktop shell).
	LaunchAtLogin bool `json:"launch_at_login"`
	// DiscoveryNeedsRestart is true when enabling discovery requires a process restart
	// to rebind Bifrost to the LAN (listener already started on loopback).
	DiscoveryNeedsRestart bool `json:"discovery_needs_restart,omitempty"`
	// UILocale is the app language as a BCP 47 tag, such as "es-MX", or ""
	// to follow each device's system language (multilingual spec §6–7, §30).
	UILocale string `json:"ui_locale"`
	// SuggestModels is this person's choice that answers may offer a
	// better-fitting model to install (#707, contract 1.45); on by default.
	SuggestModels bool `json:"suggest_models"`
	// ThinkingSound is this person's choice that voice chat plays a soft
	// chime while a spoken answer takes a while (#1334, contract 1.121); on
	// by default.
	ThinkingSound bool `json:"thinking_sound"`
	// OwnThinkingSound is whether this person uploaded their own thinking
	// sound, played in place of the bubbles (#1484, contract 1.137); GET
	// /api/v1/me/thinking-sound has it.
	OwnThinkingSound bool `json:"own_thinking_sound"`
	// OwnAvatar is whether this person added their own voice chat avatar
	// (#1477, contract 1.138); GET /api/v1/me/avatar has it, and
	// voice_avatar "own" shows it.
	OwnAvatar bool `json:"own_avatar"`
	// AvatarUploads is whether Members may add their own avatar (#1477,
	// contract 1.138); on by default. Admins always may.
	AvatarUploads bool `json:"avatar_uploads"`
	// VoiceAvatar is the character this person sees in voice chat (#1369,
	// contract 1.130): a built-in character's id, "ratatoskr" until the
	// person chooses (contract 1.135), or "none" for the plain circle.
	VoiceAvatar string `json:"voice_avatar"`
	// VoiceFillers is this person's own phrases that voice chat says while
	// an answer waits on a tool (#1493, contract 1.136).
	VoiceFillers VoiceFillers `json:"voice_fillers"`
	// AssistantLanguageMode is the language answers are written in (§11,
	// §30): "auto", the language the person writes in (the default); "app",
	// the App language; or "language", AssistantLanguage. A language asked
	// for in a message always wins.
	AssistantLanguageMode string `json:"assistant_language_mode"`
	// AssistantLanguage is the BCP 47 tag answers are written in with
	// AssistantLanguageMode "language", such as "de".
	AssistantLanguage string `json:"assistant_language"`
	// AutomationDigest is the time of day, such as "08:00", one digest of
	// every automation's results goes out, or "" for none (#204), in
	// AutomationDigestZone, an IANA time zone.
	AutomationDigest     string `json:"automation_digest"`
	AutomationDigestZone string `json:"automation_digest_zone"`
}

// Recommendation explains a recommended model setup.
type Recommendation struct {
	Purpose      string      `json:"purpose"`
	Roles        []ModelRole `json:"roles"`
	Models       []Model     `json:"models"`
	Reason       string      `json:"reason"`
	StorageBytes uint64      `json:"estimated_storage_bytes"`
	VRAMBytes    uint64      `json:"estimated_vram_bytes"`
	// CommunityChosen is true when community ratings moved the main model
	// ahead of the curated first choice.
	CommunityChosen bool `json:"community_chosen,omitempty"`
}

// VoiceFillers is a person's own phrases for voice chat to say while an
// answer waits on a tool (#1493), by kind: web, files, data, calendar,
// home, messages, code, media, other, and still, said when a tool is still
// running a while later. They're added to the built-in phrases, or replace
// them when Replace is set, and said only when the answer is in Language
// ("" for any).
type VoiceFillers struct {
	Replace  bool                `json:"replace"`
	Language string              `json:"language,omitempty"`
	Phrases  map[string][]string `json:"phrases"`
}

// OwnAvatarSaved answers PUT /api/v1/me/avatar (#1477, contract 1.138).
// Removed counts the parts Toskar left out of the picture, such as a
// script or a link to another site.
type OwnAvatarSaved struct {
	Removed int `json:"removed"`
}

// CarAvatar is one's own avatar as CarPlay shows it (yeixio/toskar-apps#547):
// each state's loop, 240-pixel PNGs in base64.
type CarAvatar struct {
	Listening []string `json:"listening"`
	Thinking  []string `json:"thinking"`
	Answering []string `json:"answering"`
}

// Dependency is a program Toskar installs for a feature and keeps up to
// date (#1564, contract 1.144), in Settings › About.
type Dependency struct {
	// ID is llamacpp, sdcpp, kitten, or reolink-cli.
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	// Version is the installed version, when one is.
	Version string `json:"version,omitempty"`
	// Wanted is the version this Toskar installs, when it's pinned.
	Wanted string `json:"wanted,omitempty"`
	// Updates is how it's kept current: automatic (checked as Toskar
	// starts and weekly), off (an automatic one turned off for itself,
	// #1574, contract 1.149), with_toskar (pinned, so a Toskar update brings
	// a newer one, since it can change answers or voices), or bundled (it
	// ships inside the app).
	Updates string `json:"updates"`
	// State is current, update_ready, updating, not_installed, or failed.
	State string `json:"state"`
	// CanUpdate is true when Update now can install a newer one.
	CanUpdate bool       `json:"can_update"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	// Problem is why the last check or update failed, or what's pending.
	Problem string `json:"problem,omitempty"`
}

// DependencyPatch is PATCH /api/v1/dependencies/{id} (#1574, contract
// 1.149): updates is automatic or off.
type DependencyPatch struct {
	Updates string `json:"updates"`
}

// Dependencies is GET /api/v1/dependencies (#1564, contract 1.144).
type Dependencies struct {
	// AutomaticUpdates is the dependency_updates setting, false also when
	// ForcedOff.
	AutomaticUpdates bool `json:"automatic_updates"`
	// ForcedOff is true when TOSKAR_RUNTIME_UPDATES=off turns them off.
	ForcedOff    bool         `json:"forced_off,omitempty"`
	Dependencies []Dependency `json:"dependencies"`
}

// ChatImportPreview is what an export holds, before anything is saved
// (#1359, contract 1.145): POST /api/v1/imports/chats?preview=true.
type ChatImportPreview struct {
	// Source is chatgpt, claude, or openwebui.
	Source string `json:"source"`
	// Chats are newest first; Index is what POST takes back in "chats".
	Chats    []ChatImportItem `json:"chats"`
	Messages int              `json:"messages"`
	// Projects are the export's projects (#1578, contract 1.155): Claude's
	// by name, with no chats (its export doesn't say which chats were in
	// them), and ChatGPT's unnamed ones with their chats. POST with
	// projects=true makes them Toskar projects.
	Projects []ChatImportProject `json:"projects,omitempty"`
}

// ChatImportProject is one project of an export.
type ChatImportProject struct {
	Name  string `json:"name"`
	Chats int    `json:"chats"`
}

// ChatImportItem is one chat of an export.
type ChatImportItem struct {
	Index    int    `json:"index"`
	Title    string `json:"title"`
	Messages int    `json:"messages"`
	// Project is the name of the export's project the chat was in, if any.
	Project   string    `json:"project,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ChatImportResult is what an import saved.
type ChatImportResult struct {
	Source   string `json:"source"`
	Imported int    `json:"imported"`
	Messages int    `json:"messages"`
	// Projects is how many projects the import made (#1578).
	Projects int `json:"projects,omitempty"`
}

// ChatMatch is a chat whose messages hold the words searched for (#1365),
// with the newest matching message's text around them.
type ChatMatch struct {
	ConversationID string    `json:"conversation_id"`
	Title          string    `json:"title"`
	MessageID      string    `json:"message_id"`
	Role           string    `json:"role"`
	Snippet        string    `json:"snippet"`
	CreatedAt      time.Time `json:"created_at"`
	// ByMeaning is a match on what the chat was about, from the installed
	// embedding model, rather than on its words (#1585).
	ByMeaning bool `json:"by_meaning,omitempty"`
}

// ChatImports is how many of the person's chats were imported, for
// Settings › Your data, and DELETE's answer: how many it removed.
type ChatImports struct {
	Imported int `json:"imported"`
	Removed  int `json:"removed,omitempty"`
}

// MemorySuggestion is something to remember found in imported chats
// (#1578, contract 1.150). It is only shown: the person saves the ones
// they choose.
type MemorySuggestion struct {
	Content  string `json:"content"`
	Category string `json:"category,omitempty"`
	// Evidence quotes the person's words it rests on.
	Evidence       string `json:"evidence"`
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title,omitempty"`
}

// MemorySuggestions is a look through imported chats for things to
// remember: state is idle, running, done, or failed.
type MemorySuggestions struct {
	State string `json:"state"`
	// Read and Total count the imported chats looked through.
	Read        int                `json:"read"`
	Total       int                `json:"total"`
	Suggestions []MemorySuggestion `json:"suggestions"`
	Problem     string             `json:"problem,omitempty"`
}
