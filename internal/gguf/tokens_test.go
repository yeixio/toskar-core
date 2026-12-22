package gguf

import (
	"slices"
	"testing"
)

func TestControlTokens(t *testing.T) {
	vocab := []struct {
		tok string
		typ uint32
	}{
		{"hello", 1}, {"<|im_start|>", 3}, {"<|im_end|>", 3}, {"<tool_call>", 4}, {"<s>", 3}, {"eos", 3}, {"▁world", 1},
	}
	path := writeGGUF(t, func(h *header) int {
		h.str("general.architecture")
		h.u32(typeString)
		h.str("qwen2")
		h.str("tokenizer.ggml.tokens")
		h.u32(typeArray)
		h.u32(typeString)
		h.u64(uint64(len(vocab)))
		for _, v := range vocab {
			h.str(v.tok)
		}
		h.str("tokenizer.ggml.token_type")
		h.u32(typeArray)
		h.u32(typeInt32)
		h.u64(uint64(len(vocab)))
		for _, v := range vocab {
			h.u32(v.typ)
		}
		return 3
	})
	got, err := ControlTokens(path)
	if err != nil {
		t.Fatal(err)
	}
	// User-defined tokens, such as Core's own <tool_call>, aren't control
	// tokens, and a control token spelled like a word isn't escaped.
	if want := []string{"<|im_start|>", "<|im_end|>", "<s>"}; !slices.Equal(got, want) {
		t.Fatalf("control tokens = %q, want %q", got, want)
	}
}

// A model fills in the middle when its vocabulary has the token for it, or
// its file names one (#1119).
func TestFillsInTheMiddle(t *testing.T) {
	file := func(key string, vocab ...string) string {
		return writeGGUF(t, func(h *header) int {
			h.str("tokenizer.ggml.tokens")
			h.u32(typeArray)
			h.u32(typeString)
			h.u64(uint64(len(vocab)))
			for _, v := range vocab {
				h.str(v)
			}
			h.str(key)
			h.u32(typeUint32)
			h.u32(7)
			return 2
		})
	}
	for name, c := range map[string]struct {
		path string
		want bool
	}{
		"Qwen Coder": {file("general.file_type", "hello", "<|fim_prefix|>"), true},
		"named":      {file("tokenizer.ggml.fim_pre_token_id", "hello"), true},
		"neither":    {file("general.file_type", "hello", "<|im_start|>"), false},
	} {
		if got, err := FillsInTheMiddle(c.path); err != nil || got != c.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if _, err := FillsInTheMiddle(t.TempDir()); err == nil {
		t.Error("a folder was read as a model file")
	}
}
