package connectors

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Listening at the door (#667): Reolink's HTTP API has no microphone, but
// reolink-cli's live preview carries it, AAC at 16 kHz, inside the preview's
// BcMedia frames, written to a file or a named pipe. Toskar reads the pipe,
// keeps the audio, and has ffmpeg decode it to 16-bit samples.

// ReolinkListenRate is the rate the doorbell's microphone is heard at, and
// the rate speech to text listens at.
const ReolinkListenRate = 16000

// listenChunk is how much audio each read gives: 20 ms.
const listenChunk = ReolinkListenRate / 50

// ffmpegBin finds ffmpeg: on the PATH, or where Homebrew and most Linux
// installs put it, since an app started from the Dock has a short PATH.
// Tests replace it.
var ffmpegBin = func() (string, error) {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/usr/bin/ffmpeg"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("ffmpeg isn't installed on this computer; install it (on a Mac, brew install ffmpeg) to hear the camera")
}

// Hearing is a camera's microphone while it's heard: Audio gives 16-bit mono
// samples at ReolinkListenRate as they arrive, and closes when listening
// ends; Err then says why, or nil when it was stopped.
type Hearing struct {
	Audio <-chan []int16
	mu    sync.Mutex
	err   error
}

func (h *Hearing) Err() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.err
}

func (h *Hearing) fail(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err == nil {
		h.err = err
	}
}

// Listen hears the service's camera, device, until ctx ends.
func (m *Manager) Listen(ctx context.Context, service, device string) (*Hearing, error) {
	s, err := m.service(service)
	if err != nil {
		return nil, err
	}
	if service != "reolink" {
		return nil, fmt.Errorf("%s has no microphone Toskar can hear", s.Name())
	}
	cred, err := m.credential(service)
	if err != nil {
		return nil, fmt.Errorf("%s is not connected. Connect it in Settings", s.Name())
	}
	cam, _, err := reolinkDevice(cred, device)
	if err != nil {
		return nil, err
	}
	h, err := reolinkListen(ctx, cam)
	if err != nil {
		return nil, sanitizeErr(err, secretsOnly(s, cred))
	}
	return h, nil
}

func reolinkListen(ctx context.Context, cred Credential) (*Hearing, error) {
	t, err := targetOf(cred)
	if err != nil {
		return nil, err
	}
	bin, err := reolinkCLI()
	if err != nil {
		return nil, err
	}
	ff, err := ffmpegBin()
	if err != nil {
		return nil, err
	}
	if err := remoteGatewayUp(ctx, t.gateway); err != nil {
		return nil, err
	}
	ensureGateway(ctx, bin, t.gateway, false)
	dir, err := os.MkdirTemp("", "toskar-door-")
	if err != nil {
		return nil, err
	}
	pipe := filepath.Join(dir, "preview")
	if err := makeFIFO(pipe); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	// The sub stream: its audio is the same, its video the smallest.
	args := []string{"preview", "capture", "--stream", "sub", "--packets", "100000000"}
	if captureAudioOnly(bin) {
		// reolink-cli 0.24 writes MPEG-TS, or with --audio-only the
		// microphone's ADTS AAC alone, which ffmpeg decodes as it is.
		args = append(args, "--audio-only")
	}
	cli := t.command(ctx, bin, append(args, "--file", pipe)...)
	var cliOut strings.Builder
	cli.Stdout = &cliOut
	cli.Stderr = &cliOut
	dec := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0",
		"-f", "aac", "-i", "pipe:0", "-f", "s16le", "-ac", "1", "-ar", fmt.Sprint(ReolinkListenRate), "-flush_packets", "1", "pipe:1")
	decIn, err := dec.StdinPipe()
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	decOut, err := dec.StdoutPipe()
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	if err := dec.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("couldn't start ffmpeg: %w", err)
	}
	if err := cli.Start(); err != nil {
		cancel()
		_ = dec.Wait()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("couldn't start reolink-cli: %w", err)
	}
	audio := make(chan []int16, 500) // 10 s
	h := &Hearing{Audio: audio}

	// reolink-cli: when it ends, the pipe's reader is let go, even if it
	// never opened the pipe.
	cliDone := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		err := cli.Wait()
		if ctx.Err() == nil {
			line := lastLine([]byte(cliOut.String()))
			detail := strings.TrimSpace(string(line))
			var out struct {
				Error any `json:"error"`
			}
			if json.Unmarshal(line, &out) == nil && out.Error != nil {
				detail = talkError(out.Error)
			}
			if detail == "" && err != nil {
				detail = err.Error()
			}
			err := withGatewayFailure(fmt.Errorf("reolink-cli stopped hearing %s: %s", t.name, detail), t.gateway)
			h.fail(err)
			// A stale gateway is restarted for the next visit.
			if unreachable(err) && localGateway(t.gateway) {
				go ensureGateway(context.WithoutCancel(ctx), bin, t.gateway, true)
			}
		}
		close(cliDone)
		releaseFIFOReader(pipe, readerDone)
	}()
	// The preview's audio, into ffmpeg.
	go func() {
		defer close(readerDone)
		defer decIn.Close()
		f, err := os.Open(pipe)
		if err != nil {
			h.fail(err)
			return
		}
		defer f.Close()
		if err := previewAudio(f, func(b []byte) error { _, err := decIn.Write(b); return err }); err != nil && ctx.Err() == nil {
			h.fail(err)
		}
	}()
	// ffmpeg's samples, out.
	go func() {
		defer func() {
			cancel()
			_ = dec.Wait()
			<-cliDone
			_ = os.RemoveAll(dir)
			close(audio)
		}()
		buf := make([]byte, 2*listenChunk)
		for {
			if _, err := io.ReadFull(decOut, buf); err != nil {
				return
			}
			samples := make([]int16, listenChunk)
			for i := range samples {
				samples[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
			}
			select {
			case audio <- samples:
			default:
				// Nobody's reading: the oldest is what's dropped, by not
				// keeping this one; the reader is only behind while it
				// speaks, when the door isn't heard anyway.
			}
		}
	}()
	return h, nil
}

