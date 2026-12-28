package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/replylang"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Talking with a visitor (#667): after the first words, an automation whose
// Say listens hears the visitor through the doorbell's microphone, answers
// through its speaker, and takes turns until it knows who came and why, or
// they leave. It doesn't listen while it speaks, since the microphone hears
// the speaker. The visit is then summed up for the people who live there,
// as the run's result, which the app notifies them with.

// thinking plays the thinking sound through the door's speaker while the
// visitor waits for an answer (#1334): after thinkAfter, then every
// thinkEvery, until the returned stop, which waits for a chime already
// playing to end, so the answer never talks over it. The door doesn't
// listen meanwhile, so the chime is never heard as the visitor. Quiet
// hours, or a zero thinkAfter, leave it out.
func (v *doorVisit) thinking(ctx context.Context) (stop func()) {
	if v.thinkAfter <= 0 || v.automation.Say == nil || v.automation.Say.NoThinkingSound || v.quiet() {
		return func() {}
	}
	every := v.thinkEvery
	if every <= 0 {
		every = voice.ThinkingGap
	}
	chime := v.chime
	if len(chime) == 0 {
		chime = voice.ThinkingSound(connectors.ReolinkTalkRate)
	}
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		wait := time.NewTimer(v.thinkAfter)
		defer wait.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ctx.Done():
				return
			case <-wait.C:
			}
			// Played whole, even when stopped meanwhile: a cut-off chime
			// sounds like a fault.
			if err := v.talk.Talk(context.WithoutCancel(ctx), v.automation.Say.Connector, v.automation.Say.Device, chime, connectors.ReolinkTalkRate); err != nil {
				return
			}
			wait.Reset(every)
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			<-done
		})
	}
}

// quiet reports the automation's quiet hours now.
func (v *doorVisit) quiet() bool {
	now := time.Now
	if v.now != nil {
		now = v.now
	}
	return v.automation.Say.Quiet(now(), doorZone(v.automation))
}

// doorEar hears a camera's microphone: connectors.Manager.
type doorEar interface {
	Listen(ctx context.Context, service, device string) (*connectors.Hearing, error)
}

// doorLine is one thing said in a visit.
type doorLine struct {
	Visitor bool
	Text    string
}

// doorVisit is one conversation at the door.
type doorVisit struct {
	ear        doorEar
	talk       doorTalker
	parts      voice.Parts
	automation automations.Automation
	// chime is the thinking sound, or nil for the bubbles.
	chime []int16
	// lang is the household's language, which the greeting is in.
	lang string
	// spoken is the language the visitor speaks, once heard with
	// confidence (#1322).
	spoken string
	// reply answers what the visitor just said, given the visit so far. It
	// calls written with the answer so far as it's written, when it may be
	// said before it's whole.
	reply func(ctx context.Context, lines []doorLine, written func(soFar string)) (string, error)
	now   func() time.Time

	// wait is how long the visitor has to start talking; longest is the
	// longest turn heard; echo is how long after speaking the door isn't
	// heard, while its own words may still be playing.
	wait, longest, echo time.Duration
	// thinkAfter is how long the visitor waits for an answer before the
	// thinking sound plays, and thinkEvery how often it plays again; zero
	// thinkAfter is no thinking sound (#1334).
	thinkAfter, thinkEvery time.Duration
	// grace is how long the door still listens after it said goodbye, in
	// case the visitor has more to say: a visit ended too quickly for Mike
	// (#667). The hub's person signal is a pulse of a few seconds, not
	// whether someone is still there, so it can't tell when they've left.
	grace time.Duration
	// turns finds when the visitor talks, learning the street's noise over
	// the visit.
	turns *voice.Turns

	// present says whether the camera sees someone now, or nil when it
	// can't tell. While it does, the door keeps listening past wait: a
	// visitor who is still there hasn't left, however long they take to
	// answer (Mike, 2026-12-13). The hub's person signal can drop for a
	// few seconds while someone stands still, so they count as there for
	// linger after the camera last saw them.
	present func(ctx context.Context) (bool, error)
	linger  time.Duration
	// seen is when the camera last saw someone, in Unix nanoseconds.
	seen atomic.Int64
	// timed is told how long each part of an answer took; nil isn't.
	timed func(doorTiming)
	// gotSound is whether the camera sent any sound at all, even silence.
	gotSound bool
}

