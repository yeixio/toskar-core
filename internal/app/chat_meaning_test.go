package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

// wordsEmbedder puts words that mean the same thing on one axis.
type wordsEmbedder struct{}

func (wordsEmbedder) ModelID() string { return "test-embed" }

func (wordsEmbedder) vector(text string) []float32 {
	axes := map[string]int{"car": 0, "automobile": 0, "engine": 0, "cake": 1, "baking": 1, "oven": 1}
	v := make([]float32, 3)
	v[2] = 0.01
	for _, w := range strings.Fields(strings.ToLower(text)) {
		if i, ok := axes[strings.Trim(w, ".,?!")]; ok {
			v[i]++
		}
	}
	return v
}

func (e wordsEmbedder) EmbedDocuments(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = e.vector(t)
	}
	return out, nil
}

func (e wordsEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	return e.vector(text), nil
}

func TestSearchChatsByMeaning(t *testing.T) {
	a, _ := memoryApp(t)
	ctx := context.Background()
	add := func(title, said string) string {
		c, err := a.Conversations.Create(ctx, title, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Conversations.AddMessage(ctx, c.ID, "user", said); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	broke := add("Weekend", "My automobile broke down, the engine smokes")
	add("Dessert", "I'm baking a cake in the oven")
	worded := add("Garage", "The car needs new tyres")

	// Without an embedding model, search stays on words.
	got, err := a.SearchConversations(ctx, "car", 10)
	if err != nil || len(got) != 1 || got[0].ConversationID != worded || got[0].ByMeaning {
		t.Fatalf("words only: %+v %v", got, err)
	}

	a.meaningEmbedder = func(context.Context) (embedder, error) { return wordsEmbedder{}, nil }
	got, err = a.SearchConversations(ctx, "car", 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("by meaning: %+v %v", got, err)
	}
	if got[0].ConversationID != worded || got[0].ByMeaning {
		t.Errorf("the words come first: %+v", got[0])
	}
	if got[1].ConversationID != broke || !got[1].ByMeaning || !strings.HasPrefix(got[1].Snippet, "My automobile") {
		t.Errorf("then the meaning: %+v", got[1])
	}
	// The background indexing finishes before the test's database closes.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.chatMeaning.mu.Lock()
		busy := len(a.chatMeaning.running) > 0
		a.chatMeaning.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}
