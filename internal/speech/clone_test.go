package speech

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// fakeClone answers as worker.py does: fetch writes the model's config,
// and a VoxCPM2 voice answers with its backend and reference file.
const fakeClone = `import base64, json, os, sys
for line in sys.stdin:
    req = json.loads(line)
    if req["op"] == "fetch":
        open(os.path.join(req["dir"], "config.json"), "w").write("{}")
        out = {}
    elif req.get("engine") == "voxcpm" and req["text"] == "clone fails":
        out = {"error": "RuntimeError: no model"}
    elif req.get("engine") == "voxcpm":
        ref = os.path.basename(os.path.dirname(req.get("reference") or "none/x"))
        out = {"pcm": base64.b64encode(("voxcpm %s %s" % (req["backend"], ref)).encode()).decode(), "rate": 48000}
    else:
        out = {"pcm": base64.b64encode(("piper " + req["voice"]).encode()).decode(), "rate": 22050}
    out["id"] = req["id"]
    print(json.dumps(out), flush=True)
`

func waitClone(t *testing.T, w *Worker, want KittenState) CloneStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := w.CloneStatus()
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("cloning is %+v, want %s", st, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An Admin installs voice cloning and makes a voice from a recording; it's
// then a voice for every language cloning speaks, reads in that voice, and
// gives way to the language's automatic voice once deleted or when
// cloning is removed (#1319).
func TestCloningMakesAVoiceThatReads(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	for _, mlx := range []bool{true, false} {
		old := cloneUsesMLX
		cloneUsesMLX = func() bool { return mlx }
		t.Cleanup(func() { cloneUsesMLX = old })

		env := &kittenEnv{py: py, have: map[string]bool{}}
		w := &Worker{Engine: &Engine{Python: env, Dir: t.TempDir()}, Script: []byte(fakeClone), Plain: true}

		st := w.CloneStatus()
		if st.State != KittenAbsent || st.License != "Apache-2.0" || len(st.Voices) != 0 || len(st.Languages) != 30 {
			t.Fatalf("before install: %+v", st)
		}
		if _, err := w.AddClonedVoice("", []byte("RIFF"), 10); err == nil {
			t.Fatal("a voice without a name was made")
		}
		if _, err := w.AddClonedVoice("Grandpa", []byte("RIFF"), 1); err == nil {
			t.Fatal("a voice was made from a second of audio")
		}
		v, err := w.AddClonedVoice("Grandpa", []byte("RIFF"), 12)
		if err != nil || !CloneVoiceRe.MatchString(v.ID) {
			t.Fatalf("add: %+v %v", v, err)
		}
		// Not installed: the voice can't be chosen and reads in Piper.
		if w.ValidVoice("de", v.ID) {
			t.Fatal("a cloned voice could be chosen before cloning was installed")
		}
		if got := said(t, w, "Hallo", v.ID, "de"); got != "piper de_DE-thorsten-medium" {
			t.Fatalf("a cloned voice without cloning: %q", got)
		}

		if err := w.InstallCloning(); err != nil {
			t.Fatal(err)
		}
		waitClone(t, w, KittenInstalled)
		if !env.have[CloneSpec().Name] {
			t.Fatalf("%s wasn't installed", CloneSpec().Name)
		}
		key := strings.TrimPrefix(v.ID, "clone:")
		backend := map[bool]string{true: "mlx", false: "torch"}[mlx]
		if got := said(t, w, "Hallo", v.ID, "de"); got != "voxcpm "+backend+" "+key {
			t.Fatalf("German in the cloned voice: %q", got)
		}
		if !w.ValidVoice("de", v.ID) || !w.ValidVoice("en", v.ID) {
			t.Fatal("the cloned voice isn't a choice in German and English")
		}
		found := false
		for _, c := range w.VoiceChoices(nil) {
			for _, o := range c.Voices {
				if o.ID == v.ID && (o.Engine != "clone" || o.Name != "Grandpa") {
					t.Fatalf("option: %+v", o)
				}
				found = found || o.ID == v.ID
			}
		}
		if !found {
			t.Fatal("the cloned voice isn't offered")
		}
		// Asked for by name, as Preview does, a failing cloned voice says
		// why; a persona's gives way to the language's automatic voice,
		// and the Voice settings show why until it reads again.
		if _, _, err := w.Speak(context.Background(), "clone fails", v.ID, "de"); err == nil || !strings.Contains(err.Error(), "no model") {
			t.Fatalf("a failing cloned voice asked for: %v", err)
		}
		w.Persona = func(context.Context) (Persona, bool) {
			return Persona{ID: "p", Name: "Mine", Language: "de", Voice: v.ID, Speed: 1}, true
		}
		if got := said(t, w, "clone fails", "", "de"); got != "piper de_DE-thorsten-medium" {
			t.Fatalf("a persona's failing cloned voice: %q", got)
		}
		if st := w.CloneStatus(); !strings.Contains(st.SpeakError, "no model") {
			t.Fatalf("the failure isn't shown: %+v", st)
		}
		if got := said(t, w, "Hallo", "", "de"); got != "voxcpm "+backend+" "+key {
			t.Fatalf("the persona's cloned voice: %q", got)
		}
		if st := w.CloneStatus(); st.SpeakError != "" {
			t.Fatalf("the failure stays after it read: %q", st.SpeakError)
		}
		w.Persona = nil

		// A Toskar update that changes cloning's requirements installs
		// the program again by itself, and the voice reads after.
		env.mu.Lock()
		env.stale = map[string]bool{CloneSpec().Name: true}
		env.mu.Unlock()
		waitClone(t, w, KittenInstalled)
		if got := said(t, w, "Hallo", v.ID, "de"); got != "voxcpm "+backend+" "+key {
			t.Fatalf("after the update: %q", got)
		}

		// Removing cloning keeps the voice for later; deleting the voice
		// removes it.
		if err := w.RemoveCloning(); err != nil {
			t.Fatal(err)
		}
		if st := w.CloneStatus(); st.State != KittenAbsent || len(st.Voices) != 1 {
			t.Fatalf("after removing cloning: %+v", st)
		}
		if err := w.RemoveClonedVoice(v.ID); err != nil {
			t.Fatal(err)
		}
		if err := w.RemoveClonedVoice(v.ID); err == nil {
			t.Fatal("a deleted voice was deleted again")
		}
		if err := w.RemoveClonedVoice("clone:../../etc"); err == nil {
			t.Fatal("a voice id outside the voices was accepted")
		}
		if st := w.CloneStatus(); len(st.Voices) != 0 {
			t.Fatalf("after deleting: %+v", st.Voices)
		}
		w.Close()
	}
}

// How fast a cloned voice is made is kept, so Settings can say when voice
// mode will pause between its sentences (#1319): 17 s for 5.4 s of speech
// on the rig before its card had room.
func TestClonePace(t *testing.T) {
	w := &Worker{Engine: &Engine{Python: &kittenEnv{have: map[string]bool{}}, Dir: t.TempDir()}}
	w.clonePaced(17*time.Second, 2*24000*54/10, 24000, "cuda")
	if st := w.CloneStatus(); st.Pace < 3.1 || st.Pace > 3.2 || st.Device != "gpu" {
		t.Fatalf("after a slow sentence: %+v", st)
	}
	w.clonePaced(time.Second, 2*24000/2, 24000, "cuda") // half a second: left out
	w.clonePaced(2*time.Second, 2*24000*5, 24000, "cuda")
	if st := w.CloneStatus(); st.Pace < 2.0 || st.Pace > 2.1 {
		t.Fatalf("averaged: %v", st.Pace)
	}
	w.clonePaced(2*time.Second, 2*24000*5, 24000, "cpu")
	if st := w.CloneStatus(); st.Pace != 0.4 || st.Device != "cpu" {
		t.Fatalf("on another device it starts again: %+v", st)
	}
}
