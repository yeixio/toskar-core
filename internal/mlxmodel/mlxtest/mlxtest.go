// Package mlxtest writes small folders laid out as MLX models, for tests.
package mlxtest

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Weights is a safetensors file with one tensor of n bytes. Format goes in
// its header: mlx, or pt for PyTorch's.
func Weights(format string, n int) []byte {
	header, _ := json.Marshal(map[string]any{
		"__metadata__": map[string]string{"format": format},
		"w":            map[string]any{"dtype": "U8", "shape": []int{n}, "data_offsets": []int{0, n}},
	})
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint64(len(header)))
	b.Write(header)
	b.Write(make([]byte, n))
	return b.Bytes()
}

// Write fills dir with files, by name.
func Write(t testing.TB, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Model writes a 4-bit Qwen 3 of two files into dir.
func Model(t testing.TB, dir string) {
	t.Helper()
	Write(t, dir, map[string]string{
		"config.json":                      `{"model_type":"qwen3","max_position_embeddings":40960,"num_hidden_layers":36,"quantization":{"group_size":64,"bits":4,"lm_head":{"bits":8}}}`,
		"model.safetensors.index.json":     `{"metadata":{"total_parameters":8190735360},"weight_map":{"a":"model-00001-of-00002.safetensors","b":"model-00002-of-00002.safetensors"}}`,
		"model-00001-of-00002.safetensors": string(Weights("mlx", 1000)),
		"model-00002-of-00002.safetensors": string(Weights("mlx", 500)),
		"tokenizer.json":                   `{"added_tokens":[{"content":"<|im_start|>","special":true},{"content":"<think>","special":false}]}`,
		"tokenizer_config.json":            `{"chat_template":"{% if tools %}{{ tools }}{% endif %}<|im_start|>{% if enable_thinking %}<think>{% endif %}"}`,
	})
}
