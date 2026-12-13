package models

import (
	"path"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func storeItem(repo string, size uint64, likes int, age time.Duration, tags ...string) contracts.StoreModel {
	return contracts.StoreModel{
		// As Hugging Face names read: no owner, no -GGUF.
		BrowseModel: contracts.BrowseModel{ID: repo, DisplayName: strings.TrimSuffix(path.Base(repo), "-GGUF"), RepoID: repo, SizeBytes: size, Variant: "Q4_K_M", Tags: tags},
		Likes:       likes, CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Add(-age),
	}
}

func shelfOf(shelves []contracts.StoreShelf, id string) []string {
	for _, s := range shelves {
		if s.ID == id {
			out := []string{}
			for _, m := range s.Models {
				out = append(out, m.ID)
			}
			return out
		}
	}
	return nil
}

func TestStoreShelves(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 16_000_000_000, AvailableBytes: 12_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	listings := StoreListings{
		Trending: []contracts.StoreModel{
			storeItem("org/Fresh", 2_000_000_000, 100, 5*day, "general"),
			storeItem("org/Unnoticed", 2_000_000_000, 1, 1*day),
			storeItem("org/Huge", 90_000_000_000, 900, 5*day),
			storeItem("org/Old", 5_000_000_000, 500, 400*day, "general"),
			storeItem("other/Old-GGUF", 5_000_000_000, 40, 400*day),
			storeItem("org/Split", 0, 900, 5*day),
		},
		Liked: []contracts.StoreModel{storeItem("org/Sees", 4_000_000_000, 700, 300*day, "vision")},
		Code:  []contracts.StoreModel{storeItem("org/Coder-7B", 4_000_000_000, 300, 300*day, "coding"), storeItem("org/Decoded-Stories", 4_000_000_000, 300, 300*day)},
	}
	catalog := []CatalogEntry{
		{ID: "task", DisplayName: "Task", SizeBytes: 5_000_000_000, MemoryNeededBytes: 6_000_000_000, Tags: []string{"coding", "tasks"}, Runtime: []string{"llamacpp"}, Source: contracts.ModelSource{URL: "https://huggingface.co/cat/Task-GGUF/resolve/main/t.gguf"}},
		{ID: "coder", DisplayName: "Coder", SizeBytes: 6_000_000_000, MemoryNeededBytes: 7_000_000_000, Tags: []string{"coding"}, Runtime: []string{"llamacpp"}, Source: contracts.ModelSource{URL: "https://huggingface.co/cat/Coder-GGUF/resolve/main/c.gguf"}},
		{ID: "embed", DisplayName: "Embed", SizeBytes: 1_000_000, SupportRole: "embedding", Runtime: []string{"llamacpp"}},
		{ID: "giant", DisplayName: "Giant", SizeBytes: 90_000_000_000, MemoryNeededBytes: 100_000_000_000, Runtime: []string{"llamacpp"}},
	}
	shelves := StoreShelves(listings, catalog, map[string]bool{"org/Sees": true}, "task", hw, FitOptions{}, now)

	equal := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
			return
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: got %v, want %v", name, got, want)
				return
			}
		}
	}
	// Doesn't fit: gone. Another upload of one model: one kept.
	// A tested model first, then what's popular and fits well.
	equal("picks", shelfOf(shelves, "picks"), "task", "org/Fresh", "org/Unnoticed")
	// Popular now doesn't repeat the picks right above it (#1344).
	equal("popular", shelfOf(shelves, "popular"), "org/Old")
	equal("new", shelfOf(shelves, "new"), "org/Fresh")
	equal("top_rated", shelfOf(shelves, "top_rated"), "org/Sees")
	// Measured to finish tasks first, then what's named for code.
	equal("code", shelfOf(shelves, "code"), "task", "org/Coder-7B", "coder")
	equal("everyday", shelfOf(shelves, "everyday"), "org/Old", "org/Fresh")
	equal("sees", shelfOf(shelves, "sees"), "org/Sees")
	equal("small", shelfOf(shelves, "small"), "org/Fresh", "org/Unnoticed")
	equal("tested", shelfOf(shelves, "tested"), "coder", "task")
	for _, s := range shelves {
		for _, m := range s.Models {
			if m.ID == "org/Sees" && !m.Installed {
				t.Errorf("%s: not installed: %+v", s.ID, m)
			}
			if m.Fit == nil {
				t.Errorf("%s: no fit: %+v", s.ID, m)
			}
			if m.ID == "task" && (m.CatalogID != "task" || m.DetailsURL != "https://huggingface.co/cat/Task-GGUF") {
				t.Errorf("%+v", m)
			}
		}
	}
	// Without Hugging Face, Toskar's own models are still there.
	offline := StoreShelves(StoreListings{}, catalog, nil, "task", hw, FitOptions{}, now)
	if len(offline) != 3 || offline[0].ID != "picks" || offline[1].ID != "code" || offline[2].ID != "tested" {
		t.Errorf("offline: %+v", offline)
	}
	// Qwen2.5 and Qwen 2.5 are one model, on one shelf.
	spaced := storeItem("a/Qwen2.5-Coder-7B", 4_000_000_000, 5, 5*day)
	spaced.DisplayName = "Qwen2.5 Coder 7B"
	other := storeItem("b/Qwen-2.5-Coder-7B", 4_000_000_000, 5, 5*day)
	other.DisplayName = "Qwen 2.5 Coder 7B"
	got := StoreShelves(StoreListings{Trending: []contracts.StoreModel{spaced, other}}, nil, nil, "", hw, FitOptions{}, now)
	if len(got[0].Models) != 1 {
		t.Errorf("%+v", got[0].Models)
	}
	// A listed model from a catalog repository is that entry.
	same := StoreListings{Trending: []contracts.StoreModel{storeItem("cat/Task-GGUF", 5_000_000_000, 10, 5*day)}}
	got = StoreShelves(same, catalog, map[string]bool{"task": true}, "", hw, FitOptions{}, now)
	if m := got[0].Models[0]; m.CatalogID != "task" || !m.Installed {
		t.Errorf("%+v", m)
	}
}

