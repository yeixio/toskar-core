package lists

import (
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	toskar "github.com/yeixio/toskar-core"
	"golang.org/x/text/unicode/norm"
)

// CommandKind is what a message asks of a shared list.
type CommandKind string

const (
	CommandNone CommandKind = ""
	// CommandAdd puts items on a list.
	CommandAdd CommandKind = "add"
	// CommandDone checks items off.
	CommandDone CommandKind = "done"
	// CommandShow reads the list.
	CommandShow CommandKind = "show"
	// CommandClear checks everything off.
	CommandClear CommandKind = "clear"
	// CommandCreate makes a list.
	CommandCreate CommandKind = "create"
	// CommandUnclear names no item, only something said earlier, such as
	// "add these ingredients to the shopping list".
	CommandUnclear CommandKind = "unclear"
)

// Command is a message about a shared list.
type Command struct {
	Kind CommandKind
	// List is the list's key: ShoppingKey, or one of the keys given to
	// ParseCommand. Empty for CommandCreate.
	List string
	// Items are what to add or check off.
	Items []string
	// Name is the new list's name.
	Name string
	// Language is the language it was asked in.
	Language string
}

const (
	// maxCommandRunes is the longest message read as a command. Longer
	// ones ask for more than a list.
	maxCommandRunes = 400
	// maxCommandItems is the most items one message adds.
	maxCommandItems = 30
)

// words is one language's phrases (i18n/lists/README.md).
type words struct {
	Spaced   bool     `json:"spaced"`
	Polite   []string `json:"polite"`
	Please   []string `json:"please"`
	The      []string `json:"the"`
	Shopping []string `json:"shopping"`
	List     []string `json:"list"`
	Add      []string `json:"add"`
	Done     []string `json:"done"`
	Show     []string `json:"show"`
	Clear    []string `json:"clear"`
	Create   []string `json:"create"`
	And      []string `json:"and"`
	Drop     []string `json:"drop"`
	Keep     []string `json:"keep"`
	Refers   []string `json:"refers"`

	// A person's own private notes (#453); see ParsePrivate.
	Private       []string `json:"private"`
	Mine          []string `json:"mine"`
	NoteWord      []string `json:"noteWord"`
	Note          []string `json:"note"`
	CreatePrivate []string `json:"createPrivate"`
	Delete        []string `json:"delete"`
	All           []string `json:"all"`

	code string
	join *regexp.Regexp
	drop *regexp.Regexp
}

type phrase struct {
	kind  CommandKind
	words *words
	re    *regexp.Regexp
	// names is each way to say a list, and the list's key.
	names map[string]string
}

// languages is every language's words, English first.
var languages = sync.OnceValue(func() []*words {
	files, _ := fs.Glob(toskar.Catalog, "i18n/lists/*.json")
	sort.Slice(files, func(i, j int) bool {
		if en := path.Base(files[i]) == "en.json"; en != (path.Base(files[j]) == "en.json") {
			return en
		}
		return files[i] < files[j]
	})
	var out []*words
	for _, file := range files {
		raw, err := fs.ReadFile(toskar.Catalog, file)
		if err != nil {
			continue
		}
		var w words
		if json.Unmarshal(raw, &w) != nil {
			continue
		}
		w.code = strings.TrimSuffix(path.Base(file), ".json")
		gap := `\s*`
		if w.Spaced {
			gap = `\s+`
		}
		w.join = regexp.MustCompile(`(?i)` + gap + w.anyOf(w.And) + gap)
		if len(w.Drop) > 0 {
			w.drop = regexp.MustCompile(`(?i)^` + w.leading(w.Drop))
		}
		out = append(out, &w)
	}
	return out
})

func (w *words) quote(s string) string {
	gap := `\s*`
	if w.Spaced {
		gap = `\s+`
	}
	return strings.ReplaceAll(regexp.QuoteMeta(s), " ", gap)
}

