package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Speaking at the door (#667): an automation with Say speaks each run's
// answer through a camera's speaker, read by this computer's own voice, so
// whoever is at the door hears Toskar. The run is told its answer is
// spoken, and says nothing when there's nobody there, or in quiet hours.

// doorTalker speaks audio through a connected camera: connectors.Manager.
type doorTalker interface {
	Talk(ctx context.Context, service, device string, samples []int16, rate int) error
}

// sayAtDoor speaks answer through the automation's speaker, and returns
// what was said: empty when there was nothing to say, or it's quiet hours.
func (a *App) sayAtDoor(ctx context.Context, automation automations.Automation, answer string) (string, error) {
	return a.speakAtDoor(ctx, automation, answer, false)
}

// speakAtDoor is sayAtDoor; remembered keeps what the voice read, for the
// greeting, which is the same words each time.
// ready is called once the words are read, before they're said.
func (a *App) speakAtDoor(ctx context.Context, automation automations.Automation, answer string, remembered bool, ready ...func()) (string, error) {
	if automation.Say == nil || automations.Spoken(answer) == "" {
		return "", nil
	}
	if a.Connectors == nil {
		return "", errors.New("speaking through a camera isn't available on this computer")
	}
	// Like looking, speaking through a camera is an Admin's (#667).
	if a.People != nil && automation.PersonID != "" {
		if p, err := a.People.Get(ctx, automation.PersonID); err != nil || !p.Role.AtLeast(auth.RoleAdmin) {
			return "", errors.New("speaking through a camera needs an Admin's automation")
		}
	}
	parts, err := a.voiceParts(ctx)
	if err != nil {
		return "", err
	}
	lang := a.replyLanguage(ctx, "", automation.Prompt, automation.ResponseLanguage).Tag
	speaker := parts.Speaker
	if remembered {
		speaker = a.greetingVoice(speaker)
	}
	said, err := sayAnswer(ctx, speaker, a.Connectors, automation, answer, lang, time.Now(), ready...)
	if said != "" && a.Egress != nil {
		a.Egress.Add(ctx, egress.Connector, a.Connectors.ServiceName(automation.Say.Connector), "spoke at the door")
	}
	return said, err
}

// doorZone is the time zone automation runs in, or nil for this computer's.
func doorZone(automation automations.Automation) *time.Location {
	if automation.Schedule.TimeZone == "" {
		return nil
	}
	loc, _ := time.LoadLocation(automation.Schedule.TimeZone)
	return loc
}

// sayAnswer reads answer aloud and sends it to the speaker, unless it's
// nothing to say or quiet hours at now in the automation's time zone.
func sayAnswer(ctx context.Context, sp voice.Speaker, talk doorTalker, automation automations.Automation, answer, language string, now time.Time, ready ...func()) (string, error) {
	text := automations.Spoken(answer)
	if text == "" {
		return "", nil
	}
	if automation.Say.Quiet(now, doorZone(automation)) {
		return "", nil
	}
	samples, err := readForDoor(ctx, sp, automation, text, language)
	if err != nil {
		return "", err
	}
	// The words are ready: anything playing meanwhile, such as the thinking
	// sound, stops first.
	for _, f := range ready {
		f()
	}
	if err := talk.Talk(ctx, automation.Say.Connector, automation.Say.Device, samples, connectors.ReolinkTalkRate); err != nil {
		return "", err
	}
	return text, nil
}

// readForDoor reads text in the automation's voice, at the rate a door's
// speaker plays.
func readForDoor(ctx context.Context, sp voice.Speaker, automation automations.Automation, text, language string) ([]int16, error) {
	samples, err := sp.Speak(ctx, text, automation.Say.Voice, language)
	if err != nil && automation.Say.Voice != "" && ctx.Err() == nil {
		// The voice chosen for the door can't read now: the language's own does.
		samples, err = sp.Speak(ctx, text, "", language)
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read the answer aloud: %w", err)
	}
	return voice.Resample(samples, voice.SampleRate, connectors.ReolinkTalkRate), nil
}

// warmDoorVoice readies the voice, and for a conversation the listening,
// while the run looks at the camera and writes its greeting: started cold,
// they held Mike's greeting back about 20 s after the doorbell saw him
// (#667). What it says goes nowhere.
func warmDoorVoice(ctx context.Context, parts voice.Parts, say *automations.Say, language string) {
	var wg sync.WaitGroup
	if say.Listen && parts.Transcriber != nil {
		wg.Go(func() {
			_, _ = parts.Transcriber.Transcribe(ctx, voice.WAV(make([]int16, voice.SampleRate/2), voice.SampleRate), language)
		})
	}
	if parts.Speaker != nil {
		wg.Go(func() { _, _ = parts.Speaker.Speak(ctx, "Hello.", say.Voice, language) })
	}
	wg.Wait()
}

// warmDoor starts warmDoorVoice for an automation that speaks.
func (a *App) warmDoor(ctx context.Context, automation automations.Automation) {
	if automation.Say == nil {
		return
	}
	parts, err := a.voiceParts(ctx)
	if err != nil {
		return
	}
	lang := a.replyLanguage(ctx, "", automation.Prompt, automation.ResponseLanguage).Tag
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		warmDoorVoice(ctx, parts, automation.Say, lang)
	}()
}

