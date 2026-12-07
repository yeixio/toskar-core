package replylang

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Modes of the assistant language setting (assistant_language_mode).
const (
	// ModeAuto answers in the language the person writes in: the message's,
	// or the conversation's when a message is too short to tell. The default.
	ModeAuto = "auto"
	// ModeApp answers in the App language.
	ModeApp = "app"
	// ModeLanguage answers in the assistant_language setting.
	ModeLanguage = "language"
)

// Where a decision came from, for traces and tests.
const (
	FromRequest = "request"
	FromMessage = "message"
	// FromSpeech is the language the person spoke in, as speech to text
	// heard it with confidence (#1322).
	FromSpeech       = "speech"
	FromConversation = "conversation"
	FromSetting      = "setting"
	FromApp          = "app"
	FromSystem       = "system"
	FromDefault      = "default"
)

// Input is what the answer's language is decided from.
type Input struct {
	Mode string
	// Setting is assistant_language, used with ModeLanguage.
	Setting string
	// App is the App language (ui_locale), or "" for the system's.
	App string
	// System is this computer's language, or "".
	System string
	// Message is the person's message this turn.
	Message string
	// History is the person's earlier messages in the conversation, oldest first.
	History []string
	// Spoken is the language the message was spoken in, when speech to text
	// was confident of it, such as es (#1322). A word or two said aloud,
	// such as "¿Hola?", is too short to tell from its text.
	Spoken string
	// Voice is a turn spoken aloud in voice mode, on a watch or in a car,
	// where a short turn is easily misheard (#1494): it never switches the
	// language, and a longer one in another language is asked about first.
	Voice bool
	// Speakable, for an answer read aloud, says whether this computer has
	// a voice for a language. A language it can't read is passed over for
	// the next choice, and the decision says which it was (#1405); nil
	// takes any language.
	Speakable func(tag string) bool
	// Offer, with Speakable, is what would add a voice for a language it
	// can't read, such as "Kitten TTS in Settings › Voice", or "".
	Offer func(tag string) string
}

// Decision is the language to answer in, as a BCP 47 tag, and why.
type Decision struct {
	Tag    string
	Source string
	// Unspoken is the language the answer would have been in, had this
	// computer a voice to read it aloud (#1405); "" when it has.
	Unspoken string
	// Offer is what would add that voice, or "".
	Offer string
	// Asked is the language a spoken turn sounded like, when it differs
	// from the person's usual one (#1494): the answer stays in Tag and
	// asks whether to switch. A yes, or another turn in it, switches.
	Asked string
}

// ValidMode reports a known assistant_language_mode; "" is the default.
func ValidMode(mode string) bool {
	return mode == "" || mode == ModeAuto || mode == ModeApp || mode == ModeLanguage
}

// Resolve decides the language to answer in (spec §11): a language the
// message asks for always wins. Then, by mode, the language the person
// writes or speaks in (Auto), the chosen language, or the App language; then this
// computer's language; then English.
func Resolve(in Input) Decision {
	d := resolve(in)
	if in.Speakable == nil || in.Speakable(d.Tag) {
		return d
	}
	// No voice reads it here: the next language that has one, saying why.
	unspoken := d.Tag
	for _, next := range []Decision{
		{Tag: canonical(in.Setting), Source: FromSetting},
		{Tag: canonical(in.App), Source: FromApp},
		{Tag: canonical(in.System), Source: FromSystem},
	} {
		if next.Tag == "" || next.Tag == unspoken || pseudo(next.Tag) || (next.Source == FromSetting && in.Mode != ModeLanguage) {
			continue
		}
		if in.Speakable(next.Tag) {
			d = next
			break
		}
	}
	if d.Tag == unspoken {
		d = Decision{Tag: "en", Source: FromDefault}
	}
	d.Unspoken = unspoken
	if in.Offer != nil {
		d.Offer = in.Offer(unspoken)
	}
	return d
}

