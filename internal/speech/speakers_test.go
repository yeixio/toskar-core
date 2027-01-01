package speech

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// What the models find is numbered in the order it's heard: one person
// heard as several voices is one, and a noise is nobody. Stand-ins for the packages give the voices.
func TestSpeakersAreNumberedAsHeard(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	if exec.Command(py, "-c", "import numpy").Run() != nil {
		t.Skip("numpy is not installed")
	}
	dir := t.TempDir()
	for name, code := range map[string]string{"av.py": "", "sherpa_onnx.py": "",
		"run.py": `
import json, speakers
import numpy as np
def voice(seconds, *v): return np.array(v, dtype=float) * seconds, seconds
# 3 and 4 are one person who turned around, 1 is a short word of theirs,
# 2 is a cough, and 0 is somebody else.
person = speakers.join({3: voice(300, 1, 0, 0), 4: voice(200, 0.9, 0.3, 0), 1: voice(5, 0.6, 0.6, 0.3), 2: voice(3, 0, 0.1, -1), 0: voice(300, 0, 0, 1)})
found = [(0, 300, 3), (300, 305, 1), (306, 309, 2), (310, 610, 0), (611, 811, 4)]
alone = speakers.join({7: voice(1, 1, 0)})
print(json.dumps([speakers.tidy(found, person), speakers.tidy([(0, 1, 7)], alone), speakers.tidy([], speakers.join({}))]))
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "speakers.py"), speakersScript, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, "run.py")
	cmd.Dir = dir
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, err.(*exec.ExitError).Stderr)
	}
	var got [][]Turn
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := []Turn{{0, 305, 1}, {310, 610, 2}, {611, 811, 1}}
	if !slices.Equal(got[0], want) {
		t.Errorf("turns %+v, want %+v", got[0], want)
	}
	if len(got[1]) != 1 || got[1][0].Speaker != 1 || len(got[2]) != 0 {
		t.Errorf("one short voice %+v, nobody %+v", got[1], got[2])
	}
}

// Models already here aren't downloaded again, and a download that isn't
// what's expected is refused and leaves nothing behind.
func TestSpeakerModelsAreChecked(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		_, _ = w.Write([]byte("not a model"))
	}))
	defer srv.Close()
	told := 0
	e := &Engine{Dir: t.TempDir(), Fetching: func(context.Context, string, string) { told++ }}
	dir := filepath.Join(e.Dir, "speakers")
	if err := e.fetchSpeakers(context.Background(), srv.Client(), srv.URL+"/", dir); err == nil {
		t.Fatal("a wrong download was taken")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 || asked != 1 || told != 1 {
		t.Fatalf("left %v after %d requests, told %d times", left, asked, told)
	}
	for name, size := range map[string]int64{segmentationName: segmentationSize, embeddingName: embeddingFile.Size} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(filepath.Join(dir, name), size); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.fetchSpeakers(context.Background(), srv.Client(), srv.URL+"/", dir); err != nil || asked != 1 {
		t.Fatalf("models already here: %v, %d requests", err, asked)
	}
	if outbound.On() {
		t.Error("the offline gate is closed in this test")
	}
}
