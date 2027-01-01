package speech

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A long recording is written out in parts that end in silence, with times
// from its start and nothing left out or said twice. A stand-in for
// faster-whisper "hears" the samples it is given.
func TestTranscribeInParts(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	if exec.Command(py, "-c", "import numpy").Run() != nil {
		t.Skip("numpy is not installed")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "faster_whisper")
	if err := os.MkdirAll(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	// 100 seconds of sound, silent from second 55 to 56.
	files := map[string]string{
		"__init__.py": `
from types import SimpleNamespace as NS
class WhisperModel:
    def __init__(self, *a, **k): pass
    def transcribe(self, audio, language=None, vad_filter=True, **more):
        return [NS(start=1.0, end=2.0, text=" %d samples " % len(audio))], NS(language="en", duration=0)
`,
		"audio.py": `
import numpy as np
def decode_audio(path, sampling_rate):
    a = np.ones(100 * sampling_rate, dtype=np.float32)
    a[55 * sampling_rate:56 * sampling_rate] = 0
    return a
`,
	}
	for name, code := range files {
		if err := os.WriteFile(filepath.Join(fake, name), []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		Duration float64 `json:"duration"`
		Next     float64 `json:"next"`
		Segments []struct {
			Start float64 `json:"start"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	run := func(start float64) result {
		t.Helper()
		cfg := filepath.Join(dir, "cfg.json")
		b, _ := json.Marshal(map[string]any{"audio": "x", "model": "small", "models_dir": dir, "start": start, "length": 60})
		if err := os.WriteFile(cfg, b, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(py, "transcribe.py", cfg)
		cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %s", err, err.(*exec.ExitError).Stderr)
		}
		var r result
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := run(0)
	if first.Duration != 100 || first.Next < 55 || first.Next > 56 {
		t.Fatalf("first part %+v", first)
	}
	last := run(first.Next)
	if last.Next != 0 || len(last.Segments) != 1 || last.Segments[0].Start != first.Next+1 {
		t.Fatalf("last part %+v", last)
	}
	if past := run(100); past.Next != 0 || len(past.Segments) != 0 {
		t.Fatalf("past the end %+v", past)
	}
}
