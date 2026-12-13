package app

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Suggest memories from imported chats (#1578): a pass over the person's
// imported chats with the main model, on this computer, that lists what it
// would remember. Nothing is saved: the person ticks what to keep. Each
// suggestion passes the checks learned memories do (the person's own
// words, no secrets, nothing they already have).

const (
	// suggestChats is how many imported chats one pass reads, newest first.
	suggestChats = 60
	// maxSuggestions ends a pass early.
	maxSuggestions = 40
	// suggestMessages is how many of a chat's messages are read.
	suggestMessages = 8
)

// ErrNoImportedChats is a look for memories with nothing imported.
var ErrNoImportedChats = contracts.Errorf("NO_IMPORTED_CHATS", nil, "no imported chats to look through")

// importSuggestions keeps each person's latest pass.
type importSuggestions struct {
	mu       sync.Mutex
	byPerson map[string]*contracts.MemorySuggestions
}

func (s *importSuggestions) get(person string) contracts.MemorySuggestions {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.byPerson[person]; v != nil {
		out := *v
		out.Suggestions = append([]contracts.MemorySuggestion{}, v.Suggestions...)
		return out
	}
	return contracts.MemorySuggestions{State: "idle", Suggestions: []contracts.MemorySuggestion{}}
}

func (s *importSuggestions) update(person string, f func(*contracts.MemorySuggestions)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byPerson == nil {
		s.byPerson = map[string]*contracts.MemorySuggestions{}
	}
	v := s.byPerson[person]
	if v == nil {
		v = &contracts.MemorySuggestions{Suggestions: []contracts.MemorySuggestion{}}
		s.byPerson[person] = v
	}
	f(v)
}

// ImportSuggestions is the person's latest look through imported chats.
func (a *App) ImportSuggestions(ctx context.Context) contracts.MemorySuggestions {
	return a.importSuggest.get(auth.PersonID(ctx))
}

// StartImportSuggestions starts a look through the person's imported chats
// for things to remember, unless one is running.
func (a *App) StartImportSuggestions(ctx context.Context) (contracts.MemorySuggestions, error) {
	person := auth.PersonID(ctx)
	if cur := a.importSuggest.get(person); cur.State == "running" {
		return cur, nil
	}
	if a.Conversations == nil || a.Muninn == nil {
		return contracts.MemorySuggestions{}, ErrNoImportedChats
	}
	chats, err := a.Conversations.ImportedChats(ctx, suggestChats)
	if err != nil {
		return contracts.MemorySuggestions{}, err
	}
	if len(chats) == 0 {
		return contracts.MemorySuggestions{}, ErrNoImportedChats
	}
	model := a.mainChatModelID(ctx)
	if model == "" {
		return contracts.MemorySuggestions{}, errors.New("there's no main model to read the chats with; add one in Models")
	}
	a.importSuggest.update(person, func(v *contracts.MemorySuggestions) {
		*v = contracts.MemorySuggestions{State: "running", Total: len(chats), Suggestions: []contracts.MemorySuggestion{}}
	})
	run := context.WithoutCancel(ctx)
	go func() {
		err := a.suggestFromImports(run, person, model, chats)
		a.importSuggest.update(person, func(v *contracts.MemorySuggestions) {
			v.State = "done"
			if err != nil && len(v.Suggestions) == 0 {
				v.State, v.Problem = "failed", err.Error()
			}
		})
	}()
	return a.importSuggest.get(person), nil
}

func (a *App) suggestFromImports(ctx context.Context, person, model string, chats []repositories.ImportedChat) error {
	seen := map[string]bool{}
	var last error
	for i, c := range chats {
		stored, err := a.Conversations.ListMessages(ctx, c.ID)
		if err != nil {
			last = err
			continue
		}
		var said []string
		for j := len(stored) - 1; j >= 0 && len(said) < suggestMessages; j-- {
			if stored[j].Role == "user" && muninn.MayTeach(stored[j].Content) {
				said = append([]string{stored[j].Content}, said...)
			}
		}
		if len(said) > 0 {
			existing, _ := a.Muninn.List(ctx)
			text, err := a.generateOnce(ctx, model, "", a.localAdapters(ctx, model), muninn.LearnPrompt(existing, said))
			if err != nil {
				last = err
			} else {
				for _, ch := range a.Muninn.Suggest(ctx, said, muninn.ParseProposals(text)) {
					key := strings.ToLower(strings.Join(strings.Fields(ch.After), " "))
					if seen[key] {
						continue
					}
					seen[key] = true
					a.importSuggest.update(person, func(v *contracts.MemorySuggestions) {
						v.Suggestions = append(v.Suggestions, contracts.MemorySuggestion{Content: ch.After, Category: ch.Category, Evidence: ch.Evidence,
							ConversationID: c.ID, Title: c.Title})
					})
				}
			}
		}
		done := 0
		a.importSuggest.update(person, func(v *contracts.MemorySuggestions) { v.Read = i + 1; done = len(v.Suggestions) })
		if done >= maxSuggestions || ctx.Err() != nil {
			break
		}
	}
	return last
}
