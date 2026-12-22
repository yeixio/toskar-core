// Package crashes notices that Toskar stopped without meaning to (#1661).
// While it runs, a small file says so, and Go writes a crash's stack trace
// to another. A stop that was asked for removes the first. When the next
// start finds either, it keeps what the log said last, so the person can
// report it. Nothing is sent from here.
package crashes

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/diagnostics"
	"github.com/yeixio/toskar-core/internal/instances"
	"github.com/yeixio/toskar-core/internal/logs"
)

// The files, in the logs folder: backups leave it out, and a log's name
// ends otherwise, so none of them is listed as one.
const (
	markerFile = "running.json"
	traceFile  = "crash.trace"
	stopFile   = "last-stop.json"
)

const (
	logLines   = 30
	traceLines = 40
	// maxTrace is how much of a trace is read; the first goroutine is the
	// one that crashed.
	maxTrace = 64 << 10
)

// Kinds of stop.
const (
	// Crashed is an error in Toskar itself, with its stack trace.
	Crashed = "crashed"
	// Killed is a stop from outside, such as Linux ending the program that
	// uses the most memory.
	Killed = "killed"
)

// Stop is one unexpected stop. All its text is scrubbed (diagnostics.Scrub).
type Stop struct {
	// At is when it stopped, or the last the log heard of it.
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Version string    `json:"version,omitempty"`
	// Reason is a crash's first line, such as "panic: …".
	Reason string `json:"reason,omitempty"`
	// Log is the last lines before it stopped, at every level.
	Log []string `json:"log,omitempty"`
	// Trace is where in Toskar it crashed.
	Trace []string `json:"trace,omitempty"`
}

// Lines is the stop as a report's log lines, the trace last: an email
// that's too long drops the first lines.
func (s Stop) Lines() []string {
	head := s.At.UTC().Format(time.RFC3339) + " Toskar " + s.Version + " stopped unexpectedly (" + s.Kind + ")"
	return append(append([]string{head}, s.Log...), s.Trace...)
}

type marker struct {
	PID     int       `json:"pid"`
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	// Boot is the computer's own start: after another one, Toskar stopped
	// with the computer.
	Boot string `json:"boot,omitempty"`
}

// Watch is this run's watch on itself. A nil Watch does nothing.
type Watch struct {
	dir string
	mu  sync.Mutex
	// started is off when another Toskar already runs on these files.
	started bool
	trace   *os.File
}

// host is what Start asks the computer, replaced in tests.
type host struct {
	pid   int
	boot  string
	alive func(pid int) bool
	// quiet is a system where an ordinary stop looks like a killed one:
	// Windows has no signal that asks, so there only a crash counts.
	quiet bool
	name  string
}

func thisHost() host {
	name, _ := os.Hostname()
	return host{pid: os.Getpid(), boot: bootID(), alive: instances.Alive, quiet: runtime.GOOS == "windows", name: name}
}

// Start looks at how the last run ended, then watches this one: its marker,
// and Go's crash output. dir is the logs folder. Call it before anything
// is written to daemon.log.
func Start(dir, version string) (*Watch, error) {
	w, err := begin(dir, version, thisHost())
	if err != nil || w.trace == nil {
		return w, err
	}
	return w, debug.SetCrashOutput(w.trace, debug.CrashOptions{})
}

func begin(dir, version string, h host) (*Watch, error) {
	w := &Watch{dir: dir}
	last, left := readMarker(filepath.Join(dir, markerFile))
	if left && last.PID != h.pid && h.alive(last.PID) {
		// Another Toskar runs on this data folder: the files are its own.
		return w, nil
	}
	if stop, ok := look(dir, last, left, h); ok {
		if err := writeJSON(filepath.Join(dir, stopFile), stop); err != nil {
			return w, err
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, traceFile), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return w, err
	}
	w.trace = f
	w.started = true
	return w, writeJSON(filepath.Join(dir, markerFile), marker{PID: h.pid, Version: version, Started: time.Now().UTC(), Boot: h.boot})
}

// look reports how the last run ended, when it wasn't asked to.
func look(dir string, last marker, left bool, h host) (Stop, bool) {
	s := Stop{Version: last.Version, At: last.Started}
	tail, _ := (&logs.Store{Dir: dir}).ReadTail("daemon.log", 64<<10)
	var at time.Time
	s.Log, at = diagnostics.LastLines(tail.Content, h.name, logLines)
	if !at.IsZero() {
		s.At = at
	}
	if trace, when := readTrace(filepath.Join(dir, traceFile)); trace != "" {
		s.Kind = Crashed
		s.Reason, s.Trace = firstGoroutine(diagnostics.Scrub(trace, h.name))
		s.At = when
		return s, true
	}
	// Without the computer's own start to compare, a power cut would look
	// like Toskar's fault.
	if !left || h.quiet || h.boot == "" || last.Boot != h.boot {
		return Stop{}, false
	}
	s.Kind = Killed
	return s, true
}

func readTrace(path string) (string, time.Time) {
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 {
		return "", time.Time{}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}
	}
	defer f.Close()
	buf := make([]byte, min(st.Size(), maxTrace))
	n, _ := f.Read(buf)
	return strings.TrimSpace(string(buf[:n])), st.ModTime().UTC()
}

// firstGoroutine is a trace's first line, and the lines up to the end of
// the goroutine that crashed.
func firstGoroutine(trace string) (string, []string) {
	var out []string
	in := false
	for _, line := range strings.Split(trace, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "goroutine ") {
			if in {
				break
			}
			in = true
		}
		if strings.TrimSpace(line) == "" {
			if in {
				break
			}
			continue
		}
		if len(out) < traceLines {
			out = append(out, line)
		}
	}
	reason := []rune(out[0])
	if len(reason) > 300 {
		reason = reason[:300]
	}
	return string(reason), out
}

// Last is the unexpected stop to tell the person about, or nil.
func (w *Watch) Last() *Stop {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	raw, err := os.ReadFile(filepath.Join(w.dir, stopFile))
	if err != nil {
		return nil
	}
	var s Stop
	if json.Unmarshal(raw, &s) != nil || s.Kind == "" {
		return nil
	}
	return &s
}

// Dismiss forgets it, once it was reported or put away.
func (w *Watch) Dismiss() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := os.Remove(filepath.Join(w.dir, stopFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// End says this run was asked to stop. It comes first in a shutdown, so
// one that takes too long and is killed isn't called unexpected.
func (w *Watch) End() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.started {
		return
	}
	w.started = false
	_ = os.Remove(filepath.Join(w.dir, markerFile))
}

func readMarker(path string) (marker, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return marker{}, false
	}
	var m marker
	if json.Unmarshal(raw, &m) != nil {
		return marker{}, false
	}
	return m, true
}

func writeJSON(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
