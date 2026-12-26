package models

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Runtime-memory thresholds and buffers live here so the model cards and the
// recommendation path do not each invent a multiplier.
//
// Headroom is the memory a model may use divided by the low runtime
// estimate. That's unified memory on Apple Silicon, or system RAM less
// systemReserveBytes everywhere else. Dedicated VRAM is not added on top of
// system RAM; a model that needs more than the card has is tight at best
// (cardFit).
//
//	>= 1.50  excellent
//	>= 1.20  good
//	>= 0.95  tight
//	>= 0.75  heavy
//	<  0.75  unsupported
//
// Swap is reported and mentioned as a degraded fallback. It is not added to capacity.
const (
	headroomExcellent = 1.50
	headroomGood      = 1.20
	headroomTight     = 0.95
	headroomHeavy     = 0.75

	// runningContextTokens is the window a chat model starts with when
	// nothing bigger fits well (AutoContext, #962), and what llamacpp
	// starts one with when it's given none.
	runningContextTokens = 8192

	// Weights are memory-mapped. The low estimate is the file plus KV cache
	// and a scratch buffer. The high estimate adds runtimeOverheadFraction
	// of the weights for copies and backend buffers.
	runtimeScratchBytes     = 512 << 20
	runtimeOverheadFraction = 0.08

	// KV cache, bytes per token per billion parameters.
	// The low rate matches grouped-query attention (Qwen, Llama 3).
	// The high rate matches full multi-head attention.
	kvBytesPerTokenPerBillionLow  = 8000
	kvBytesPerTokenPerBillionHigh = 20000

	// Used only when the artifact size is missing, so the estimate is marked approximate.
	unknownQuantBytesPerParam = 0.55

	// visionComputeBytes is the image encoder's working memory, on top of
	// its projector file, for a model that sees pictures (#751).
	visionComputeBytes = 1 << 30

	// On Apple silicon, a model that needs more than graphicsTightShare of
	// what the graphics may use is tight, and one that needs more than all
	// of it can't run there: llama.cpp's Metal backend stops with "out of
	// memory" however much memory the Mac has (#751).
	graphicsTightShare = 0.85

	// systemReserveBytes is what the operating system and other apps keep
	// on a computer without unified memory (#932). Without it, 6.5 GB on
	// an 8 GB computer was a good fit.
	systemReserveBytes = 2 << 30
)

// FitOptions carries measurements and the context window the daemon actually runs.
type FitOptions struct {
	// ContextTokens overrides the running window. Zero uses the window the
	// model starts with on this hardware (AutoContext, #962).
	ContextTokens int
	// Slots is how many requests each model answers at once, by model ID
	// (#1135): each keeps the whole window, so its cache is that many
	// times the size. A model that isn't listed answers one at a time.
	Slots            map[string]int
	Proven           map[string]bool
	Measured         map[string]MeasuredRun
	LoadedModelNames []string
	// Community is community ratings by model ID, from hardware like this
	// computer's; nil leaves recommendations to the curated order.
	Community map[string]CommunitySignal
	// Speeds are how fast people with hardware like the computer's ran each
	// model, by model ID (#964). One measured here comes before them.
	Speeds map[string]CommunitySpeed
}

// CommunitySpeed is the median speed of the people who shared one.
type CommunitySpeed struct {
	TokPerSec float64
	People    int
}

// MeasuredRun is a prior successful load or benchmark on this machine.
type MeasuredRun struct {
	TokPerSec       float64
	PeakMemoryBytes uint64
	UsedSwap        bool
}

