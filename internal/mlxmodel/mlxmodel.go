// Package mlxmodel reads models in Apple's MLX format (#72): a folder with
// config.json, the tokenizer, and the weights in safetensors files, as LM
// Studio and Hugging Face's mlx-community keep them. It reads only the
// small files and each weights file's header.
package mlxmodel

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Details is what a model's folder says about it.
type Details struct {
	// Name is the repository's or folder's name, such as
	// Qwen3.5-35B-A3B-4bit.
	Name string
	// Architecture is config.json's model_type, such as qwen3_5_moe.
	Architecture string
	// Parameters counts the weights before quantization; 0 when the folder
	// doesn't say.
	Parameters uint64
	// Quantization is the weights' size, such as 4bit; empty for models
	// that aren't quantized.
	Quantization  string
	ContextLength uint64
	Layers        int
	// SizeBytes is the weights files' total.
	SizeBytes uint64
	// Template is its chat template, empty when it has none.
	Template string
}

// ErrNotMLX is a folder that isn't an MLX model, such as one with PyTorch's
// weights.
var ErrNotMLX = errors.New("this folder isn't an MLX model")

// ErrIncomplete is a model some of whose weights are missing or cut short,
// as while another app still downloads it.
var ErrIncomplete = errors.New("the model is incomplete: some of its weights are missing")

//go:embed architectures.txt
var architectures string

var supported = strings.Fields(architectures)

// Supported reports whether the mlx-lm Toskar installs runs the
// architecture. gpt-oss is left out: mlx-lm's server doesn't take its
// thinking and tool calls apart from its answer.
func Supported(architecture string) bool { return slices.Contains(supported, architecture) }

// Is reports whether path is a folder with a model's config.json, without
// reading it.
func Is(path string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return false
	}
	st, err = os.Stat(filepath.Join(path, "config.json"))
	return err == nil && st.Mode().IsRegular()
}

// config is what Toskar reads of config.json. A model that also sees
// pictures keeps the language model's own in text_config.
type config struct {
	ModelType    string `json:"model_type"`
	MaxPositions uint64 `json:"max_position_embeddings"`
	Layers       int    `json:"num_hidden_layers"`
	// Quantization has the default bits, and settings for single layers.
	Quantization *struct {
		Bits int `json:"bits"`
	} `json:"quantization"`
	Text *config `json:"text_config"`
	// ModelFile is Python in the folder that mlx-lm would run to build the
	// model.
	ModelFile string `json:"model_file"`
}

// maxText bounds a config, an index, or a weights file's header; a large
// model's tokenizer.json is tens of megabytes.
const maxText = 128 << 20

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, maxText)).Decode(v)
}

// ErrOwnCode is a model that comes with a program of its own, which Toskar
// doesn't run.
var ErrOwnCode = errors.New("this model needs a program from its own folder to run, which Toskar doesn't allow")

// Inspect reads the model in dir, and checks that all its weights are there.
func Inspect(dir string) (Details, error) {
	if !Is(dir) {
		return Details{}, ErrNotMLX
	}
	var c config
	if err := readJSON(filepath.Join(dir, "config.json"), &c); err != nil {
		return Details{}, fmt.Errorf("config.json: %w", err)
	}
	if c.ModelFile != "" {
		return Details{}, ErrOwnCode
	}
	shards, parameters, err := weights(dir)
	if err != nil {
		return Details{}, err
	}
	if len(shards) == 0 || c.ModelType == "" {
		return Details{}, ErrNotMLX
	}
	d, mlx := c.details()
	d.Name, d.Parameters, d.Template = name(dir), parameters, template(dir)
	for _, shard := range shards {
		size, format, err := checkShard(filepath.Join(dir, shard))
		if err != nil {
			return Details{}, err
		}
		d.SizeBytes += size
		mlx = mlx || format == "mlx"
	}
	if !mlx {
		return Details{}, ErrNotMLX
	}
	return d, nil
}

// details is what config.json says by itself, and whether it says the
// weights are quantized for MLX. One that doesn't may still be MLX's: the
// weights, or the repository, say so.
func (c config) details() (d Details, quantized bool) {
	d = Details{Architecture: c.ModelType, ContextLength: c.MaxPositions, Layers: c.Layers}
	if c.Text != nil {
		if d.ContextLength == 0 {
			d.ContextLength = c.Text.MaxPositions
		}
		if d.Layers == 0 {
			d.Layers = c.Text.Layers
		}
	}
	if c.Quantization != nil && c.Quantization.Bits > 0 {
		d.Quantization = fmt.Sprintf("%dbit", c.Quantization.Bits)
		return d, true
	}
	return d, false
}

// ReadConfig reads a config.json before the rest of its model is here
// (#1709), and reports whether it says the weights are quantized for MLX.
func ReadConfig(r io.Reader) (d Details, quantized bool, err error) {
	var c config
	if err := json.NewDecoder(io.LimitReader(r, maxText)).Decode(&c); err != nil {
		return Details{}, false, fmt.Errorf("config.json: %w", err)
	}
	if c.ModelFile != "" {
		return Details{}, false, ErrOwnCode
	}
	d, quantized = c.details()
	return d, quantized, nil
}

// Needed reports a file of a model's repository that running it takes: its
// settings, tokenizer, chat template, and weights. Programs, pictures, and
// other formats' weights stay behind.
func Needed(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) {
		return false
	}
	switch filepath.Ext(name) {
	case ".safetensors":
		return strings.HasPrefix(name, "model")
	case ".json", ".jinja", ".txt", ".model", ".tiktoken":
		return true
	}
	return false
}

