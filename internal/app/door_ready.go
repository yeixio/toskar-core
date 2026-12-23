package app

import (
	"context"
	"time"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/speech"
)

// Keeping a door ready: speech stops after ten quiet minutes, so nearly
// every visitor's first answer waited for it to load, which a cloned voice
// takes about ten seconds to. While an automation talks with visitors, the
// voice and listening stay loaded instead, and the greeting is read ahead
// in the voice chosen now. They let go for a picture or clip, a game, or
// training, and in the automation's quiet hours.

const (
	// doorReadyEvery is how often it's checked, such as after the voice in
	// Settings changed.
	doorReadyEvery = time.Minute
	// doorReadyRetry is how long a voice that didn't load is left before
	// it's tried again.
	doorReadyRetry = 10 * time.Minute
	// doorReadyShare is the most of this computer's memory speech may take
	// and still be kept loaded for a door. With less, it loads when someone
	// is seen.
	doorReadyShare = 0.2
	// What speech holds while loaded, listening included: with a cloned
	// voice, and with any other.
	doorCloneMemory = 6 << 30
	doorVoiceMemory = 3 << 29
)

// doorReadyFits reports whether speech reading in voice may stay loaded on
// a computer with total bytes of memory.
func doorReadyFits(voice string, total uint64) bool {
	need := float64(doorVoiceMemory)
	if speech.CloneVoiceRe.MatchString(voice) {
		need = doorCloneMemory
	}
	return need <= float64(total)*doorReadyShare
}

// talksNow reports an automation that would talk with a visitor at now.
func talksNow(automation automations.Automation, now time.Time) bool {
	return automation.Enabled && automation.Say != nil && automation.Say.Listen && !automation.Say.Quiet(now, doorZone(automation))
}

// keepDoorsReady keeps speech ready for the doors until ctx ends.
func (a *App) keepDoorsReady(ctx context.Context) {
	if a.stubInference || a.voiceWorker == nil || a.Automations == nil {
		return
	}
	tried := map[string]time.Time{}
	t := time.NewTicker(doorReadyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.readyDoors(ctx, tried)
	}
}

// memoryWanted reports that something else needs the memory speech holds:
// a picture or clip, now or a moment ago, since the next shot of a video
// follows; a game; or training.
func (a *App) memoryWanted() bool {
	if _, _, making := a.media.running(); making {
		return true
	}
	return time.Since(time.Unix(0, a.mediaEnded.Load())) < yieldAtLeast || a.steppingAside() || a.isTraining()
}

// readyDoors loads speech for each automation that talks with visitors, and
// holds it loaded while there are any. tried is when each voice was last
// loaded.
func (a *App) readyDoors(ctx context.Context, tried map[string]time.Time) {
	list, err := a.Automations.List(ctx)
	if err != nil {
		return
	}
	held := false
	for _, automation := range list {
		if !talksNow(automation, time.Now()) || a.memoryWanted() {
			continue
		}
		person, err := a.asAutomationPerson(ctx, automation)
		if err != nil {
			continue
		}
		lang := a.replyLanguage(person, "", automation.Prompt, automation.ResponseLanguage).Tag
		greeting := doorGreeting(lang)
		name, _ := a.voiceWorker.Wanted(person, greeting, automation.Say.Voice, lang)
		if !doorReadyFits(name, a.memoryTotal(ctx)) {
			continue
		}
		held = true
		a.doorHold.Store(true)
		parts, err := a.voiceParts(person)
		if err != nil {
			continue
		}
		speaker := a.greetingVoice(parts.Speaker)
		key := speaker.key(person, greeting, automation.Say.Voice, lang)
		_, kept := a.doorGreetings.Load(key)
		if (kept && a.voiceWorker.Running(name, lang)) || time.Since(tried[key]) < doorReadyRetry {
			continue
		}
		tried[key] = time.Now()
		load, cancel := context.WithTimeout(speech.Readying(person), warmFor)
		_, _ = speaker.Speak(load, greeting, automation.Say.Voice, lang)
		warmDoorVoice(load, parts, automation.Say, lang)
		cancel()
	}
	a.doorHold.Store(held && !a.memoryWanted())
}
