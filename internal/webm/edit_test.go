package webm

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// written parses a clip as it's written, after checking that ffmpeg, where
// it's installed, reads every frame of it without an error.
func written(t *testing.T, c *Clip) *Clip {
	t.Helper()
	data := c.Bytes()
	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		path := filepath.Join(t.TempDir(), "clip.webm")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(ffprobe, "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", path).CombinedOutput()
		if err != nil || string(bytes.TrimSpace(out)) != strconv.Itoa(len(c.Frames)) {
			t.Fatalf("ffprobe: %s %v, want %d frames", out, err, len(c.Frames))
		}
	}
	got, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCut(t *testing.T) {
	a := load(t, "a.webm")
	c, err := a.Cut(0.12, 0.3)
	if err != nil {
		t.Fatal(err)
	}
	c = written(t, c)
	// 16 fps: frames 2, 3, and 4 are at 125, 188, and 250 ms.
	if len(c.Frames) != 3 || !bytes.Equal(c.Frames[0].Data, a.Frames[2].Data) || c.Frames[0].Time != 0 {
		t.Fatalf("%d frames, the first at %d", len(c.Frames), c.Frames[0].Time)
	}
	if _, err := a.Cut(9, 10); err == nil {
		t.Fatal("a cut past the end kept something")
	}
	// A cut into frames that depend on earlier ones starts at the frame
	// they need.
	inter := load(t, "inter.webm")
	c, err = inter.Cut(0.2, 0.4)
	if err != nil || !c.Frames[0].Keyframe {
		t.Fatalf("an inter-frame cut: %v", err)
	}
	written(t, c)
}

func TestSpeedAndReverse(t *testing.T) {
	a := load(t, "a.webm")
	for _, f := range []float64{0.5, 2} {
		c, err := a.Speed(f)
		if err != nil {
			t.Fatal(err)
		}
		c = written(t, c)
		if want := a.Seconds() / f; len(c.Frames) != 9 || c.Seconds() < want-0.02 || c.Seconds() > want+0.02 {
			t.Errorf("speed %v plays %.3f s, want %.3f", f, c.Seconds(), want)
		}
	}
	if _, err := a.Speed(0); err == nil {
		t.Error("speed 0 was taken")
	}
	r, err := a.Reverse()
	if err != nil {
		t.Fatal(err)
	}
	r = written(t, r)
	for i := range r.Frames {
		if !bytes.Equal(r.Frames[i].Data, a.Frames[8-i].Data) {
			t.Fatalf("frame %d isn't frame %d", i, 8-i)
		}
		if i > 0 && r.Frames[i].Time <= r.Frames[i-1].Time {
			t.Fatalf("frame %d isn't after the one before", i)
		}
	}
	// The clip it came from is as it was.
	if a.Frames[0].Time != 0 || !a.Frames[0].Keyframe || len(a.Frames) != 9 {
		t.Error("an edit changed the clip it was given")
	}
	if _, err := load(t, "inter.webm").Reverse(); !errors.Is(err, ErrBackwards) {
		t.Fatalf("an inter-frame clip: %v", err)
	}
}
