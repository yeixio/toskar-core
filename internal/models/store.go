package models

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

const (
	// shelfSize is how many models a shelf shows.
	shelfSize = 8
	// picksSize is how many models are recommended first.
	picksSize = 3
	// smallSize is the largest model on the small and fast shelf.
	smallSize = 3_000_000_000
	// newFor is how long a model counts as new.
	newFor = 60 * 24 * time.Hour
	// newLikes keeps uploads nobody has noticed off the new shelf: Hugging
	// Face's newest is mostly those.
	newLikes = 20
)

// memoryForSize estimates what a model needs from its file: the catalog's
// entries need about this much more than their file, for context.
const memoryForSize = 1.2

var (
	codeNames = regexp.MustCompile(`(?i)cod(e|er|ing|estral)\b|devstral|starcoder|programming`)
	// quantWords differ between uploads of one model.
	// notNameChars differ too: Qwen2.5 and Qwen 2.5.
	notNameChars = regexp.MustCompile(`[^\pL\pN.]`)
	sameModel    = regexp.MustCompile(`(?i)[-_ ](gguf|q\d\w*|imatrix|i1|bf16|f16|instruct|chat)\b`)
	// paramsInName is a size in billions in a name, such as 27B in "Qwen3.8
	// 27B"; not E4B or 4GB.
	paramsInName = regexp.MustCompile(`(?i)(?:^|[^\pL\pN.])(\d+(?:\.\d+)?)\s?b\b`)
)

const (
	// leastModelBytes is the smallest file that's a whole chat model; below
	// it is an adapter or a piece of one (#1344).
	leastModelBytes = 200_000_000
	// leastBytesPerParam is the least a whole model's file takes for each
	// of its parameters, at 1.6 bits; a 27B model's isn't 1.2 GB (#1344).
	leastBytesPerParam = 0.2
)

// StoreListings are the store's raw listings from Hugging Face.
type StoreListings struct {
	Trending, Liked, Code []contracts.StoreModel
	// New are known makers' and quantizers' recent uploads, most noticed
	// first, from the daily store (#1529).
	New []contracts.StoreModel
	// Categories are the daily store's top models for what a model is
	// good at, by StoreCategories id (#1580).
	Categories map[string][]contracts.StoreModel
}

// StoreCategory is a shelf of models good at one thing (#1580). Its models
// carry Tag, so the store page can browse by it.
type StoreCategory struct {
	ID, Tag string
	// Names are what Hugging Face's names say for it, for models the
	// daily store didn't list in it.
	Names *regexp.Regexp
}

// StoreCategories are the store's category shelves, in the order they show.
var StoreCategories = []StoreCategory{
	{ID: "reasoning", Tag: "reasoning", Names: regexp.MustCompile(`(?i)reason|thinking|\bqwq\b|[-_]r1\b|magistral|phi-4-mini-flash`)},
	{ID: "tools", Tag: "tools", Names: regexp.MustCompile(`(?i)tool|function|agent|hermes|xlam|toolace`)},
	{ID: "long_context", Tag: "long_context", Names: regexp.MustCompile(`(?i)\b(128k|200k|256k|512k|1m|long)\b|[-_](128k|256k|1m)`)},
	{ID: "languages", Tag: "multilingual", Names: regexp.MustCompile(`(?i)multilingual|translat|\baya\b|seallm|sailor|euro|swallow|llama-3-elyza|jais|sea-lion`)},
	// Embedding models don't chat: Knowledge and memory search use them,
	// and they stay off every other shelf.
	{ID: "embeddings", Tag: "embedding", Names: regexp.MustCompile(`(?i)embed`)},
}