// anyOf is the phrases as an alternation, longest first.
func (w *words) anyOf(phrases []string) string {
	sorted := append([]string(nil), phrases...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return utf8.RuneCountInString(sorted[i]) > utf8.RuneCountInString(sorted[j])
	})
	for i, p := range sorted {
		sorted[i] = w.quote(p)
	}
	return `(?:` + strings.Join(sorted, "|") + `)`
}

// leading is anyOf with the space after it. One that ends in an
// apostrophe ("l'") runs into the next word.
func (w *words) leading(phrases []string) string {
	if !w.Spaced {
		return `(?:` + w.anyOf(phrases) + `\s*)`
	}
	var glued, spaced []string
	for _, p := range phrases {
		if strings.HasSuffix(p, "'") {
			glued = append(glued, p)
		} else {
			spaced = append(spaced, p)
		}
	}
	out := w.anyOf(spaced) + `\s+`
	if len(glued) > 0 {
		out += `|` + w.anyOf(glued)
	}
	return `(?:` + out + `)`
}

// compile is one phrase as a regular expression over the whole message.
func (w *words) compile(p, listNames string) *regexp.Regexp {
	end := `[\s.!?。！？]*$`
	if len(w.Please) > 0 {
		end = `(?:[,\s]*` + w.anyOf(w.Please) + `)?` + end
	}
	return w.compileTo(p, listNames, end)
}