// ClassifyFit estimates runtime memory and grades one model against one machine.
func ClassifyFit(e CatalogEntry, hw contracts.HardwareInventory, nodeID, nodeName string, opts FitOptions) contracts.ModelFit {
	fit := contracts.ModelFit{
		ModelID:        e.ID,
		NodeID:         nodeID,
		NodeName:       nodeName,
		Quantization:   strings.TrimSpace(e.Variant),
		InstallAllowed: true,
	}
	if !backendSupported(e, hw) {
		fit.Label = contracts.FitUnsupported
		fit.Reason = "This model is not compatible with this machine."
		fit.InstallAllowed = false
		return fit
	}

	capacity, kind := machineCapacity(hw)
	fit.TotalMemoryBytes = capacity
	fit.AvailableMemoryBytes = hw.Memory.AvailableBytes
	fit.MemoryKind = kind
	fit.ContextTokens = opts.ContextTokens
	if fit.ContextTokens <= 0 {
		fit.ContextTokens = AutoContextSlots(e, hw, opts.Slots[e.ID])
	}

	weights, approx := weightBytes(e)
	fit.WeightBytes = weights
	fit.Approximate = approx
	if weights == 0 {
		fit.Label = contracts.FitGood
		fit.Reason = "Memory requirement unknown; treat as provisional."
		return fit
	}
	if capacity == 0 {
		fit.Label = contracts.FitTight
		fit.Reason = "Could not measure this computer's memory."
		fit.ExpectedMemoryBytes = weights
		return fit
	}

	billions := parameterBillions(e.Parameters)
	if billions <= 0 {
		bpp := quantBytesPerParam(e.Variant)
		billions = float64(weights) / (bpp * 1e9)
		fit.Approximate = true
	}
	// A mixture-of-experts model's cache is its attention's, which is the
	// size of its active parameters' model, not of all its experts' (#1140).
	if active := parameterBillions(e.ActiveParameters); active > 0 && active < billions {
		billions = active
	}
	// Each slot has a window of its own (#1135), and the cache type follows
	// one slot's window, as llamacpp sets it.
	slots := max(1, opts.Slots[e.ID])
	ctx := float64(fit.ContextTokens)
	kvLow := uint64(billions*ctx*kvBytesPerTokenPerBillionLow/attentionShare(e)*cacheShare(fit.ContextTokens)) * uint64(slots)
	kvHigh := uint64(billions*ctx*kvBytesPerTokenPerBillionHigh/attentionShare(e)*cacheShare(fit.ContextTokens)) * uint64(slots)
	vision := visionBytes(e)
	draftLow, draftHigh := draftBytes(e, ctx*float64(slots))
	low := weights + vision + draftLow + kvLow + runtimeScratchBytes
	high := weights + vision + draftHigh + kvHigh + runtimeScratchBytes + uint64(float64(weights)*runtimeOverheadFraction)
	if high < low {
		high = low
	}

	measured, hasMeasured := opts.Measured[e.ID]
	if hasMeasured && measured.PeakMemoryBytes > 0 {
		// A run is measured with one slot; more add their caches to it.
		extra := kvLow / uint64(slots) * uint64(slots-1)
		low = measured.PeakMemoryBytes + extra
		high = measured.PeakMemoryBytes + extra
		fit.Approximate = false
	}

	fit.RuntimeMemoryLowBytes = low
	fit.RuntimeMemoryHighBytes = high
	fit.ExpectedMemoryBytes = low
	usable := capacity
	if kind == "system" && capacity > 2*systemReserveBytes {
		usable -= systemReserveBytes
	}
	fit.Headroom = float64(usable) / float64(low)
	fit.Label = labelForHeadroom(fit.Headroom)
	fit.Reason = reasonForLabel(fit.Label)
	fit.EstTokPerSec = estimateTokPerSec(e, hw, low, readPerToken(e, weights, low), capacity)
	if card := cardMemory(hw); card > 0 && low > card {
		// A model split between the card and system memory runs at the
		// processor's pace, which the estimate doesn't know (#984): on a
		// 16 GB laptop card it said about 62 tokens a second for Qwen 3.6
		// 35B-A3B, which answered at 6.3, and 19 for Qwen 2.5 32B, which
		// answered at 3.8. No number until a run here measures one.
		fit.EstTokPerSec = 0
	}
	fit.GPUNote = gpuNote(hw, low)
	if kind == "unified" && !opts.Proven[e.ID] && !hasMeasured {
		graphicsFit(&fit, low, SharedGraphics(capacity))
	} else if card := cardMemory(hw); card > 0 && !opts.Proven[e.ID] && !hasMeasured {
		cardFit(&fit, low, card, readPerToken(e, weights, low))
	}
	fit.InstallAllowed = fit.Label != contracts.FitUnsupported
	fit.Recommendations = recommendationsFor(fit.Label, kind)

	if avail := hw.Memory.AvailableBytes; avail > 0 && avail < low && fit.InstallAllowed {
		fit.RuntimeWarning = "Right now other apps are using the memory this needs: close some before running it."
	}
	if others := otherLoaded(e, opts.LoadedModelNames); len(others) > 0 && hw.Memory.AvailableBytes > 0 && hw.Memory.AvailableBytes < low {
		// About now, not the fit: the fit is the machine's, and the loaded
		// model makes room when this one runs (#1270).
		fit.RuntimeWarning = fmt.Sprintf("Right now %s is using the memory this needs, so it's unloaded first when this runs.", strings.Join(others, " and "))
	}

	proven := opts.Proven[e.ID] || (hasMeasured && (measured.TokPerSec > 0 || measured.PeakMemoryBytes > 0))
	if proven && fit.Label == contracts.FitUnsupported {
		fit.Label = contracts.FitHeavy
		fit.InstallAllowed = true
		fit.KnownToRun = true
		if hasMeasured && measured.UsedSwap {
			fit.Reason = "Known to run with swap."
		} else {
			fit.Reason = "Known to run on this machine."
		}
		fit.Recommendations = recommendationsFor(fit.Label, kind)
	} else if proven {
		fit.KnownToRun = true
		if hasMeasured && measured.PeakMemoryBytes > 0 {
			fit.Reason = fmt.Sprintf("Measured peak memory: %s. Previously ran successfully on this machine.", formatGiB(measured.PeakMemoryBytes))
		} else if hasMeasured && measured.UsedSwap {
			fit.Reason = "Known to run with swap."
		} else if opts.Proven[e.ID] && fit.Label == contracts.FitHeavy {
			fit.Reason = "Known to run on this machine."
		}
	}
	if hasMeasured && measured.TokPerSec > 0 {
		fit.EstTokPerSec = measured.TokPerSec
		fit.TokPerSecMeasured = true
	} else if shared := opts.Speeds[e.ID]; shared.TokPerSec > 0 {
		fit.EstTokPerSec, fit.TokPerSecPeople = shared.TokPerSec, shared.People
	}
	return fit
}

