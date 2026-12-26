package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"

	"github.com/yeixio/toskar-core/internal/voice"
)

// The person's own avatar on the car's screen (yeixio/toskar-apps#547).
// CarPlay shows a voice app only in Apple's voice template, one picture
// for each state, and the phone can't draw SVG there, so the computer
// draws each state's short loop as PNGs, posed as the built-in characters
// are (the apps' src/carAvatarFrames.ts): a breath and a blink while
// listening, eyes looking around while thinking, and a talking mouth while
// answering. CarPlay plays the loop by itself, so the mouth takes the shapes
// talk does (#1551), but not in time with the words.

// carAvatarSize is each frame's width and height in pixels: 80 points at
// the car screen's 3x, as the built-in frames are.
const carAvatarSize = 240

// avatarPose is one frame: how open the mouth is, the eyes, and the body.
type avatarPose struct {
	open, blink, lookX, lookY, breath, bob float64
	// mouth is the shape it makes, for a picture with a part for it.
	mouth string
}

func wave(i, n int) float64 { return math.Sin(2 * math.Pi * float64(i) / float64(n)) }

// carAvatarPoses are each state's loop.
func carAvatarPoses() map[string][]avatarPose {
	still := avatarPose{blink: 1}
	out := map[string][]avatarPose{}
	for i := 0; i < 10; i++ {
		p := still
		p.breath = wave(i, 10) * 0.018
		if i == 8 {
			p.blink = 0.1
		}
		out["listening"] = append(out["listening"], p)
	}
	for i := 0; i < 8; i++ {
		p := still
		p.lookX, p.lookY, p.bob = wave(i, 8)*3, -3, wave(i, 8)*2
		out["thinking"] = append(out["thinking"], p)
	}
	for _, m := range []struct {
		open  float64
		mouth string
	}{{0.2, voice.MouthClosed}, {0.7, voice.MouthWide}, {1, voice.MouthOpen}, {0.5, voice.MouthTeeth}, {0.8, voice.MouthRound}, {0.3, voice.MouthTeeth}} {
		p := still
		p.open, p.mouth = m.open, m.mouth
		out["answering"] = append(out["answering"], p)
	}
	return out
}

// CarAvatar is the person's own avatar as the car shows it: each state's
// frames, PNGs in base64.
func (a *App) CarAvatar(ctx context.Context) (map[string][]string, error) {
	svg, ok := a.OwnAvatar(ctx)
	if !ok {
		return nil, errors.New("no own avatar")
	}
	return carAvatarFrames(svg)
}

func carAvatarFrames(svg []byte) (map[string][]string, error) {
	out := map[string][]string{}
	for state, poses := range carAvatarPoses() {
		for _, p := range poses {
			b, err := drawAvatar(posedAvatar(string(svg), p))
			if err != nil {
				return nil, err
			}
			out[state] = append(out[state], base64.StdEncoding.EncodeToString(b))
		}
	}
	return out, nil
}

// drawAvatar is svg as a carAvatarSize PNG.
func drawAvatar(svg string) ([]byte, error) {
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	icon.SetTarget(0, 0, carAvatarSize, carAvatarSize)
	img := image.NewRGBA(image.Rect(0, 0, carAvatarSize, carAvatarSize))
	icon.Draw(rasterx.NewDasher(carAvatarSize, carAvatarSize, rasterx.NewScannerGV(carAvatarSize, carAvatarSize, img, img.Bounds())), 1)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// avatarPart is an element with an id: where it starts and ends, and its
// opening tag.
type avatarPart struct {
	start, end int
	open       string
}

var tagRe = regexp.MustCompile(`<(/?)([A-Za-z]+)\b[^>]*?(/?)>`)

func partOf(xml, id string) (avatarPart, bool) {
	m := regexp.MustCompile(`<([A-Za-z]+)\b[^>]*\bid="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindStringSubmatchIndex(xml)
	if m == nil {
		return avatarPart{}, false
	}
	open := xml[m[0]:m[1]]
	tag := xml[m[2]:m[3]]
	if strings.HasSuffix(open, "/>") {
		return avatarPart{m[0], m[1], open}, true
	}
	depth := 1
	for _, t := range tagRe.FindAllStringSubmatchIndex(xml[m[1]:], -1) {
		if xml[m[1]+t[4]:m[1]+t[5]] != tag {
			continue
		}
		switch {
		case t[3] > t[2]:
			depth--
		case t[7] == t[6]:
			depth++
		}
		if depth == 0 {
			return avatarPart{m[0], m[1] + t[1], open}, true
		}
	}
	return avatarPart{m[0], len(xml), open}, true
}

type box struct{ x0, y0, x1, y1 float64 }

var (
	numRe    = regexp.MustCompile(`-?\d*\.?\d+(?:[eE]-?\d+)?`)
	pathAttr = regexp.MustCompile(`\s(?:d|points)="([^"]*)"`)
)

