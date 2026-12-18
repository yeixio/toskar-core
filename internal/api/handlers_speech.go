package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/voice"
)

// BindSpeech attaches Read aloud (Gungnir §19).
func (s *Server) BindSpeech(engine *speech.Engine, store *artifacts.Store) {
	s.speech, s.speechStore = engine, store
}

func (s *Server) speechRoutes(api *mux.Router) {
	api.HandleFunc("/speech", s.handleSpeech).Methods(http.MethodPost)
	api.HandleFunc("/speech/transcribe", s.handleTranscribe).Methods(http.MethodPost)
	api.HandleFunc("/speech/say", s.handleSay).Methods(http.MethodPost)
	api.HandleFunc("/speech/voices", s.atLeast(auth.RoleAdmin, s.handleSpeechVoices)).Methods(http.MethodGet)
	api.HandleFunc("/speech/voices/{language}", s.atLeast(auth.RoleAdmin, s.handleSetSpeechVoice)).Methods(http.MethodPut)
	api.HandleFunc("/speech/kitten", s.atLeast(auth.RoleAdmin, s.handleInstallKitten)).Methods(http.MethodPost)
	api.HandleFunc("/speech/kitten", s.atLeast(auth.RoleAdmin, s.handleRemoveKitten)).Methods(http.MethodDelete)
	api.HandleFunc("/speech/cloning", s.atLeast(auth.RoleAdmin, s.handleInstallCloning)).Methods(http.MethodPost)
	api.HandleFunc("/speech/cloning", s.atLeast(auth.RoleAdmin, s.handleRemoveCloning)).Methods(http.MethodDelete)
	api.HandleFunc("/speech/cloned-voices", s.atLeast(auth.RoleAdmin, s.handleAddClonedVoice)).Methods(http.MethodPost)
	api.HandleFunc("/speech/cloned-voices/{id}", s.atLeast(auth.RoleAdmin, s.handleRemoveClonedVoice)).Methods(http.MethodDelete)
	api.HandleFunc("/voice/realtime", s.handleRealtime).Methods(http.MethodGet)
	api.HandleFunc("/voice/turn", s.handleVoiceTurn).Methods(http.MethodPost)
}

// handleTranscribe turns a recording the person attached into text, for
// speaking a message instead of typing it (yeixio/toskar-apps#155). It runs
// speech.transcribe (Whisper) wherever it's set up, this computer or a
// paired one, and answers the text for the person to check before sending.
func (s *Server) handleTranscribe(w http.ResponseWriter, r *http.Request) {
	if s.deps.Transcribe == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Transcription is not available.", nil)
		return
	}
	var body struct {
		// ArtifactID is the recording, added with POST /artifacts.
		ArtifactID string `json:"artifact_id"`
		// Language is a hint, such as en or de; empty detects it.
		Language string `json:"language"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ArtifactID == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "artifact_id is required", nil)
		return
	}
	out, err := s.deps.Transcribe(r.Context(), body.ArtifactID, body.Language)
	if err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSpeech reads text aloud on this computer and keeps the audio as a
// file in the chat, so the app can play it.
func (s *Server) handleSpeech(w http.ResponseWriter, r *http.Request) {
	if s.speech == nil || s.speechStore == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Read aloud is not available.", nil)
		return
	}
	if ok, why := s.speech.Available(); !ok {
		writeErr(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", why, nil)
		return
	}
	var body struct {
		Text           string `json:"text"`
		Voice          string `json:"voice"`
		ConversationID string `json:"conversation_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	ctx := artifacts.WithConversation(r.Context(), body.ConversationID)
	a, seconds, err := speech.SaveSpeech(ctx, s.speech, s.speechStore, body.Text, body.Voice, "read-aloud")
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "SPEECH_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, spokenText{Artifact: a, Seconds: seconds})
}

// spokenText is text read aloud: the recording, and how long it plays.
type spokenText struct {
	Artifact artifacts.Artifact `json:"artifact"`
	Seconds  float64            `json:"seconds"`
}

// Transcription is a recording's text, for the person to check before
// sending, with the language it was in and how long it was.
type Transcription struct {
	Text            string  `json:"text"`
	Language        string  `json:"language"`
	DurationSeconds float64 `json:"duration_seconds"`
}

// maxSayRunes is the most handleSay reads at once: a sentence or a few,
// as a client speaking an answer as it arrives sends them.
const maxSayRunes = 1000

