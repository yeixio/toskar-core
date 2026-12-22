package crashes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testHost(pid int, boot string) host {
	return host{pid: pid, boot: boot, alive: func(int) bool { return false }, name: "mikes-mac"}
}

func writeLog(t *testing.T, dir string) {
	t.Helper()
	log := `{"time":"2026-12-22T10:00:00Z","level":"INFO","msg":"loading model","model":"qwen4","prompt":"my secret plan"}` + "\n" +
		`{"time":"2026-12-22T10:00:05Z","level":"WARN","msg":"low memory on mikes-mac","error":"from 8.8.8.8"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
}

func start(t *testing.T, dir, version string, h host) *Watch {
	t.Helper()
	w, err := begin(dir, version, h)
	if err != nil {
		t.Fatal(err)
	}
	if w.trace != nil {
		t.Cleanup(func() { w.trace.Close() })
	}
	return w
}

func TestKilled(t *testing.T) {
	dir := t.TempDir()
	start(t, dir, "1.18.0", testHost(10, "boot-a"))
	writeLog(t, dir)
	// Killed: no End. The next start is another version.
	w := start(t, dir, "1.19.0", testHost(11, "boot-a"))
	s := w.Last()
	if s == nil || s.Kind != Killed || s.Version != "1.18.0" || !s.At.Equal(time.Date(2026, 12, 22, 10, 0, 5, 0, time.UTC)) {
		t.Fatalf("%+v", s)
	}
	lines := strings.Join(s.Lines(), "\n")
	if !strings.Contains(lines, `loading model model="qwen4"`) || !strings.Contains(lines, "low memory on <computer>") {
		t.Fatalf("log: %s", lines)
	}
	if strings.Contains(lines, "secret plan") || strings.Contains(lines, "8.8.8.8") {
		t.Fatalf("not scrubbed: %s", lines)
	}
	// It stays through a clean stop and another start, until dismissed.
	w.End()
	w = start(t, dir, "1.19.0", testHost(12, "boot-a"))
	if w.Last() == nil {
		t.Fatal("forgotten before it was dismissed")
	}
	if err := w.Dismiss(); err != nil {
		t.Fatal(err)
	}
	if w.Last() != nil {
		t.Fatal("still there after Dismiss")
	}
	if err := w.Dismiss(); err != nil {
		t.Fatalf("a second Dismiss: %v", err)
	}
}

func TestNotUnexpected(t *testing.T) {
	cases := map[string]struct {
		clean bool
		next  host
	}{
		"asked to stop":           {clean: true, next: testHost(11, "boot-a")},
		"the computer restarted":  {next: testHost(11, "boot-b")},
		"the start can't be told": {next: testHost(11, "")},
		"Windows, no way to ask":  {next: host{pid: 11, boot: "boot-a", quiet: true, alive: func(int) bool { return false }}},
		"another one still runs":  {next: host{pid: 11, boot: "boot-a", alive: func(pid int) bool { return pid == 10 }}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			first := start(t, dir, "1.18.0", testHost(10, "boot-a"))
			writeLog(t, dir)
			if c.clean {
				first.End()
			}
			if s := start(t, dir, "1.18.0", c.next).Last(); s != nil {
				t.Fatalf("%+v", s)
			}
		})
	}
}

// A second Toskar on the same folder leaves the first one's files alone.
func TestSecondLeavesTheFirst(t *testing.T) {
	dir := t.TempDir()
	start(t, dir, "1.18.0", testHost(10, "boot-a"))
	second := start(t, dir, "1.18.0", host{pid: 11, boot: "boot-a", alive: func(int) bool { return true }})
	second.End()
	if m, ok := readMarker(filepath.Join(dir, markerFile)); !ok || m.PID != 10 {
		t.Fatalf("marker: %+v %v", m, ok)
	}
}

// In a container Toskar is process 1 each time.
func TestSamePID(t *testing.T) {
	dir := t.TempDir()
	h := host{pid: 1, boot: "boot-a", alive: func(int) bool { return true }}
	start(t, dir, "1.18.0", h)
	if start(t, dir, "1.18.0", h).Last() == nil {
		t.Fatal("a stop under the same process ID went unnoticed")
	}
}

// A real panic in another process leaves its trace, and the next start
// finds it, on every system.
func TestCrash(t *testing.T) {
	if dir := os.Getenv("CRASHES_TEST_DIR"); dir != "" {
		if _, err := Start(dir, "1.18.0"); err != nil {
			os.Exit(3)
		}
		done := make(chan struct{})
		go func() { panic("boom for mike@example.com") }()
		<-done
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrash$")
	cmd.Env = append(os.Environ(), "CRASHES_TEST_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "boom") {
		t.Fatalf("the child didn't crash: %v %s", err, out)
	}
	h := testHost(os.Getpid(), "")
	h.quiet = true
	s := start(t, dir, "1.19.0", h).Last()
	if s == nil || s.Kind != Crashed || s.Version != "1.18.0" {
		t.Fatalf("%+v", s)
	}
	if s.Reason != "panic: boom for <email>" {
		t.Fatalf("reason: %q", s.Reason)
	}
	if trace := strings.Join(s.Trace, "\n"); !strings.Contains(trace, "TestCrash") || strings.Count(trace, "\ngoroutine ") != 1 {
		t.Fatalf("trace: %s", trace)
	}
	// Told once: the start after has nothing new.
	w := start(t, dir, "1.19.0", h)
	if err := w.Dismiss(); err != nil {
		t.Fatal(err)
	}
	w.End()
	if s := start(t, dir, "1.19.0", h).Last(); s != nil {
		t.Fatalf("again: %+v", s)
	}
}

func TestNilWatch(t *testing.T) {
	var w *Watch
	w.End()
	if w.Last() != nil || w.Dismiss() != nil {
		t.Fatal("a nil Watch does something")
	}
}
