package notes

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Turn is a stretch of a recording in which one person speaks, numbered
// from 1.
type Turn struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
}

// MaxNameRunes is the longest a speaker's name can be.
const MaxNameRunes = 60

// speakerCount is how many people turns tells apart.
func speakerCount(turns []Turn) int {
	n := 0
	for _, t := range turns {
		n = max(n, t.Speaker)
	}
	return n
}

// Speak says who says each phrase, and splits one at the word where
// somebody else goes on. With fewer than two speakers there's nothing to
// say.
func Speak(segments []Segment, turns []Turn) []Segment {
	if speakerCount(turns) < 2 {
		return segments
	}
	var out []Segment
	for _, s := range segments {
		if len(s.Words) == 0 {
			s.Speaker = speakerAt(turns, s.Start, s.End)
			out = append(out, s)
			continue
		}
		who := make([]int, len(s.Words))
		for i, w := range s.Words {
			who[i] = speakerAt(turns, w.Start, w.End)
		}
		toSentences(s.Words, who)
		var runs []Segment
		for i, w := range s.Words {
			if k := len(runs) - 1; k >= 0 && runs[k].Speaker == who[i] {
				runs[k].Text += w.Text
				runs[k].End = w.End
				runs[k].Words = append(runs[k].Words, w)
				continue
			}
			runs = append(runs, Segment{Start: w.Start, End: w.End, Text: w.Text, Speaker: who[i], Words: []Segment{w}})
		}
		out = append(out, settle(runs)...)
	}
	return out
}

// toSentences moves a change of speaker that comes a word or two from the end
// of a sentence to there.
func toSentences(words []Segment, who []int) {
	for i := 1; i < len(words); i++ {
		if who[i] == who[i-1] || ends(words[i-1].Text) {
			continue
		}
		before, after := who[i-1], who[i]
		switch {
		case ends(words[i].Text):
			who[i] = before
		case i+1 < len(words) && ends(words[i+1].Text) && who[i+1] == after:
			who[i], who[i+1] = before, before
			i++
		case i >= 2 && ends(words[i-2].Text):
			who[i-1] = after
		case i >= 3 && ends(words[i-3].Text) && who[i-2] == before:
			who[i-1], who[i-2] = after, after
		}
	}
}

// settle gives a word or two between somebody else's words to them, since
// where a voice changes is only known to about half a second. A short answer
// that is a sentence of its own, such as "Yes.", stays.
func settle(runs []Segment) []Segment {
	var out []Segment
	for i, r := range runs {
		whole := ends(r.Text) && (i == 0 || ends(runs[i-1].Text))
		if k := len(out) - 1; k >= 0 && (out[k].Speaker == r.Speaker || len(r.Words) <= 2 && !whole) {
			out[k].Text += r.Text
			out[k].End = r.End
			out[k].Words = append(out[k].Words, r.Words...)
			continue
		}
		if i == 0 && len(runs) > 1 && len(r.Words) <= 2 && !whole {
			// The phrase's first words, before the voice that says the rest.
			r.Speaker = runs[1].Speaker
		}
		out = append(out, r)
	}
	return out
}

// ends reports text that ends a sentence.
func ends(text string) bool {
	last, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(text))
	return strings.ContainsRune(".!?。！？…", last)
}

// speakerAt is who speaks most from start to end, or whoever's turn is
// nearest when nobody's is then.
func speakerAt(turns []Turn, start, end float64) int {
	said := map[int]float64{}
	best, nearest, gap := 0, 0, 0.0
	for _, t := range turns {
		if over := min(end, t.End) - max(start, t.Start); over > 0 {
			said[t.Speaker] += over
			if best == 0 || said[t.Speaker] > said[best] {
				best = t.Speaker
			}
			continue
		}
		if away := max(t.Start-end, start-t.End); nearest == 0 || away < gap {
			nearest, gap = t.Speaker, away
		}
	}
	if best != 0 {
		return best
	}
	return nearest
}

// defaultLabel is what a speaker without a name is called, when the store
// has no Label.
func defaultLabel(n int) string { return fmt.Sprintf("Speaker %d", n) }

// speakerName is what the speaker numbered n is called, or empty for 0.
func speakerName(speakers []string, n int, label func(int) string) string {
	if n < 1 || n > len(speakers) {
		return ""
	}
	if name := speakers[n-1]; name != "" {
		return name
	}
	return label(n)
}

// line is a paragraph with who says it in front.
func line(p contracts.NoteParagraph, speakers []string, label func(int) string) string {
	if name := speakerName(speakers, p.Speaker, label); name != "" {
		return name + ": " + p.Text
	}
	return p.Text
}

// lines is a note's transcript, a line for each paragraph.
func lines(n contracts.Note, label func(int) string) []string {
	out := make([]string, 0, len(n.Transcript))
	for _, p := range n.Transcript {
		out = append(out, line(p, n.Speakers, label))
	}
	return out
}

// A speaker in what a model wrote is kept as their number between these two
// private-use characters, so giving them a name changes them and never
// another word that is spelled the same.
const markStart, markEnd = "\uE000", "\uE001"

var mark = regexp.MustCompile(markStart + `(\d{1,4})` + markEnd)

// withNames is kept text to read: each mark is its speaker's name.
func withNames(text string, speakers []string, label func(int) string) string {
	if !strings.Contains(text, markStart) {
		return text
	}
	return mark.ReplaceAllStringFunc(text, func(m string) string {
		n, _ := strconv.Atoi(strings.Trim(m, markStart+markEnd))
		return speakerName(speakers, n, label)
	})
}

// withMarks is text to keep: each speaker's name is their mark. A name two
// speakers share is the first one's.
func withMarks(text string, speakers []string, label func(int) string) string {
	to := map[string]string{}
	var names []string
	for i := range speakers {
		name := speakerName(speakers, i+1, label)
		if _, ok := to[name]; ok || name == "" {
			continue
		}
		to[name] = markStart + strconv.Itoa(i+1) + markEnd
		names = append(names, name)
	}
	// Longest first, so "Anna Lee" isn't read as "Anna".
	sort.SliceStable(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	var b strings.Builder
	before := rune(0)
next:
	for text != "" {
		for _, name := range names {
			rest, ok := strings.CutPrefix(text, name)
			if !ok {
				continue
			}
			first, _ := utf8.DecodeRuneInString(name)
			last, _ := utf8.DecodeLastRuneInString(name)
			after, _ := utf8.DecodeRuneInString(rest)
			if oneWord(before, first) || rest != "" && oneWord(last, after) {
				continue
			}
			b.WriteString(to[name])
			text, before = rest, last
			continue next
		}
		r, size := utf8.DecodeRuneInString(text)
		b.WriteString(text[:size])
		text, before = text[size:], r
	}
	return b.String()
}

// eachText changes the texts a model wrote of a note.
func eachText(n *contracts.Note, change func(string) string) {
	n.Summary = change(n.Summary)
	for i := range n.KeyPoints {
		n.KeyPoints[i] = change(n.KeyPoints[i])
	}
	for i := range n.ActionItems {
		n.ActionItems[i].Text = change(n.ActionItems[i].Text)
	}
}

// oneWord reports two characters in a row that are parts of one word.
// Chinese and Japanese have no spaces, and Korean adds endings to a name.
func oneWord(a, b rune) bool {
	if unicode.IsDigit(a) && unicode.IsDigit(b) {
		return true
	}
	part := func(r rune) bool {
		return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unspaced(r) && !unicode.Is(unicode.Hangul, r)
	}
	return part(a) && part(b)
}
