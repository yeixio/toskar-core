// Command storegen writes the daily model store (#1529): Hugging Face's
// listings as the store reads them, and known makers' and quantizers' new
// GGUF releases, most noticed first. toskar-model-data's daily job runs it
// and publishes store/store.json, which Toskar reads for What's new and in
// place of a listing Hugging Face doesn't answer, with no Toskar release.
//
//	go run ./cmd/storegen -out store.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// shelf is how many models each listing keeps: more than a shelf shows,
// since each computer leaves out what doesn't fit it.
const shelf = 48

// newFor is how far back What's new reads releases.
const newFor = 45 * 24 * time.Hour

// phoneLargest is the largest model a phone or tablet offers from the store,
// and so the largest whose image encoder is looked up for one.
const phoneLargest = 5_500_000_000

func main() {
	out := flag.String("out", "store.json", "where to write the daily store")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	hf := hfclient.New()
	// The build runs unattended, so it waits out Hugging Face's rate limit
	// rather than skip a day, and signs in when the workflow gives it a token.
	hf.Retries = 5
	hf.Token = os.Getenv("HF_TOKEN")
	store := hfclient.DailyStore{Version: 1, GeneratedAt: time.Now().UTC().Truncate(time.Second)}
	var err error
	listing := func(into *[]contracts.StoreModel, sort, search string) {
		if err != nil {
			return
		}
		*into, err = hf.Listing(ctx, sort, search, shelf)
	}
	listing(&store.Trending, "trendingScore", "")
	listing(&store.Liked, "likes", "")
	listing(&store.Code, "likes", "code")
	// Category shelves (#1580): what Hugging Face's names say, most liked
	// first, a shelf's worth each.
	store.Categories = map[string][]contracts.StoreModel{}
	for id, searches := range categorySearches {
		if err != nil {
			break
		}
		list := hf.Listing
		if id == "embeddings" {
			list = hf.EmbeddingListing
		}
		store.Categories[id], err = categoryListing(ctx, list, searches)
	}
	if err == nil {
		store.New, err = hf.Releases(ctx, hfclient.ReleaseAuthors, time.Now().Add(-newFor), shelf)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "storegen:", err)
		os.Exit(1)
	}
	// An empty listing means Hugging Face answered oddly: keep yesterday's.
	if len(store.Trending) == 0 || len(store.New) == 0 {
		fmt.Fprintf(os.Stderr, "storegen: too little to publish (%d trending, %d new)\n", len(store.Trending), len(store.New))
		os.Exit(1)
	}
	listed := slices.Concat(store.Trending, store.Liked, store.Code, store.New)
	for _, id := range slices.Sorted(maps.Keys(store.Categories)) {
		listed = append(listed, store.Categories[id]...)
	}
	store.Projectors = hf.ProjectorsFor(ctx, listed, phoneLargest)
	b, err := json.MarshalIndent(store, "", " ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "storegen:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "storegen:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "storegen:", err)
		os.Exit(1)
	}
	fmt.Printf("storegen: %d trending, %d liked, %d code, %d new", len(store.Trending), len(store.Liked), len(store.Code), len(store.New))
	for _, id := range slices.Sorted(maps.Keys(store.Categories)) {
		fmt.Printf(", %d %s", len(store.Categories[id]), id)
	}
	fmt.Printf(", %d image encoders\n", len(store.Projectors))
}

// categorySearches are the Hugging Face searches each category reads.
var categorySearches = map[string][]string{
	"reasoning":    {"reasoning", "thinking", "qwq"},
	"tools":        {"tool", "function", "hermes"},
	"long_context": {"128k", "256k", "1m"},
	"languages":    {"multilingual", "translate", "aya"},
	// Embedding models are their own Hugging Face task: the most liked of
	// it, then the usual families.
	"embeddings": {"", "embed", "bge"},
}

// categoryListing merges a category's searches, most liked first, each
// model once.
func categoryListing(ctx context.Context, listing func(ctx context.Context, sort, search string, limit int) ([]contracts.StoreModel, error), searches []string) ([]contracts.StoreModel, error) {
	var out []contracts.StoreModel
	seen := map[string]bool{}
	for _, q := range searches {
		list, err := listing(ctx, "likes", q, shelf)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			if !seen[m.ID] {
				seen[m.ID] = true
				out = append(out, m)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b contracts.StoreModel) int { return b.Likes - a.Likes })
	if len(out) > shelf {
		out = out[:shelf]
	}
	return out, nil
}