// doorTiming is where the visitor's wait for one answer went: making out
// what they said, writing the answer's first sentence, and reading that
// aloud. Turn is how long they were heard, which is longer than they talked
// when the street kept their turn going; Said is saying the answer through
// the camera, start to end.
type doorTiming struct {
	Turn, Heard, Answered, Read, Said time.Duration
}

// doorSeenPoll is how often a visit asks the camera whether it still sees
// someone; tests shorten it. doorLinger is how long they count as there
// once it doesn't.
var doorSeenPoll = time.Second

const doorLinger = 10 * time.Second

// watchPresence asks the camera whether it still sees someone, every
// doorSeenPoll, until ctx ends. The visitor was just seen: that's what
// started the visit.
func (v *doorVisit) watchPresence(ctx context.Context) {
	v.seen.Store(v.now().UnixNano())
	if v.present == nil {
		return
	}
	go func() {
		t := time.NewTicker(doorSeenPoll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			ask, cancel := context.WithTimeout(ctx, 3*time.Second)
			there, err := v.present(ask)
			cancel()
			if err == nil && there {
				v.seen.Store(v.now().UnixNano())
			}
		}
	}()
}

// stillThere is whether the camera saw someone within linger: only when it
// can tell. A door that can't tell ends a silent visit after wait, as
// before.
func (v *doorVisit) stillThere() bool {
	if v.present == nil {
		return false
	}
	linger := v.linger
	if linger <= 0 {
		linger = doorLinger
	}
	return v.now().Sub(time.Unix(0, v.seen.Load())) < linger
}

// doneMark ends the visit: the model adds it to its goodbye.
const doneMark = "[done]"

var doneMarkRe = regexp.MustCompile(`(?i)\[done\]`)

// errNoOneThere is a door that heard nothing: the visitor left or didn't
// answer, which ends the visit.
var errNoOneThere = errors.New("nobody answered")

// errNoSound is a camera that sent no sound at all, not even silence, as one
// with its audio turned off does: the visitor may well have answered (#1501).
var errNoSound = errors.New("the camera sends no sound; turn on its audio in the Reolink app")

func (v *doorVisit) run(ctx context.Context, greeting string) ([]doorLine, error) {
	if v.now == nil {
		v.now = time.Now
	}
	connector := v.automation.Say.Connector
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h, err := v.ear.Listen(ctx, connector, v.automation.Say.Device)
	if err != nil {
		return []doorLine{{Text: greeting}}, err
	}
	lines := []doorLine{{Text: greeting}}
	v.watchPresence(ctx)
	// The greeting may still be playing as listening starts.
	v.drain(ctx, h, v.echo)
	wait := v.wait
	for turn := 0; turn < automations.MaxVisitTurns; turn++ {
		samples, err := v.hear(ctx, h, wait)
		if errors.Is(err, errNoOneThere) {
			return lines, nil
		}
		if err != nil {
			return lines, err
		}
		var took doorTiming
		began := time.Now()
		heard, spoken, err := v.listen(ctx, voice.WAV(samples, connectors.ReolinkListenRate))
		if err != nil {
			return lines, fmt.Errorf("couldn't make out what the visitor said: %w", err)
		}
		if spoken != "" {
			// Answer the visitor in the language they speak (#1322).
			v.spoken = spoken
		}
		heard = strings.TrimSpace(heard)
		if heard == "" {
			continue
		}
		lines = append(lines, doorLine{Visitor: true, Text: heard})
		took.Heard = time.Since(began)
		took.Turn = time.Duration(len(samples)) * time.Second / connectors.ReolinkListenRate
		said, done, err := v.answer(voice.WithHeardLanguage(ctx, v.spoken), lines, &took)
		if said != "" {
			if v.timed != nil {
				v.timed(took)
			}
			lines = append(lines, doorLine{Text: said})
		}
		if err != nil {
			return lines, err
		}
		if said == "" || (done && v.grace <= 0) {
			return lines, nil
		}
		wait = v.wait
		if done {
			// Goodbye said: the visit ends unless they speak again.
			wait = v.grace
		}
		v.drain(ctx, h, v.echo)
	}
	return lines, nil
}