// graphicsFit holds a model on Apple silicon to what its graphics may use
// (#751): over all of it, it's heavy at best, and over most of it, tight;
// short says so, with what it needs and what there is.
func graphicsFit(fit *contracts.ModelFit, need, share uint64) {
	var label contracts.FitLabel
	switch {
	case need > share:
		label = contracts.FitHeavy
		fit.Reason = fmt.Sprintf("Needs about %s of graphics memory; this Mac's graphics can use %s.", formatGiB(need), formatGiB(share))
	case float64(need) > float64(share)*graphicsTightShare:
		label = contracts.FitTight
		fit.Reason = fmt.Sprintf("Needs about %s of the %s of graphics memory this Mac can use.", formatGiB(need), formatGiB(share))
	default:
		return
	}
	if fitRank(label) < fitRank(fit.Label) {
		fit.Label = label
	} else {
		fit.Reason = reasonForLabel(fit.Label)
	}
	fit.Short, fit.NeedBytes, fit.HaveBytes = "shared", need, share
}

// cardFit holds a model to a graphics card's own memory (#932): one that
// needs more runs partly on the processor, far slower than a good fit
// promises, so it's tight at best, and short says so.
func cardFit(fit *contracts.ModelFit, need, card, read uint64) {
	if need <= card {
		return
	}
	if read < need && read <= card {
		// A mixture-of-experts model whose experts don't fit the card runs
		// with them in system memory, llama.cpp's --fit putting them there
		// first, and the rest on the card (#984): each token reads a few
		// experts, so it isn't held to the card as a dense model is.
		if fitRank(fit.Label) > fitRank(contracts.FitGood) {
			fit.Label = contracts.FitGood
		}
		if fitRank(fit.Label) >= fitRank(contracts.FitGood) {
			fit.Reason = fmt.Sprintf("Needs about %s; this computer's graphics card has %s, so its experts run from system memory and the rest on the card.", formatGiB(need), formatGiB(card))
		}
		return
	}
	if fitRank(fit.Label) > fitRank(contracts.FitTight) {
		fit.Label = contracts.FitTight
	}
	if fit.Label == contracts.FitTight {
		fit.Reason = fmt.Sprintf("Needs about %s; this computer's graphics card has %s, so the rest runs on the processor, more slowly.", formatGiB(need), formatGiB(card))
	}
	fit.Short, fit.NeedBytes, fit.HaveBytes = "graphics", need, card
}

