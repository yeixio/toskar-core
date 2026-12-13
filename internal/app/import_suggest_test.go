package app

import (
	"context"
	"errors"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestImportSuggestionsNeedImportedChats(t *testing.T) {
	a, _ := memoryApp(t)
	ctx := context.Background()
	if got := a.ImportSuggestions(ctx); got.State != "idle" || got.Suggestions == nil {
		t.Errorf("before a look: %+v", got)
	}
	if _, err := a.StartImportSuggestions(ctx); !errors.Is(err, ErrNoImportedChats) {
		t.Errorf("own chats only: %v", err)
	}
}

func TestImportSuggestionsAreKeptPerPerson(t *testing.T) {
	var s importSuggestions
	s.update("ann", func(v *contracts.MemorySuggestions) {
		v.State = "done"
		v.Suggestions = append(v.Suggestions, contracts.MemorySuggestion{Content: "Ann leads the Berlin sales team"})
	})
	got := s.get("ann")
	got.Suggestions[0].Content = "changed"
	if s.get("ann").Suggestions[0].Content != "Ann leads the Berlin sales team" {
		t.Error("get hands out a copy")
	}
	if s.get("bob").State != "idle" {
		t.Error("another person has their own")
	}
}
