package ratings

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const sharedSpeeds = `{"schema_version":1,"generated_at":"2026-12-26T04:17:00Z","min_people":3,"models":[
	{"model":"qwen2.5-coder-7b-instruct","format":"gguf","quantization":"Q8_0","runtime":"llamacpp","backend":"metal","speeds":[
		{"tier":"family","cohort":"apple:m4-max","prompt_band":"0-8k","speculation":"none","offload":"all","people":50,"confidence":"community","median_tokens_per_second":30}]},
	{"model":"qwen2.5-coder-7b-instruct","format":"gguf","quantization":"Q4_K_M","runtime":"llamacpp","backend":"metal","speeds":[
		{"tier":"family","cohort":"apple:m4-max","prompt_band":"8-32k","speculation":"none","offload":"all","people":9,"confidence":"community","median_tokens_per_second":44},
		{"tier":"family","cohort":"apple:m4-max","prompt_band":"0-8k","speculation":"draft","offload":"all","people":3,"confidence":"early","median_tokens_per_second":90},
		{"tier":"family","cohort":"apple:m4-max","prompt_band":"0-8k","speculation":"none","offload":"all","people":4,"confidence":"early","median_tokens_per_second":61.5},
		{"tier":"class","cohort":"apple:apple-silicon:32-64","prompt_band":"0-8k","speculation":"none","offload":"all","people":20,"confidence":"community","median_tokens_per_second":40},
		{"tier":"global","prompt_band":"0-8k","speculation":"none","offload":"all","people":80,"confidence":"community","median_tokens_per_second":35}]}]}`

func TestSpeedsFromSimilarComputers(t *testing.T) {
	fake := &fakeService{speeds: sharedSpeeds, snap: Snapshot{SchemaVersion: 1}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, settings, records := newService(t, srv)
	ctx := context.Background()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	mac, _ := s.Hardware(ctx)

	speeds := func(inv contracts.HardwareInventory) map[string]models.CommunitySpeed {
		t.Helper()
		got, err := s.Speeds(ctx, inv)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, err := s.Community(ctx); err != nil {
		t.Fatal(err)
	}
	if got := speeds(mac); got != nil || len(*records) != 0 {
		t.Fatalf("community ratings are off, but got %v and sent %v", got, *records)
	}

	_ = settings.SetBool(ctx, SettingShow, true)
	if got := speeds(mac); got != nil || len(*records) != 0 {
		t.Fatalf("asking for speeds downloaded them: %v, %v", got, *records)
	}
	if _, err := s.Community(ctx); err != nil {
		t.Fatal(err)
	}
	want := models.CommunitySpeed{TokPerSec: 61.5, People: 4}
	if got := speeds(mac); len(got) != 1 || got["qwen2.5-coder-7b-q4"] != want {
		t.Fatalf("on the same chip: %v", got)
	}
	// Nobody has this chip, but others with as much memory have its kind.
	other := mac
	other.Accelerators = []contracts.Accelerator{{Vendor: "Apple", Model: "Apple M3 Pro", UnifiedMemory: 36 * gb}}
	if got := speeds(other)["qwen2.5-coder-7b-q4"]; got.TokPerSec != 40 || got.People != 20 {
		t.Fatalf("on the same class: %+v", got)
	}
	// Everyone's speed says nothing about a card nobody shared.
	pc := contracts.HardwareInventory{OS: "linux", Arch: "amd64",
		Accelerators: []contracts.Accelerator{{Vendor: "NVIDIA", Model: "NVIDIA GeForce RTX 4090", DedicatedVRAM: 24 * gb}}}
	if got := speeds(pc); len(got) != 0 {
		t.Fatalf("a card nobody shared: %v", got)
	}

	// The speeds here stay when a later download has none.
	fake.mu.Lock()
	fake.speeds = ""
	fake.mu.Unlock()
	now = now.Add(25 * time.Hour)
	if _, err := s.Community(ctx); err != nil {
		t.Fatal(err)
	}
	if got := speeds(mac)["qwen2.5-coder-7b-q4"]; got != want {
		t.Fatalf("after a failed download: %+v", got)
	}
}
