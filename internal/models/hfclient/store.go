package hfclient

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/cache"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// StoreCachePolicy is the store listing's cache policy. Rankings change slowly,
// and a person browsing shouldn't wait on Hugging Face at every look.
var StoreCachePolicy = cache.Policy{
	Name: "model_store", Label: "Model store listing", Key: "the listing's sort and search",
	TTL: time.Hour, Invalidation: "age", Scope: "this computer", Privacy: cache.Public, MaxEntries: 16,
}

// uncensored are names of re-uploads with their safeguards removed. They're
// on the shelves like any other, tagged "uncensored" so each card says so
// and they have a shelf of their own.
var uncensored = regexp.MustCompile(`(?i)uncensored|abliterated|obliterated|heretic|nsfw|erotic|roleplay`)

// sizeLookups is how many repositories' file sizes are read at once.
const sizeLookups = 6

type storeRepo struct {
	hfModel
	Likes         int       `json:"likes"`
	TrendingScore float64   `json:"trendingScore"`
	CreatedAt     time.Time `json:"createdAt"`
	// Gated is false, or "auto" or "manual" for a model that needs asking.
	Gated any `json:"gated"`
}

// Listing is GGUF models Toskar can run, by a Hugging Face sort: trendingScore,
// likes, or createdAt. search narrows it.
func (c *Client) Listing(ctx context.Context, sort, search string, limit int) ([]contracts.StoreModel, error) {
	return c.listing(ctx, storePipelines, "", sort, search, limit)
}

// EmbeddingListing is Listing of embedding models, the ones Knowledge and
// memory search use, each tagged "embedding" (#1580).
func (c *Client) EmbeddingListing(ctx context.Context, sort, search string, limit int) ([]contracts.StoreModel, error) {
	return c.listing(ctx, embeddingPipelines, "embedding", sort, search, limit)
}

// embeddingPipelines are the Hugging Face tasks an embedding model is
// listed under.
var embeddingPipelines = []string{"feature-extraction", "sentence-similarity"}

func (c *Client) listing(ctx context.Context, pipelines []string, tag, sort, search string, limit int) ([]contracts.StoreModel, error) {
	key := strings.Join(pipelines, ",") + "|" + sort + "|" + strings.ToLower(search) + "|" + fmt.Sprint(limit)
	if c.StoreCache == nil {
		c.StoreCache = cache.New[[]contracts.StoreModel](StoreCachePolicy)
	}
	if cached, ok := c.StoreCache.Get(key); ok {
		return cached, nil
	}
	// A model that sees pictures is listed as image-text-to-text, not
	// text-generation, and most new chat models do: Qwen4 was missing from
	// every shelf. Both lists are read and merged by the same sort.
	var raw []storeRepo
	seen := map[string]bool{}
	for _, pipeline := range pipelines {
		list, err := c.listRepos(ctx, pipeline, sort, search, limit*4)
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			if !seen[r.ID] {
				seen[r.ID] = true
				raw = append(raw, r)
			}
		}
	}
	slices.SortStableFunc(raw, func(a, b storeRepo) int { return cmp.Compare(b.sortKey(sort), a.sortKey(sort)) })
	var out []contracts.StoreModel
	for _, r := range raw {
		if m, ok := storeModel(r); ok {
			if tag != "" {
				m.Tags = []string{tag}
			}
			out = append(out, m)
		}
		if len(out) == limit {
			break
		}
	}
	c.withSizes(ctx, out)
	c.StoreCache.Put(key, out)
	return out, nil
}

// storePipelines are the Hugging Face tasks a chat model is listed under.
var storePipelines = []string{"text-generation", "image-text-to-text"}

// sortKey is the repository's value for a Hugging Face sort.
func (r storeRepo) sortKey(sort string) float64 {
	switch sort {
	case "likes":
		return float64(r.Likes)
	case "createdAt":
		return float64(r.CreatedAt.Unix())
	default:
		return r.TrendingScore
	}
}

// listRepos reads one Hugging Face listing of GGUF repositories.
func (c *Client) listRepos(ctx context.Context, pipeline, sort, search string, limit int) ([]storeRepo, error) {
	return c.listReposBy(ctx, pipeline, sort, search, "", limit)
}

