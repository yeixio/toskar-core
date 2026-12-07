package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A person's own thinking sound (#1484), kept as a WAV at voice.SampleRate
// in the data folder, one per person, and removed with them. It plays in
// place of the bubbles in voice mode, on the phone and in the car, and at
// the door for their automations.

// ownThinkingPath is where a person's own thinking sound is kept.
func (a *App) ownThinkingPath(personID string) string {
	if a.Config == nil {
		return ""
	}
	if personID == "" {
		personID = auth.OwnerID
	}
	return filepath.Join(a.Config.Get().DataDir, "voice", "thinking-sounds", filepath.Base(personID)+".wav")
}

// OwnThinkingSound is ctx's person's own thinking sound, as WAV.
func (a *App) OwnThinkingSound(ctx context.Context) ([]byte, bool) {
	return a.thinkingSoundOf(auth.PersonID(ctx))
}

func (a *App) thinkingSoundOf(personID string) ([]byte, bool) {
	path := a.ownThinkingPath(personID)
	if path == "" {
		return nil, false
	}
	b, err := os.ReadFile(path)
	return b, err == nil && len(b) > 44
}

// SetOwnThinkingSound keeps a recording, as WAV, as ctx's person's own
// thinking sound, made short, soft and without silence around it.
func (a *App) SetOwnThinkingSound(ctx context.Context, wav []byte) error {
	samples, rate, err := voice.ParseWAV(wav)
	if err == nil {
		samples, err = voice.OwnThinkingSound(samples, rate)
	}
	if err != nil {
		return contracts.Errorf("INVALID_SOUND", nil, "That sound can't be used: %v. Send a short WAV file.", err)
	}
	path := a.ownThinkingPath(auth.PersonID(ctx))
	if path == "" {
		return errors.New("no data folder")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, voice.WAV(samples, voice.SampleRate), 0o600)
}

// ForgetOwnThinkingSound goes back to the built-in bubbles.
func (a *App) ForgetOwnThinkingSound(ctx context.Context) error {
	path := a.ownThinkingPath(auth.PersonID(ctx))
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// thinkingChime is what the door plays while a visitor waits, at rate:
// the automation's owner's own sound when they have one, else the bubbles.
func (a *App) thinkingChime(personID string, rate int) []int16 {
	if b, ok := a.thinkingSoundOf(personID); ok {
		if samples, r, err := voice.ParseWAV(b); err == nil {
			return voice.Resample(samples, r, rate)
		}
	}
	return voice.ThinkingSound(rate)
}
