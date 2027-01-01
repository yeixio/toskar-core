package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/notes"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/internal/structured"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// EventNoteChanged says a note was written out or summarized further.
const EventNoteChanged = "note.changed"

// notePartSeconds is how much of a recording is written out at a time, so
// voice and read-aloud get their turn in between, and an interrupted
// recording loses at most this much work.
const notePartSeconds = 600.0

// noteService is notes for the API: the person's own.
type noteService struct{ app *App }

func (s *noteService) List(ctx context.Context, query string) ([]contracts.Note, error) {
	return s.app.Notes.List(ctx, query)
}

func (s *noteService) Get(ctx context.Context, id string) (contracts.Note, error) {
	return s.app.Notes.Get(ctx, id)
}

func (s *noteService) Create(ctx context.Context, title, text string) (contracts.Note, error) {
	return s.app.Notes.Create(ctx, title, text)
}

func (s *noteService) Update(ctx context.Context, id string, patch contracts.NotePatch) (contracts.Note, error) {
	return s.app.Notes.Update(ctx, id, patch)
}

func (s *noteService) Delete(ctx context.Context, id string) error {
	n, err := s.app.Notes.Delete(ctx, id)
	if err != nil {
		return err
	}
	return s.deleteRecording(ctx, n.RecordingID)
}

func (s *noteService) deleteRecording(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	if err := s.app.Artifacts.Delete(ctx, id); err != nil && !errors.Is(err, artifacts.ErrNotFound) {
		return err
	}
	return nil
}

func (s *noteService) Record(ctx context.Context, id, artifactID string) (contracts.Note, error) {
	art, err := s.app.Artifacts.Get(ctx, artifactID)
	if err != nil {
		return contracts.Note{}, err
	}
	// A chat's file goes when the chat does, so a note has its own.
	if !artifacts.IsAudio(art.Name) || art.ConversationID != "" {
		return contracts.Note{}, notes.ErrNotAudio
	}
	if err := s.app.Notes.Record(ctx, id, artifactID); err != nil {
		return contracts.Note{}, err
	}
	if err := s.app.Artifacts.Keep(ctx, artifactID); err != nil {
		return contracts.Note{}, err
	}
	s.app.wakeNotes()
	return s.app.Notes.Get(ctx, id)
}

func (s *noteService) DeleteRecording(ctx context.Context, id string) (contracts.Note, error) {
	recording, err := s.app.Notes.Forget(ctx, id)
	if err != nil {
		return contracts.Note{}, err
	}
	if err := s.deleteRecording(ctx, recording); err != nil {
		return contracts.Note{}, err
	}
	return s.app.Notes.Get(ctx, id)
}

func (s *noteService) Summarize(ctx context.Context, id string) (contracts.Note, error) {
	if err := s.app.Notes.Queue(ctx, id); err != nil {
		return contracts.Note{}, err
	}
	s.app.wakeNotes()
	return s.app.Notes.Get(ctx, id)
}

// Chat starts a chat that begins with the note, so it can be asked about on
// any device. A long transcript goes along as a file, whose parts that match
// a question are read with it.
func (s *noteService) Chat(ctx context.Context, id string) (contracts.Conversation, error) {
	a := s.app
	n, err := a.Notes.Get(ctx, id)
	if err != nil {
		return contracts.Conversation{}, err
	}
	lang := a.appLanguage(ctx)
	text, transcript := notes.ForChat(n, func(key string) string { return locale.T(lang, "notes:"+key, nil) },
		func(k int) string { return a.speakerLabel(ctx, k) })
	if text == "" {
		return contracts.Conversation{}, notes.ErrEmpty
	}
	title := n.Title
	if title == "" {
		title = locale.T(lang, "notes:untitled", nil)
	}
	conv, err := a.Conversations.Create(ctx, title, "", "")
	if err != nil {
		return contracts.Conversation{}, err
	}
	if transcript != "" {
		if _, err := a.Artifacts.Save(ctx, artifacts.Input{ConversationID: conv.ID, Name: artifacts.CleanName(title) + ".md", Producer: artifacts.ProducerUser, Data: []byte(transcript)}); err != nil {
			return contracts.Conversation{}, err
		}
	}
	if _, err := a.Conversations.AddMessage(ctx, conv.ID, "user", text); err != nil {
		return contracts.Conversation{}, err
	}
	if _, err := a.Conversations.AddMessage(ctx, conv.ID, "assistant", locale.T(lang, "notes:chatReady", nil)); err != nil {
		return contracts.Conversation{}, err
	}
	return a.Conversations.Get(ctx, conv.ID)
}

// wakeNotes has noteLoop look for a note to work on.
func (a *App) wakeNotes() {
	select {
	case a.noteAdded <- struct{}{}:
	default:
	}
}

// noteLoop writes out and summarizes the notes in line, one at a time,
// until ctx ends. What was in line when Toskar stopped still is.
func (a *App) noteLoop(ctx context.Context) {
	for {
		for a.nextNote(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-a.noteAdded:
		}
	}
}

