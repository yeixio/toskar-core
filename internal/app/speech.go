package app

import (
	"context"
	"errors"
	"strings"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Speaking a message instead of typing it (yeixio/toskar-apps#155): a
// device records, attaches the recording, and asks for its text, which the
// person checks before sending. The text comes from speech.transcribe
// (Whisper), run on this computer or a paired one that has it.

const noTranscription = "speech can't be turned into text on any of your computers yet; set up transcription on the Tools page"

var errNoTranscription = contracts.NewError("SPEECH_UNAVAILABLE", map[string]any{"detail": noTranscription}, errors.New(noTranscription))

// transcribeRecording answers an attached recording's text, its language,
// and its length.
func (a *App) transcribeRecording(ctx context.Context, artifactID, language string) (api.Transcription, error) {
	args := map[string]any{"file": artifactID}
	if lang := strings.ToLower(strings.TrimSpace(language)); lang != "" {
		args["language"] = lang
	}
	out, err := a.runTranscription(ctx, args)
	if err != nil {
		return api.Transcription{}, err
	}
	spoken, _ := out["language"].(string)
	seconds, _ := out["duration_seconds"].(float64)
	return api.Transcription{Text: strings.TrimSpace(asString(out["text"])), Language: spoken, DurationSeconds: seconds}, nil
}

// runTranscription runs speech.transcribe with args, and gives why it can't
// a code.
func (a *App) runTranscription(ctx context.Context, args map[string]any) (map[string]any, error) {
	if a.Tools == nil {
		return nil, errNoTranscription
	}
	t, err := a.Tools.Get("speech.transcribe")
	if err != nil {
		return nil, errNoTranscription
	}
	if av, ok := t.(interface{ Available() (bool, string) }); ok {
		if ready, why := av.Available(); !ready {
			if why == "" {
				return nil, errNoTranscription
			}
			return nil, contracts.NewError("SPEECH_UNAVAILABLE", map[string]any{"detail": why}, errors.New(why))
		}
	}
	out, err := t.Execute(ctx, args)
	if err != nil {
		// A coded error, such as SPEECH_SETUP_FAILED when speech couldn't be
		// installed, keeps its code and its plain text in every language.
		if code, _ := contracts.ErrorCode(err); code != "" {
			return nil, err
		}
		return nil, contracts.NewError("SPEECH_FAILED", map[string]any{"detail": err.Error()}, err)
	}
	return out, nil
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
