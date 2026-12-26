package lists

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/internal/typo"
)

const (
	// CommandNote writes a private note: its text is Name.
	CommandNote CommandKind = "note"
	// CommandDelete names a private item to delete.
	CommandDelete CommandKind = "delete"
	// CommandAll asks for every private item.
	CommandAll CommandKind = "all"
	// CommandMissing names a private item there isn't.
	CommandMissing CommandKind = "missing"
)

// maxPrivateRunes is the longest message read as a private note.
const maxPrivateRunes = 8000

// privateWord finds a language's word for private, as a word of its own.
func (w *words) privateWord() *regexp.Regexp {
	if !w.Spaced {
		return regexp.MustCompile(`(?i)` + w.anyOf(w.Private))
	}
	return regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + w.anyOf(w.Private) + `($|[^\p{L}\p{N}])`)
}

var privateWords = sync.OnceValue(func() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for _, w := range languages() {
		if len(w.Private) > 0 {
			out[w.code] = w.privateWord()
		}
	}
	return out
})

// notPrivate are real words a letter away from private.
var notPrivate = map[string]bool{"pirate": true, "primate": true, "privet": true, "privates": true}

// wordRe is a word that may be misspelled.
var wordRe = regexp.MustCompile(`[\p{L}']+`)

// privateSpelling and requestSpelling correct a language's word for
// private, and the other words a private request is made of. Languages
// written without spaces have none.
var (
	privateSpelling = spelling(func(w *words) []string {
		// "Price" is as near privé as a misspelled one is.
		return slices.DeleteFunc(slices.Clone(w.Private), func(p string) bool { return utf8.RuneCountInString(p) < 6 })
	})
	requestSpelling = spelling(func(w *words) []string {
		return slices.Concat(w.Mine, w.List, w.NoteWord, w.Note, w.CreatePrivate, w.All, w.Show, w.Add, w.Done, w.Clear, w.Delete)
	})
)

func spelling(of func(*words) []string) func() map[string]*typo.Vocab {
	return sync.OnceValue(func() map[string]*typo.Vocab {
		out := map[string]*typo.Vocab{}
		for _, w := range languages() {
			if w.Spaced {
				out[w.code] = typo.FromWords(of(w)...)
			}
		}
		return out
	})
}

// respelled is the message with one of its misspelled words corrected, once
// for each such word. Only one is changed, so an entry or a note keeps its
// own spelling.
func respelled(message string, vocab *typo.Vocab) []string {
	if vocab == nil {
		return nil
	}
	var out []string
	for _, at := range wordRe.FindAllStringIndex(message, -1) {
		word := message[at[0]:at[1]]
		if notPrivate[strings.ToLower(word)] {
			continue
		}
		if fixed := vocab.Fix(word); fixed != word {
			out = append(out, message[:at[0]]+fixed+message[at[1]:])
		}
	}
	return out
}

// requestWords is how many words of a message are looked at for a
// misspelled one: a request's own words come first, and what follows a
// colon is the person's text.
const requestWords = 25

// request is the start of a message that makes a request, and the rest.
func request(message string) (start, rest string) {
	end := len(message)
	if i := strings.IndexAny(message, ":：\n"); i >= 0 {
		end = i
	}
	if found := wordRe.FindAllStringIndex(message[:end], requestWords); len(found) == requestWords {
		end = found[requestWords-1][1]
	}
	return message[:end], message[end:]
}

// misspelled is the message as it was likely meant, for each word that is
// nearly a language's word for private.
func misspelled(message, language string) []string {
	start, rest := request(message)
	out := respelled(start, privateSpelling()[language])
	for i := range out {
		out[i] += rest
	}
	return out
}

// MentionsPrivate reports a message with the word private in any of the
// app's languages, spelled right or nearly, without which ParsePrivate
// finds nothing.
func MentionsPrivate(message string) bool {
	if utf8.RuneCountInString(message) > maxPrivateRunes {
		return false
	}
	message = plain(message)
	for _, re := range privateWords() {
		if re.MatchString(message) {
			return true
		}
	}
	for code := range privateSpelling() {
		if len(misspelled(message, code)) > 0 {
			return true
		}
	}
	return false
}

// ParsePrivate reads a request about a person's own private notes (#453),
// such as "add milk to my private packing list" or "private note: the gate
// code is 4417". titles are the items there are; none are kept, so a locked
// title doesn't stay in memory here. Command.List is one of titles, or
// ShoppingKey.
func ParsePrivate(message string, titles []string) Command {
	message = strings.TrimLeft(strings.TrimSpace(plain(message)), "¿¡")
	if message == "" || utf8.RuneCountInString(message) > maxPrivateRunes {
		return Command{}
	}
	// As it's written first, then with private spelled right.
	for _, w := range languages() {
		marked := privateWords()[w.code]
		if marked == nil || !marked.MatchString(message) {
			continue
		}
		if cmd := w.spelledPrivate(message, marked, titles); cmd.Kind != CommandNone {
			return cmd
		}
	}
	for _, w := range languages() {
		if marked := privateWords()[w.code]; marked == nil || marked.MatchString(message) {
			continue
		}
		for _, meant := range misspelled(message, w.code) {
			if cmd := w.spelledPrivate(meant, privateWords()[w.code], titles); cmd.Kind != CommandNone {
				return cmd
			}
		}
	}
	return Command{}
}