// answer writes the answer to what the visitor just said, and says it. Its
// first sentence is said as soon as it's written, and the rest is read
// while that plays: the whole answer written and read first was seconds
// more of silence. done is whether the answer ends the visit.
func (v *doorVisit) answer(ctx context.Context, lines []doorLine, took *doorTiming) (said string, done bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopThinking := v.thinking(ctx)
	defer stopThinking()
	began := time.Now()
	lap := func() time.Duration {
		d := time.Since(began)
		began = time.Now()
		return d
	}
	type piece struct {
		text    string
		samples []int16
	}
	texts, read := make(chan string, 2), make(chan piece, 2)
	var readErr, sayErr error
	// The voice reads a piece while the one before it plays.
	go func() {
		defer close(read)
		for text := range texts {
			if readErr != nil || ctx.Err() != nil {
				continue
			}
			text = automations.Spoken(text)
			if text == "" || v.quiet() {
				continue
			}
			samples, err := readForDoor(ctx, v.parts.Speaker, v.automation, text, v.speaking())
			if err != nil {
				readErr = err
				cancel()
				continue
			}
			read <- piece{text, samples}
		}
	}()
	var spoken []string
	quiet := make(chan struct{})
	go func() {
		defer close(quiet)
		for p := range read {
			if sayErr != nil {
				continue
			}
			if len(spoken) == 0 {
				took.Read = lap()
				stopThinking()
			}
			if err := v.talk.Talk(ctx, v.automation.Say.Connector, v.automation.Say.Device, p.samples, connectors.ReolinkTalkRate); err != nil {
				sayErr = err
				cancel()
				continue
			}
			spoken = append(spoken, p.text)
		}
	}()

	// In any case, such as [Done], the mark is never said aloud (#1339).
	first := ""
	start := func(text string) {
		first = text
		took.Answered = lap()
		texts <- doneMarkRe.ReplaceAllString(text, "")
	}
	answer, err := v.reply(ctx, lines, func(soFar string) {
		if first != "" {
			return
		}
		if text, ok := voice.FirstSentence(soFar); ok {
			start(text)
		}
	})
	if err == nil {
		rest := answer
		if first == "" {
			if text, ok := voice.FirstSentence(answer); ok {
				start(text)
			} else {
				start(answer)
			}
		}
		// An answer that changed after its first sentence was said keeps to
		// what was said.
		rest, same := strings.CutPrefix(rest, first)
		if rest = strings.TrimSpace(doneMarkRe.ReplaceAllString(rest, "")); same && rest != "" {
			texts <- rest
		}
	}
	close(texts)
	<-quiet
	took.Said = lap()
	// What stopped the voice also stopped the answer, so it's the reason.
	switch {
	case sayErr != nil:
		err = sayErr
	case readErr != nil:
		err = readErr
	}
	return strings.Join(spoken, " "), doneMarkRe.MatchString(answer), err
}

// hear waits for the visitor to talk and returns what they said, as 16-bit
// samples at ReolinkListenRate, once they stop.
// doorTurns hears when a visitor starts and stops talking. A Reolink
// doorbell's microphone is quiet: measured on Mike's (#667), someone talking
// at the door is about -34 dBFS, 20 ms frames mostly 0.02 to 0.05 of full
// scale, over a background near -65 dBFS. Threshold 0.8, a floor of 0.048,
// heard almost none of it, and the visit ended before the visitor had been
// heard; 0.2 is a floor of 0.012, about 20 dB above that background, and
// a noisier street still raises it, to four times its own level.
func doorTurns() *voice.Turns {
	return voice.NewTurns(voice.TurnDetection{Type: "server_vad", Threshold: 0.2, PrefixPaddingMs: 300, SilenceDurationMs: 800}).FollowVoice()
}

