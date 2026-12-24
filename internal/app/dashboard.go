package app

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/usage"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// dashboardDays is how many days a range has, today included.
var dashboardDays = map[string]int{"today": 1, "7d": 7, "30d": 30, "90d": 90}

// dashboardShown is how many models, apps, and automations are listed.
const dashboardShown = 5

// dashboard is what Toskar did over a range of days (#344), from the daily
// counts.
func (a *App) dashboard(ctx context.Context, days string) (contracts.Dashboard, error) {
	return a.dashboardAt(ctx, days, time.Now())
}

func (a *App) dashboardAt(ctx context.Context, days string, now time.Time) (contracts.Dashboard, error) {
	n := dashboardDays[days]
	y, m, d := now.Local().Date()
	// Noon, so a day added over a clock change is still the next day.
	today := time.Date(y, m, d, 12, 0, 0, 0, time.Local)
	from, before := today.AddDate(0, 0, 1-n), today.AddDate(0, 0, 1-2*n)
	shownFrom := today.AddDate(0, 0, 1-max(n, 7))
	key := func(t time.Time) string { return t.Format(time.DateOnly) }
	out := contracts.Dashboard{Range: days, From: key(from), To: key(today), Days: []contracts.DashboardDay{},
		Models: []contracts.DashboardModel{}, Apps: []contracts.DashboardApp{},
		Automations: contracts.DashboardAutomations{Next: []contracts.DashboardAutomation{}, Failing: []contracts.DashboardAutomation{}}}

	start := before
	if shownFrom.Before(start) {
		start = shownFrom
	}
	requests, err := a.Usage.Between(ctx, start, today)
	if err != nil {
		return out, err
	}
	models, err := a.Usage.ModelsBetween(ctx, start, today)
	if err != nil {
		return out, err
	}
	first, err := a.Usage.First(ctx)
	if err != nil {
		return out, err
	}

	index := map[string]int{}
	for t := shownFrom; !t.After(today); t = t.AddDate(0, 0, 1) {
		index[key(t)] = len(out.Days)
		out.Days = append(out.Days, contracts.DashboardDay{Day: key(t)})
	}
	var old contracts.DashboardTotals
	apps := map[string]int{}
	for _, r := range requests {
		if i, ok := index[r.Day]; ok {
			day := &out.Days[i]
			switch r.Source {
			case egress.SourceAutomation:
				day.Automations += r.Requests
			case egress.SourceAPI:
				day.Apps += r.Requests
			case egress.SourcePortal:
				day.Portals += r.Requests
			default:
				day.Chat += r.Requests
			}
		}
		total := &out.Totals
		if r.Day < out.From {
			if r.Day < key(before) {
				continue
			}
			total = &old
		}
		total.Requests += r.Requests
		total.Failed += r.Failed
		total.Online += r.Online
		total.External += r.External
		if total != &out.Totals {
			continue
		}
		switch r.Source {
		case egress.SourceAutomation:
			out.Automations.Runs += r.Requests
			out.Automations.Failed += r.Failed
		case egress.SourceAPI:
			if r.KeyID != "" {
				apps[r.KeyID] += r.Requests
			}
		}
	}

	var sums, oldSums speeds
	daySums := make([]speeds, len(out.Days))
	byModel := map[string]*contracts.DashboardModel{}
	modelSums := map[string]*speeds{}
	for _, m := range models {
		if i, ok := index[m.Day]; ok {
			out.Days[i].CompletionTokens += m.CompletionTokens
			daySums[i].add(m)
		}
		if m.Day < out.From {
			if m.Day >= key(before) {
				old.CompletionTokens += m.CompletionTokens
				oldSums.add(m)
			}
			continue
		}
		out.Totals.CompletionTokens += m.CompletionTokens
		sums.add(m)
		if byModel[m.ModelID] == nil {
			byModel[m.ModelID], modelSums[m.ModelID] = &contracts.DashboardModel{ID: m.ModelID, Name: a.modelName(m.ModelID)}, &speeds{}
		}
		byModel[m.ModelID].Requests += m.Requests
		byModel[m.ModelID].CompletionTokens += m.CompletionTokens
		modelSums[m.ModelID].add(m)
	}
	out.Totals.TokPerSec, out.Totals.FirstTokenMs = sums.averages()
	old.TokPerSec, old.FirstTokenMs = oldSums.averages()
	for i := range out.Days {
		out.Days[i].TokPerSec, out.Days[i].FirstTokenMs = daySums[i].averages()
	}
	if !first.IsZero() && key(first) <= key(before) {
		out.Before = &old
	}
	for id, m := range byModel {
		m.TokPerSec, _ = modelSums[id].averages()
		out.Models = append(out.Models, *m)
	}
	slices.SortFunc(out.Models, func(x, y contracts.DashboardModel) int {
		return cmp.Or(cmp.Compare(y.Requests, x.Requests), cmp.Compare(x.ID, y.ID))
	})
	out.Models = out.Models[:min(len(out.Models), dashboardShown)]

	if out.Apps, err = a.dashboardApps(ctx, apps); err != nil {
		return out, err
	}
	return out, a.dashboardAutomations(ctx, &out.Automations)
}