func attrNums(fragment, name string) []float64 {
	var out []float64
	for _, m := range regexp.MustCompile(`\s`+name+`="([-\d.]+)"`).FindAllStringSubmatch(fragment, -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// roughBox is a rough box around a part, from the coordinates it names:
// enough to scale it around its centre or its bottom edge.
func roughBox(fragment string) (box, bool) {
	var xs, ys []float64
	at := func(v []float64, i int) float64 {
		if i < len(v) {
			return v[i]
		}
		return 0
	}
	rs := append(attrNums(fragment, "r"), attrNums(fragment, "rx")...)
	rys := append(attrNums(fragment, "r"), attrNums(fragment, "ry")...)
	for i, c := range attrNums(fragment, "cx") {
		xs = append(xs, c-at(rs, i), c+at(rs, i))
	}
	for i, c := range attrNums(fragment, "cy") {
		ys = append(ys, c-at(rys, i), c+at(rys, i))
	}
	w, h := attrNums(fragment, "width"), attrNums(fragment, "height")
	for i, v := range attrNums(fragment, "x") {
		xs = append(xs, v, v+at(w, i))
	}
	for i, v := range attrNums(fragment, "y") {
		ys = append(ys, v, v+at(h, i))
	}
	for _, m := range pathAttr.FindAllStringSubmatch(fragment, -1) {
		ns := numRe.FindAllString(m[1], -1)
		for i := 0; i+1 < len(ns); i += 2 {
			x, _ := strconv.ParseFloat(ns[i], 64)
			y, _ := strconv.ParseFloat(ns[i+1], 64)
			xs, ys = append(xs, x), append(ys, y)
		}
	}
	if len(xs) == 0 || len(ys) == 0 {
		return box{}, false
	}
	b := box{xs[0], ys[0], xs[0], ys[0]}
	for _, x := range xs {
		b.x0, b.x1 = math.Min(b.x0, x), math.Max(b.x1, x)
	}
	for _, y := range ys {
		b.y0, b.y1 = math.Min(b.y0, y), math.Max(b.y1, y)
	}
	return b, true
}

func withAttr(open, name, value string, prepend bool) string {
	re := regexp.MustCompile(`\s` + name + `="([^"]*)"`)
	if m := re.FindStringSubmatch(open); m != nil {
		if prepend {
			value += " " + m[1]
		}
		return re.ReplaceAllLiteralString(open, " "+name+`="`+value+`"`)
	}
	return regexp.MustCompile(`\s*(/?)>$`).ReplaceAllString(open, ` `+name+`="`+value+`"$1>`)
}

func r2(n float64) string { return strconv.FormatFloat(math.Round(n*100)/100, 'f', -1, 64) }

// mouthParts are the parts of a picture that may each draw one shape of its
// mouth.
var mouthParts = []string{"mouth-" + voice.MouthClosed, "mouth-" + voice.MouthOpen, "mouth-" + voice.MouthWide, "mouth-" + voice.MouthRound, "mouth-" + voice.MouthTeeth}

// mouthPart is which of them draws the mouth in this pose: the one for its
// shape, or mouth-open for an open one, or "" for the plain mouth. any is
// whether the picture has any.
func mouthPart(xml string, p avatarPose) (shown string, any bool) {
	has := map[string]bool{}
	for _, id := range mouthParts {
		if _, ok := partOf(xml, id); ok {
			has[id], any = true, true
		}
	}
	shape := p.mouth
	if shape == "" {
		shape = voice.MouthClosed
		if p.open > 0.25 {
			shape = voice.MouthOpen
		}
	}
	if has["mouth-"+shape] {
		return "mouth-" + shape, any
	}
	if shape != voice.MouthClosed && p.open > 0.25 && has["mouth-"+voice.MouthOpen] {
		return "mouth-" + voice.MouthOpen, any
	}
	return "", any
}

// posedAvatar is the person's picture in one pose, as the phone poses it
// (ownAvatarFrame in the apps' src/voiceAvatarParts.ts): body breathes and
// bobs around its bottom edge, the eyes blink and look, and mouth opens,
// or the part for its shape, such as mouth-open, shows in its place. Parts it doesn't have stay still.
func posedAvatar(xml string, p avatarPose) string {
	type edit struct {
		part avatarPart
		next string
	}
	var edits []edit
	move := func(id string, posed func(b box, open string) string) {
		part, ok := partOf(xml, id)
		if !ok {
			return
		}
		b, ok := roughBox(xml[part.start:part.end])
		if !ok {
			return
		}
		edits = append(edits, edit{part, posed(b, part.open)})
	}
	move("body", func(b box, open string) string {
		cx, by := (b.x0+b.x1)/2, b.y1
		return withAttr(open, "transform", fmt.Sprintf("translate(%s %s) scale(%s %s) translate(%s %s)", r2(cx), r2(by+p.bob), r2(1+p.breath), r2(1-p.breath), r2(-cx), r2(-by)), true)
	})
	for _, id := range []string{"eye-left", "eye-right"} {
		move(id, func(b box, open string) string {
			cx, cy := (b.x0+b.x1)/2, (b.y0+b.y1)/2
			return withAttr(open, "transform", fmt.Sprintf("translate(%s %s) scale(1 %s) translate(%s %s)", r2(cx+p.lookX), r2(cy+p.lookY), r2(math.Max(0.12, p.blink)), r2(-cx), r2(-cy)), true)
		})
	}
	shown, hasShapes := mouthPart(xml, p)
	opacity := func(show bool) string {
		if show {
			return "1"
		}
		return "0"
	}
	move("mouth", func(b box, open string) string {
		cx, cy := (b.x0+b.x1)/2, (b.y0+b.y1)/2
		scaled := withAttr(open, "transform", fmt.Sprintf("translate(%s %s) scale(1 %s) translate(%s %s)", r2(cx), r2(cy), r2(1+p.open*1.6), r2(-cx), r2(-cy)), true)
		if hasShapes {
			return withAttr(scaled, "opacity", opacity(shown == ""), false)
		}
		return scaled
	})
	for _, id := range mouthParts {
		move(id, func(_ box, open string) string { return withAttr(open, "opacity", opacity(id == shown), false) })
	}
	// Body holds the others, so the inner parts' tags are replaced first,
	// from the end.
	sort.Slice(edits, func(i, j int) bool { return edits[i].part.start > edits[j].part.start })
	out := xml
	for _, e := range edits {
		out = out[:e.part.start] + e.next + out[e.part.start+len(e.part.open):]
	}
	return out
}