func (v *doorVisit) hear(ctx context.Context, h *connectors.Hearing, wait time.Duration) ([]int16, error) {
	turns := v.turns
	if turns == nil {
		turns = doorTurns()
		v.turns = turns
	}
	// A third of a second before they start, so the first word is whole.
	prefix := connectors.ReolinkListenRate * 3 / 10
	var heard []int16
	speaking := turns.Speaking()
	// A pause that sounds unfinished keeps listening a little (#1403):
	// judged is Smart Turn's answer, and hold ends the turn when no more
	// words come.
	var judged chan bool
	var hold <-chan time.Time
	start := time.NewTimer(wait)
	defer start.Stop()
	longest := time.NewTimer(wait + v.longest)
	defer longest.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-start.C:
			if !speaking {
				if !v.gotSound {
					// However long they stay, they won't be heard.
					return nil, errNoSound
				}
				if v.stillThere() {
					// Someone's still there: keep listening for them.
					start.Reset(doorSeenPoll)
					longest.Reset(doorSeenPoll + v.longest)
					continue
				}
				return nil, errNoOneThere
			}
		case <-longest.C:
			if speaking || judged != nil || hold != nil {
				return heard, nil
			}
			if v.stillThere() {
				longest.Reset(doorSeenPoll + v.longest)
				continue
			}
			return nil, errNoOneThere
		case unfinished := <-judged:
			judged = nil
			if !unfinished {
				return heard, nil
			}
			hold = time.After(voice.UnfinishedWait)
		case <-hold:
			return heard, nil
		case chunk, ok := <-h.Audio:
			if !ok {
				if err := h.Err(); err != nil {
					return nil, err
				}
				if !v.gotSound {
					return nil, errNoSound
				}
				return nil, errors.New("the door stopped being heard")
			}
			v.gotSound = true
			heard = append(heard, chunk...)
			started, stopped := turns.Feed(voice.Resample(chunk, connectors.ReolinkListenRate, voice.SampleRate))
			if started && (judged != nil || hold != nil) {
				// More words: the turn goes on.
				judged, hold = nil, nil
			} else if started && !speaking {
				speaking = true
				longest.Reset(v.longest)
			}
			if !speaking && len(heard) > prefix {
				heard = append(heard[:0], heard[len(heard)-prefix:]...)
			}
			if speaking && stopped {
				if v.parts.Judge == nil {
					return heard, nil
				}
				judged = make(chan bool, 1)
				go func(c chan bool, audio []int16) {
					c <- voice.SoundsUnfinished(ctx, v.parts.Judge, audio)
				}(judged, voice.Resample(append([]int16(nil), heard...), connectors.ReolinkListenRate, voice.SampleRate))
			}
		}
	}
}

// drain lets go of what the door heard, and hears for d more without
// keeping it: the door's own words, coming back through its microphone.
func (v *doorVisit) drain(ctx context.Context, h *connectors.Hearing, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			return
		case _, ok := <-h.Audio:
			if !ok {
				return
			}
			v.gotSound = true
		}
	}
}

// doorGrace is how long the door listens after saying goodbye.
const doorGrace = 60 * time.Second

// doorTalkStyle is how Toskar talks with a visitor.
const doorTalkStyle = `You're talking with a visitor outside the home you look after, through a camera's speaker; they answer through its microphone. You already greeted them. Find out, politely and briefly, who they are and what they need, one question at a time. Never say whether anyone is home, never offer to open the door or let anyone in, and say nothing about the people who live here. If it's a delivery, ask them to leave it at the door. Call them by a name only once they've said it's theirs: a name they mention may be someone else's, such as who sent a package. If they say something threatening or alarming, even as a joke, such as that they're a burglar, be a calm, polite house sitter: don't lecture them, argue, or call it inappropriate, and don't help with it. Say you'll let the people who live here know, and ask what brings them by. Keep each reply to one or two short sentences, with no formatting. When you know who they are and what they want, or they say goodbye or leave, thank them, say you'll pass the message on, and end that reply with ` + doneMark + `.`

// urgentMark starts a summary the people who live there should see at once.
const urgentMark = "[urgent]"

var urgentMarkRe = regexp.MustCompile(`(?i)\[urgent\]:?`)

// doorSummaryStyle is how the visit is told to the people who live there.
const doorSummaryStyle = `Below is a conversation outside a home, through a camera, between the house's assistant and a visitor. Write a short note for the people who live there: who came, what they wanted, and anything they should do, in at most three short sentences. Say only what the visitor said in the conversation. You heard them and saw nothing: never describe what anyone looks like or is doing, and never add a person, an animal, or an event the conversation doesn't mention. If the visitor didn't say who they are or why they came, say so. A name the visitor mentions may be someone else's, such as who sent a package: say whose it is as they did. If the visitor threatened someone or the home, even as a joke, or said someone is in danger or needs help, start the note with ` + urgentMark + ` and quote their words; otherwise never write that. It's read as a phone notification: plain sentences, with no headings, lists, bold, or notes about yourself, this conversation, or how you were set up.`

// summaryPlace names the camera, by the name its owner gave it, so the note
// doesn't call a driveway the front door (#1502).
func summaryPlace(camera string) string {
	if camera == "" {
		return " Don't say where it was."
	}
	return fmt.Sprintf(" The camera is called %q: if you say where it was, use that name, not another place.", camera)
}

// doorVisited is a visit's result: Text is the visit summed up, then what
// was said, or "" when nobody answered. Urgent is a visitor who threatened
// someone or needs help.
type doorVisited struct {
	Text   string
	Urgent bool
}