// StoreShelves arranges the store's front page: Hugging Face's rankings for
// this computer, and Toskar's tested models. What doesn't fit here is left out,
// so anything on a shelf can be installed and run. now is for the new shelf.
func StoreShelves(listings StoreListings, catalog []CatalogEntry, installed map[string]bool, bestOverall string, hw contracts.HardwareInventory, opts FitOptions, now time.Time) []contracts.StoreShelf {
	source := map[string]string{}
	byID := map[string]*CatalogEntry{}
	tested := map[string]bool{}
	for i, e := range catalog {
		source[entryRepo(e)] = e.ID
		byID[e.ID] = &catalog[i]
		if !e.Dynamic {
			tested[nameKey(e.DisplayName)] = true
		}
	}
	prepare := func(list []contracts.StoreModel) []contracts.StoreModel {
		out := make([]contracts.StoreModel, 0, len(list))
		for _, m := range list {
			if id, ok := source[m.RepoID]; ok {
				m.CatalogID = id
			}
			// The tested entry stands for an upload of the same model
			// under another spelling, and a file that isn't a whole model
			// isn't listed (#1344).
			if m.CatalogID == "" && (tested[nameKey(m.DisplayName)] || !wholeModel(m)) {
				continue
			}
			m.Installed = installed[m.ID] || installed[m.CatalogID]
			m.Tags = categoryTags(m)
			storeLicense(&m, byID[m.CatalogID])
			// No size means no saying it fits, and usually a model in parts
			// that install from a link can't fetch.
			fit := storeFit(m, hw, opts)
			if fit == nil || !runsHere(*fit) {
				continue
			}
			m.Fit = fit
			out = append(out, m)
		}
		return out
	}
	trending, liked, code, releases := prepare(listings.Trending), prepare(listings.Liked), prepare(listings.Code), prepare(listings.New)
	categories := map[string][]contracts.StoreModel{}
	for _, c := range StoreCategories {
		listed := slices.Clone(listings.Categories[c.ID])
		for i := range listed {
			if !slices.Contains(listed[i].Tags, c.Tag) {
				listed[i].Tags = append(slices.Clone(listed[i].Tags), c.Tag)
			}
		}
		categories[c.ID] = prepare(listed)
	}
	everything := slices.Concat(trending, liked, code, releases)
	for _, c := range StoreCategories {
		everything = append(everything, categories[c.ID]...)
	}
	// Only the embeddings shelf lists embedding models.
	everything = filterStore(everything, func(m contracts.StoreModel) bool { return !slices.Contains(m.Tags, "embedding") })

	testedList := testedModels(catalog, installed, hw, opts)
	// Measured to finish tasks first, then Hugging Face's ranking, then the
	// rest of what's been tested for code.
	var finishes, testedCode []contracts.StoreModel
	for _, m := range testedList {
		switch {
		case slices.Contains(m.Tags, "tasks"):
			finishes = append(finishes, m)
		case slices.Contains(m.Tags, "coding"):
			testedCode = append(testedCode, m)
		}
	}
	rankedCode := filterStore(code, func(m contracts.StoreModel) bool {
		return codeNames.MatchString(m.RepoID) || slices.Contains(m.Tags, "coding")
	})

	fresh := filterStore(everything, func(m contracts.StoreModel) bool {
		return m.Likes >= newLikes && !m.CreatedAt.IsZero() && now.Sub(m.CreatedAt) < newFor
	})
	slices.SortStableFunc(fresh, func(a, b contracts.StoreModel) int { return b.CreatedAt.Compare(a.CreatedAt) })
	// Known makers' releases come first, in the daily store's order: how
	// much each has been noticed (#1529).
	fresh = slices.Concat(filterStore(releases, func(m contracts.StoreModel) bool {
		return !m.CreatedAt.IsZero() && now.Sub(m.CreatedAt) < newFor
	}), fresh)
	everyday := filterStore(everything, func(m contracts.StoreModel) bool { return slices.Contains(m.Tags, "general") })
	slices.SortStableFunc(everyday, byLikes)
	sees := filterStore(everything, func(m contracts.StoreModel) bool { return slices.Contains(m.Tags, "vision") })
	slices.SortStableFunc(sees, byLikes)
	unsafe := filterStore(everything, func(m contracts.StoreModel) bool { return slices.Contains(m.Tags, "uncensored") })
	slices.SortStableFunc(unsafe, byLikes)
	// Each category: the daily store's top picks for it, then any other
	// model whose name says it, most liked first (#1580).
	categoryShelves := make([]contracts.StoreShelf, 0, len(StoreCategories))
	for _, c := range StoreCategories {
		named := filterStore(everything, func(m contracts.StoreModel) bool {
			return slices.Contains(m.Tags, c.Tag) && !slices.Contains(m.Tags, "uncensored")
		})
		slices.SortStableFunc(named, byLikes)
		listed := filterStore(categories[c.ID], func(m contracts.StoreModel) bool { return !slices.Contains(m.Tags, "uncensored") })
		categoryShelves = append(categoryShelves, contracts.StoreShelf{ID: c.ID, Models: slices.Concat(listed, named)})
	}
	small := filterStore(everything, func(m contracts.StoreModel) bool { return m.SizeBytes > 0 && m.SizeBytes <= smallSize })
	slices.SortStableFunc(small, byLikes)

	picks := storePicks(testedList, trending, bestOverall)
	// Popular now doesn't start with the picks right above it (#1344).
	popular := filterStore(trending, func(m contracts.StoreModel) bool {
		return !slices.ContainsFunc(picks, func(p contracts.StoreModel) bool { return p.ID == m.ID })
	})
	shelves := []contracts.StoreShelf{
		{ID: "picks", Models: picks},
		{ID: "popular", Models: popular},
		{ID: "top_rated", Models: liked},
		{ID: "new", Models: fresh},
		{ID: "everyday", Models: everyday},
		{ID: "code", Models: slices.Concat(finishes, rankedCode, testedCode)},
		{ID: "sees", Models: sees},
	}
	shelves = append(shelves, categoryShelves...)
	shelves = append(shelves,
		contracts.StoreShelf{ID: "uncensored", Models: unsafe},
		contracts.StoreShelf{ID: "small", Models: small},
		contracts.StoreShelf{ID: "tested", Models: testedList},
	)
	out := shelves[:0]
	for _, s := range shelves {
		s.Models = firstOfEach(s.Models)
		if len(s.Models) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// storePicks are the store's first recommendations: one model we've tested, so
// there's always a safe choice, then what's most popular that runs well here.
func storePicks(tested, trending []contracts.StoreModel, bestOverall string) []contracts.StoreModel {
	var picks []contracts.StoreModel
	for _, m := range tested {
		if m.ID == bestOverall {
			picks = append(picks, m)
		}
	}
	for _, m := range trending {
		if len(picks) == picksSize {
			break
		}
		// A safe choice first: no model with its safeguards removed.
		if slices.Contains(m.Tags, "uncensored") {
			continue
		}
		if m.Fit != nil && (m.Fit.Label == contracts.FitExcellent || m.Fit.Label == contracts.FitGood) {
			picks = append(picks, m)
		}
	}
	return picks
}

// categoryTags are a model's tags with each category its name says added.
func categoryTags(m contracts.StoreModel) []string {
	tags := m.Tags
	name := m.RepoID + " " + m.DisplayName
	for _, c := range StoreCategories {
		if !slices.Contains(tags, c.Tag) && c.Names.MatchString(name) {
			tags = append(slices.Clone(tags), c.Tag)
		}
	}
	return tags
}

func byLikes(a, b contracts.StoreModel) int { return b.Likes - a.Likes }

func filterStore(list []contracts.StoreModel, keep func(contracts.StoreModel) bool) []contracts.StoreModel {
	var out []contracts.StoreModel
	for _, m := range list {
		if keep(m) {
			out = append(out, m)
		}
	}
	return out
}

// nameKey is a model's name without the words and marks that differ
// between uploads of it: gpt-oss 20B and gpt oss 20b are one model.
func nameKey(name string) string {
	return notNameChars.ReplaceAllString(strings.ToLower(sameModel.ReplaceAllString(name, "")), "")
}

// wholeModel is whether a listing's file can be the whole model its name
// says: not a few megabytes, and not far too small for its parameters
// (#1344).
func wholeModel(m contracts.StoreModel) bool {
	if m.SizeBytes == 0 {
		return true
	}
	if m.SizeBytes < leastModelBytes && !slices.Contains(m.Tags, "embedding") {
		return false
	}
	params := m.Parameters
	if params == "" {
		if found := paramsInName.FindStringSubmatch(m.DisplayName); found != nil {
			params = found[1] + "B"
		}
	}
	billions := parameterBillions(params)
	return billions == 0 || float64(m.SizeBytes) >= billions*1e9*leastBytesPerParam
}

// firstOfEach keeps one upload of each model, up to a shelf's worth. Many people
// upload the same model, and a shelf of them shows nothing.
func firstOfEach(list []contracts.StoreModel) []contracts.StoreModel {
	seen := map[string]bool{}
	var out []contracts.StoreModel
	for _, m := range list {
		key := nameKey(m.DisplayName)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m)
		if len(out) == shelfSize {
			break
		}
	}
	return out
}

// runsHere is a fit that lets a model run on this computer, if slowly.
func runsHere(fit contracts.ModelFit) bool {
	return fit.InstallAllowed && fit.Label != contracts.FitUnsupported && fit.Label != contracts.FitTooLarge
}

// storeFit estimates how a Hugging Face model fits, from its size. Without a
// size there's no saying.
func storeFit(m contracts.StoreModel, hw contracts.HardwareInventory, opts FitOptions) *contracts.ModelFit {
	if m.SizeBytes == 0 {
		return nil
	}
	fit := ClassifyFit(CatalogEntry{
		ID: m.ID, DisplayName: m.DisplayName, Variant: m.Variant, SizeBytes: m.SizeBytes,
		MemoryNeededBytes: uint64(float64(m.SizeBytes) * memoryForSize), Runtime: []string{"llamacpp"},
	}, hw, "", "", opts)
	return &fit
}

// testedModels are the catalog's chat models that run here, best first.
func testedModels(catalog []CatalogEntry, installed map[string]bool, hw contracts.HardwareInventory, opts FitOptions) []contracts.StoreModel {
	var out []contracts.StoreModel
	// Newer and larger first: the catalog is ordered by neither.
	entries := slices.Clone(catalog)
	slices.SortStableFunc(entries, func(a, b CatalogEntry) int {
		if a.SizeBytes != b.SizeBytes {
			if a.SizeBytes > b.SizeBytes {
				return -1
			}
			return 1
		}
		return 0
	})
	for _, e := range entries {
		if e.Supporting() {
			continue
		}
		fit := ClassifyFit(e, hw, "", "", opts)
		if !runsHere(fit) {
			continue
		}
		repo := entryRepo(e)
		out = append(out, contracts.StoreModel{
			BrowseModel: contracts.BrowseModel{
				ID: e.ID, DisplayName: e.DisplayName, Summary: e.Summary, RepoID: repo, SourceURL: e.Source.URL,
				SizeBytes: e.SizeBytes, Parameters: e.Parameters, Variant: e.Variant, Tags: e.Tags,
			},
			Fit: &fit, CatalogID: e.ID, Installed: installed[e.ID], DetailsURL: "https://huggingface.co/" + repo,
		})
		storeLicense(&out[len(out)-1], &e)
	}
	return out
}

// entryRepo is the Hugging Face repository a catalog entry comes from.
func entryRepo(e CatalogEntry) string {
	path, ok := strings.CutPrefix(e.Source.URL, "https://huggingface.co/")
	if !ok {
		return ""
	}
	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