// compileTo is compile with what may come after the phrase.
func (w *words) compileTo(p, listNames, end string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?is)^\s*`)
	if len(w.Polite) > 0 {
		b.WriteString(`(?:` + w.anyOf(w.Polite) + `[,\s]*)?`)
	}
	for p != "" {
		switch {
		case strings.HasPrefix(p, "{item}"):
			b.WriteString(`(?P<item>.+?)`)
			p = p[len("{item}"):]
		case strings.HasPrefix(p, "{name}"):
			b.WriteString(`(?P<name>.+?)`)
			p = p[len("{name}"):]
		case strings.HasPrefix(p, "{the}"):
			b.WriteString(w.leading(w.The) + `?`)
			p = p[len("{the}"):]
		case strings.HasPrefix(p, "{list}"):
			b.WriteString(`(?P<list>` + listNames + `)`)
			p = p[len("{list}"):]
			// What comes after a list's name may follow a colon: "add to
			// the shopping list: milk".
			if strings.HasPrefix(p, " ") {
				b.WriteString(`[\s:,]+`)
				p = p[1:]
			}
		case strings.HasPrefix(p, "{:}"):
			b.WriteString(`\s*[:：]\s*`)
			p = p[len("{:}"):]
		case p[0] == '(':
			b.WriteString(`(?:`)
			p = p[1:]
		case p[0] == ')' || p[0] == '|':
			b.WriteByte(p[0])
			p = p[1:]
		default:
			n := strings.IndexAny(p, "{()|")
			if n < 0 {
				n = len(p)
			}
			b.WriteString(w.quote(p[:n]))
			p = p[n:]
		}
	}
	b.WriteString(end)
	return regexp.MustCompile(b.String())
}

// spoken is each way w's language says the lists: the shopping list, and
// every other list's name with the word for a list.
func (w *words) spoken(keys []string) map[string]string {
	out := map[string]string{}
	for _, s := range w.Shopping {
		out[s] = ShoppingKey
	}
	for _, key := range keys {
		if key == ShoppingKey {
			continue
		}
		for _, l := range w.List {
			// quote makes the space optional where a language does.
			out[key+" "+l] = key
			out[l+" "+key] = key
		}
	}
	return out
}

var (
	phrasesMu  sync.Mutex
	phrasesFor string
	phraseList []phrase
)

// phrases is every language's phrases for these lists, kept until the
// lists change.
func phrases(keys []string) []phrase {
	id := strings.Join(keys, "\x00")
	phrasesMu.Lock()
	defer phrasesMu.Unlock()
	if phraseList != nil && phrasesFor == id {
		return phraseList
	}
	var out []phrase
	for _, w := range languages() {
		names := w.spoken(keys)
		all := make([]string, 0, len(names))
		byName := map[string]string{}
		for n, key := range names {
			all = append(all, n)
			byName[squash(n)] = key
		}
		sort.Strings(all)
		alternation := w.anyOf(all)
		for _, k := range []struct {
			kind    CommandKind
			phrases []string
		}{{CommandShow, w.Show}, {CommandClear, w.Clear}, {CommandCreate, w.Create}, {CommandDone, w.Done}, {CommandAdd, w.Add}} {
			for _, p := range k.phrases {
				out = append(out, phrase{kind: k.kind, words: w, re: w.compile(p, alternation), names: byName})
			}
		}
	}
	phrasesFor, phraseList = id, out
	return out
}

// squash is a name without its spaces and case, as names are compared.
func squash(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

func plain(s string) string {
	return strings.NewReplacer("’", "'", "‘", "'").Replace(norm.NFC.String(s))
}

// ParseCommand reads a request about a shared list, such as "add milk to
// the shopping list", in any of the app's languages. keys are the other
// lists there are. Toskar does these itself, so they work the same with
// every model.
func ParseCommand(message string, keys []string) Command {
	message = strings.TrimLeft(strings.TrimSpace(plain(message)), "¿¡")
	if message == "" || utf8.RuneCountInString(message) > maxCommandRunes {
		return Command{}
	}
	for _, p := range phrases(keys) {
		m := p.re.FindStringSubmatch(message)
		if m == nil {
			continue
		}
		cmd := Command{Kind: p.kind, Language: p.words.code}
		if i := p.re.SubexpIndex("list"); i >= 0 {
			cmd.List = p.names[squash(m[i])]
		}
		if i := p.re.SubexpIndex("name"); i >= 0 {
			cmd.Name = strings.Trim(m[i], " \t\"“”„«»「」'")
			if cmd.Name == "" {
				continue
			}
		}
		if i := p.re.SubexpIndex("item"); i >= 0 {
			items, refers := p.words.items(m[i])
			switch {
			case refers:
				cmd.Kind = CommandUnclear
			case len(items) == 0 || len(items) > maxCommandItems:
				continue
			}
			cmd.Items = items
		}
		return cmd
	}
	return Command{}
}

// MentionsShopping reports text that names a shopping list.
func MentionsShopping(text string) bool {
	text = squash(plain(text))
	for _, w := range languages() {
		for _, s := range w.Shopping {
			if strings.Contains(text, squash(s)) {
				return true
			}
		}
	}
	return false
}

var separators = regexp.MustCompile(`\s*[,;、，；\n]\s*`)

// items splits "milk, eggs and bread", and reports whether it only points
// at something said earlier.
func (w *words) items(text string) (items []string, refers bool) {
	for _, part := range separators.Split(strings.TrimSpace(text), -1) {
		for _, item := range w.split(part) {
			item = strings.Trim(item, " \t\"“”.:")
			for w.drop != nil {
				rest := w.drop.ReplaceAllString(item, "")
				if rest == item || rest == "" {
					break
				}
				item = rest
			}
			if item == "" {
				continue
			}
			for _, r := range w.Refers {
				if squash(item) == squash(r) {
					return nil, true
				}
			}
			items = append(items, sentence(item))
		}
	}
	return items, false
}

func (w *words) split(part string) []string {
	for _, keep := range w.Keep {
		if strings.Contains(squash(part), squash(keep)) {
			return []string{w.withoutAnd(part)}
		}
	}
	if !w.Spaced {
		// と and 和 are also inside words, so only a piece of two or more
		// characters on each side is split there.
		pieces := w.join.Split(part, -1)
		for _, p := range pieces {
			if utf8.RuneCountInString(strings.TrimSpace(p)) < 2 {
				return []string{w.withoutAnd(part)}
			}
		}
		return pieces
	}
	return w.join.Split(w.withoutAnd(part), -1)
}

// withoutAnd is part without a joining word at its front: "and bread".
func (w *words) withoutAnd(part string) string {
	loc := w.join.FindStringIndex(" " + part)
	if loc == nil || loc[0] != 0 || !w.Spaced {
		return part
	}
	return (" " + part)[loc[1]:]
}

// sentence is s with a capital first letter.
func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
