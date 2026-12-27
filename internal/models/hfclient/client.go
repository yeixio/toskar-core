package hfclient

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yeixio/toskar-core/internal/cache"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

var preferredQuants = []string{"q4_k_m", "q4_k_xl", "q5_k_m", "q5_k_xl", "q4_k_s", "q8_0", "q4_0"}

var splitPart = regexp.MustCompile(`-\d{5}-of-\d{5}\.gguf$`)

var paramRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*[bB]\b`)

// Client searches Hugging Face Hub for GGUF models Yggdrasil can run.
type Client struct {
	HTTP    *http.Client
	BaseURL string

	// Cache keeps recent search results (§36).
	Cache *cache.Cache[[]contracts.BrowseModel]
	// StoreCache keeps the store's listings.
	StoreCache *cache.Cache[[]contracts.StoreModel]

	// Token, when set, is sent as a bearer token: Hugging Face gives a
	// signed-in caller a much higher rate limit than an anonymous one.
	Token string
	// Retries is how many more times a request is tried when Hugging Face
	// turns it away as too many (429) or busy (503). The app leaves it at 0,
	// since a person is waiting; the daily store build waits it out.
	Retries int
}

// maxRetryWait caps one wait between tries, whatever Retry-After asks.
var maxRetryWait = 2 * time.Minute

// get asks the Hub for u, trying again after the wait Hugging Face asks for
// when it is rate limited or busy.
func (c *Client) get(ctx context.Context, u string) (*http.Response, error) {
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Toskar/0.1")
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		limited := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
		if !limited || try >= c.Retries {
			return resp, nil
		}
		wait := retryWait(resp.Header.Get("Retry-After"), try)
		resp.Body.Close()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// retryWait is how long to wait before try+1: what Retry-After says (seconds
// or a date), or else 5 s doubling, never past maxRetryWait.
func retryWait(after string, try int) time.Duration {
	wait := 5 * time.Second << try
	if secs, err := strconv.Atoi(strings.TrimSpace(after)); err == nil && secs >= 0 {
		wait = time.Duration(secs) * time.Second
	} else if at, err := http.ParseTime(after); err == nil {
		wait = time.Until(at)
	}
	return max(0, min(wait, maxRetryWait))
}

// CachePolicy is the Hub search cache's policy.
var CachePolicy = cache.Policy{
	Name: "model_search", Label: "Hugging Face model search", Key: "format, search text, and result limit",
	TTL: 5 * time.Minute, Invalidation: "age", Scope: "this computer", Privacy: cache.Public, MaxEntries: 100,
}

// New creates a Hub client with a short in-memory cache.
// defaultBaseURL is Hugging Face's API.
const defaultBaseURL = "https://huggingface.co/api"

func New() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		BaseURL: defaultBaseURL,
		Cache:   cache.New[[]contracts.BrowseModel](CachePolicy),
	}
}

// Search returns GGUF-filtered models matching query.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]contracts.BrowseModel, error) {
	return c.search(ctx, query, limit, "gguf", mapRepo)
}

// SearchWithMLX is Search with the models in Apple's MLX format among the
// results, by downloads, for a Mac that runs them (#1709).
func (c *Client) SearchWithMLX(ctx context.Context, query string, limit int) ([]contracts.BrowseModel, error) {
	limit = searchLimit(limit)
	// "gguf" in the search would leave every MLX model out.
	words := slices.DeleteFunc(strings.Fields(query), func(w string) bool { return strings.EqualFold(w, "gguf") })
	var mlx []contracts.BrowseModel
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Without them, the search still answers with the GGUF models.
		mlx, _ = c.search(ctx, strings.Join(words, " "), limit, "mlx", mapMLX)
	}()
	out, err := c.search(ctx, query, limit, "gguf", mapRepo)
	<-done
	if err != nil {
		return nil, err
	}
	out = append(out, mlx...)
	slices.SortStableFunc(out, func(a, b contracts.BrowseModel) int { return b.Downloads - a.Downloads })
	return out[:min(len(out), limit)], nil
}

func searchLimit(limit int) int {
	if limit <= 0 || limit > 50 {
		return 24
	}
	return limit
}

// search returns the models of one format matching query, each as mapped
// makes it; one without an address is left out.
func (c *Client) search(ctx context.Context, query string, limit int, format string, mapped func(hfModel) contracts.BrowseModel) ([]contracts.BrowseModel, error) {
	limit = searchLimit(limit)
	q := strings.TrimSpace(query)
	cacheKey := format + "|" + strings.ToLower(q) + "|" + fmt.Sprint(limit)
	if cached, ok := c.Cache.Get(cacheKey); ok {
		return append([]contracts.BrowseModel(nil), cached...), nil
	}

	u, _ := url.Parse(c.BaseURL + "/models")
	vals := u.Query()
	vals.Set("filter", format)
	vals.Set("sort", "downloads")
	vals.Set("direction", "-1")
	vals.Set("limit", fmt.Sprint(limit*2))
	if q != "" {
		vals.Set("search", q)
	}
	// The full listing names each repository's files, so a result has its
	// real file and shows whether it can see pictures.
	vals.Set("full", "true")
	if format == "mlx" {
		// What kind of model each is, to leave out those mlx-lm doesn't run.
		vals.Set("config", "true")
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

	var raw []hfModel
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	var out []contracts.BrowseModel
	for _, m := range raw {
		b := mapped(m)
		if b.SourceURL == "" {
			continue
		}
		out = append(out, b)
		if len(out) >= limit {
			break
		}
	}

	c.Cache.Put(cacheKey, append([]contracts.BrowseModel(nil), out...))
	return out, nil
}

type hfModel struct {
	ID          string   `json:"id"`
	ModelID     string   `json:"modelId"`
	Downloads   int      `json:"downloads"`
	Tags        []string `json:"tags"`
	PipelineTag string   `json:"pipeline_tag"`
	Siblings    []hfFile `json:"siblings"`
	Config      struct {
		ModelType string `json:"model_type"`
	} `json:"config"`
}

type hfFile struct {
	RFilename string `json:"rfilename"`
	Size      int64  `json:"size"`
}

func mapRepo(m hfModel) contracts.BrowseModel {
	repo := m.ID
	if repo == "" {
		repo = m.ModelID
	}
	file, size, variant := pickGGUF(m.Siblings)
	if file == "" {
		// Sibling list often omitted from search; invent a resolve path if name looks like GGUF repo.
		if !strings.Contains(strings.ToLower(repo), "gguf") {
			return contracts.BrowseModel{}
		}
		file = guessFilename(repo)
		variant = "Q4_K_M"
	}
	name := friendlyName(repo, file)
	params := extractParams(repo + " " + file)
	id := sanitizeID(repo + "-" + variant)
	return contracts.BrowseModel{
		ID:          id,
		DisplayName: name,
		Summary:     "From Hugging Face · " + repo,
		RepoID:      repo,
		Filename:    file,
		SourceURL:   fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s", repo, file),
		SizeBytes:   uint64(size),
		Parameters:  params,
		Variant:     variant,
		Downloads:   m.Downloads,
		Tags:        searchTags(repo, m.Tags, hasProjector(m.Siblings)),
	}
}

// searchTags is what a repository's name and tags say its model is for.
func searchTags(repo string, repoTags []string, vision bool) []string {
	tags := []string{}
	low := strings.ToLower(repo + " " + strings.Join(repoTags, " "))
	if strings.Contains(low, "code") || strings.Contains(low, "coder") {
		tags = append(tags, "coding")
	}
	if vision || strings.Contains(low, "vision") || strings.Contains(low, "llava") {
		tags = append(tags, "vision")
	}
	if strings.Contains(low, "reason") || strings.Contains(low, "r1") || strings.Contains(low, "think") {
		tags = append(tags, "reasoning")
	}
	if len(tags) == 0 {
		tags = append(tags, "general")
	}
	return tags
}

// hasProjector reports a repository with a vision projector (#191).
func hasProjector(files []hfFile) bool {
	for _, f := range files {
		low := strings.ToLower(f.RFilename)
		if strings.Contains(low, "mmproj") && strings.HasSuffix(low, ".gguf") {
			return true
		}
	}
	return false
}

func pickGGUF(files []hfFile) (name string, size int64, variant string) {
	type cand struct {
		f     hfFile
		rank  int
		quant string
	}
	var cands []cand
	for _, f := range files {
		low := strings.ToLower(f.RFilename)
		if !strings.HasSuffix(low, ".gguf") {
			continue
		}
		if strings.Contains(low, "mmproj") || strings.Contains(low, "encoder") {
			continue
		}
		// A draft head for speculative decoding (MTP) and one part of a
		// split model can't run alone.
		if strings.Contains(path.Base(low), "mtp") || strings.Contains(path.Base(low), "dflash") || strings.Contains(path.Base(low), "draft") ||
			strings.Contains(path.Base(low), "imatrix") {
			continue
		}
		// A model split into files is offered by its first part, with the
		// size of them all; Toskar downloads every part (#1529).
		if splitPart.MatchString(low) {
			total, ok := splitTotal(files, f.RFilename)
			if !ok {
				continue
			}
			f.Size = total
		}
		quant := detectQuant(low)
		rank := 100
		for i, q := range preferredQuants {
			if quant == q {
				rank = i
				break
			}
		}
		// A file in a subfolder is usually an extra, not the model.
		if strings.Contains(low, "/") {
			rank += 200
		}
		cands = append(cands, cand{f: f, rank: rank, quant: quant})
	}
	if len(cands) == 0 {
		return "", 0, ""
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return cands[i].f.Size < cands[j].f.Size
	})
	best := cands[0]
	v := strings.ToUpper(best.quant)
	if v == "" {
		v = "GGUF"
	}
	return best.f.RFilename, best.f.Size, v
}

func detectQuant(name string) string {
	for _, q := range preferredQuants {
		if strings.Contains(name, q) {
			return q
		}
	}
	return ""
}

func guessFilename(repo string) string {
	base := repo
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		base = repo[i+1:]
	}
	base = strings.TrimSuffix(base, "-GGUF")
	base = strings.TrimSuffix(base, "-gguf")
	return base + "-Q4_K_M.gguf"
}

func friendlyName(repo, file string) string {
	base := repo
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		base = repo[i+1:]
	}
	base = strings.ReplaceAll(base, "-GGUF", "")
	base = strings.ReplaceAll(base, "-gguf", "")
	base = strings.ReplaceAll(base, "-Instruct", "")
	base = strings.ReplaceAll(base, "-instruct", "")
	base = strings.ReplaceAll(base, "-", " ")
	base = strings.TrimSpace(base)
	if base == "" {
		base = file
	}
	return base
}

func extractParams(s string) string {
	m := paramRe.FindStringSubmatch(s)
	if len(m) >= 2 {
		return m[1] + "B"
	}
	return ""
}

func sanitizeID(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '/' || r == '-' || r == '_' || r == '.':
			b.WriteByte('-')
		}
	}
	out := b.String()
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return strings.Trim(out, "-")
}

// splitTotal is the size of every part of the split model whose first part
// is first (name-00001-of-00003.gguf), and false when first isn't a first
// part or a part is missing.
func splitTotal(files []hfFile, first string) (int64, bool) {
	m := splitFirstPart.FindStringSubmatch(first)
	if m == nil {
		return 0, false
	}
	count, err := strconv.Atoi(m[2])
	if err != nil || count < 2 {
		return 0, false
	}
	sizes := map[string]int64{}
	for _, f := range files {
		sizes[f.RFilename] = f.Size
	}
	var total int64
	for i := 1; i <= count; i++ {
		size, ok := sizes[fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[2])]
		if !ok {
			return 0, false
		}
		total += size
	}
	return total, true
}

var splitFirstPart = regexp.MustCompile(`^(.*)-00001-of-(\d{5})\.gguf$`)
