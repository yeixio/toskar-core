package hfclient_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/models/hfclient"
)

// The store shows what it can install, with what Hugging Face says about it.
func TestListingForTheStore(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/tree/") {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"type": "file", "path": "Good-Q4_K_M.gguf", "size": 2_000_000_000}})
			return
		}
		calls++
		if got := r.URL.Query().Get("sort"); got != "trendingScore" {
			t.Errorf("sort %q", got)
		}
		repo := func(id, file string, more map[string]any) map[string]any {
			m := map[string]any{"id": id, "likes": 50, "createdAt": "2026-10-24T00:00:00.000Z", "tags": []string{"gguf", "license:apache-2.0"},
				"siblings": []map[string]any{{"rfilename": file}}}
			for k, v := range more {
				m[k] = v
			}
			return m
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			repo("org/Good-GGUF", "Good-Q4_K_M.gguf", map[string]any{"gated": false}),
			repo("org/Good-Uncensored-GGUF", "Good-Q4_K_M.gguf", nil),
			repo("org/Locked-GGUF", "Locked-Q4_K_M.gguf", map[string]any{"gated": "manual"}),
			repo("org/Odd-GGUF", "Odd-GSQ-RCO-Q4_K_M.gguf", nil),
			repo("org/Raw-GGUF", "Raw-BF16.gguf", nil),
		})
	}))
	defer srv.Close()
	c := hfclient.New()
	c.BaseURL = srv.URL
	got, err := c.Listing(context.Background(), "trendingScore", "", 8)
	if err != nil {
		t.Fatal(err)
	}
	// Locked, Odd and Raw can't be installed; Uncensored is listed, and says so.
	if len(got) != 2 || got[1].RepoID != "org/Good-Uncensored-GGUF" || !slices.Contains(got[1].Tags, "uncensored") || slices.Contains(got[0].Tags, "uncensored") {
		t.Fatalf("got %+v", got)
	}
	m := got[0]
	if m.RepoID != "org/Good-GGUF" || m.Likes != 50 || m.License != "apache-2.0" || m.SizeBytes != 2_000_000_000 || m.DetailsURL != "https://huggingface.co/org/Good-GGUF" || m.CreatedAt.IsZero() {
		t.Fatalf("%+v", m)
	}
	// One read for each of the two tasks a chat model is listed under.
	if _, err := c.Listing(context.Background(), "trendingScore", "", 8); err != nil || calls != 2 {
		t.Fatalf("not kept: %d calls, %v", calls, err)
	}
}

func TestListingSaysWhenHuggingFaceFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	c := hfclient.New()
	c.BaseURL = srv.URL
	if _, err := c.Listing(context.Background(), "likes", "", 8); err == nil {
		t.Fatal("no error")
	}
}

// A draft head or a calibration file can't run alone, whatever its size says.
func TestListingPicksTheModelFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/tree/") {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"type": "file", "path": "Bolt-UD-Q4_K_XL.gguf", "size": 5_000_000_000}})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "org/Bolt-GGUF", "siblings": []map[string]any{
			{"rfilename": "dflash-Bolt-Q8_0.gguf"}, {"rfilename": "imatrix_org.gguf"}, {"rfilename": "Bolt-draft-Q4_K_M.gguf"},
			{"rfilename": "Bolt-BF16.gguf"}, {"rfilename": "Bolt-UD-Q4_K_XL.gguf"}, {"rfilename": "mmproj-Q8_0.gguf"},
		}}})
	}))
	defer srv.Close()
	c := hfclient.New()
	c.BaseURL = srv.URL
	got, err := c.Listing(context.Background(), "likes", "", 8)
	if err != nil || len(got) != 1 || got[0].Filename != "Bolt-UD-Q4_K_XL.gguf" || got[0].SizeBytes != 5_000_000_000 {
		t.Fatalf("%+v %v", got, err)
	}
}

// A chat model that sees pictures is listed as image-text-to-text, as Qwen4
// is. The store reads both lists and ranks them together.
func TestListingHasModelsThatSeePictures(t *testing.T) {
	var pipelines []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/tree/") {
			_ = json.NewEncoder(w).Encode([]map[string]any{})
			return
		}
		pipeline := r.URL.Query().Get("pipeline_tag")
		pipelines = append(pipelines, pipeline)
		repo := func(id string, score float64) map[string]any {
			name := strings.TrimPrefix(id, "org/")
			return map[string]any{"id": id, "trendingScore": score, "siblings": []map[string]any{{"rfilename": name + "-Q4_K_M.gguf"}}}
		}
		switch pipeline {
		case "text-generation":
			_ = json.NewEncoder(w).Encode([]map[string]any{repo("org/Text", 300), repo("org/Older", 10)})
		case "image-text-to-text":
			_ = json.NewEncoder(w).Encode([]map[string]any{repo("org/Qwen4", 1800), repo("org/Text", 300)})
		default:
			t.Errorf("pipeline %q", pipeline)
		}
	}))
	defer srv.Close()
	c := hfclient.New()
	c.BaseURL = srv.URL
	got, err := c.Listing(context.Background(), "trendingScore", "", 8)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range got {
		ids = append(ids, m.RepoID)
	}
	if strings.Join(ids, " ") != "org/Qwen4 org/Text org/Older" {
		t.Fatalf("got %v from %v", ids, pipelines)
	}
}
