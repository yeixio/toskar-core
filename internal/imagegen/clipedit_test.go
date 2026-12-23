package imagegen

import (
	"os"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/webm"
)

// Clips in the chat are cut, joined, reversed, and played at another speed,
// each as a new clip, with no video model set up (#1311).
func TestClipEditTool(t *testing.T) {
	_, _, st, ctx := videoFixture(t)
	save := func(name, file string) {
		t.Helper()
		data, err := os.ReadFile("../webm/testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Save(ctx, artifacts.Input{ConversationID: "c1", Name: name, Producer: artifacts.ProducerAssistant, Data: data,
			Details: map[string]any{"prompt": "Waves", "seed": 7}}); err != nil {
			t.Fatal(err)
		}
	}
	tool := &ClipEditTool{Store: st}
	if _, err := tool.Execute(ctx, map[string]any{"reverse": true}); err == nil || !strings.Contains(err.Error(), "no clip in this chat") {
		t.Fatalf("a chat with no clip: %v", err)
	}
	save("phone.webm", "inter.webm")
	save("sea.webm", "b.webm")
	save("waves.webm", "a.webm")

	for _, tc := range []struct {
		name   string
		args   map[string]any
		frames int
		length float64
	}{
		{"the first part", map[string]any{"end": 0.25}, 4, 0.3},
		{"the last part", map[string]any{"start": -0.25}, 4, 0.2},
		{"without the end", map[string]any{"end": -0.25}, 5, 0.3},
		{"half speed, as text", map[string]any{"speed": "0.5x"}, 9, 1.1},
		{"backwards, as text", map[string]any{"reverse": "true"}, 9, 0.6},
		{"three times", map[string]any{"repeat": float64(3)}, 27, 1.7},
		{"joined", map[string]any{"join": []any{"sea.webm"}}, 18, 1.1},
		{"joined by one name, with fillers", map[string]any{"join": "sea.webm", "speed": float64(1), "start": float64(0), "end": float64(0), "repeat": float64(1), "reverse": false}, 18, 1.1},
		{"all of it", map[string]any{"clip": "waves.webm", "end": 0.25, "join": []any{"sea.webm"}, "reverse": true, "speed": float64(2), "repeat": float64(2)}, 26, 0.8},
	} {
		tc.args["clip"] = "waves.webm"
		res, err := tool.Execute(ctx, tc.args)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if res["frames"] != tc.frames || res["length_seconds"] != tc.length || res["name"] != "waves-edited.webm" || res["edited"] != "waves.webm" {
			t.Errorf("%s: %v", tc.name, res)
		}
		a, data, err := st.Read(ctx, res["id"].(string))
		if err != nil || a.Details["prompt"] != "Waves" || a.Details["seed"] != nil {
			t.Errorf("%s: saved %+v %v", tc.name, a.Details, err)
		}
		if c, err := webm.Parse(data); err != nil || len(c.Frames) != tc.frames {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	// The newest clip is used when none is named, and a name is kept.
	res, err := tool.Execute(ctx, map[string]any{"reverse": true, "name": "rewind"})
	if err != nil || res["name"] != "rewind.webm" || res["edited"] != "waves-edited.webm" {
		t.Errorf("newest: %v %v", res, err)
	}

	for want, args := range map[string]map[string]any{
		"say what to change":      {},
		"can't change what":       {"prompt": "make it night"},
		"end must come after":     {"start": 0.3, "end": 0.2},
		"seconds long":            {"start": float64(9)},
		"speed is from":           {"speed": float64(50)},
		"repeat is a whole":       {"repeat": 2.5},
		"speed must be a number":  {"speed": "fast"},
		"no clip named":           {"join": []any{"missing.webm"}},
		"can't play backwards":    {"clip": "phone.webm", "reverse": true},
		"start must be a number":  {"start": []any{}},
		"at most 24 clips can be": {"join": make25()},
	} {
		if _, ok := args["clip"]; !ok {
			args["clip"] = "waves.webm"
		}
		if _, err := tool.Execute(ctx, args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", args, err, want)
		}
	}
}

func make25() []any {
	out := make([]any, 25)
	for i := range out {
		out[i] = "sea.webm"
	}
	return out
}