func resolve(in Input) Decision {
	if tag, ok := Requested(in.Message); ok {
		return Decision{Tag: tag, Source: FromRequest}
	}
	// Said aloud, "speak Spanish" holds for the rest of the conversation,
	// until another request (#1494).
	if tag, ok := stickyRequest(in.History); ok && in.Voice {
		return Decision{Tag: tag, Source: FromRequest}
	}
	if in.Voice && in.Mode != ModeLanguage && in.Mode != ModeApp {
		return resolveSpoken(in)
	}
	switch in.Mode {
	case ModeLanguage:
		if tag := canonical(in.Setting); tag != "" {
			return Decision{Tag: tag, Source: FromSetting}
		}
	case ModeApp:
		// Below.
	default:
		if tag, ok := Detect(in.Message); ok {
			return Decision{Tag: tag, Source: FromMessage}
		}
		if tag := canonical(in.Spoken); tag != "" {
			return Decision{Tag: tag, Source: FromSpeech}
		}
		// The conversation's recent messages, newest first.
		for i := len(in.History) - 1; i >= 0 && i >= len(in.History)-6; i-- {
			if tag, ok := Detect(in.History[i]); ok {
				return Decision{Tag: tag, Source: FromConversation}
			}
		}
	}
	if tag := canonical(in.App); tag != "" && !pseudo(tag) {
		return Decision{Tag: tag, Source: FromApp}
	}
	if tag := canonical(in.System); tag != "" {
		return Decision{Tag: tag, Source: FromSystem}
	}
	return Decision{Tag: "en", Source: FromDefault}
}

// resolveSpoken decides a spoken turn in Auto (#1494). A short turn, such
// as "ok" or "sí", never switches: it keeps the conversation's language, or
// the person's. A longer one in another language is answered in the usual
// one, which asks whether to switch; a yes to that, or a second such turn
// straight after, switches.
func resolveSpoken(in Input) Decision {
	usual, pending := usualLanguage(in)
	heard := ""
	source := FromMessage
	if long(in.Message) {
		var ok bool
		if heard, ok = Detect(in.Message); !ok {
			heard, source = canonical(in.Spoken), FromSpeech
		}
	}
	switch {
	case heard != "" && (usual.Tag == "" || sameLanguage(heard, usual.Tag)):
		return Decision{Tag: heard, Source: source}
	case heard != "" && pending != "" && sameLanguage(heard, pending):
		return Decision{Tag: heard, Source: source}
	case heard != "":
		usual.Asked = heard
		return usual
	case pending != "" && yes(in.Message):
		return Decision{Tag: pending, Source: FromConversation}
	case usual.Tag != "":
		return usual
	}
	return Decision{Tag: "en", Source: FromDefault}
}

// usualLanguage is the person's language before this turn, from the App
// language (or this computer's) and the conversation, oldest first: a
// longer turn in another language is pending until a yes or a second such
// turn makes it the usual one. pending is a switch the last turn asked
// about, or "".
func usualLanguage(in Input) (usual Decision, pending string) {
	if tag := canonical(in.App); tag != "" && !pseudo(tag) {
		usual = Decision{Tag: tag, Source: FromApp}
	} else if tag := canonical(in.System); tag != "" {
		usual = Decision{Tag: tag, Source: FromSystem}
	}
	for _, m := range in.History {
		was := pending
		pending = ""
		tag, ok := Detect(m)
		switch {
		case was != "" && yes(m):
			usual = Decision{Tag: was, Source: FromConversation}
		case !ok:
		case usual.Tag == "" || sameLanguage(tag, usual.Tag):
			usual = Decision{Tag: tag, Source: FromConversation}
		case !long(m):
		case was != "" && sameLanguage(tag, was):
			usual = Decision{Tag: tag, Source: FromConversation}
		default:
			pending = tag
		}
	}
	return usual, pending
}

// Asked is the language the conversation's last turn sounded like, when
// the answer asked whether to switch to it (#1494), or "".
func Asked(in Input) string {
	if !in.Voice || in.Mode == ModeLanguage || in.Mode == ModeApp {
		return ""
	}
	if _, ok := stickyRequest(in.History); ok {
		return ""
	}
	_, pending := usualLanguage(in)
	return pending
}