// talkAtDoor talks with the visitor an automation greeted, and returns the
// run's result.
func (a *App) talkAtDoor(ctx context.Context, automation automations.Automation, modelID, greeting string) (doorVisited, error) {
	var out doorVisited
	if a.Connectors == nil {
		return out, errors.New("hearing a camera isn't available on this computer")
	}
	parts, err := a.voiceParts(ctx)
	if err != nil {
		return out, err
	}
	lang := a.replyLanguage(ctx, "", automation.Prompt, automation.ResponseLanguage).Tag
	// One visit is at most a few minutes.
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	v := &doorVisit{ear: a.Connectors, talk: a.Connectors, parts: parts, automation: automation, lang: lang,
		reply: func(ctx context.Context, lines []doorLine, written func(string)) (string, error) {
			return a.doorReply(ctx, automation, modelID, doorTalkStyle, lines, written)
		},
		wait: 10 * time.Second, longest: 30 * time.Second, echo: time.Second, grace: doorGrace,
		present: func(ctx context.Context) (bool, error) {
			return a.Connectors.SeesSomeone(ctx, automation.Say.Connector, automation.Say.Device)
		},
		thinkAfter: voice.ThinkingDelay,
		timed: func(t doorTiming) {
			if a.Logger != nil {
				a.Logger.InfoContext(ctx, "answered a visitor", "automation_id", automation.ID, "model_id", modelID,
					"turn_ms", t.Turn.Milliseconds(), "heard_ms", t.Heard.Milliseconds(), "answered_ms", t.Answered.Milliseconds(),
					"read_ms", t.Read.Milliseconds(), "said_ms", t.Said.Milliseconds())
			}
		},
		// The automation's owner's own thinking sound, when they have one (#1484).
		chime: a.thinkingChime(automation.PersonID, connectors.ReolinkTalkRate)}
	lines, err := v.run(ctx, greeting)
	if a.Egress != nil {
		a.Egress.Add(ctx, egress.Connector, a.Connectors.ServiceName(automation.Say.Connector), "heard the door")
	}
	if len(lines) < 2 {
		if errors.Is(err, errNoSound) {
			out.Text = noSound(lang, a.cameraName(ctx, automation))
			return out, nil
		}
		// Nobody answered: the greeting is the result, as before.
		return out, err
	}
	summary, sumErr := a.doorAnswer(context.WithoutCancel(ctx), automation, modelID,
		doorSummaryStyle+summaryPlace(a.cameraName(ctx, automation))+summaryLanguage(lang, v.spoken), nil, transcript(lines, "en"))
	if sumErr != nil {
		summary = ""
	}
	summary, out.Urgent = splitUrgent(lang, plainSummary(summary))
	out.Text = strings.TrimSpace(summary + "\n\n" + transcript(lines, lang))
	return out, err
}

// cameraName is the camera's own name, such as Driveway 360, or "" when it
// doesn't say.
func (a *App) cameraName(ctx context.Context, automation automations.Automation) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.Connectors.CameraName(ctx, automation.Say.Connector, automation.Say.Device)
}

// noSound tells the owner somebody came and couldn't be heard, with what to
// do about it (#1501).
func noSound(lang, camera string) string {
	if camera == "" {
		return locale.T(lang, "automations:door.noSoundUnnamed", nil)
	}
	return locale.T(lang, "automations:door.noSound", map[string]any{"camera": camera})
}

// splitUrgent takes the summary's urgent mark out, and says it's urgent in
// words, in lang, instead.
func splitUrgent(lang, summary string) (string, bool) {
	if !urgentMarkRe.MatchString(summary) {
		return summary, false
	}
	summary = strings.Join(strings.Fields(urgentMarkRe.ReplaceAllString(summary, " ")), " ")
	return locale.T(lang, "automations:door.urgent", map[string]any{"note": summary}), true
}

// summaryLanguage tells the summary to use the household's language, and to
// say which one the visitor spoke when it was another (#1322): answer in
// theirs, notify in mine.
func summaryLanguage(household, visitor string) string {
	if household == "" || household == "auto" {
		household = "en"
	}
	line := " Write the note in " + replylang.Name(household) + "."
	if visitor != "" && base(visitor) != base(household) {
		line += " The visitor spoke " + replylang.Name(visitor) + "; say so in the note."
	}
	return line
}

var (
	listMarkRe = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+`)
	inlineMark = regexp.MustCompile("[*_`#]+")
)