// cardMemory is the memory of the graphics cards a model can run on: ones
// with their own memory and a graphics backend.
func cardMemory(hw contracts.HardwareInventory) uint64 {
	var total uint64
cards:
	for _, a := range hw.Accelerators {
		if a.DedicatedVRAM == 0 {
			continue
		}
		for _, b := range a.Backends {
			switch strings.ToLower(b) {
			case "cuda", "hip", "rocm", "vulkan", "sycl":
				total += a.DedicatedVRAM
				continue cards
			}
		}
	}
	return total
}

// fitRank orders labels from unsupported (0) to excellent.
func fitRank(l contracts.FitLabel) int {
	switch l {
	case contracts.FitExcellent:
		return 4
	case contracts.FitGood:
		return 3
	case contracts.FitTight:
		return 2
	case contracts.FitHeavy:
		return 1
	}
	return 0
}

// visionBytes is what a model that sees pictures adds: its projector and
// the image encoder's working memory (#751).
func visionBytes(e CatalogEntry) uint64 {
	if e.Projector == nil || e.Projector.SizeBytes <= 0 {
		return 0
	}
	return uint64(e.Projector.SizeBytes) + visionComputeBytes
}

// draftBytes is what a model's draft adds besides its weights, which
// SizeBytes counts: its own window of ctx tokens.
func draftBytes(e CatalogEntry, ctx float64) (low, high uint64) {
	if e.Draft == nil || e.Draft.SizeBytes <= 0 {
		return 0, 0
	}
	billions := float64(e.Draft.SizeBytes) / (quantBytesPerParam(e.Variant) * 1e9)
	return uint64(billions * ctx * kvBytesPerTokenPerBillionLow), uint64(billions * ctx * kvBytesPerTokenPerBillionHigh)
}

// longWindow is llamacpp.LongWindow: past it, a chat model's cache is q8_0,
// 17/32 of the default f16's size (#962).
const longWindow = 32768

// cacheShare is the size of a window's cache against an f16 one.
func cacheShare(window int) float64 {
	if window > longWindow {
		return 17.0 / 32
	}
	return 1
}

// readPerToken is how much of a model's memory each token reads: all of
// it, or for a mixture-of-experts model, its active parameters' share of
// the weights and all the rest (#1140).
func readPerToken(e CatalogEntry, weights, need uint64) uint64 {
	total, active := parameterBillions(e.Parameters), parameterBillions(e.ActiveParameters)
	if total <= 0 || active <= 0 || active >= total || weights > need {
		return need
	}
	return need - weights + uint64(float64(weights)*active/total)
}

// attentionShare is how many layers there are for each one that keeps a
// key/value cache: 1, or a hybrid model's FullAttentionInterval (#962).
func attentionShare(e CatalogEntry) float64 {
	if e.FullAttentionInterval > 1 {
		return float64(e.FullAttentionInterval)
	}
	return 1
}

func labelForHeadroom(headroom float64) contracts.FitLabel {
	switch {
	case headroom >= headroomExcellent:
		return contracts.FitExcellent
	case headroom >= headroomGood:
		return contracts.FitGood
	case headroom >= headroomTight:
		return contracts.FitTight
	case headroom >= headroomHeavy:
		return contracts.FitHeavy
	default:
		return contracts.FitUnsupported
	}
}

func reasonForLabel(label contracts.FitLabel) string {
	switch label {
	case contracts.FitExcellent:
		return "Plenty of memory headroom."
	case contracts.FitGood:
		return "Should run comfortably."
	case contracts.FitTight:
		return "Should run, but memory headroom is limited."
	case contracts.FitHeavy:
		return "May require swap or reduced context."
	default:
		return "This model is not compatible with this machine."
	}
}

func recommendationsFor(label contracts.FitLabel, kind string) []string {
	if label != contracts.FitTight && label != contracts.FitHeavy {
		return nil
	}
	out := []string{
		"Close memory-heavy apps",
		"Reduce context length",
		"Avoid running multiple large models at once",
	}
	if kind == "unified" && label == contracts.FitHeavy {
		out = append([]string{"Expect macOS to use swap"}, out...)
	}
	return out
}