// weights are the files the weights are in, and how many there are of them,
// from the index mlx-lm writes, or every model*.safetensors without one.
func weights(dir string) (files []string, parameters uint64, err error) {
	var index struct {
		Metadata struct {
			Parameters uint64 `json:"total_parameters"`
		} `json:"metadata"`
		Map map[string]string `json:"weight_map"`
	}
	err = readJSON(filepath.Join(dir, "model.safetensors.index.json"), &index)
	switch {
	case err == nil:
		for _, f := range index.Map {
			// A name from the file, never a path out of the folder.
			if f != filepath.Base(f) || !filepath.IsLocal(f) {
				return nil, 0, fmt.Errorf("the weights' index names %q", f)
			}
			if !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
		slices.Sort(files)
		return files, index.Metadata.Parameters, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, 0, fmt.Errorf("model.safetensors.index.json: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	for _, e := range entries {
		if n := e.Name(); strings.HasPrefix(n, "model") && strings.HasSuffix(n, ".safetensors") {
			files = append(files, n)
		}
	}
	return files, 0, nil
}

// checkShard is a safetensors file's size and the format its header names,
// after checking that the file is as long as its header says.
func checkShard(path string) (size uint64, format string, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, "", ErrIncomplete
	}
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, "", err
	}
	size = uint64(st.Size())
	var n uint64
	if err := binary.Read(f, binary.LittleEndian, &n); err != nil {
		return 0, "", ErrIncomplete
	}
	if n > maxText {
		return 0, "", fmt.Errorf("%s isn't a weights file", filepath.Base(path))
	}
	if 8+n > size {
		return 0, "", ErrIncomplete
	}
	var header map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(f, int64(n))).Decode(&header); err != nil {
		return 0, "", fmt.Errorf("%s isn't a weights file: %w", filepath.Base(path), err)
	}
	var meta struct {
		Format string `json:"format"`
	}
	end := uint64(0)
	for key, raw := range header {
		if key == "__metadata__" {
			_ = json.Unmarshal(raw, &meta)
			continue
		}
		var tensor struct {
			Offsets [2]uint64 `json:"data_offsets"`
		}
		if err := json.Unmarshal(raw, &tensor); err != nil {
			return 0, "", fmt.Errorf("%s isn't a weights file: %w", filepath.Base(path), err)
		}
		end = max(end, tensor.Offsets[1])
	}
	if end > size-8-n {
		return 0, "", ErrIncomplete
	}
	return size, meta.Format, nil
}

// name is the folder's name, or the repository's for a snapshot in Hugging
// Face's cache: models--mlx-community--Qwen3-8B-4bit/snapshots/<revision>.
func name(dir string) string {
	if parent := filepath.Dir(dir); filepath.Base(parent) == "snapshots" {
		if repo, ok := strings.CutPrefix(filepath.Base(filepath.Dir(parent)), "models--"); ok {
			return repo[strings.LastIndex(repo, "--")+len("--"):]
		}
	}
	return filepath.Base(dir)
}

// template is the model's chat template: a file of its own in newer models,
// or a setting of the tokenizer's, which may name several.
func template(dir string) string {
	if f, err := os.Open(filepath.Join(dir, "chat_template.jinja")); err == nil {
		defer f.Close()
		if b, err := io.ReadAll(io.LimitReader(f, 4<<20)); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	for _, file := range []string{"tokenizer_config.json", "chat_template.json"} {
		var holder struct {
			Template json.RawMessage `json:"chat_template"`
		}
		if readJSON(filepath.Join(dir, file), &holder) != nil || len(holder.Template) == 0 {
			continue
		}
		var one string
		if json.Unmarshal(holder.Template, &one) == nil && one != "" {
			return one
		}
		var several []struct {
			Name     string `json:"name"`
			Template string `json:"template"`
		}
		if json.Unmarshal(holder.Template, &several) == nil {
			for _, t := range several {
				if t.Name == "default" {
					return t.Template
				}
			}
		}
	}
	return ""
}

// ControlTokens are the tokens that mean something to the model besides
// their spelling, such as <|im_end|>, which text it reads mustn't spell
// (#829).
func ControlTokens(dir string) ([]string, error) {
	var tokenizer struct {
		Added []struct {
			Content string `json:"content"`
			Special bool   `json:"special"`
		} `json:"added_tokens"`
	}
	if err := readJSON(filepath.Join(dir, "tokenizer.json"), &tokenizer); err != nil {
		return nil, err
	}
	var out []string
	for _, t := range tokenizer.Added {
		if t.Special && notAWord(t.Content) {
			out = append(out, t.Content)
		}
	}
	return out, nil
}

// notAWord is a spelling that isn't an ordinary word's, as gguf's is.
func notAWord(token string) bool {
	return len(token) >= 3 && strings.ContainsFunc(token, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_'
	})
}

var sizeInName = regexp.MustCompile(`(?i)(?:^|[-_ ])(\d+(?:\.\d+)?[BM])(?:[-_ ]|$)`)

// SizeLabel is the size a model's name gives, such as 35B in
// Qwen3.5-35B-A3B-4bit, or "".
func SizeLabel(name string) string {
	if m := sizeInName.FindStringSubmatch(name); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}
