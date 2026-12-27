package hfclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/mlxmodel"
)

func TestParseRepoURL(t *testing.T) {
	for link, want := range map[string][2]string{
		"https://huggingface.co/mlx-community/Qwen3-8B-4bit":             {"mlx-community/Qwen3-8B-4bit", "main"},
		"https://huggingface.co/mlx-community/Qwen3-8B-4bit/":            {"mlx-community/Qwen3-8B-4bit", "main"},
		"https://huggingface.co/mlx-community/Qwen3-8B-4bit/tree/v2?x=1": {"mlx-community/Qwen3-8B-4bit", "v2"},
	} {
		repo, rev, ok := ParseRepoURL(link)
		if !ok || repo != want[0] || rev != want[1] {
			t.Errorf("%s: %q %q %v", link, repo, rev, ok)
		}
	}
	for _, bad := range []string{
		"http://huggingface.co/org/r", "https://example.com/org/r", "https://huggingface.co.evil.test/org/r",
		"https://huggingface.co/org", "https://huggingface.co/datasets/r", "https://huggingface.co/datasets/org/r",
		"https://huggingface.co/org/r/resolve/main/m.gguf", "https://huggingface.co/org/r/blob/main/m.gguf", "https://huggingface.co/org/..",
	} {
		if _, _, ok := ParseRepoURL(bad); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

// fakeHub answers for one repository, org/Model, now at revision abc.
func fakeHub(t *testing.T, info map[string]any, config string, files ...string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models/org/Model/revision/main":
			info["sha"] = "abc"
			_ = json.NewEncoder(w).Encode(info)
		case "/api/models/org/Model/tree/abc":
			var tree []map[string]any
			for _, f := range files {
				e := map[string]any{"type": "file", "path": f, "size": 100}
				if strings.HasSuffix(f, ".safetensors") {
					e["lfs"] = map[string]any{"oid": "sum-" + f}
				}
				tree = append(tree, e)
			}
			_ = json.NewEncoder(w).Encode(tree)
		case "/org/Model/resolve/abc/config.json":
			_, _ = w.Write([]byte(config))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.BaseURL, c.HTTP = srv.URL+"/api", srv.Client()
	return c
}

// An MLX repository's files are the ones the model takes, at the revision
// main is at, and never its programs (#1709).
func TestMLXRepository(t *testing.T) {
	const link = "https://huggingface.co/org/Model"
	ctx := context.Background()
	all := []string{"README.md", "config.json", "tokenizer.json", "chat_template.jinja", "modeling.py", "model-00001-of-00001.safetensors",
		"optimizer.safetensors", "model.gguf", "extra/model.safetensors", ".gitattributes"}
	quantized := `{"model_type":"qwen3","max_position_embeddings":40960,"quantization":{"bits":4}}`
	repo, err := fakeHub(t, map[string]any{}, quantized, all...).MLX(ctx, link)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range repo.Files {
		names = append(names, f.Path)
	}
	if want := []string{"config.json", "tokenizer.json", "chat_template.jinja", "model-00001-of-00001.safetensors"}; !slices.Equal(names, want) {
		t.Fatalf("files %v", names)
	}
	if f := repo.Files[3]; f.URL != "https://huggingface.co/org/Model/resolve/abc/model-00001-of-00001.safetensors" || f.SHA256 == "" {
		t.Fatalf("weights %+v", f)
	}
	if repo.Name != "Model" || repo.Details.Architecture != "qwen3" || repo.Details.Quantization != "4bit" || repo.Details.ContextLength != 40960 {
		t.Fatalf("repo %+v", repo)
	}

	plain := `{"model_type":"qwen3"}`
	if _, err := fakeHub(t, map[string]any{"tags": []string{"mlx"}}, plain, all...).MLX(ctx, link); err != nil {
		t.Fatalf("an MLX model that isn't quantized: %v", err)
	}
	if _, err := fakeHub(t, map[string]any{}, plain, all...).MLX(ctx, link); !errors.Is(err, ErrNotMLX) {
		t.Fatalf("PyTorch's weights: %v", err)
	}
	if _, err := fakeHub(t, map[string]any{}, plain, "model.gguf", "config.json").MLX(ctx, link); !errors.Is(err, ErrNotMLX) {
		t.Fatalf("a GGUF repository: %v", err)
	}
	if _, err := fakeHub(t, map[string]any{}, `{"model_type":"x","model_file":"m.py"}`, all...).MLX(ctx, link); !errors.Is(err, mlxmodel.ErrOwnCode) {
		t.Fatalf("a model with its own program: %v", err)
	}
	if _, err := fakeHub(t, map[string]any{}, plain).MLX(ctx, "https://huggingface.co/org/Missing"); err == nil || errors.Is(err, ErrNotMLX) {
		t.Fatalf("a missing repository: %v", err)
	}
}

// On a Mac, a search has the models in both formats, the most downloaded
// first, without MLX models Toskar can't run.
func TestSearchWithMLX(t *testing.T) {
	mlxDown := false
	searched := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("filter") == "gguf" {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "org/Big-GGUF", "downloads": 900, "siblings": []map[string]any{{"rfilename": "Big-Q4_K_M.gguf"}}},
				{"id": "org/Small-GGUF", "downloads": 10, "siblings": []map[string]any{{"rfilename": "Small-Q4_K_M.gguf"}}},
			})
			return
		}
		if mlxDown {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		searched["mlx"] = r.URL.Query().Get("search")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": "mlx-community/Qwen3-8B-4bit", "downloads": 500, "pipeline_tag": "text-generation", "tags": []string{"mlx"}, "config": map[string]any{"model_type": "qwen3"}},
			{"id": "mlx-community/whisper", "downloads": 800, "config": map[string]any{"model_type": "whisper"}},
			{"id": "mlx-community/Speech", "downloads": 700, "pipeline_tag": "text-to-speech"},
		})
	}))
	defer srv.Close()
	c := New()
	c.BaseURL, c.HTTP = srv.URL, srv.Client()
	out, err := c.SearchWithMLX(context.Background(), "gguf instruct", 10)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range out {
		ids = append(ids, m.RepoID)
	}
	if want := []string{"org/Big-GGUF", "mlx-community/Qwen3-8B-4bit", "org/Small-GGUF"}; !slices.Equal(ids, want) {
		t.Fatalf("found %v", ids)
	}
	q := out[1]
	if q.Format != "mlx" || q.SourceURL != "https://huggingface.co/mlx-community/Qwen3-8B-4bit" || q.Parameters != "8B" || q.ID != "mlx-community-qwen3-8b-4bit" {
		t.Fatalf("MLX result %+v", q)
	}
	if out[0].Format != "" || searched["mlx"] != "instruct" {
		t.Fatalf("GGUF %+v, searched MLX for %q", out[0], searched["mlx"])
	}
	mlxDown = true
	if out, err := c.SearchWithMLX(context.Background(), "other", 10); err != nil || len(out) != 2 {
		t.Fatalf("without the MLX list: %v, %v", out, err)
	}
}