// A model someone added is in the catalog, and isn't tested for being there.
func TestTestedEntriesLeaveOutAddedModels(t *testing.T) {
	shipped, err := NewCatalogEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	real := shipped.List()[0]
	got := TestedEntries([]CatalogEntry{real, {ID: "liquidai-lfm3-1-7b-gguf-q4-k-m"}})
	if len(got) != 1 || got[0].ID != real.ID {
		t.Fatalf("%+v", got)
	}
}

// Regression: toskar-core#1344
// The tested entry stands for an upload of the same model under another
// spelling, and a file that can't be the whole model its name says isn't
// listed.
func TestStoreDropsLookAlikesAndParts(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 64_000_000_000, AvailableBytes: 48_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	named := func(repo, name string, size uint64) contracts.StoreModel {
		m := storeItem(repo, size, 100, 24*time.Hour, "general")
		m.DisplayName = name
		return m
	}
	listings := StoreListings{Trending: []contracts.StoreModel{
		named("u/gpt-oss-20b-GGUF", "gpt oss 20b", 10_800_000_000),
		named("u/Qwen2.5-Coder-14B-GGUF", "Qwen2.5 Coder 14B", 9_000_000_000),
		named("u/Qwen3.8-27B-DSpine", "Qwen3.8 27B DSpine b16", 1_200_000_000),
		named("u/Supra2.5-Pro", "Supra2.5 Pro", 51_400_000),
		named("u/Nemotron-E4B", "NVIDIA Nemotron 3.5 Bolt E4B 4GB", 5_800_000_000),
		named("u/Llama-8B", "Llama 8B", 4_900_000_000),
	}}
	catalog := []CatalogEntry{
		{ID: "gpt-oss-20b", DisplayName: "gpt-oss 20B", SizeBytes: 11_300_000_000, MemoryNeededBytes: 14_000_000_000, Runtime: []string{"llamacpp"}},
		{ID: "qwen2.5-coder-14b", DisplayName: "Qwen 2.5 Coder 14B", SizeBytes: 9_000_000_000, MemoryNeededBytes: 11_000_000_000, Runtime: []string{"llamacpp"}},
	}
	shelves := StoreShelves(listings, catalog, nil, "", hw, FitOptions{}, now)
	got := shelfOf(shelves, "everyday")
	want := []string{"u/Nemotron-E4B", "u/Llama-8B"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("everyday: got %v, want %v", got, want)
	}
}

// Models with their safeguards removed aren't hidden: they're on the
// shelves, with one of their own, but never a recommendation.
func TestStoreShowsUncensoredModels(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 16_000_000_000, AvailableBytes: 12_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	listings := StoreListings{Trending: []contracts.StoreModel{
		storeItem("org/Open-Abliterated", 2_000_000_000, 900, 24*time.Hour, "general", "uncensored"),
		storeItem("org/Plain", 2_000_000_000, 100, 24*time.Hour, "general"),
	}}
	shelves := StoreShelves(listings, nil, nil, "", hw, FitOptions{}, now)
	if got := shelfOf(shelves, "uncensored"); len(got) != 1 || got[0] != "org/Open-Abliterated" {
		t.Errorf("uncensored shelf %v", got)
	}
	if got := shelfOf(shelves, "picks"); len(got) != 1 || got[0] != "org/Plain" {
		t.Errorf("picks %v", got)
	}
	if got := shelfOf(shelves, "popular"); !strings.Contains(strings.Join(got, " "), "org/Open-Abliterated") {
		t.Errorf("popular %v", got)
	}
}

