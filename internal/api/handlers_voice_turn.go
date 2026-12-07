package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// maxTurnBytes is the most a voice turn's recording may be: about two
// minutes of 16 kHz 16-bit speech.
const maxTurnBytes = 4 << 20

// voiceTurnHeard, voiceTurnToken, voiceTurnDone and voiceTurnError are the
// events POST /voice/turn streams.
type voiceTurnHeard struct {
	Text     string `json:"text"`
	Language string `json:"language"`
}

type voiceTurnToken struct {
	Content string `json:"content"`
}

type voiceTurnDone struct {
	ConversationID string `json:"conversation_id"`
	// Language is the answer's, for reading it aloud, "" when unknown.
	Language string `json:"language"`
}

type voiceTurnError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// handleVoiceTurn is one tap-to-talk turn (#1509), for a watch, which
// can't hold live voice mode's WebSocket: the recording goes up as a WAV
// file (16-bit PCM, mono, any rate), and the answer streams back as
// server-sent events: heard, with what was heard, token, with the answer
// as it's written, and done, with the chat it's in, to send with the next
// turn. Over plain HTTPS, so it works through the relay too. The watch
// reads the answer aloud itself, with POST /speech/say.
func (s *Server) handleVoiceTurn(w http.ResponseWriter, r *http.Request) {
	if s.deps.Voice == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	wav, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTurnBytes))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "TOO_LARGE", "a voice turn is at most two minutes", nil)
		return
	}
	if _, _, err := voice.ParseWAV(wav); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "send the recording as a 16-bit PCM WAV file", nil)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "Streaming is not supported.", nil)
		return
	}
	ctx := r.Context()
	parts, err := s.deps.Voice(ctx)
	if err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	chat, _ := parts.Responder.(voice.Continuer)
	if id := r.URL.Query().Get("conversation_id"); id != "" && chat != nil {
		if err := chat.Continue(ctx, id); err != nil {
			writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	send := func(event string, v any) {
		data, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		flusher.Flush()
	}
	fail := func(err error) {
		code, _ := contracts.ErrorCode(err)
		if code == "" {
			code = "SPEECH_FAILED"
		}
		send("error", voiceTurnError{Code: code, Message: err.Error()})
	}
	text, heard, err := voice.HearReply(ctx, parts.Transcriber, parts.Responder, wav, r.URL.Query().Get("language"))
	if err != nil {
		fail(err)
		return
	}
	send("heard", voiceTurnHeard{Text: text, Language: heard})
	id := func() string {
		if chat == nil {
			return ""
		}
		return chat.ConversationID()
	}
	if text == "" {
		send("done", voiceTurnDone{ConversationID: id()})
		return
	}
	turn := voice.WithHeardLanguage(ctx, heard)
	lang := ""
	if l, ok := parts.Responder.(voice.AnswerLanguager); ok {
		lang = l.AnswerLanguage(turn, text)
	}
	if err := parts.Responder.Respond(turn, text, func(d string) { send("token", voiceTurnToken{Content: d}) }); err != nil {
		if ctx.Err() == nil {
			fail(err)
		}
		return
	}
	// The answer is kept in the chat after it's written; this request
	// ending would stop that, and the next turn wouldn't see it.
	if chat != nil {
		chat.Saved(ctx)
	}
	send("done", voiceTurnDone{ConversationID: id(), Language: lang})
}
