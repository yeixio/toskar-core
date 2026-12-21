//go:build unix

package llamacpp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// While a game has the graphics card, a model starts on the processor, and
// one already running is taken as it is (#1363).
func TestStartsOnTheProcessorWhileAside(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "llamacpp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Args[0], filepath.Join(root, "llamacpp", "llama-server")); err != nil {
		t.Fatal(err)
	}
	if bundledLlamaServer() != "" {
		t.Skip("a bundled llama-server takes precedence on this machine")
	}
	t.Setenv(fakeLlamaEnv, filepath.Join(root, "child.pid"))
	model := filepath.Join(root, "model.gguf")
	_ = os.WriteFile(model, []byte("GGUF"), 0o600)
	r := New(root, t.TempDir())
	aside := false
	StepAside = func() bool { return aside }
	t.Cleanup(func() {
		StepAside = nil
		list, _ := r.ListRunning(context.Background())
		for _, m := range list {
			_ = r.StopModel(context.Background(), m.ID)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := func(id string) pluginapi.RunningModel {
		t.Helper()
		m, err := r.StartModel(ctx, pluginapi.ModelStartConfig{ModelID: id, ModelPath: model})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	onProcessor := func(id string) (flag, args bool) {
		r.sup.mu.Lock()
		defer r.sup.mu.Unlock()
		p := r.sup.procs[id]
		i := slices.Index(p.cmd.Args, "--device")
		return p.onProcessor, i > 0 && p.cmd.Args[i+1] == "none"
	}

	kept := start("kept")
	if flag, args := onProcessor(kept.ID); flag || args || kept.OnProcessor {
		t.Fatal("started on the processor without a game")
	}
	aside = true
	if again := start("kept"); again.ID != kept.ID {
		t.Fatal("a model kept running was started again")
	}
	small := start("small")
	if flag, args := onProcessor(small.ID); !flag || !args || !small.OnProcessor {
		t.Fatalf("not on the processor: %v, %v, %+v", flag, args, small)
	}
	list, _ := r.ListRunning(ctx)
	for _, m := range list {
		if m.OnProcessor != (m.ModelID == "small") {
			t.Errorf("listed %s on the processor: %v", m.ModelID, m.OnProcessor)
		}
	}
	// It answers until the app unloads it, so an answer isn't cut off.
	aside = false
	if again := start("small"); again.ID != small.ID {
		t.Fatal("started again while it may be answering")
	}
}
