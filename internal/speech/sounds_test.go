package speech

import (
	"os/exec"
	"strings"
	"testing"
)

// The worker's own parts of a voice's timing (#1551), without the voices: a
// Piper model file asked for its sounds' lengths, and Kitten's pieces put
// back together.
const soundsCheck = `
import sys
sys.path.insert(0, ".")
import worker as w

def ld(field, body):
    assert len(body) < 128
    return bytes([field << 3 | 2, len(body)]) + body

def node(op, out):
    return ld(1, ld(1, b"in") + ld(2, out) + ld(4, op))

model = bytes([8, 9]) + ld(7, node(b"Mul", b"m") + node(b"Ceil", b"/Ceil_out") + ld(12, ld(1, b"output")))
timed = w.with_timing(model)
assert timed == model + ld(7, ld(12, ld(1, b"/Ceil_out"))), timed
assert w.with_timing(ld(7, node(b"Mul", b"m"))) is None
assert w.with_timing(ld(7, node(b"Ceil", b"a") + node(b"Ceil", b"b"))) is None

class Kitten:
    vocab = {"m": 1, "u": 2, ".": 10}
    sample_rate = 1000
    def _run(self, lang, tokens, style, speed):
        return [0.0] * 100, [2, 3, 3, 1, 1]

m = Kitten()
w.note_runs(m)
m._run("en", [0, 1, 2, 10, 0], None, 1.0)
m._run("en", [0, 1, 2, 10, 0], None, 1.0)
# The first piece whole, a gap of 150, and the second without a frame of its start.
got = w.kitten_sounds(m, m.toskar_runs, 100 + 150 + 90)
assert "".join(s["Symbol"] for s in got) == " mu.  " + " mu. ", got
assert abs(sum(s["Seconds"] for s in got) - 0.34) < 1e-6, got
# An update that trims another way: the sounds, without times.
got = w.kitten_sounds(m, m.toskar_runs[:1], 500)
assert [s["Seconds"] for s in got] == [0.0] * 5, got
`

func TestWorkerTimesSounds(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	cmd := exec.Command(py, "-B", "-c", soundsCheck)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, strings.TrimSpace(string(out)))
	}
}