// Known makers' new releases lead What's new in the daily store's order, so
// a release shows there without being added by hand (#1529).
func TestStoreNewLeadsWithReleases(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 16_000_000_000, AvailableBytes: 12_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	listings := StoreListings{
		Trending: []contracts.StoreModel{storeItem("org/Newest", 2_000_000_000, 300, time.Hour, "general")},
		New: []contracts.StoreModel{
			storeItem("Qwen/Qwen9-GGUF", 2_000_000_000, 5, 10*24*time.Hour, "general"),
			storeItem("org/Old-GGUF", 2_000_000_000, 900, 400*24*time.Hour, "general"),
		},
	}
	got := shelfOf(StoreShelves(listings, nil, nil, "", hw, FitOptions{}, now), "new")
	if len(got) != 2 || got[0] != "Qwen/Qwen9-GGUF" || got[1] != "org/Newest" {
		t.Errorf("new shelf %v", got)
	}
}

// Category shelves lead with the daily store's top picks for each, then
// other models whose names say it, and tag them so the page can browse by
// them (#1580).
func TestStoreCategoryShelves(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 16_000_000_000, AvailableBytes: 12_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	daily := map[string][]contracts.StoreModel{
		"tools": {storeItem("org/Plain-Helper", 2_000_000_000, 50, 100*24*time.Hour, "general")},
	}
	listings := StoreListings{
		Trending: []contracts.StoreModel{
			storeItem("org/Thinking-7B", 2_000_000_000, 300, 100*24*time.Hour, "general"),
			storeItem("org/Hermes-Tool-8B", 2_000_000_000, 900, 100*24*time.Hour, "general"),
			storeItem("org/Qwen-7B-Instruct-1M", 2_000_000_000, 200, 100*24*time.Hour, "general"),
			storeItem("org/Reasoning-Abliterated", 2_000_000_000, 999, 100*24*time.Hour, "general", "uncensored"),
		},
		Categories: daily,
	}
	shelves := StoreShelves(listings, nil, nil, "", hw, FitOptions{}, now)
	if got := shelfOf(shelves, "reasoning"); len(got) != 1 || got[0] != "org/Thinking-7B" {
		t.Errorf("reasoning %v", got)
	}
	if got := shelfOf(shelves, "tools"); len(got) != 2 || got[0] != "org/Plain-Helper" || got[1] != "org/Hermes-Tool-8B" {
		t.Errorf("tools %v", got)
	}
	if got := shelfOf(shelves, "long_context"); len(got) != 1 || got[0] != "org/Qwen-7B-Instruct-1M" {
		t.Errorf("long context %v", got)
	}
	if shelfOf(shelves, "languages") != nil {
		t.Error("an empty category got a shelf")
	}
	// The daily store's list isn't changed by tagging.
	if len(daily["tools"][0].Tags) != 1 {
		t.Errorf("daily store tags changed: %v", daily["tools"][0].Tags)
	}
	for _, s := range shelves {
		for _, m := range s.Models {
			if m.ID == "org/Plain-Helper" && !strings.Contains(strings.Join(m.Tags, " "), "tools") {
				t.Errorf("listed model not tagged: %v", m.Tags)
			}
		}
	}
}

func TestStoreEmbeddingsShelf(t *testing.T) {
	hw := contracts.HardwareInventory{Memory: contracts.MemoryInfo{TotalBytes: 16_000_000_000, AvailableBytes: 12_000_000_000}}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	listings := StoreListings{
		Trending: []contracts.StoreModel{storeItem("org/Chat-7B", 2_000_000_000, 300, 100*24*time.Hour, "general")},
		Categories: map[string][]contracts.StoreModel{
			"embeddings": {storeItem("org/nomic-embed-text-v2", 140_000_000, 80, 100*24*time.Hour, "embedding")},
		},
	}
	shelves := StoreShelves(listings, nil, nil, "", hw, FitOptions{}, now)
	if got := shelfOf(shelves, "embeddings"); len(got) != 1 || got[0] != "org/nomic-embed-text-v2" {
		t.Errorf("embeddings %v", got)
	}
	for _, s := range shelves {
		if s.ID == "embeddings" {
			continue
		}
		for _, m := range s.Models {
			if m.ID == "org/nomic-embed-text-v2" {
				t.Errorf("embedding model on the %s shelf", s.ID)
			}
		}
	}
}
