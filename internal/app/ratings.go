package app

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/models"
	modelhealth "github.com/yeixio/toskar-core/internal/models/health"
	"github.com/yeixio/toskar-core/internal/ratings"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// newRatings sets up community model ratings (#37). Ratings stay on this
// computer unless the person shares one; each rating shared or withdrawn,
// and each download of the public summary, is recorded in What left this
// computer.
func (a *App) newRatings(cfg config.Config) *ratings.Service {
	var (
		mu  sync.Mutex
		inv contracts.HardwareInventory
		at  time.Time
	)
	return &ratings.Service{
		DB:       a.DB.SQL,
		Settings: a.Settings,
		Client: &ratings.Client{
			ServiceURL: cfg.RatingsURL, SummaryURL: cfg.RatingsSummaryURL,
			HTTP:      &http.Client{Timeout: 20 * time.Second},
			UserAgent: "Toskar/" + version.Version + " (+https://github.com/yeixio/toskar-core)",
		},
		// Hardware detection is slow on some computers, and it is the same
		// from one minute to the next.
		Hardware: func(ctx context.Context) (contracts.HardwareInventory, error) {
			mu.Lock()
			defer mu.Unlock()
			if time.Since(at) < 10*time.Minute {
				return inv, nil
			}
			got, err := a.detectHardware(ctx)
			if err != nil {
				return got, err
			}
			inv, at = got, time.Now()
			return inv, nil
		},
		Models: a.Models.List,
		Record: func(ctx context.Context, destination, detail string) {
			if a.Egress != nil {
				a.Egress.Add(ctx, egress.CommunityRatings, destination, detail)
			}
		},
		RecordQuality: func(ctx context.Context, raw string) {
			if a.Egress == nil {
				return
			}
			host := raw
			if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
				host = u.Hostname()
			}
			a.Egress.Add(context.WithoutCancel(ctx), egress.QualityResults, host, raw)
		},
		OutOfMemory: modelhealth.OutOfMemory,
		LocalNode:   func() string { return a.Config.Get().NodeID },
		AppVersion:  version.Version,
	}
}

// benchmarkDone shares a finished benchmark when the person chose to share
// every one (#964). A failure is only logged: the results are still on this
// computer, with a Share button.
func (a *App) benchmarkDone(job contracts.BenchmarkJob) {
	if a.Ratings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := a.Ratings.BenchmarkDone(ctx, job); err != nil {
		slog.Warn("a benchmark could not be shared", "error", err)
	}
}

// withLanguageRatings moves the models' levels for lang by how the
// community rates them in it (multilingual spec §23), so Auto counts them.
// Nothing changes with community ratings off or no language.
func (a *App) withLanguageRatings(ctx context.Context, list []contracts.Model, lang string) []contracts.Model {
	if a.Ratings == nil || lang == "" {
		return list
	}
	byModel, err := a.Ratings.Languages(ctx)
	if err != nil {
		a.Logger.Debug("community ratings by language", "error", err)
		return list
	}
	tag, _ := ratings.RatingLanguage(lang)
	out := make([]contracts.Model, len(list))
	for i, m := range list {
		var stats []ratings.LanguageStats
		for _, st := range byModel[m.ID] {
			if st.Language == tag {
				stats = append(stats, st)
			}
		}
		out[i] = ratings.WithLanguageRatings(m, stats)
	}
	return out
}

// communitySpeeds are how fast people with hardware like hw ran each model
// (#964), or nil when community ratings are off or nobody shared any.
func (a *App) communitySpeeds(ctx context.Context, hw contracts.HardwareInventory) map[string]models.CommunitySpeed {
	if a.Ratings == nil {
		return nil
	}
	speeds, err := a.Ratings.Speeds(ctx, hw)
	if err != nil {
		a.Logger.DebugContext(ctx, "community speeds", "error", err)
		return nil
	}
	return speeds
}

// communitySignals are community ratings as a recommendation signal (#37),
// or nil when they are off or there is no summary yet.
func (a *App) communitySignals(ctx context.Context) map[string]models.CommunitySignal {
	if a.Ratings == nil {
		return nil
	}
	signals, err := a.Ratings.Signals(ctx)
	if err != nil {
		a.Logger.Debug("community ratings signals", "error", err)
		return nil
	}
	return signals
}
