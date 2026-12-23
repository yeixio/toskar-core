package models

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/gguf/gguftest"
	"github.com/yeixio/toskar-core/internal/mlxmodel/mlxtest"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// MLX models LM Studio or mlx-lm downloaded are found, added where they
// are, and left alone when the model is removed (#72).
func TestMLXModels(t *testing.T) {
	m, storage, dir := importManager(t)
	home := filepath.Join(dir, "home")
	m.Home = home
	isolateAppDirs(t, home)
	ctx := context.Background()

	lm := filepath.Join(home, ".lmstudio", "models", "mlx-community", "Qwen3-8B-4bit")
	mlxtest.Model(t, lm)
	partial := filepath.Join(home, ".lmstudio", "models", "mlx-community", "Partial-4bit")
	mlxtest.Model(t, partial)
	_ = os.Remove(filepath.Join(partial, "model-00002-of-00002.safetensors"))
	// A GGUF beside a config.json is still found.
	both := filepath.Join(home, ".lmstudio", "models", "someone", "Tiny-GGUF")
	gguftest.Write(t, both, "Tiny-Q8_0.gguf", gguftest.Options{Name: "Tiny"})
	mlxtest.Write(t, both, map[string]string{"config.json": `{"model_type":"llama"}`})
	repo := filepath.Join(home, ".cache", "huggingface", "hub", "models--mlx-community--gpt-oss-20b-4bit")
	mlxtest.Write(t, filepath.Join(repo, "snapshots", "old"), map[string]string{"config.json": "{}"})
	mlxtest.Write(t, filepath.Join(repo, "snapshots", "abc"), map[string]string{
		"config.json": `{"model_type":"gpt_oss"}`, "model.safetensors": string(mlxtest.Weights("mlx", 9)),
	})
	mlxtest.Write(t, filepath.Join(repo, "refs"), map[string]string{"main": "abc"})

	find := func() map[string]FoundModel {
		got := map[string]FoundModel{}
		for _, f := range m.FindOtherApps(ctx) {
			got[f.App+":"+f.Name] = f
		}
		return got
	}
	// This computer isn't a Mac unless told so.
	if f := find()["lmstudio:Qwen3-8B-4bit"]; f.Unsupported != MLXNeedsMac {
		t.Fatalf("without a Mac: %+v", f)
	}
	if _, err := m.ImportFile(ctx, ImportRequest{Path: lm}); codeOf(err) != MLXNeedsMac {
		t.Fatalf("added without a Mac: %v", err)
	}
	m.MLXUnavailable = func() string { return "" }
	got := find()
	q, oss := got["lmstudio:Qwen3-8B-4bit"], got["huggingface:gpt-oss-20b-4bit"]
	if len(got) != 3 || got["lmstudio:Tiny"].Format != "gguf" {
		t.Fatalf("found %+v", got)
	}
	if q.Format != "mlx" || q.Unsupported != "" || q.Path != lm || q.Parameters != "8B" || q.Quantization != "4bit" || q.SizeBytes < 1500 {
		t.Fatalf("Qwen: %+v", q)
	}
	if oss.Unsupported != MLXArchitecture {
		t.Fatalf("gpt-oss: %+v", oss)
	}
	if _, err := m.ImportFile(ctx, ImportRequest{Path: partial}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("added a partial model: %v", err)
	}

	added, err := m.ImportFile(ctx, ImportRequest{Path: lm, DisplayName: q.Name})
	if err != nil {
		t.Fatal(err)
	}
	// Its folder names the bits already, so its ID has them once.
	if n := strings.Count(added.ID, "4bit"); n != 1 {
		t.Errorf("ID = %q", added.ID)
	}
	e, _ := m.Catalog().Get(added.ID)
	if added.Copying || !slices.Equal(e.Runtime, []string{"mlx"}) || e.Source.Format != "mlx" || e.Context != 40960 || !e.Capabilities.ToolCalling || !e.Capabilities.Thinks {
		t.Fatalf("added %+v as %+v", added, e)
	}
	if path, err := m.Path(ctx, added.ID); err != nil || path != lm {
		t.Fatalf("path %q, %v", path, err)
	}
	if !m.Thinks(ctx, added.ID) || !m.TemplateTakesTools(ctx, added.ID) {
		t.Error("the chat template wasn't read")
	}
	if find()["lmstudio:Qwen3-8B-4bit"].ModelID != added.ID {
		t.Error("an added model isn't marked")
	}
	if err := storage.DeleteInstalled(ctx, added.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lm, "config.json")); err != nil {
		t.Fatalf("LM Studio's copy was deleted: %v", err)
	}

	// One in Toskar's own folder is Toskar's to delete.
	own := filepath.Join(storage.ModelsDir(), "Mine-4bit")
	mlxtest.Model(t, own)
	mine, err := m.ImportFile(ctx, ImportRequest{Path: own})
	if err != nil {
		t.Fatal(err)
	}
	if _, listed := find()["toskar:Mine-4bit"]; listed {
		t.Error("Toskar's own model is listed")
	}
	if err := storage.DeleteInstalled(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}

func codeOf(err error) string {
	code, _ := contracts.ErrorCode(err)
	return code
}

func TestMLXFit(t *testing.T) {
	e := CatalogEntry{Runtime: []string{"mlx"}}
	mac := contracts.HardwareInventory{Accelerators: []contracts.Accelerator{{Kind: "gpu", Backends: []string{"metal"}}}}
	if !backendSupported(e, mac) || backendSupported(e, contracts.HardwareInventory{}) {
		t.Error("an MLX model fits a Mac, and nothing else")
	}
}
