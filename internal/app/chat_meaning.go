package app

import (
	"context"
	"encoding/binary"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Search chats by meaning (#1585). With an embedding model installed, each
// chat message gets a vector of its meaning, and History's search finds
// chats about the same thing in other words, or in another language, after
// the ones that have the words. Without one, search stays on words.

const (
	// meaningFloor is how close in meaning a message must be to the search
	// to count, as for memories and knowledge.
	meaningFloor = 0.5
	// meaningBatch is how many messages are embedded at a time: while a
	// search waits, then in the background until every message has one.
	meaningBatch = 64
	// meaningChars is how much of a long message is embedded.
	meaningChars = 2000
)

// chatMeaning keeps one background indexing per person at a time.
type chatMeaning struct {
	mu      sync.Mutex
	running map[string]bool
}

// SearchConversations finds the person's chats by the words in them, then
// by what they were about.
func (a *App) SearchConversations(ctx context.Context, query string, limit int) ([]contracts.ChatMatch, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	out, err := a.Conversations.Search(ctx, query, limit)
	if err != nil || len(out) >= limit {
		return out, err
	}
	emb := a.chatEmbedder(ctx)
	if emb == nil {
		return out, nil
	}
	model := emb.ModelID()
	// The newest messages are embedded while the search waits; the rest
	// follow in the background, for the next search.
	if err := a.embedMessages(ctx, emb, model); err != nil {
		return out, nil
	}
	a.indexMessagesLater(ctx, emb, model)
	q, err := emb.EmbedQuery(ctx, strings.TrimSpace(query))
	if err != nil {
		return out, nil
	}
	qv := unit(q)
	stored, err := a.Conversations.MessageVectors(ctx, model)
	if err != nil {
		return out, nil
	}
	seen := map[string]bool{}
	for _, m := range out {
		seen[m.ConversationID] = true
	}
	type hit struct {
		m     contracts.ChatMatch
		score float64
	}
	best := map[string]hit{}
	for _, v := range stored {
		if seen[v.ConversationID] {
			continue
		}
		score := dot(qv, unpack(v.Vector))
		if score < meaningFloor || score <= best[v.ConversationID].score {
			continue
		}
		best[v.ConversationID] = hit{contracts.ChatMatch{ConversationID: v.ConversationID, Title: v.Title, MessageID: v.MessageID, Role: v.Role,
			Snippet: meaningSnippet(v.Content), CreatedAt: v.CreatedAt, ByMeaning: true}, score}
	}
	hits := make([]hit, 0, len(best))
	for _, h := range best {
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		out = append(out, h.m)
	}
	return out, nil
}

// chatEmbedder is the installed embedding model, or nil when there's none
// or it can't run now.
func (a *App) chatEmbedder(ctx context.Context) embedder {
	if a.meaningEmbedder != nil {
		emb, err := a.meaningEmbedder(ctx)
		if err != nil {
			return nil
		}
		return emb
	}
	if a.knowledgeModels == nil {
		return nil
	}
	emb, err := a.knowledgeModels.Embedder(ctx)
	if err != nil || emb == nil {
		return nil
	}
	return emb
}

// embedder is what a search by meaning needs of the embedding model.
type embedder interface {
	ModelID() string
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}

// embedMessagesBatch gives one batch of the person's newest messages
// without a vector one, and says how many it did.
func (a *App) embedMessagesBatch(ctx context.Context, emb embedder, model string) (int, error) {
	todo, err := a.Conversations.UnembeddedMessages(ctx, model, meaningBatch)
	if err != nil || len(todo) == 0 {
		return 0, err
	}
	texts := make([]string, len(todo))
	for i, m := range todo {
		texts[i] = clip(m.Content, meaningChars)
	}
	vecs, err := emb.EmbedDocuments(ctx, texts)
	if err != nil {
		return 0, err
	}
	for i, m := range todo {
		if i >= len(vecs) {
			break
		}
		if b := pack(vecs[i]); b != nil {
			if err := a.Conversations.SaveMessageVector(ctx, m.ID, model, b); err != nil {
				return i, err
			}
		}
	}
	return len(todo), nil
}

func (a *App) embedMessages(ctx context.Context, emb embedder, model string) error {
	_, err := a.embedMessagesBatch(ctx, emb, model)
	return err
}

// indexMessagesLater embeds the rest of the person's messages in the
// background, a batch at a time, unless that is already running.
func (a *App) indexMessagesLater(ctx context.Context, emb embedder, model string) {
	person := auth.PersonID(ctx)
	a.chatMeaning.mu.Lock()
	if a.chatMeaning.running == nil {
		a.chatMeaning.running = map[string]bool{}
	}
	if a.chatMeaning.running[person] {
		a.chatMeaning.mu.Unlock()
		return
	}
	a.chatMeaning.running[person] = true
	a.chatMeaning.mu.Unlock()
	run := context.WithoutCancel(ctx)
	go func() {
		defer func() {
			a.chatMeaning.mu.Lock()
			delete(a.chatMeaning.running, person)
			a.chatMeaning.mu.Unlock()
		}()
		_ = a.Conversations.PruneMessageVectors(run)
		for {
			n, err := a.embedMessagesBatch(run, emb, model)
			if err != nil || n < meaningBatch {
				return
			}
		}
	}()
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// meaningSnippet is the start of a message, on one line.
func meaningSnippet(content string) string {
	line := strings.Join(strings.Fields(content), " ")
	if r := []rune(line); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return line
}

// unit is v scaled to length 1.
func unit(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n == 0 {
		return nil
	}
	n = math.Sqrt(n)
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

// pack keeps a vector at length 1 as little-endian float32s.
func pack(v []float32) []byte {
	u := unit(v)
	if u == nil {
		return nil
	}
	b := make([]byte, 4*len(u))
	for i, x := range u {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func unpack(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}
