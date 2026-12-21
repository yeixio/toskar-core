package mlxmodel

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/mlxmodel/mlxtest"
)

func TestInspect(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Qwen3-8B-4bit")
	mlxtest.Model(t, dir)
	d, err := Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Qwen3-8B-4bit" || d.Architecture != "qwen3" || d.Quantization != "4bit" || d.Parameters != 8190735360 ||
		d.ContextLength != 40960 || d.Layers != 36 || d.SizeBytes < 1500 || !strings.Contains(d.Template, "tools") {
		t.Fatalf("%+v", d)
	}
	if tokens, err := ControlTokens(dir); err != nil || !slices.Equal(tokens, []string{"<|im_start|>"}) {
		t.Fatalf("control tokens %q, %v", tokens, err)
	}

	// Still downloading: a file missing, then one cut short.
	second := filepath.Join(dir, "model-00002-of-00002.safetensors")
	whole, _ := os.ReadFile(second)
	_ = os.WriteFile(second, whole[:len(whole)-1], 0o644)
	if _, err := Inspect(dir); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("cut short: %v", err)
	}
	_ = os.Remove(second)
	if _, err := Inspect(dir); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("missing: %v", err)
	}
}

// A model that sees pictures keeps the language model's settings in
// text_config, and Hugging Face's cache keeps it by revision.
func TestInspectSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "models--mlx-community--Qwen3.5-35B-A3B-4bit", "snapshots", "0a1b2c")
	mlxtest.Write(t, dir, map[string]string{
		"config.json":           `{"model_type":"qwen3_5_moe","text_config":{"model_type":"qwen3_5_moe_text","max_position_embeddings":262144,"num_hidden_layers":40},"quantization":{"bits":4}}`,
		"model.safetensors":     string(mlxtest.Weights("mlx", 100)),
		"chat_template.jinja":   "from the file",
		"tokenizer_config.json": `{"chat_template":"from the settings"}`,
	})
	d, err := Inspect(dir)
	if err != nil || d.Name != "Qwen3.5-35B-A3B-4bit" || d.ContextLength != 262144 || d.Layers != 40 || d.Template != "from the file" {
		t.Fatalf("%+v, %v", d, err)
	}
}

func TestInspectRefuses(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  error
	}{
		"empty":       {map[string]string{}, ErrNotMLX},
		"no weights":  {map[string]string{"config.json": `{"model_type":"llama"}`}, ErrNotMLX},
		"pytorch":     {map[string]string{"config.json": `{"model_type":"llama"}`, "model.safetensors": string(mlxtest.Weights("pt", 10))}, ErrNotMLX},
		"own program": {map[string]string{"config.json": `{"model_type":"llama","model_file":"evil.py"}`, "model.safetensors": string(mlxtest.Weights("mlx", 10))}, ErrOwnCode},
		"path out": {map[string]string{"config.json": `{"model_type":"llama"}`,
			"model.safetensors.index.json": `{"weight_map":{"a":"../../secrets"}}`}, nil},
		"not weights": {map[string]string{"config.json": `{"model_type":"llama"}`, "model.safetensors": "\xff\xff\xff\xff\xff\xff\xff\xffjunk"}, nil},
	}
	for name, c := range cases {
		dir := t.TempDir()
		mlxtest.Write(t, dir, c.files)
		if _, err := Inspect(dir); err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSupported(t *testing.T) {
	for arch, want := range map[string]bool{"qwen3_5_moe": true, "llama": true, "mistral": true, "gpt_oss": false, "cache": false, "": false} {
		if Supported(arch) != want {
			t.Errorf("Supported(%q) = %v", arch, !want)
		}
	}
}

func TestSizeLabel(t *testing.T) {
	for name, want := range map[string]string{"Qwen3.5-35B-A3B-4bit": "35B", "SmolLM-135M-Instruct": "135M", "Llama-3.2-1.5b": "1.5B", "gemma": ""} {
		if got := SizeLabel(name); got != want {
			t.Errorf("SizeLabel(%q) = %q", name, got)
		}
	}
}
