package lists

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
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

// MentionsPrivate reports a message with the word private in any of the
// app's languages, without which ParsePrivate finds nothing.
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
	for _, w := range languages() {
		marked := privateWords()[w.code]
		if marked == nil || !marked.MatchString(message) {
			continue
		}
		if cmd := w.private(message, marked, titles); cmd.Kind != CommandNone {
			cmd.Language = w.code
			return cmd
		}
	}
	return Command{}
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
