package imagegen

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/internal/webm"
)

// What one edit can do, so a repeated clip stays a file a chat can hold.
const (
	maxRepeat    = 20
	maxJoin      = 24
	minSpeed     = 0.1
	maxSpeed     = 10
	maxClipBytes = 200 << 20
)

// ClipEditTool is video.edit: clips in the chat cut, slowed down, sped up,
// reversed, repeated, or joined (#1311). It moves frames and never re-encodes
// them, so it needs no model, takes no time, and loses no quality. Changing
// what a clip shows needs a video model, and isn't this.
type ClipEditTool struct {
	Store *artifacts.Store
}

func (t *ClipEditTool) ID() string          { return "video.edit" }
func (t *ClipEditTool) DisplayName() string { return "Edit Video" }
func (t *ClipEditTool) Description() string {
	return "Cut, slow down, speed up, reverse, repeat, or join clips in this chat"
}

// numberArg reads a number a model may have written as text: 2, "2", "0.5x",
// or "3s".
func numberArg(args map[string]any, key string) (v float64, given bool, err error) {
	switch n := args[key].(type) {
	case nil:
		return 0, false, nil
	case float64:
		v = n
	case int:
		v = float64(n)
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false, nil
		}
		v, err = strconv.ParseFloat(strings.TrimRight(strings.ToLower(s), "xs× "), 64)
		if err != nil {
			return 0, false, fmt.Errorf("%s must be a number, not %q", key, n)
		}
	default:
		return 0, false, fmt.Errorf("%s must be a number", key)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false, fmt.Errorf("%s must be a number", key)
	}
	return v, true, nil
}

func boolArg(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		ok, _ := strconv.ParseBool(strings.ToLower(strings.TrimSpace(b)))
		return ok
	}
	return false
}

// namesArg reads a list of names, or one name.
func namesArg(v any) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	switch l := v.(type) {
	case string:
		add(l)
	case []string:
		for _, s := range l {
			add(s)
		}
	case []any:
		for _, x := range l {
			if s, ok := x.(string); ok {
				add(s)
			}
		}
	}
	return out
}

// open finds and reads a clip in the chat.
func (t *ClipEditTool) open(ctx context.Context, ref string) (artifacts.Artifact, *webm.Clip, error) {
	a, data, err := findClip(ctx, t.Store, ref)
	if err != nil {
		return a, nil, err
	}
	c, err := webm.Parse(data)
	if err != nil {
		return a, nil, fmt.Errorf("%s can't be edited: %w", a.Name, err)
	}
	return a, c, nil
}

// Execute applies what was asked for, always in the same order: cut, join,
// reverse, speed, repeat.
func (t *ClipEditTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	start, hasStart, err := numberArg(args, "start")
	if err != nil {
		return nil, err
	}
	end, hasEnd, err := numberArg(args, "end")
	if err != nil {
		return nil, err
	}
	speed, hasSpeed, err := numberArg(args, "speed")
	if err != nil {
		return nil, err
	}
	times, hasRepeat, err := numberArg(args, "repeat")
	if err != nil {
		return nil, err
	}
	// Models fill in what they were told is optional: these change nothing.
	hasStart = hasStart && start != 0
	hasEnd = hasEnd && end != 0
	hasSpeed = hasSpeed && speed != 0 && speed != 1
	hasRepeat = hasRepeat && times != 0 && times != 1
	reverse, join := boolArg(args["reverse"]), namesArg(args["join"])
	if !hasStart && !hasEnd && !hasSpeed && !hasRepeat && !reverse && len(join) == 0 {
		return nil, errors.New("say what to change: start and end to cut, speed, reverse, repeat, or join. This tool can't change what the clip shows")
	}
	if hasSpeed && (speed < minSpeed || speed > maxSpeed) {
		return nil, fmt.Errorf("speed is from %v to %v: 2 is twice as fast, 0.5 half as fast", minSpeed, maxSpeed)
	}
	if hasRepeat && (times < 1 || times > maxRepeat || times != math.Trunc(times)) {
		return nil, fmt.Errorf("repeat is a whole number up to %d", maxRepeat)
	}
	if len(join) > maxJoin {
		return nil, fmt.Errorf("at most %d clips can be joined at once", maxJoin)
	}

	ref, _ := args["clip"].(string)
	from, clip, err := t.open(ctx, strings.TrimSpace(ref))
	if err != nil {
		return nil, err
	}
	before := clip.Seconds()
	if hasStart || hasEnd {
		a, b := start, before
		if a < 0 {
			a = max(before+a, 0)
		}
		if hasEnd {
			if b = end; b < 0 {
				b = before + b
			}
		}
		if a >= before {
			return nil, fmt.Errorf("%s is only %v seconds long", from.Name, tenth(before))
		}
		if b <= a {
			return nil, errors.New("end must come after start")
		}
		if clip, err = clip.Cut(a, b); err != nil {
			return nil, err
		}
	}
	joined := []string{}
	for _, name := range join {
		a, next, err := t.open(ctx, name)
		if err != nil {
			return nil, err
		}
		if next.Width != clip.Width || next.Height != clip.Height {
			return nil, fmt.Errorf("%s is %d×%d and %s is %d×%d; only clips of the same size can be joined", from.Name, clip.Width, clip.Height, a.Name, next.Width, next.Height)
		}
		if clip.Size()+next.Size() > maxClipBytes {
			return nil, errTooLong
		}
		if clip, err = clip.Append(next, false); err != nil {
			return nil, fmt.Errorf("%s can't be joined on: %w", a.Name, err)
		}
		joined = append(joined, a.Name)
	}
	if reverse {
		if clip, err = clip.Reverse(); err != nil {
			return nil, err
		}
	}
	if hasSpeed {
		if clip, err = clip.Speed(speed); err != nil {
			return nil, err
		}
	}
	if hasRepeat {
		if clip.Size()*int(times) > maxClipBytes {
			return nil, errTooLong
		}
		once := clip
		for range int(times) - 1 {
			if clip, err = clip.Append(once, false); err != nil {
				return nil, err
			}
		}
	}

	name, _ := args["name"].(string)
	if strings.TrimSpace(name) == "" {
		name = strings.TrimSuffix(from.Name, filepath.Ext(from.Name)) + "-edited"
	}
	result := map[string]any{"width": clip.Width, "height": clip.Height, "frames": len(clip.Frames),
		"length_seconds": tenth(clip.Seconds()), "length_before": tenth(before), "edited": from.Name}
	if len(joined) > 0 {
		result["joined"] = joined
	}
	if p, _ := from.Details["prompt"].(string); p != "" {
		result["prompt"] = p
	}
	res, err := finishClip(ctx, t.Store, remotetools.Output{Result: result,
		Files: []remotetools.File{{Name: FileName(name, name, ".webm"), Data: clip.Bytes()}}})
	if err != nil {
		return nil, err
	}
	res["note"] = "The new clip is attached to your answer, where it plays, and the one it was made from is kept. Do not describe it as if you can see it."
	return res, nil
}

var errTooLong = errors.New("the clip would be too large; repeat it fewer times or join fewer clips")

func tenth(v float64) float64 { return math.Round(v*10) / 10 }