// SeesSomeone is whether the service's camera, device, sees a person now,
// or has its doorbell button pressed: a visit at the door goes on while it
// does. device is the camera, such as camera@4 on a hub's channel 4.
func (m *Manager) SeesSomeone(ctx context.Context, service, device string) (bool, error) {
	s, err := m.service(service)
	if err != nil {
		return false, err
	}
	if service != "reolink" {
		return false, fmt.Errorf("%s can't say whether someone is there", s.Name())
	}
	cred, err := m.credential(service)
	if err != nil {
		return false, fmt.Errorf("%s is not connected. Connect it in Settings", s.Name())
	}
	cam, _, err := reolinkDevice(cred, device)
	if err != nil {
		return false, err
	}
	states, err := reolinkStates(ctx, m.client, cam)
	if err != nil {
		return false, sanitizeErr(err, secretsOnly(s, cred))
	}
	return states[ReolinkPerson] == "on" || states[ReolinkDoorbell] == "on", nil
}

// releaseFIFOReader lets go of a reader blocked opening the pipe after
// reolink-cli ended without opening it. A writer can only open the pipe once
// the reader is opening it, so a reader that hasn't got there yet would block
// for good on a single try: it is tried again until the reader is done, for
// at most five seconds.
func releaseFIFOReader(pipe string, readerDone <-chan struct{}) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-readerDone:
			return
		default:
		}
		if w, err := openFIFOWriter(pipe); err == nil {
			_ = w.Close()
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// captureAudioOnly is whether bin's preview capture has --audio-only, asked
// once per reolink-cli. Older ones, such as 0.21, write BcMedia and have no
// such option; 0.24 writes MPEG-TS without it, which the door can't hear
// (it greeted visitors and then heard nothing, 2026-12-18).
func captureAudioOnly(bin string) bool {
	audioOnlyMu.Lock()
	defer audioOnlyMu.Unlock()
	if ok, seen := audioOnlyBins[bin]; seen {
		return ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, bin, "preview", "capture", "--help").CombinedOutput()
	ok := strings.Contains(string(out), "--audio-only")
	if ctx.Err() == nil {
		audioOnlyBins[bin] = ok
	}
	return ok
}

var (
	audioOnlyMu   sync.Mutex
	audioOnlyBins = map[string]bool{}
)

// previewAudio reads what reolink-cli captured and calls aac with its ADTS
// AAC: ADTS as it is, from --audio-only, or the audio frames of BcMedia,
// from an older reolink-cli. A transport stream is refused, rather than read
// for minutes as if it were BcMedia while the visitor goes unheard.
func previewAudio(r io.Reader, aac func([]byte) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	head, err := br.Peek(2)
	if err != nil {
		return eof(err)
	}
	switch {
	case head[0] == 0xff && head[1]&0xf0 == 0xf0:
		buf := make([]byte, 4<<10)
		for {
			n, err := br.Read(buf)
			if n > 0 {
				if err := aac(buf[:n]); err != nil {
					return err
				}
			}
			if err != nil {
				return eof(err)
			}
		}
	case head[0] == 0x47:
		return errors.New("this reolink-cli sends the camera's sound in a form Toskar can't hear; update it in Settings › About › Dependencies")
	}
	return bcmediaAudio(br, aac)
}