// spelledPrivate is private, and when that finds nothing, private with one
// of the request's words spelled right: a "private noet" isn't for a model
// to read either.
func (w *words) spelledPrivate(message string, marked *regexp.Regexp, titles []string) Command {
	cmd := w.private(message, marked, titles)
	if cmd.Kind == CommandNone {
		start, rest := request(message)
		for _, meant := range respelled(start, requestSpelling()[w.code]) {
			if cmd = w.private(meant+rest, marked, titles); cmd.Kind != CommandNone {
				break
			}
		}
	}
	if cmd.Kind != CommandNone {
		cmd.Language = w.code
	}
	return cmd
}

func (w *words) private(message string, marked *regexp.Regexp, titles []string) Command {
	for _, p := range w.Note {
		// The note is kept as written, with its "for me" and its full stop.
		if m := w.compileTo(p, "", `\s*$`).FindStringSubmatch(message); m != nil {
			return Command{Kind: CommandNote, Name: strings.TrimSpace(m[1])}
		}
	}
	for _, p := range w.All {
		if w.compile(p, "").MatchString(message) {
			return Command{Kind: CommandAll}
		}
	}
	if utf8.RuneCountInString(message) > maxCommandRunes {
		return Command{}
	}
	for _, p := range w.CreatePrivate {
		re := w.compile(p, "")
		m := re.FindStringSubmatch(message)
		if m == nil {
			continue
		}
		cmd := Command{Kind: CommandCreate}
		if i := re.SubexpIndex("name"); i >= 0 {
			cmd.Name = sentence(strings.Trim(m[i], " \t\"“”„«»「」'"))
		}
		if i := re.SubexpIndex("item"); i >= 0 {
			items, refers := w.items(m[i])
			if refers || len(items) == 0 || len(items) > maxCommandItems {
				continue
			}
			cmd.Items = items
		}
		if cmd.Name == "" && len(cmd.Items) == 0 {
			continue
		}
		return cmd
	}

	// The rest are a shared list's phrases, without the word private.
	gap := ""
	if w.Spaced {
		gap = " "
	}
	message = strings.Join(strings.Fields(marked.ReplaceAllString(message, "${1}"+gap+"${2}")), " ")
	names := map[string]string{}
	for _, s := range w.Shopping {
		names[s] = ShoppingKey
	}
	nouns := slices.Concat(w.List, w.NoteWord)
	for _, title := range titles {
		if key := strings.Join(strings.Fields(plain(title)), " "); key != "" {
			names[key] = title
			for _, n := range nouns {
				names[key+" "+n], names[n+" "+key] = title, title
			}
		}
	}
	if cmd := w.about(message, names, ""); cmd.Kind != CommandNone {
		return cmd
	}
	if len(w.Mine) > 0 && !regexp.MustCompile(`(?i)(^|\s)`+w.anyOf(w.Mine)+`\s`).MatchString(message) {
		return Command{}
	}
	// "My private … list" that there isn't one of is still about a private
	// list, so a model isn't asked to make one up.
	any := w.anyOf(nouns)
	space := `\s*`
	if w.Spaced {
		space = `\s+`
	}
	return w.about(message, nil, `(?:.+?`+space+any+`|`+any+space+`.+?|`+any+`)`)
}

// about is a request about one of names, or about any list that other
// matches, which is CommandMissing.
func (w *words) about(message string, names map[string]string, other string) Command {
	alternation := other
	byName := map[string]string{}
	if other == "" {
		all := make([]string, 0, len(names))
		for n, title := range names {
			all = append(all, n)
			// An item's own title goes before the words for a shopping list.
			if s := squash(n); byName[s] == "" || byName[s] == ShoppingKey {
				byName[s] = title
			}
		}
		sort.Strings(all)
		alternation = w.anyOf(all)
	}
	for _, k := range []struct {
		kind    CommandKind
		phrases []string
	}{{CommandShow, w.Show}, {CommandClear, w.Clear}, {CommandDelete, w.Delete}, {CommandDone, w.Done}, {CommandAdd, w.Add}} {
		for _, p := range k.phrases {
			re := w.compile(p, alternation)
			m := re.FindStringSubmatch(message)
			if m == nil {
				continue
			}
			if other != "" {
				return Command{Kind: CommandMissing}
			}
			cmd := Command{Kind: k.kind, List: byName[squash(m[re.SubexpIndex("list")])]}
			if i := re.SubexpIndex("item"); i >= 0 {
				items, refers := w.items(m[i])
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
	}
	return Command{}
}

// ShoppingTitle reports a title that names a shopping list, with or without
// the word for a list: "Groceries list", "Einkaufsliste".
func ShoppingTitle(title string) bool {
	if MentionsShopping(title) {
		return true
	}
	for _, w := range languages() {
		for _, l := range w.List {
			if MentionsShopping(title+l) || MentionsShopping(l+title) {
				return true
			}
		}
	}
	return false
}