func machineCapacity(hw contracts.HardwareInventory) (uint64, string) {
	var unified uint64
	var dedicated uint64
	for _, a := range hw.Accelerators {
		if a.UnifiedMemory > 0 && a.DedicatedVRAM == 0 {
			if a.UnifiedMemory > unified {
				unified = a.UnifiedMemory
			}
		}
		if a.DedicatedVRAM > 0 {
			dedicated += a.DedicatedVRAM
		}
	}
	// Unified memory is the same pool as system RAM. Do not add them.
	if unified > 0 {
		capacity := unified
		if hw.Memory.TotalBytes > capacity {
			capacity = hw.Memory.TotalBytes
		}
		return capacity, "unified"
	}
	if hw.Memory.TotalBytes > 0 {
		return hw.Memory.TotalBytes, "system"
	}
	if dedicated > 0 {
		return dedicated, "system"
	}
	return 0, ""
}

func gpuNote(hw contracts.HardwareInventory, runtimeLow uint64) string {
	var dedicated uint64
	offload := false
	for _, a := range hw.Accelerators {
		dedicated += a.DedicatedVRAM
		for _, b := range a.Backends {
			switch strings.ToLower(b) {
			case "cuda", "hip", "rocm", "metal", "cpu", "vulkan":
				offload = true
			}
		}
	}
	if dedicated == 0 || runtimeLow == 0 {
		return ""
	}
	if dedicated >= runtimeLow {
		return "Good GPU fit"
	}
	if offload {
		return "Partial GPU offload expected"
	}
	return ""
}

func backendSupported(e CatalogEntry, hw contracts.HardwareInventory) bool {
	if len(e.Runtime) == 0 {
		return true
	}
	for _, rt := range e.Runtime {
		switch strings.ToLower(strings.TrimSpace(rt)) {
		case "", "llamacpp", "cpu", "gguf":
			return true
		case "metal", "mlx":
			if hasBackend(hw, "metal") {
				return true
			}
		case "cuda":
			if hasBackend(hw, "cuda") {
				return true
			}
		case "hip", "rocm":
			if hasBackend(hw, "hip") || hasBackend(hw, "rocm") {
				return true
			}
		}
	}
	return false
}

func hasBackend(hw contracts.HardwareInventory, name string) bool {
	for _, a := range hw.Accelerators {
		for _, b := range a.Backends {
			if strings.EqualFold(b, name) {
				return true
			}
		}
	}
	return false
}

func weightBytes(e CatalogEntry) (uint64, bool) {
	if e.SizeBytes > 0 {
		if e.LazyBytes > 0 && e.LazyBytes < e.SizeBytes {
			return e.SizeBytes - e.LazyBytes, false
		}
		return e.SizeBytes, false
	}
	billions := parameterBillions(e.Parameters)
	if billions > 0 {
		return uint64(billions * 1e9 * quantBytesPerParam(e.Variant)), true
	}
	if e.MemoryNeededBytes > 0 {
		return e.MemoryNeededBytes, true
	}
	return 0, true
}

func quantBytesPerParam(variant string) float64 {
	v := strings.ToUpper(variant)
	switch {
	case strings.Contains(v, "Q2"):
		return 0.35
	case strings.Contains(v, "Q3"):
		return 0.40
	case strings.Contains(v, "Q4"):
		return 0.55
	case strings.Contains(v, "Q5"):
		return 0.65
	case strings.Contains(v, "Q6"):
		return 0.80
	case strings.Contains(v, "Q8"):
		return 1.05
	case strings.Contains(v, "FP16"), strings.Contains(v, "F16"):
		return 2.0
	case strings.Contains(v, "FP32"), strings.Contains(v, "F32"):
		return 4.0
	default:
		return unknownQuantBytesPerParam
	}
}

func parameterBillions(parameters string) float64 {
	s := strings.TrimSpace(strings.ToUpper(parameters))
	s = strings.TrimSuffix(s, "B")
	if s == "" || strings.ContainsAny(s, "X ") {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return 0
	}
	return f
}

func otherLoaded(e CatalogEntry, names []string) []string {
	var out []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if strings.EqualFold(name, e.DisplayName) || strings.EqualFold(name, e.ID) {
			continue
		}
		out = append(out, name)
	}
	return out
}

func formatGiB(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
}