// handleSay reads a little text aloud in live voice mode's voice (#795):
// Kokoro, natural, where it speaks the language, and Piper elsewhere, kept
// loaded between requests. It answers the audio itself, a WAV file, and
// keeps nothing, so a phone, the car, or the TV can speak an answer a
// sentence at a time in the voice the computer uses, over plain HTTPS,
// through the relay too.
func (s *Server) handleSay(w http.ResponseWriter, r *http.Request) {
	if s.deps.Voice == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	var body struct {
		Text string `json:"text"`
		// Voice is a Kokoro or Piper voice; empty is the language's own.
		Voice string `json:"voice"`
		// Language is the text's, such as en or pt-BR; empty detects it.
		Language string `json:"language"`
		// Speed is how fast to read, 0.5 to 2, such as to preview a voice
		// persona (#1319); 0 is the caller's persona's, or normal.
		Speed float64 `json:"speed"`
		// Format is wav, the default, or small: 16 kHz µ-law, a third
		// the size, for a watch (#1509).
		Format string `json:"format"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	if body.Format != "" && body.Format != "wav" && body.Format != "small" {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "format is wav or small", nil)
		return
	}
	if body.Speed != 0 && !speech.ValidSpeed(body.Speed) {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "speed is from 0.5 to 2", nil)
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "text is required", nil)
		return
	}
	if utf8.RuneCountInString(text) > maxSayRunes {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "text is longer than "+strconv.Itoa(maxSayRunes)+" characters; send a sentence or a few at a time", nil)
		return
	}
	parts, err := s.deps.Voice(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	samples, err := parts.Speaker.Speak(speech.WithSpeed(r.Context(), body.Speed), text, body.Voice, body.Language)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeErrFrom(w, http.StatusBadRequest, "SPEECH_FAILED", err)
		return
	}
	wav := voice.WAV(samples, voice.SampleRate)
	if body.Format == "small" {
		wav = voice.MuLawWAV(samples, voice.SampleRate)
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(wav)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wav)
}

// handleSpeechVoices answers the Voice settings (#1304): Kitten TTS 2
// mini's install and the voice each language is read aloud in.
func (s *Server) handleSpeechVoices(w http.ResponseWriter, r *http.Request) {
	if s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	v, err := s.deps.SpeechVoices(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// speechLanguageRe is a language code read-aloud keeps a voice for.
var speechLanguageRe = regexp.MustCompile(`^[a-z]{2,3}$`)

// handleSetSpeechVoice chooses the voice a language is read aloud in; an
// empty voice goes back to automatic.
func (s *Server) handleSetSpeechVoice(w http.ResponseWriter, r *http.Request) {
	if s.deps.SetSpeechVoice == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	lang := mux.Vars(r)["language"]
	if !speechLanguageRe.MatchString(lang) {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "language must be a code such as en or de", nil)
		return
	}
	var body struct {
		Voice string `json:"voice"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "invalid body", nil)
		return
	}
	if err := s.deps.SetSpeechVoice(r.Context(), lang, strings.TrimSpace(body.Voice)); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INVALID_VOICE", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// handleInstallKitten starts installing Kitten TTS 2 mini in the
// background; the Voice settings show how it's going.
func (s *Server) handleInstallKitten(w http.ResponseWriter, r *http.Request) {
	if s.deps.InstallKitten == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	if err := s.deps.InstallKitten(r.Context()); err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// handleRemoveKitten deletes Kitten TTS 2 mini; the languages it read go
// back to their automatic voices.
func (s *Server) handleRemoveKitten(w http.ResponseWriter, r *http.Request) {
	if s.deps.RemoveKitten == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Speech isn't available.", nil)
		return
	}
	if err := s.deps.RemoveKitten(r.Context()); err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "SPEECH_FAILED", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// handleInstallCloning starts installing voice cloning (#1319) in the
// background; the Voice settings show how it's going.
func (s *Server) handleInstallCloning(w http.ResponseWriter, r *http.Request) {
	if s.deps.InstallCloning == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Voice cloning isn't available.", nil)
		return
	}
	if err := s.deps.InstallCloning(r.Context()); err != nil {
		writeErrFrom(w, http.StatusServiceUnavailable, "SPEECH_UNAVAILABLE", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// handleRemoveCloning deletes voice cloning; the voices made are kept, and
// read in their languages' automatic voices until it's installed again.
func (s *Server) handleRemoveCloning(w http.ResponseWriter, r *http.Request) {
	if s.deps.RemoveCloning == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Voice cloning isn't available.", nil)
		return
	}
	if err := s.deps.RemoveCloning(r.Context()); err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "SPEECH_FAILED", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// maxCloneUpload is the largest recording a voice is made from: a minute
// of 48 kHz stereo 16-bit WAV, as base64.
const maxCloneUpload = 16 << 20

// handleAddClonedVoice makes a voice from a recording (#1319): a 16-bit
// PCM WAV of one person speaking, 3 to 60 seconds long, as base64. The
// first 20 seconds are kept, in mono at 24 kHz.
func (s *Server) handleAddClonedVoice(w http.ResponseWriter, r *http.Request) {
	if s.deps.AddClonedVoice == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Voice cloning isn't available.", nil)
		return
	}
	var body struct {
		Name string `json:"name"`
		// Audio is the WAV recording, base64.
		Audio string `json:"audio"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCloneUpload)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "name and audio, a WAV recording up to a minute long, are required", nil)
		return
	}
	raw, err := base64.StdEncoding.DecodeString(body.Audio)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_AUDIO", "audio must be base64", nil)
		return
	}
	samples, rate, err := voice.ParseWAV(raw)
	if err != nil || rate < 8000 {
		writeErr(w, http.StatusBadRequest, "INVALID_AUDIO", "audio must be a 16-bit PCM WAV recording", nil)
		return
	}
	seconds := float64(len(samples)) / float64(rate)
	if seconds > speech.MaxCloneSeconds {
		writeErr(w, http.StatusBadRequest, "INVALID_AUDIO", "the recording must be at most a minute long", nil)
		return
	}
	samples = voice.Resample(samples, rate, 24000)
	if keep := speech.KeptCloneSeconds * 24000; len(samples) > keep {
		samples = samples[:keep]
		seconds = speech.KeptCloneSeconds
	}
	if _, err := s.deps.AddClonedVoice(r.Context(), body.Name, voice.WAV(samples, 24000), seconds); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INVALID_CLONED_VOICE", err)
		return
	}
	s.handleSpeechVoices(w, r)
}

// handleRemoveClonedVoice deletes a voice made from a recording, and the
// recording; a language or persona that read in it goes back to automatic.
func (s *Server) handleRemoveClonedVoice(w http.ResponseWriter, r *http.Request) {
	if s.deps.RemoveClonedVoice == nil || s.deps.SpeechVoices == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Voice cloning isn't available.", nil)
		return
	}
	if err := s.deps.RemoveClonedVoice(r.Context(), mux.Vars(r)["id"]); err != nil {
		writeErrFrom(w, http.StatusNotFound, "NOT_FOUND", err)
		return
	}
	s.handleSpeechVoices(w, r)
}