// listReposBy is listRepos of one author's repositories, or everyone's.
func (c *Client) listReposBy(ctx context.Context, pipeline, sort, search, author string, limit int) ([]storeRepo, error) {
	u, _ := url.Parse(c.BaseURL + "/models")
	vals := u.Query()
	if author != "" {
		vals.Set("author", author)
	}
	vals.Set("filter", "gguf")
	vals.Set("pipeline_tag", pipeline)
	vals.Set("sort", sort)
	vals.Set("direction", "-1")
	vals.Set("full", "true")
	// Many are left out, so ask for more than a shelf holds.
	vals.Set("limit", fmt.Sprint(limit))
	if search != "" {
		vals.Set("search", search)
	}
	u.RawQuery = vals.Encode()
	resp, err := c.get(ctx, u.String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("huggingface api status %d", resp.StatusCode)
	}
	var raw []storeRepo
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// storeModel is a repository as the store shows it, if the store shows it: not
// gated, and with a file in a standard size that this
// build can run, since a shelf shouldn't offer what may not load.
func storeModel(r storeRepo) (contracts.StoreModel, bool) {
	if gated, isBool := r.Gated.(bool); r.Gated != nil && (!isBool || gated) {
		return contracts.StoreModel{}, false
	}
	b := mapRepo(r.hfModel)
	if b.SourceURL == "" {
		return contracts.StoreModel{}, false
	}
	if uncensored.MatchString(b.RepoID) || uncensored.MatchString(strings.Join(r.Tags, " ")) {
		b.Tags = append(slices.Clone(b.Tags), "uncensored")
	}
	if !slices.Contains(preferredQuants, strings.ToLower(b.Variant)) || strings.Contains(strings.ToLower(b.Filename), "gsq") {
		return contracts.StoreModel{}, false
	}
	license := ""
	for _, tag := range r.Tags {
		if name, ok := strings.CutPrefix(tag, "license:"); ok {
			license = name
		}
	}
	b.Summary = ""
	return contracts.StoreModel{
		BrowseModel: b, Likes: r.Likes, CreatedAt: r.CreatedAt, License: license,
		DetailsURL: "https://huggingface.co/" + b.RepoID,
	}, true
}

// withSizes reads each model's file size, which the listing leaves out and fit
// depends on. A model whose size can't be read keeps none, and has no fit.
func (c *Client) withSizes(ctx context.Context, models []contracts.StoreModel) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, sizeLookups)
	for i := range models {
		if models[i].SizeBytes > 0 {
			continue
		}
		wg.Add(1)
		go func(m *contracts.StoreModel) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			files, err := c.tree(ctx, m.RepoID, "main")
			if err != nil {
				return
			}
			for _, f := range files {
				if f.Path == m.Filename {
					m.SizeBytes = f.Size
				}
			}
		}(&models[i])
	}
	wg.Wait()
}

// ReleaseAuthors are the model makers and the well-known quantizers whose new
// GGUF uploads the store's What's new reads (#1529), so a release such as
// Qwen4 shows there without anyone adding it.
var ReleaseAuthors = []string{
	"Qwen", "google", "meta-llama", "mistralai", "openai", "deepseek-ai", "microsoft", "ibm-granite", "nvidia", "THUDM", "zai-org", "moonshotai", "allenai",
	"ggml-org", "bartowski", "unsloth", "lmstudio-community",
}

// Releases are the GGUF models authors uploaded since then, most noticed
// first: early traction, not only the date (#1529).
func (c *Client) Releases(ctx context.Context, authors []string, since time.Time, limit int) ([]contracts.StoreModel, error) {
	var raw []storeRepo
	seen := map[string]bool{}
	var firstErr error
	for _, author := range authors {
		for _, pipeline := range storePipelines {
			list, err := c.listReposBy(ctx, pipeline, "createdAt", "", author, 40)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for _, r := range list {
				if !seen[r.ID] && !r.CreatedAt.Before(since) {
					seen[r.ID] = true
					raw = append(raw, r)
				}
			}
		}
	}
	if len(raw) == 0 && firstErr != nil {
		return nil, firstErr
	}
	slices.SortStableFunc(raw, func(a, b storeRepo) int {
		return cmp.Or(cmp.Compare(traction(b), traction(a)), b.CreatedAt.Compare(a.CreatedAt))
	})
	var out []contracts.StoreModel
	for _, r := range raw {
		if m, ok := storeModel(r); ok {
			out = append(out, m)
		}
		if len(out) == limit {
			break
		}
	}
	c.withSizes(ctx, out)
	return out, nil
}

