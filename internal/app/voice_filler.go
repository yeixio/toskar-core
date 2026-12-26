package app

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// What voice mode says when an answer has to wait on a tool (#1487, #1493):
// a few words that fit what Toskar is doing, as a person would say while
// they go and check, so the pause reads as Toskar looking it up rather than
// not hearing. Plain thinking with no tool says nothing: the thinking
// bubbles (#1334) play on their own. A tool still running a while later
// gets a "Still looking." now and then.
//
// No phrase comes back until its kind's pool is used up in the voice chat,
// and the first of a new chat is never the last one the person heard.

// The follow-up lines' timing: the first stillAfter after the tool's
// phrase, the next ones stillEvery apart. A turn says at most maxFillers.
var (
	stillAfter = 7 * time.Second
	stillEvery = 8 * time.Second
)

const maxFillers = 3

// settingVoiceFillers is the personal setting with a person's own phrases.
const settingVoiceFillers = "voice_fillers"

// fillerKind is which kind of phrase suits a tool.
func fillerKind(toolID string) string {
	group, _, _ := strings.Cut(toolID, ".")
	switch group {
	case "internet", "web", "browser", "news", "places", "maps", "flights", "weather":
		return "web"
	case "filesystem", "files", "documents", "pdf":
		return "files"
	case "spreadsheet", "svc", "linear", "knowledge", "memory", "database", "sql":
		return "data"
	case "calendar":
		return "calendar"
	case "homeassistant", "camera", "reolink", "frigate", "automations", "devices":
		return "home"
	case "email", "mail", "messages":
		return "messages"
	case "git", "github", "code", "terminal", "shell":
		return "code"
	case "image", "video", "comfyui", "speech", "music", "audio", "sonarr", "radarr", "lidarr", "jellyfin", "plex", "seerr":
		return "media"
	}
	return "other"
}

// fillersIn is lang's phrases, or English's.
func fillersIn(lang string) (string, map[string][]string) {
	base := fillerBase(lang)
	if set, ok := voiceFillers[base]; ok {
		return base, set
	}
	return "en", voiceFillers["en"]
}

func fillerBase(lang string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-")
	return base
}

// fillerPhrases is what may be said for kind in lang: the built-in ones,
// with the person's own added, or only theirs when they chose to replace
// them. Their own are said only in their language.
func fillerPhrases(own contracts.VoiceFillers, lang, kind string) []string {
	base, set := fillersIn(lang)
	list := set[kind]
	if mine := own.Phrases[kind]; len(mine) > 0 && (own.Language == "" || fillerBase(own.Language) == base) {
		if own.Replace {
			return mine
		}
		return append(append([]string(nil), list...), mine...)
	}
	return list
}

// fillerPools keeps a voice chat's phrases not yet said, by language and
// kind, and the last one said.
type fillerPools struct {
	mu    sync.Mutex
	left  map[string][]string
	last  string
	shuff func([]string)
}

// next is the next of list to say under key, never last.
func (p *fillerPools) next(key string, list []string) string {
	if len(list) == 0 {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.left == nil {
		p.left = map[string][]string{}
	}
	left := p.left[key]
	if len(left) == 0 {
		left = append([]string(nil), list...)
		if p.shuff != nil {
			p.shuff(left)
		} else {
			rand.Shuffle(len(left), func(i, j int) { left[i], left[j] = left[j], left[i] })
		}
		if len(left) > 1 && left[0] == p.last {
			left[0], left[len(left)-1] = left[len(left)-1], left[0]
		}
	}
	phrase := left[0]
	p.left[key] = left[1:]
	p.last = phrase
	return phrase
}

// lastFillers is the last phrase each person heard, so a new voice chat
// doesn't open with it.
var lastFillers sync.Map

// filler is the next thing to say for kind in lang.
func (c *voiceChat) filler(own contracts.VoiceFillers, lang, kind string) string {
	who := auth.PersonID(c.ctx)
	c.pools.mu.Lock()
	if c.pools.last == "" {
		if v, ok := lastFillers.Load(who); ok {
			c.pools.last = v.(string)
		}
	}
	c.pools.mu.Unlock()
	base, _ := fillersIn(lang)
	phrase := c.pools.next(base+"/"+kind, fillerPhrases(own, lang, kind))
	if phrase != "" {
		lastFillers.Store(who, phrase)
	}
	return phrase
}

// ownFillers is the person's own phrases, if they have any.
func (a *App) ownFillers(ctx context.Context) contracts.VoiceFillers {
	var own contracts.VoiceFillers
	if a == nil {
		return own
	}
	if raw := a.personalString(ctx, settingVoiceFillers, ""); raw != "" {
		_ = json.Unmarshal([]byte(raw), &own)
	}
	return own
}

// cleanFillers checks and tidies a person's own phrases before they're
// saved: known kinds, whole short sentences, at most 50 a kind.
func cleanFillers(in contracts.VoiceFillers) (contracts.VoiceFillers, error) {
	out := contracts.VoiceFillers{Replace: in.Replace, Language: strings.TrimSpace(in.Language), Phrases: map[string][]string{}}
	for kind, list := range in.Phrases {
		known := false
		for _, k := range fillerKinds {
			known = known || k == kind
		}
		if !known {
			return out, contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceFillers, "kind": kind}, "%s isn't a kind of phrase; the kinds are %s", kind, strings.Join(fillerKinds, ", "))
		}
		seen := map[string]bool{}
		for _, s := range list {
			s = strings.Join(strings.Fields(s), " ")
			if s == "" {
				continue
			}
			if len([]rune(s)) > 80 {
				return out, contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceFillers, "kind": kind}, "a phrase is at most 80 characters")
			}
			if !strings.ContainsAny(string([]rune(s)[len([]rune(s))-1:]), ".!?。！？") {
				s += "."
			}
			if seen[s] {
				continue
			}
			seen[s] = true
			out.Phrases[kind] = append(out.Phrases[kind], s)
		}
		if len(out.Phrases[kind]) > 50 {
			return out, contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceFillers, "kind": kind}, "at most 50 phrases a kind")
		}
	}
	return out, nil
}

// fillerLanguage is the language the answer will be in, so the filler and
// the answer are read in one voice: the chat's choice, else the language
// voice mode heard, else English.
func (c *voiceChat) fillerLanguage(ctx context.Context, text string) string {
	if lang := c.AnswerLanguage(ctx, text); lang != "" {
		return lang
	}
	if heard := voice.HeardLanguage(ctx); heard != "" {
		return heard
	}
	return "en"
}
