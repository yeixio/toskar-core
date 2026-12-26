package voice

import (
	"context"
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Mouth shapes (#1551): a voice avatar's mouth follows the sounds of the
// answer, not only its loudness. Each piece of an answer's audio says which
// shapes the mouth takes in it, for clients that ask with mouth_shapes.
// They come from the voice's own timing of its sounds where it has one
// (Piper, Kitten), from its sounds spread over the audio where it doesn't
// (Kokoro), and from the sentence's letters where it says nothing (a cloned
// voice).

// The mouth's shapes.
const (
	MouthClosed = "closed" // m, b, p, and silence
	MouthOpen   = "open"   // a as in father
	MouthWide   = "wide"   // ee as in see
	MouthRound  = "round"  // oo as in too
	MouthTeeth  = "teeth"  // f, s, t
)

// Sound is one sound a voice made: its phonetic symbol, or a space or a
// punctuation mark for a pause. Seconds is how long it lasts, 0 for all of
// a sentence's when the voice doesn't say.
type Sound struct {
	Symbol  string
	Seconds float64
}

// SoundSpeaker is a Speaker that also says which sounds it made, for a
// voice avatar's mouth. No sounds is fine: the mouth is then guessed from
// the text.
type SoundSpeaker interface {
	SpeakSounds(ctx context.Context, text, voice, language string) ([]int16, []Sound, error)
}

// mouthAt is a shape and the sample it starts at.
type mouthAt struct {
	at    int
	shape string
}

const (
	// pauseSeconds is how long a silence shuts the mouth.
	pauseSeconds = 0.12
	// flickerSeconds is the shortest a shape is held; one shorter is left
	// out, except closed, which is what makes an m or a b look right.
	flickerSeconds = 0.045
)

// mouthShapes is the mouth through one sentence's audio.
func mouthShapes(text string, sounds []Sound, pcm []int16) []mouthAt {
	if len(pcm) == 0 {
		return nil
	}
	total := 0.0
	for _, s := range sounds {
		total += s.Seconds
	}
	var out []mouthAt
	if long := float64(len(pcm)) / SampleRate; total > 0 && math.Abs(total-long) < 0.25+long*0.1 {
		out = timedShapes(sounds)
	} else {
		units := soundUnits(sounds)
		if len(units) == 0 {
			units = letterUnits(text)
		}
		out = spreadShapes(units, pcm)
	}
	return settle(out, len(pcm))
}

// timedShapes places each sound's shape by the voice's own timing.
func timedShapes(sounds []Sound) []mouthAt {
	var out []mouthAt
	at, pause, pauseFrom, lead := 0.0, 0.0, 0.0, -1.0
	for _, s := range sounds {
		shape, kind := soundShape(s.Symbol)
		switch kind {
		case unitPause:
			if pause == 0 {
				pauseFrom = at
			}
			pause += s.Seconds
			lead = -1
			if pause >= pauseSeconds {
				out = append(out, mouthAt{sampleAt(pauseFrom), MouthClosed})
			}
		case unitLead:
			// The mouth is already on its way to the next sound.
			pause = 0
			if lead < 0 {
				lead = at
			}
		case unitShape:
			pause = 0
			from := at
			if lead >= 0 {
				from, lead = lead, -1
			}
			out = append(out, mouthAt{sampleAt(from), shape})
		}
		at += s.Seconds
	}
	return out
}

func sampleAt(seconds float64) int { return int(math.Round(seconds * SampleRate)) }

type unit struct {
	shape  string
	weight float64
}

func soundUnits(sounds []Sound) []unit {
	var out []unit
	lead := 0.0
	for _, s := range sounds {
		shape, kind := soundShape(s.Symbol)
		switch {
		case kind == unitShape:
			out = append(out, unit{shape, lead + weightOf(shape)})
			lead = 0
		case kind == unitLead:
			lead += 0.7
		case s.Symbol == "ː" && len(out) > 0:
			out[len(out)-1].weight += 0.8
		}
	}
	return out
}

// weightOf is how long a shape's sounds last beside each other: vowels are
// longer than consonants.
func weightOf(shape string) float64 {
	if shape == MouthClosed || shape == MouthTeeth {
		return 0.9
	}
	return 1.4
}

// spreadShapes spreads the sounds over the parts of the audio that aren't
// silent, and shuts the mouth in its pauses.
func spreadShapes(units []unit, pcm []int16) []mouthAt {
	total := 0.0
	for _, u := range units {
		total += u.weight
	}
	spans := spokenSpans(pcm)
	spoken := 0
	for _, s := range spans {
		spoken += s[1] - s[0]
	}
	if total == 0 || spoken == 0 {
		return nil
	}
	var out []mouthAt
	next, done, passed := 0, 0.0, 0
	last := MouthOpen
	for _, span := range spans {
		n := span[1] - span[0]
		resumed := false
		for next < len(units) {
			at := int(done/total*float64(spoken)) - passed
			if at >= n {
				break
			}
			if at > 0 && !resumed {
				// A sound that began before the pause goes on after it.
				out = append(out, mouthAt{span[0], last})
			}
			resumed = true
			last = units[next].shape
			out = append(out, mouthAt{span[0] + max(0, at), last})
			done += units[next].weight
			next++
		}
		if !resumed {
			out = append(out, mouthAt{span[0], last})
		}
		out = append(out, mouthAt{span[1], MouthClosed})
		passed += n
	}
	return out
}

// spokenSpans is where the audio has sound, joined across silences too
// short to shut a mouth.
func spokenSpans(pcm []int16) [][2]int {
	const frame = SampleRate / 100
	levels := make([]float64, 0, len(pcm)/frame+1)
	loudest := 0.0
	for i := 0; i < len(pcm); i += frame {
		sum := 0.0
		part := pcm[i:min(i+frame, len(pcm))]
		for _, v := range part {
			sum += float64(v) * float64(v)
		}
		l := math.Sqrt(sum / float64(len(part)))
		levels = append(levels, l)
		loudest = math.Max(loudest, l)
	}
	floor := math.Max(60, loudest*0.05)
	var out [][2]int
	for i, l := range levels {
		if l < floor {
			continue
		}
		from, to := i*frame, min((i+1)*frame, len(pcm))
		if n := len(out); n > 0 && float64(from-out[n-1][1]) < pauseSeconds*SampleRate {
			out[n-1][1] = to
		} else {
			out = append(out, [2]int{from, to})
		}
	}
	return out
}

// settle puts the shapes in order from the sentence's start, joins the ones
// that repeat, and leaves out the ones too short to see.
func settle(in []mouthAt, end int) []mouthAt {
	out := []mouthAt{{0, MouthClosed}}
	for i, m := range in {
		if m.at >= end {
			break
		}
		until := end
		if i+1 < len(in) {
			until = in[i+1].at
		}
		if m.shape != MouthClosed && float64(until-m.at) < flickerSeconds*SampleRate {
			continue
		}
		if until <= m.at {
			continue
		}
		last := &out[len(out)-1]
		switch {
		case last.shape == m.shape:
		case last.at >= m.at:
			last.shape = m.shape
		default:
			out = append(out, m)
		}
	}
	return out
}

// mouthIn is the mouth in the audio from sample from to sample to, as a
// response.audio.delta says it: the first shape is at 0.
func mouthIn(shapes []mouthAt, from, to int) []map[string]any {
	var out []map[string]any
	for _, m := range shapes {
		if m.at >= to {
			break
		}
		at := map[string]any{"at_ms": max(0, m.at-from) * 1000 / SampleRate, "shape": m.shape}
		if m.at <= from {
			out = []map[string]any{at}
		} else {
			out = append(out, at)
		}
	}
	return out
}

type unitKind int

const (
	// unitNone changes nothing: stress marks, length marks, the unknown.
	unitNone unitKind = iota
	unitShape
	// unitLead is a sound made inside the mouth, such as k or h: the lips
	// take the next sound's shape.
	unitLead
	unitPause
)

// soundShapes are the shapes of the phonetic symbols espeak (Piper, Kokoro)
// and Kitten write, whose capitals are diphthongs.
var soundShapes = shapeTable(map[string]string{
	MouthClosed: "mbpɓɱʘβɸ",
	MouthTeeth:  "fvszʃʒθðtdnlʧʤʦʣɕʑçcɟɾTʂʐʈɖɳɲɭʎɬɮ",
	MouthWide:   "iɪeɛjæɨᵻAEʝ",
	MouthRound:  "ouʊɔwʍOQYyʏøœɵʉɥɒ",
	MouthOpen:   "aɑʌɐəɜɚɝɞɘᵊIWɤɯɶ",
})

// leadSounds also has the stress marks, which come before their vowel.
const leadSounds = "ˈˌ'kgɡŋhɦʔxɣqɢχʁħʕɹrɻʀɰ"

func soundShape(symbol string) (string, unitKind) {
	for _, r := range symbol {
		if s, ok := soundShapes[r]; ok {
			return s, unitShape
		}
		if strings.ContainsRune(leadSounds, r) {
			return "", unitLead
		}
		// Piper's ^, $ and _ are where a sentence starts, ends and rests.
		if unicode.IsSpace(r) || strings.ContainsRune(".,;:!?…—^$_\"“”«»¡¿()", r) {
			return "", unitPause
		}
	}
	return "", unitNone
}

// letterShapes are the shapes letters usually sound like, for a voice that
// doesn't say its sounds.
var letterShapes = shapeTable(map[string]string{
	MouthClosed: "mbpмбпמבפまみむめもばびぶべぼぱぴぷぺぽマミムメモバビブベボパピプペポ",
	MouthTeeth:  "fvsztdnlcjфвсзтднлцчшщжθδστζ",
	MouthWide:   "ieyиіїеєэыιεηいえきけしせちてにねひへりれイエキケシセチテニネヒヘリレ",
	MouthRound:  "ouwqоуюёωουおうこくそすとつのぬほふよゆろるをオウコクソストツノヌホフヨユロルヲ",
	MouthOpen:   "aаяαあかさたなはやらわアカサタナハヤラワ",
})

// letterUnits is a rough guess of a sentence's sounds from its letters. In
// scripts whose signs don't say a vowel here, such as Chinese or Korean,
// each sign opens the mouth in one of three ways, always the same for the
// same sign.
func letterUnits(text string) []unit {
	var out []unit
	for _, r := range norm.NFD.String(strings.ToLower(text)) {
		if shape, ok := letterShapes[r]; ok {
			out = append(out, unit{shape, weightOf(shape)})
			continue
		}
		if r < 0x250 || strings.ContainsRune("кгхрйьъкγκχρ", r) {
			if unicode.IsDigit(r) {
				out = append(out, unit{MouthOpen, 2}, unit{MouthTeeth, 1})
			}
			continue
		}
		if unicode.IsLetter(r) {
			out = append(out, unit{[]string{MouthOpen, MouthWide, MouthRound}[int(r^r>>2^r>>5)%3], 1.4})
		}
	}
	return out
}

func shapeTable(in map[string]string) map[rune]string {
	out := map[rune]string{}
	for shape, runes := range in {
		for _, r := range runes {
			out[r] = shape
		}
	}
	return out
}