// stickyRequest is the language the conversation's latest request asked
// for, such as "speak Spanish", or ok false. Asking for a translation is
// a one-off and isn't kept.
func stickyRequest(history []string) (string, bool) {
	for i := len(history) - 1; i >= 0; i-- {
		if oneOff.MatchString(history[i]) {
			continue
		}
		if tag, ok := Requested(history[i]); ok {
			return tag, true
		}
	}
	return "", false
}

var oneOff = regexp.MustCompile(`(?i)translat|übersetz|tradu|翻訳|翻译|翻譯|번역`)

// long is a turn with enough words to trust the language it was heard
// in: five words, or ten letters in a language written without spaces.
func long(text string) bool {
	if len(strings.Fields(text)) >= 5 {
		return true
	}
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return len(strings.Fields(text)) < 3 && letters >= 10
}

// yes is a short yes, in the languages of the app.
func yes(text string) bool {
	t := strings.ToLower(strings.Trim(strings.TrimSpace(text), ".!?¡¿,。！？ "))
	for _, prefix := range []string{"no", "nein", "non", "nee", "não", "nie", "いいえ", "아니", "不"} {
		if t == prefix || strings.HasPrefix(t, prefix+" ") || strings.HasPrefix(t, prefix+",") {
			return false
		}
	}
	for _, w := range strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch w {
		case "yes", "yeah", "yep", "sure", "please", "sí", "si", "claro", "ja", "jawohl", "gerne", "oui", "volontiers",
			"sim", "certo", "tak", "evet", "da", "はい", "ええ", "네", "예", "응", "是", "是的", "好", "对", "對":
			return true
		}
	}
	return false
}

func sameLanguage(a, b string) bool {
	ba, _ := language.Make(a).Base()
	bb, _ := language.Make(b).Base()
	return ba == bb
}

func canonical(tag string) string {
	tag = strings.ReplaceAll(strings.TrimSpace(tag), "_", "-")
	if tag == "" {
		return ""
	}
	t, err := language.Parse(tag)
	if err != nil {
		return ""
	}
	return t.String()
}

// pseudo is a pseudo-locale (en-XA, ar-XB), which answers in English.
func pseudo(tag string) bool {
	return strings.EqualFold(tag, "en-XA") || strings.EqualFold(tag, "ar-XB")
}

// Name is a language's name in English, such as "German" for de and
// "Traditional Chinese" for zh-Hant, for instructions to a model.
func Name(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return tag
	}
	if name := display.English.Tags().Name(t); name != "" {
		return name
	}
	return tag
}

// Instruction is the line that tells a model which language to answer in.
func (d Decision) Instruction() string {
	line := "Write your reply in " + Name(d.Tag) + ", whatever language the question, sources, or earlier messages are in. " +
		"Keep code, commands, file names, and quoted text as they are."
	if d.Source != FromRequest && d.Source != FromSetting {
		// Never "I can't switch languages" (#1494): Toskar can, and a
		// request it didn't catch still gets its way.
		line += " If this message asks you to use another language from now on, never say you can't: reply in that language instead."
	}
	if d.Unspoken != "" {
		// The person hears the answer, and this computer has no voice for
		// their language (#1405): say so once, so the switch isn't a mystery.
		line += " Your reply is read aloud, and there is no voice here for " + Name(d.Unspoken) +
			", so start with one short sentence, in " + Name(d.Tag) + ", saying you can't speak " + Name(d.Unspoken) + " aloud yet"
		if d.Offer != "" {
			line += " and that " + d.Offer + " would add a voice for it"
		}
		line += "."
	}
	if d.Asked != "" && d.Asked != d.Tag {
		// The turn sounded like another language (#1494): don't switch on
		// a guess, ask.
		line += " The person's last words sounded like " + Name(d.Asked) + ", which may be a mishearing. Answer them in " + Name(d.Tag) +
			", then ask in one short sentence, in " + Name(d.Tag) + ", whether they want to switch to " + Name(d.Asked) + "."
	}
	return line
}
