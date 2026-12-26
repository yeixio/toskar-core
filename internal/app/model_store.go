package app

import (
	"context"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// storeListing is how many models each Hugging Face listing reads.
const storeListing = 24

// modelStore is the store's front page for this computer (#593). Without
// Hugging Face, it still has the models Toskar knows.
func (a *App) modelStore(ctx context.Context) (contracts.ModelStore, error) {
	if a.HF == nil {
		a.HF = hfclient.New()
	}
	a.recordModelSearch(ctx, "the store's listings: trending, most liked, and code")
	var listings models.StoreListings
	var wg sync.WaitGroup
	var mu sync.Mutex
	live := false
	read := func(into *[]contracts.StoreModel, sort, search string) {
		defer wg.Done()
		list, err := a.HF.Listing(ctx, sort, search, storeListing)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			a.Logger.WarnContext(ctx, "model store listing", "sort", sort, "error", err)
			return
		}
		*into, live = list, true
	}
	// The daily store (#1529): known makers' new releases, and the listings
	// as they were this morning for any Hugging Face doesn't answer now.
	var daily hfclient.DailyStore
	dailyRead := false
	wg.Add(4)
	go read(&listings.Trending, "trendingScore", "")
	go read(&listings.Liked, "likes", "")
	go read(&listings.Code, "likes", "code")
	go func() {
		defer wg.Done()
		got, fresh, err := a.HF.Daily(ctx, "")
		if err != nil {
			a.Logger.WarnContext(ctx, "daily model store", "error", err)
			return
		}
		if fresh && a.Egress != nil {
			a.Egress.Add(context.WithoutCancel(ctx), egress.Models, "raw.githubusercontent.com", "the daily model store listing (toskar-model-data)")
		}
		daily, dailyRead = got, true
	}()
	wg.Wait()
	if dailyRead {
		listings.New = daily.New
		listings.Categories = daily.Categories
		for _, l := range []struct {
			into *[]contracts.StoreModel
			kept []contracts.StoreModel
		}{
			{&listings.Trending, daily.Trending}, {&listings.Liked, daily.Liked}, {&listings.Code, daily.Code},
		} {
			if len(*l.into) == 0 {
				*l.into = l.kept
			}
		}
		live = live || len(daily.Trending) > 0
	}

	hw, err := a.detectHardware(ctx)
	if err != nil {
		hw = contracts.HardwareInventory{}
	}
	installed := map[string]bool{}
	if list, err := a.Models.List(ctx); err == nil {
		for _, m := range list {
			if m.Installed {
				installed[m.ID] = true
			}
		}
	}
	cfg := a.Config.Get()
	running, _ := a.listRunningAll(ctx)
	opts := a.fitOptions(ctx, cfg.NodeID, true, hw, running)
	best := ""
	for _, w := range a.Models.Fit(hw, cfg.NodeID, cfg.NodeName, opts).Winners {
		if w.Category == "general" || w.Category == "best_overall" {
			best = w.ModelID
			break
		}
	}
	shelves := models.StoreShelves(listings, models.TestedEntries(a.Models.Catalog().List()), installed, best, hw, opts, time.Now())
	return contracts.ModelStore{Shelves: shelves, Live: live}, nil
}

// qualityResults are the public quality results. Not being able to read them
// isn't an error: the page says so.
func (a *App) qualityResults(ctx context.Context) contracts.QualityResults {
	empty := contracts.QualityResults{Results: []contracts.QualityResult{}}
	if a.Ratings == nil {
		return empty
	}
	got, err := a.Ratings.QualityResults(ctx)
	if err != nil {
		a.Logger.WarnContext(ctx, "quality results", "error", err)
		return empty
	}
	return got
}