// speeds add up to averages of what was measured.
type speeds struct {
	speed, first           float64
	speedCount, firstCount int
}

func (s *speeds) add(m usage.ModelDay) {
	s.speed += m.SpeedSum
	s.speedCount += m.SpeedCount
	s.first += m.FirstMsSum
	s.firstCount += m.FirstMsCount
}

func (s speeds) averages() (tokPerSec, firstMs float64) {
	if s.speedCount > 0 {
		tokPerSec = s.speed / float64(s.speedCount)
	}
	if s.firstCount > 0 {
		firstMs = s.first / float64(s.firstCount)
	}
	return tokPerSec, firstMs
}

// dashboardApps names the keys that asked, most first.
func (a *App) dashboardApps(ctx context.Context, requests map[string]int) ([]contracts.DashboardApp, error) {
	out := []contracts.DashboardApp{}
	if len(requests) == 0 {
		return out, nil
	}
	names := map[string]string{}
	if a.APIKeys != nil {
		keys, err := a.APIKeys.List(ctx)
		if err != nil {
			return out, err
		}
		for _, k := range keys {
			names[k.ID] = k.Name
		}
	}
	for id, n := range requests {
		out = append(out, contracts.DashboardApp{ID: id, Name: names[id], Requests: n})
	}
	slices.SortFunc(out, func(x, y contracts.DashboardApp) int {
		return cmp.Or(cmp.Compare(y.Requests, x.Requests), cmp.Compare(x.ID, y.ID))
	})
	return out[:min(len(out), dashboardShown)], nil
}

// dashboardAutomations adds the asking person's automations that run next,
// soonest first, and those whose last run failed.
func (a *App) dashboardAutomations(ctx context.Context, into *contracts.DashboardAutomations) error {
	if a.Automations == nil {
		return nil
	}
	list, err := a.Automations.List(ctx)
	if err != nil {
		return err
	}
	for _, auto := range list {
		if !auto.Enabled && auto.ConsecutiveFailures == 0 {
			continue
		}
		item := contracts.DashboardAutomation{ID: auto.ID, Name: auto.Name, NextRunAt: auto.NextRunAt, LastRunAt: auto.LastRunAt}
		if auto.LastStatus == automations.RunFailed {
			item.Error, item.ErrorCode, item.ErrorDetails = auto.LastError, auto.LastErrorCode, auto.LastErrorDetails
			into.Failing = append(into.Failing, item)
		} else if auto.Enabled && auto.NextRunAt != nil {
			into.Next = append(into.Next, item)
		}
	}
	slices.SortFunc(into.Next, func(x, y contracts.DashboardAutomation) int { return x.NextRunAt.Compare(*y.NextRunAt) })
	into.Next = into.Next[:min(len(into.Next), dashboardShown)]
	return nil
}