// doorGreetings are what the door says the moment it sees someone, for an
// automation that talks with the visitor, by language: Mike chose to greet
// right away rather than after the run had looked at the picture and
// written a greeting, about 20 s later (#667). Someone just passing by
// hears it too.
var doorGreetings = map[string]string{
	"en": "Hello! How can I help you?",
	"es": "¡Hola! ¿En qué puedo ayudarle?",
	"fr": "Bonjour ! Comment puis-je vous aider ?",
	"de": "Hallo! Wie kann ich Ihnen helfen?",
	"it": "Salve! Come posso aiutarla?",
	"pt": "Olá! Como posso ajudar?",
	"ja": "こんにちは。ご用件をお伺いします。",
	"ko": "안녕하세요. 무엇을 도와드릴까요?",
	"zh": "您好！请问有什么可以帮您？",
	"nl": "Hallo! Waarmee kan ik u helpen?",
	"ru": "Здравствуйте! Чем могу помочь?",
	"sv": "Hej! Hur kan jag hjälpa dig?",
	"da": "Hej! Hvordan kan jeg hjælpe dig?",
	"nb": "Hei! Hvordan kan jeg hjelpe deg?",
	"no": "Hei! Hvordan kan jeg hjelpe deg?",
	"fi": "Hei! Miten voin auttaa?",
	"pl": "Dzień dobry! W czym mogę pomóc?",
	"cs": "Dobrý den! Jak vám mohu pomoci?",
	"uk": "Доброго дня! Чим можу допомогти?",
	"tr": "Merhaba! Size nasıl yardımcı olabilirim?",
	"el": "Γεια σας! Πώς μπορώ να βοηθήσω;",
	"hu": "Jó napot! Miben segíthetek?",
	"ro": "Bună ziua! Cu ce vă pot ajuta?",
	"hi": "नमस्ते! मैं आपकी क्या मदद कर सकता हूँ?",
	"ar": "مرحبًا! كيف يمكنني مساعدتك؟",
	"he": "שלום! איך אפשר לעזור?",
	"vi": "Xin chào! Tôi có thể giúp gì cho bạn?",
	"id": "Halo! Ada yang bisa saya bantu?",
	"th": "สวัสดีครับ มีอะไรให้ช่วยไหมครับ",
}

// doorGreeting is the greeting in language, or English.
func doorGreeting(language string) string {
	base, _, _ := strings.Cut(strings.ToLower(language), "-")
	if g, ok := doorGreetings[base]; ok {
		return g
	}
	return doorGreetings["en"]
}

// rememberedVoice keeps what it read, by words, language, and the voice
// that read them, so the greeting is ready at once from the second visit
// on, without the voice.
type rememberedVoice struct {
	voice.Speaker
	kept *sync.Map
	// wanted is the voice name stands for now: "" is whichever is chosen in
	// the Voice settings, which can change between visits.
	wanted func(ctx context.Context, text, name, language string) string
}

func (r rememberedVoice) key(ctx context.Context, text, name, language string) string {
	if r.wanted != nil {
		name = r.wanted(ctx, text, name, language)
	}
	return text + "\x00" + name + "\x00" + language
}

func (r rememberedVoice) Speak(ctx context.Context, text, name, language string) ([]int16, error) {
	key := r.key(ctx, text, name, language)
	if pcm, ok := r.kept.Load(key); ok {
		return pcm.([]int16), nil
	}
	var gave atomic.Bool
	pcm, err := r.Speaker.Speak(speech.NoteGaveWay(ctx, &gave), text, name, language)
	// Another voice standing in for the one chosen, such as while it can't
	// load, is said this once and not kept.
	if err == nil && !gave.Load() {
		r.kept.Store(key, pcm)
	}
	return pcm, err
}

// greetingVoice is speaker, keeping the greetings it reads.
func (a *App) greetingVoice(speaker voice.Speaker) rememberedVoice {
	return rememberedVoice{Speaker: speaker, kept: &a.doorGreetings, wanted: func(ctx context.Context, text, name, language string) string {
		if a.voiceWorker == nil {
			return name
		}
		wanted, speed := a.voiceWorker.Wanted(ctx, text, name, language)
		return fmt.Sprintf("%s@%g", wanted, speed)
	}}
}

// greetAtDoor greets whoever the door sees at once, then talks with them,
// for an automation that talks with the visitor: the run doesn't look at
// the picture or write a greeting first. ok is false when it didn't greet,
// in quiet hours, and the run goes on as usual.
func (a *App) greetAtDoor(ctx context.Context, automation automations.Automation, modelID string) (out automations.Execution, ok bool, err error) {
	lang := a.replyLanguage(ctx, "", automation.Prompt, automation.ResponseLanguage).Tag
	// The greeting is usually kept from an earlier visit, so nothing else
	// has loaded what the conversation needs: the model loads from now, and
	// the voice and listening while the greeting plays. Otherwise the
	// visitor's first answer waited for all three.
	if !automation.Say.Quiet(time.Now(), doorZone(automation)) {
		_, _ = a.warmChat(ctx, contracts.ModelWarmRequest{ModelID: modelID})
	}
	said, err := a.speakAtDoor(ctx, automation, doorGreeting(lang), true, func() { a.warmDoor(ctx, automation) })
	if err != nil {
		return out, true, doorFailed("couldn't say the answer at the door", err)
	}
	if said == "" {
		return out, false, nil
	}
	out = automations.Execution{ModelID: modelID,
		Acted: []string{automations.Action{Tool: automation.Say.Connector + ".say", Args: map[string]string{"text": said}}.Describe()}}
	visit, err := a.talkAtDoor(ctx, automation, modelID, said)
	out.Urgent = visit.Urgent
	switch {
	case visit.Text != "" && err != nil:
		out.Text = visit.Text + "\n\n" + conversationStopped(lang, err)
	case visit.Text != "":
		out.Text = visit.Text
	case err != nil:
		return out, true, doorFailed("couldn't hear the visitor", err)
	default:
		out.Text = locale.T(lang, "automations:door.nobodyAnswered", nil)
	}
	return out, true, nil
}