// nextNote works on one note, and reports whether there may be another.
func (a *App) nextNote(ctx context.Context) bool {
	id, personID, ok, err := a.Notes.Next(ctx)
	if err != nil && ctx.Err() == nil {
		a.Logger.WarnContext(ctx, "next note", "error", err)
	}
	if !ok || ctx.Err() != nil {
		return false
	}
	mine := ctx
	if a.People != nil {
		person, err := a.People.Active(ctx, personID)
		if err != nil {
			a.Logger.WarnContext(ctx, "a note's person", "note_id", id, "error", err)
			return a.Notes.Drop(ctx, id) == nil
		}
		mine = auth.AsPerson(ctx, person)
	}
	w := &notes.Worker{Store: a.Notes, Transcribe: a.transcribeNotePart, Speakers: a.noteSpeakers, Model: a.noteModel, Changed: a.noteChanged}
	if err := w.Run(mine, id); err != nil && ctx.Err() == nil {
		a.Logger.WarnContext(ctx, "note not finished", "note_id", id, "error", err)
		// One that couldn't even be marked failed isn't tried over and over.
		if n, err := a.Notes.Get(mine, id); err == nil && n.Status != contracts.NoteFailed {
			_ = a.Notes.Drop(ctx, id)
		}
	}
	a.noteChanged(mine, id)
	return ctx.Err() == nil
}

func (a *App) noteChanged(ctx context.Context, id string) {
	a.publish(ctx, events.New(EventNoteChanged, map[string]any{"note_id": id}))
}

// transcribeNotePart writes out one part of a recording with
// speech.transcribe, on this computer or a paired one that has it, after
// any chat that's answering.
func (a *App) transcribeNotePart(ctx context.Context, recordingID, language string, start float64, words bool) (notes.Part, error) {
	work, err := a.enterWork(ctx, share.Automation, "note", nil)
	if err != nil {
		return notes.Part{}, err
	}
	if work != nil {
		defer work.Done()
	}
	args := map[string]any{"file": recordingID, "language": language, "quality": "accurate", "start": start, "length": notePartSeconds}
	if words {
		args["words"] = true
	}
	out, err := a.runTranscription(ctx, args)
	if err != nil {
		return notes.Part{}, err
	}
	// The same shape whether it ran here or on another computer.
	raw, err := json.Marshal(out)
	if err != nil {
		return notes.Part{}, err
	}
	var said struct {
		Language string          `json:"language"`
		Seconds  float64         `json:"duration_seconds"`
		Text     string          `json:"text"`
		Segments []notes.Segment `json:"segments"`
		Next     float64         `json:"next"`
	}
	if err := json.Unmarshal(raw, &said); err != nil {
		return notes.Part{}, err
	}
	if len(said.Segments) == 0 && said.Text != "" {
		// A paired computer on an older Toskar gives a long one as text only.
		said.Segments = []notes.Segment{{Start: start, Text: said.Text}}
	}
	return notes.Part{Segments: said.Segments, Language: said.Language, Seconds: said.Seconds, Next: said.Next}, nil
}

// speakerLabel is what the speaker of a recording numbered n is called until
// they're named.
func (a *App) speakerLabel(ctx context.Context, n int) string {
	return locale.T(a.appLanguage(ctx), "notes:speaker", map[string]any{"number": n})
}

// noteSpeakers finds who speaks when in a recording, on this computer. A
// note is as good as before without it, so what goes wrong is only logged.
func (a *App) noteSpeakers(ctx context.Context, recordingID string) ([]notes.Turn, error) {
	art, data, err := a.Artifacts.Read(ctx, recordingID)
	if err != nil {
		return nil, err
	}
	found, err := a.Speech.Speakers(ctx, art.Name, data)
	if err != nil {
		if ctx.Err() == nil {
			a.Logger.WarnContext(ctx, "a note's speakers weren't told apart", "error", err)
		}
		return nil, err
	}
	turns := make([]notes.Turn, 0, len(found))
	for _, t := range found {
		turns = append(turns, notes.Turn(t))
	}
	return turns, nil
}

// noteTime is how long one answer of a model for a note may take.
const noteTime = 15 * time.Minute

// noteModel is what summarizes a note: the main model, or else Auto's
// choice for reading a document.
func (a *App) noteModel(ctx context.Context, text string) (notes.Model, error) {
	if a.Profiles == nil {
		return notes.Model{}, errNoModel
	}
	profile, err := a.Profiles.Get(ctx, a.defaultProfileID(ctx))
	if err != nil {
		return notes.Model{}, err
	}
	modelID := a.mainChatModelID(ctx)
	if modelID == "" {
		choice, err := a.chooseAuto(ctx, text, true, "")
		if errors.Is(err, errNoModel) {
			return notes.Model{}, contracts.NewError("NO_MODEL_INSTALLED", nil, err)
		}
		if err != nil {
			return notes.Model{}, err
		}
		modelID = choice.Model.ID
	}
	env := &chatExecEnv{app: a, ctx: ctx, profile: withChatModel(profile, modelID), modelOverride: modelID, trace: &turnTrace{lang: a.appLanguage(ctx)}}
	return notes.Model{
		Window: env.ContextLimit(),
		Generate: func(ctx context.Context, messages []pluginapi.ChatMessage) (string, error) {
			work, err := a.enterWork(ctx, share.Automation, "note", nil)
			if err != nil {
				return "", err
			}
			if work != nil {
				defer work.Done()
			}
			ctx, cancel := context.WithTimeout(ctx, noteTime)
			defer cancel()
			ctx = structured.WithSchema(ctx, []byte(notes.Schema))
			ctx = pluginapi.WithGenerateOptions(ctx, pluginapi.GenerateOptions{Temperature: 0.2, MaxTokens: notes.ReplyTokens, NoThinking: true})
			return collectText(ctx, env, profiles.RolePrimary, messages)
		},
	}, nil
}
