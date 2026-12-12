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
	"os"
	"path/filepath"
	"time"

	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// shelf is how many models each listing keeps: more than a shelf shows,
// since each computer leaves out what doesn't fit it.
const shelf = 48

// newFor is how far back What's new reads releases.
const newFor = 45 * 24 * time.Hour

func main() {
	out := flag.String("out", "store.json", "where to write the daily store")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	hf := hfclient.New()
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
	fmt.Printf("storegen: %d trending, %d liked, %d code, %d new\n", len(store.Trending), len(store.Liked), len(store.Code), len(store.New))
}
