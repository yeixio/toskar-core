package app

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"os"
	"strings"
	"testing"
)

// The car shows a person's own avatar as PNG loops the computer draws,
// posed as the built-in characters are (yeixio/toskar-apps#547).
func TestCarAvatarFrames(t *testing.T) {
	svg, err := os.ReadFile("../../web/public/avatar-template.svg")
	if err != nil {
		t.Fatal(err)
	}
	frames, err := carAvatarFrames(svg)
	if err != nil {
		t.Fatal(err)
	}
	for state, n := range map[string]int{"listening": 10, "thinking": 8, "answering": 6} {
		if len(frames[state]) != n {
			t.Fatalf("%s: %d frames", state, len(frames[state]))
		}
		b, _ := base64.StdEncoding.DecodeString(frames[state][0])
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != carAvatarSize {
			t.Fatalf("%s: %v %v", state, err, img)
		}
	}
	if frames["answering"][0] == frames["answering"][2] {
		t.Error("the mouth doesn't move")
	}

	open := posedAvatar(string(svg), avatarPose{open: 1, blink: 0.1, lookX: 3})
	if !strings.Contains(open, `id="mouth-open" cx="60" cy="81" rx="7" ry="5" fill="#3b2a2a" opacity="1"`) {
		t.Errorf("mouth-open isn't shown:\n%s", open)
	}
	if !strings.Contains(open, `<ellipse id="eye-left" cx="46" cy="62" rx="4.5" ry="5" fill="#1f2a33" transform="translate(49 62) scale(1 0.12) translate(-46 -62)"/>`) {
		t.Errorf("the left eye doesn't blink and look:\n%s", open)
	}
	round := posedAvatar(string(svg), avatarPose{open: 0.8, mouth: "round", blink: 1})
	if !strings.Contains(round, `<ellipse id="mouth-round" cx="60" cy="81" rx="4" ry="5" fill="#3b2a2a" opacity="1"/>`) || strings.Count(round, `opacity="1"`) != 1 {
		t.Errorf("only mouth-round should show:\n%s", round)
	}
	if !strings.Contains(open, `<g id="body" transform="translate(`) {
		t.Errorf("the body isn't posed:\n%s", open)
	}
}
