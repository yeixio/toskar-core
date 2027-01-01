package speech

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/pyenv"
)

//go:embed speakers.py
var speakersScript []byte

// SpeakersSpec is the environment that tells the voices of a recording
// apart, with sherpa-onnx (Apache 2.0). It's apart from Spec, so a computer
// that never records a note doesn't install it, and adding it doesn't
// install the voices again.
func SpeakersSpec() pyenv.Spec {
	return pyenv.Spec{Name: "speakers", Requirements: []string{"sherpa-onnx==2.0.4", "av==18.0.0", "numpy==2.6.0"}}
}

// speakersRelease is where sherpa-onnx publishes the models.
const speakersRelease = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"

// Two models do it: pyannote's segmentation 3.0 (MIT, 6 MB), which hears
// where somebody speaks and where it's somebody else, and WeSpeaker's CAM++
// (trained on VoxCeleb, CC BY 4.0, 29 MB), which says how alike two voices
// are.
var (
	segmentationArchive = kokoroFile{"sherpa-onnx-pyannote-segmentation-3-0.tar.bz2", 6958444, "24615ee884c897d9d2ba09bb4d30da6bb1b15e685065962db5b02e76e4996488"}
	embeddingFile       = kokoroFile{"wespeaker_en_voxceleb_CAM++_LM.onnx", 29281678, "0be5daa2973ccf935ff75016ac908e78a2b8bba6b0d92a4d51474a6f4e767704"}
)

const (
	segmentationName = "segmentation.onnx"
	segmentationSize = 5992913
	embeddingName    = "embedding.onnx"
	// speakersThreshold is how unalike two voices are to be two people:
	// higher finds fewer.
	speakersThreshold = 0.7
	// speakersLimit allows for 100 minutes on a slow computer.
	speakersLimit = 45 * time.Minute
)

// Turn is a stretch of a recording in which one person speaks. Speakers are
// numbered from 1 in the order they're first heard.
type Turn struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
}

// Speakers finds who speaks when in a recording. Voices are only told apart
// within it: nobody is recognized, and nothing about a voice is kept.
//
// It uses at most half the processor and doesn't wait for other speech
// work, nor hold it up, so a long meeting doesn't keep voice from answering.
func (e *Engine) Speakers(ctx context.Context, name string, audio []byte) ([]Turn, error) {
	if len(audio) > maxAudioBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", name, maxAudioBytes>>20)
	}
	py, err := e.Python.Ensure(ctx, SpeakersSpec(), nil)
	if err != nil {
		return nil, fmt.Errorf("telling speakers apart could not be installed: %w", err)
	}
	dir := filepath.Join(e.Dir, "speakers")
	if err := e.fetchSpeakers(ctx, http.DefaultClient, speakersRelease, dir); err != nil {
		return nil, err
	}
	var out struct {
		Turns []Turn `json:"turns"`
	}
	cfg := map[string]any{"segmentation": filepath.Join(dir, segmentationName), "embedding": filepath.Join(dir, embeddingName),
		"threads": min(max(runtime.NumCPU()/2, 1), 4), "threshold": speakersThreshold}
	err = e.runWith(ctx, py, speakersLimit, speakersScript, cfg, map[string][]byte{"audio" + strings.ToLower(filepath.Ext(name)): audio}, &out)
	return out.Turns, err
}

// fetchSpeakers downloads the models that aren't in dir yet.
func (e *Engine) fetchSpeakers(ctx context.Context, client *http.Client, base, dir string) error {
	segmentation, embedding := filepath.Join(dir, segmentationName), filepath.Join(dir, embeddingName)
	missing := func(path string, size int64) bool {
		st, err := os.Stat(path)
		return err != nil || st.Size() != size
	}
	noSegmentation, noEmbedding := missing(segmentation, segmentationSize), missing(embedding, embeddingFile.Size)
	if !noSegmentation && !noEmbedding {
		return nil
	}
	if err := outbound.Program(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	e.fetching(ctx, hostOf(base), "models that tell the speakers of a recording apart, the first time they're used")
	if noSegmentation {
		archive := filepath.Join(dir, segmentationArchive.Name)
		defer os.Remove(archive)
		if err := fetchFile(ctx, client, base+"speaker-segmentation-models/"+segmentationArchive.Name, archive, segmentationArchive); err != nil {
			return fmt.Errorf("couldn't download the speaker models: %w", err)
		}
		if err := extractModel(archive, segmentation); err != nil {
			return fmt.Errorf("couldn't unpack the speaker models: %w", err)
		}
	}
	if noEmbedding {
		// The release's own spelling.
		if err := fetchFile(ctx, client, base+"speaker-recongition-models/"+embeddingFile.Name, embedding, embeddingFile); err != nil {
			return fmt.Errorf("couldn't download the speaker models: %w", err)
		}
	}
	return nil
}

// extractModel writes an archive's model.onnx to target.
func extractModel(archive, target string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	files := tar.NewReader(bzip2.NewReader(f))
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("there's no model in it")
		}
		if err != nil {
			return err
		}
		if path.Base(h.Name) != "model.onnx" || h.Typeflag != tar.TypeReg {
			continue
		}
		part := target + ".part"
		out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(files, segmentationSize+1))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err == nil && n != segmentationSize {
			err = fmt.Errorf("expected %d bytes, got %d", segmentationSize, n)
		}
		if err != nil {
			_ = os.Remove(part)
			return err
		}
		return os.Rename(part, target)
	}
}
