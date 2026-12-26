package ratings

import (
	"context"
	"net/http"

	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// SpeedSnapshot is the public summary of the benchmarks people shared
// (#964): no per-person records, and only cohorts with enough people.
type SpeedSnapshot struct {
	SchemaVersion int `json:"schema_version"`
	Models        []struct {
		Model        string  `json:"model"`
		Format       string  `json:"format"`
		Quantization string  `json:"quantization"`
		Runtime      string  `json:"runtime"`
		Backend      string  `json:"backend"`
		Speeds       []Speed `json:"speeds"`
	} `json:"models"`
}

// Speed is how fast one cohort ran a model one way.
type Speed struct {
	Tier                  string  `json:"tier"`
	Cohort                string  `json:"cohort,omitempty"`
	PromptBand            string  `json:"prompt_band"`
	Speculation           string  `json:"speculation"`
	Offload               string  `json:"offload"`
	People                int     `json:"people"`
	MedianTokensPerSecond float64 `json:"median_tokens_per_second"`
}

// speedBand is the length of prompt a speed is shown for: most questions'.
const speedBand = "0-8k"

// speedSnapshot downloads the public speeds. A service without them, or
// with a version this Toskar doesn't read, has none.
func (c *Client) speedSnapshot(ctx context.Context) (*SpeedSnapshot, error) {
	var snap SpeedSnapshot
	if err := c.do(ctx, http.MethodGet, c.service()+"/v1/benchmarks", nil, nil, &snap); err != nil {
		return nil, err
	}
	if snap.SchemaVersion != 1 {
		return nil, nil
	}
	return &snap, nil
}

// Speeds are how fast people with hardware like inv ran each model here, by
// local model ID. They come from the summary already kept, so asking never
// sends anything; with community ratings off there are none.
func (s *Service) Speeds(ctx context.Context, inv contracts.HardwareInventory) (map[string]models.CommunitySpeed, error) {
	h, ok := Normalize(inv)
	if !ok {
		return nil, nil
	}
	snap, ok, err := s.kept(ctx)
	if !ok || err != nil || snap.Speeds == nil || len(snap.Speeds.Models) == 0 {
		return nil, err
	}
	list, err := s.Models(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]models.CommunitySpeed{}
	for _, m := range list {
		id, err := Identify(m, "")
		if err != nil {
			continue
		}
		if sp, ok := speedFor(*snap.Speeds, id, h); ok {
			out[m.ID] = models.CommunitySpeed{TokPerSec: sp.MedianTokensPerSecond, People: sp.People}
		}
	}
	return out, nil
}

// speedFor is the speed most people with hardware like h got, from the same
// accelerator when enough have it, or else from its class with as much
// memory. Wider cohorts say too little about one computer. Which backend it
// was and how it guessed ahead follow from what Toskar picks for that
// hardware, so the way most people ran it stands for them.
func speedFor(snap SpeedSnapshot, id Identity, h Hardware) (Speed, bool) {
	var best Speed
	cohorts := Cohorts(h, "")
	for _, c := range cohorts[:2] {
		for _, e := range snap.Models {
			if e.Model != id.ID || e.Format != id.Format || e.Quantization != id.Quantization || e.Runtime != id.Runtime {
				continue
			}
			for _, sp := range e.Speeds {
				if sp.Tier == c.Tier && sp.Cohort == c.Key && sp.PromptBand == speedBand && sp.MedianTokensPerSecond > 0 && sp.People > best.People {
					best = sp
				}
			}
		}
		if best.People > 0 {
			return best, true
		}
	}
	return Speed{}, false
}