// traction is how much a new upload has been noticed: a like counts for a
// hundred downloads.
func traction(r storeRepo) int { return r.Likes*100 + r.Downloads }

// DailyStore is the store's listings as Toskar's daily job read them from
// Hugging Face (toskar-model-data store/store.json, #1529). Toskar reads it
// for What's new, and in place of a listing Hugging Face doesn't answer.
type DailyStore struct {
	Version     int                    `json:"version"`
	GeneratedAt time.Time              `json:"generated_at"`
	Trending    []contracts.StoreModel `json:"trending"`
	Liked       []contracts.StoreModel `json:"liked"`
	Code        []contracts.StoreModel `json:"code"`
	New         []contracts.StoreModel `json:"new"`
	// Categories are the most liked models for what each is good at, by
	// category id: reasoning, tools, long_context, languages, embeddings (#1580).
	Categories map[string][]contracts.StoreModel `json:"categories,omitempty"`
	// Projectors are the image encoders of the listed models that see
	// pictures, by model id, for the phone apps, which install from this list
	// alone (toskar-apps#578). Toskar itself finds one when it installs.
	Projectors map[string]StoreProjector `json:"projectors,omitempty"`
}

// StoreProjector is a listed model's image encoder (llama.cpp's mmproj).
type StoreProjector struct {
	URL       string `json:"url"`
	SizeBytes uint64 `json:"size_bytes"`
}

// ProjectorsFor finds the image encoder of each model that sees pictures and
// is no larger than maxBytes. One that can't be read is left out: that model
// then only chats in text on a phone.
func (c *Client) ProjectorsFor(ctx context.Context, models []contracts.StoreModel, maxBytes uint64) map[string]StoreProjector {
	out := map[string]StoreProjector{}
	asked := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, sizeLookups)
	for _, m := range models {
		if asked[m.ID] || !slices.Contains(m.Tags, "vision") || m.SizeBytes == 0 || m.SizeBytes > maxBytes {
			continue
		}
		asked[m.ID] = true
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			repo, err := c.Resolve(ctx, m.SourceURL)
			if err != nil || repo.Projector == nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			out[m.ID] = StoreProjector{URL: repo.Projector.URL, SizeBytes: repo.Projector.Size}
		})
	}
	wg.Wait()
	return out
}

// DefaultDailyStoreURL is where the daily job publishes it.
const DefaultDailyStoreURL = "https://raw.githubusercontent.com/yeixio/toskar-model-data/main/store/store.json"

// dailyStoreFor is how long a read of the daily store is kept: it changes
// once a day.
const dailyStoreFor = 6 * time.Hour

var dailyStore struct {
	mu   sync.Mutex
	at   time.Time
	kept DailyStore
}

// Daily reads the daily store, kept for six hours. fresh reports a read
// that wasn't kept, for What left this computer.
//
// address "" is the published one, read only by a client of Hugging Face
// itself, so a test's client never reaches GitHub.
func (c *Client) Daily(ctx context.Context, address string) (store DailyStore, fresh bool, err error) {
	if address == "" {
		if c.BaseURL != defaultBaseURL {
			return DailyStore{}, false, fmt.Errorf("no daily store for this client")
		}
		address = DefaultDailyStoreURL
	}
	dailyStore.mu.Lock()
	defer dailyStore.mu.Unlock()
	if !dailyStore.at.IsZero() && time.Since(dailyStore.at) < dailyStoreFor {
		return dailyStore.kept, false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return DailyStore{}, false, err
	}
	req.Header.Set("User-Agent", "Toskar/0.1")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return DailyStore{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return DailyStore{}, false, fmt.Errorf("daily store status %d", resp.StatusCode)
	}
	var got DailyStore
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&got); err != nil {
		return DailyStore{}, false, err
	}
	if got.Version != 1 {
		return DailyStore{}, false, fmt.Errorf("daily store version %d isn't one this Toskar reads", got.Version)
	}
	dailyStore.at, dailyStore.kept = time.Now(), got
	return got, true, nil
}