// plainSummary is the summary as a phone notification shows it: plain
// sentences on one line. A small model wrote headings, bold, a list, and a
// note about its own settings, for Mike's first visit (#667).
func plainSummary(summary string) string {
	var out []string
	for _, line := range strings.Split(summary, "\n") {
		line = inlineMark.ReplaceAllString(listMarkRe.ReplaceAllString(line, ""), "")
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "(note") || strings.HasPrefix(lower, "note:") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, " ")
}

// transcript is the visit, a line each, labelled in lang (#1340).
func transcript(lines []doorLine, lang string) string {
	var b strings.Builder
	you, visitor := locale.T(lang, "automations:door.you", nil), locale.T(lang, "automations:door.visitor", nil)
	for _, l := range lines {
		who := you
		if l.Visitor {
			who = visitor
		}
		fmt.Fprintf(&b, "%s: %s\n", who, l.Text)
	}
	return strings.TrimSpace(b.String())
}

// doorAnswer asks the run's model, with the automation's profile and no
// tools or memories: the visitor's last words with the visit before them,
// or, with no lines, message alone.
func (a *App) doorAnswer(ctx context.Context, automation automations.Automation, modelID, style string, lines []doorLine, message ...string) (string, error) {
	return a.doorReply(ctx, automation, modelID, style, lines, nil, message...)
}

// doorReply is doorAnswer, calling written, when it isn't nil, with the
// answer so far as it's written. A profile that enforces its topic gives it
// only once checked.
func (a *App) doorReply(ctx context.Context, automation automations.Automation, modelID, style string, lines []doorLine, written func(string), message ...string) (string, error) {
	var history []pluginapi.ChatMessage
	msg := strings.Join(message, "\n")
	if len(lines) > 0 {
		for _, l := range lines[:len(lines)-1] {
			role := "assistant"
			if l.Visitor {
				role = "user"
			}
			history = append(history, pluginapi.ChatMessage{Role: role, Content: l.Text})
		}
		msg = lines[len(lines)-1].Text
	}
	ctx = turnopts.With(ctx, &turnopts.Options{History: history, System: style, FixedProfile: true, Tools: []string{}, ReadOnlyTools: true, AnswerCheckOnly: true})
	// Answered in one go: a visitor's long sentence, or one with a few parts,
	// isn't research to plan, draft and check while they stand there.
	ctx = huginn.WithEffort(ctx, huginn.EffortFast)
	if written != nil {
		ctx = turnopts.WithLive(ctx)
	}
	if len(lines) > 0 {
		ctx = turnopts.WithSpoken(ctx)
	}
	ctx = pluginapi.WithAnswerOptions(ctx, pluginapi.GenerateOptions{NoThinking: true})
	// The run is stopped with ctx, but once it has answered it's left to
	// finish its record on its own.
	run, stop := context.WithCancel(context.WithoutCancel(ctx))
	unhook := context.AfterFunc(ctx, stop)
	answered := false
	defer func() {
		if !answered {
			stop()
		}
	}()
	chunks, err := a.RunChat(run, automation.ProfileID, "", msg, true, modelID, "local")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for chunk := range chunks {
		if chunk.Error != "" {
			for range chunks {
			}
			return "", errors.New(chunk.Error)
		}
		if chunk.Replace {
			b.Reset()
		}
		b.WriteString(chunk.Content)
		if written != nil && chunk.Content != "" {
			written(strings.TrimLeft(b.String(), " \n"))
		}
		if chunk.Done {
			answered = true
			unhook()
			go func() {
				defer stop()
				for range chunks {
				}
			}()
			break
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// listen transcribes what the visitor said, and the language they said it
// in when that's sure (#1322). When the language
// isn't sure, it listens again in the visit's language so far, which
// Whisper hears better than a guess.
func (v *doorVisit) listen(ctx context.Context, wav []byte) (text, spoken string, err error) {
	if _, ok := v.parts.Transcriber.(voice.LanguageHearer); !ok {
		text, err = v.parts.Transcriber.Transcribe(ctx, wav, v.speaking())
		return text, "", err
	}
	text, heard, err := voice.Hear(ctx, v.parts.Transcriber, wav, "")
	if err != nil {
		return "", "", err
	}
	if heard == "" {
		text, err = v.parts.Transcriber.Transcribe(ctx, wav, v.speaking())
		return text, "", err
	}
	return text, heard, nil
}

// speaking is the language the visit is in: the visitor's, once heard, or
// the household's.
func (v *doorVisit) speaking() string {
	if v.spoken != "" {
		return v.spoken
	}
	return v.lang
}

func base(tag string) string {
	b, _, _ := strings.Cut(strings.ToLower(tag), "-")
	return b
}
