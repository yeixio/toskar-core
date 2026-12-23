package webm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// ErrBackwards says a clip can't play backwards: its frames depend on the
// ones before them, and this package doesn't re-encode.
var ErrBackwards = errors.New("the clip's frames can't be read on their own, so it can't play backwards")

// ErrStart says a clip can't be joined on: it doesn't start with a frame
// that stands alone.
var ErrStart = errors.New("the clip doesn't start with a frame that can be read on its own")

// with is the clip with other frames.
func (c *Clip) with(frames []Frame) *Clip {
	out := *c
	out.Frames = frames
	return &out
}

// units turns seconds into the clip's time units.
func (c *Clip) units(seconds float64) int64 {
	return int64(math.Round(seconds * 1e9 / float64(c.Scale)))
}

// Cut keeps the frames from start up to end, in seconds from the clip's
// start. When the frame at start depends on earlier ones, the cut begins at
// the frame they all depend on, so what's kept can always be shown.
func (c *Clip) Cut(start, end float64) (*Clip, error) {
	zero := c.Frames[0].Time
	from, to := zero+c.units(start), zero+c.units(end)
	first, last := -1, -1
	for i, f := range c.Frames {
		if f.Time >= to {
			break
		}
		if first < 0 && f.Time >= from {
			first = i
		}
		last = i
	}
	if first < 0 {
		return nil, errors.New("nothing is left between those times")
	}
	for first > 0 && !c.Frames[first].Keyframe {
		first--
	}
	return c.with(append([]Frame(nil), c.Frames[first:last+1]...)), nil
}

// Speed plays the clip factor times as fast; under 1 is slower. Every frame
// is kept, so a slower clip shows fewer frames a second.
func (c *Clip) Speed(factor float64) (*Clip, error) {
	if !(factor > 0) || math.IsInf(factor, 0) {
		return nil, errors.New("the speed must be more than 0")
	}
	zero := c.Frames[0].Time
	frames := append([]Frame(nil), c.Frames...)
	for i := range frames {
		frames[i].Time = zero + int64(math.Round(float64(frames[i].Time-zero)/factor))
	}
	return c.with(frames), nil
}

// Reverse plays the clip backwards.
func (c *Clip) Reverse() (*Clip, error) {
	n := len(c.Frames)
	zero, last := c.Frames[0].Time, c.Frames[n-1].Time
	frames := make([]Frame, n)
	for i, f := range c.Frames {
		if !f.Keyframe {
			return nil, ErrBackwards
		}
		f.Time = zero + last - f.Time
		frames[n-1-i] = f
	}
	return c.with(frames), nil
}

// Append plays b after c. When b starts from c's last frame, as a continued
// clip does, that frame is shown once.
func (c *Clip) Append(b *Clip, continued bool) (*Clip, error) {
	if c.Codec != b.Codec || c.Width != b.Width || c.Height != b.Height {
		return nil, fmt.Errorf("the clips differ: %s %dx%d and %s %dx%d", c.Codec, c.Width, c.Height, b.Codec, b.Width, b.Height)
	}
	if c.Scale != b.Scale {
		return nil, errors.New("the clips keep time differently")
	}
	last := c.Frames[len(c.Frames)-1].Time
	rest, shift := b.Frames, last+c.step()-b.Frames[0].Time
	if continued && len(rest) > 1 {
		rest, shift = rest[1:], last-b.Frames[0].Time
	} else if !rest[0].Keyframe {
		return nil, ErrStart
	}
	frames := make([]Frame, 0, len(c.Frames)+len(rest))
	frames = append(frames, c.Frames...)
	for _, f := range rest {
		f.Time += shift
		frames = append(frames, f)
	}
	return c.with(frames), nil
}

// Size is about how many bytes the clip takes: its frames.
func (c *Clip) Size() int {
	n := 0
	for _, f := range c.Frames {
		n += len(f.Data)
	}
	return n
}

// Bytes writes the clip as a WebM file, starting at time 0.
func (c *Clip) Bytes() []byte {
	start := c.Frames[0].Time
	end := c.Frames[len(c.Frames)-1].Time + c.step()

	var seg, info bytes.Buffer
	for _, x := range c.info {
		info.Write(x)
	}
	var dur [8]byte
	binary.BigEndian.PutUint64(dur[:], math.Float64bits(float64(end-start)))
	writeElement(&info, idDuration, dur[:])
	writeElement(&seg, idInfo, info.Bytes())
	seg.Write(c.tracks)
	for _, f := range c.Frames {
		var cluster bytes.Buffer
		writeElement(&cluster, idTimecode, uintBytes(uint64(f.Time-start)))
		var block bytes.Buffer
		block.Write(vintBytes(c.Track))
		block.Write([]byte{0, 0})
		flags := byte(0)
		if f.Keyframe {
			flags = 0x80
		}
		block.WriteByte(flags)
		block.Write(f.Data)
		writeElement(&cluster, idSimpleBlock, block.Bytes())
		writeElement(&seg, idCluster, cluster.Bytes())
	}
	var out bytes.Buffer
	out.Write(c.Header)
	writeElement(&out, idSegment, seg.Bytes())
	return out.Bytes()
}
