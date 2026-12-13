package muninn

import (
	"context"
	"sort"
	"strings"
)

// The recall check (#1589): before a learned change is kept, the person's
// past questions are asked again of memory as it is and as it would be. A
// change that makes memory answer them worse is left out. Memory is found
// here by words, as Relevant's first pass finds it, so the check costs no
// model time.

// PastQuestions is how many of the person's recent questions a change is
// checked against.
const PastQuestions = 40

// meaningSame is how close in meaning a new memory must be to a kept one to
// be the same memory said another way.
const meaningSame = 0.9

// stems is a text's meaningful words, trimmed of English endings.
func stems(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range significant(s) {
		out[stem(w)] = true
	}
	return out
}

// recallScore is how well memories answer the questions: for each question,
// the share of its meaningful words that the memories recalled for it hold,
// added up. A question recalls at most maxRelevant memories, those sharing
// the most words with it. Words in skip don't count: they are what the
// person said is changing.
func recallScore(questions []map[string]bool, memories []Memory, skip map[string]bool) float64 {
	type scored struct {
		words map[string]bool
		n     int
	}
	mem := make([]map[string]bool, len(memories))
	for i, m := range memories {
		mem[i] = stems(m.Content)
	}
	total := 0.0
	for _, q := range questions {
		asked := 0
		for w := range q {
			if !skip[w] {
				asked++
			}
		}
		if asked == 0 {
			continue
		}
		var hits []scored
		for _, words := range mem {
			n := 0
			for w := range q {
				if words[w] && !skip[w] {
					n++
				}
			}
			if n > 0 {
				hits = append(hits, scored{words, n})
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
		covered := map[string]bool{}
		for i, h := range hits {
			if i >= maxRelevant {
				break
			}
			for w := range q {
				if h.words[w] && !skip[w] {
					covered[w] = true
				}
			}
		}
		total += float64(len(covered)) / float64(asked)
	}
	return total
}

// recallHolds replays past questions against memory before and after the
// change c and reports whether recall holds up. Retiring isn't checked:
// the person said the memory no longer holds, so it goes even if questions
// used it.
func recallHolds(c Change, all []Memory, projectID string, past []string) bool {
	if c.Action == ActionRetire || len(past) == 0 {
		return true
	}
	var questions []map[string]bool
	for _, q := range past {
		if w := stems(q); len(w) > 0 {
			questions = append(questions, w)
		}
	}
	if len(questions) == 0 {
		return true
	}
	var before, after []Memory
	for _, m := range all {
		if !m.Enabled || !recalledIn(m, projectID) {
			continue
		}
		before = append(before, m)
		if c.Action == ActionEdit && m.ID == c.MemoryID {
			m.Content = c.After
		}
		after = append(after, m)
	}
	if c.Action == ActionAdd {
		after = append(after, Memory{Content: c.After, Enabled: true})
	}
	// What the person said is changing, such as the old city in "we moved
	// from Juneau to Seattle", is meant to be forgotten.
	skip := stems(c.Evidence)
	return recallScore(questions, after, skip) >= recallScore(questions, before, skip)-1e-9
}

// sameInMeaning returns the memory recalled in projectID that means what
// content means, when an embedding model can tell, or nil.
func (s *Store) sameInMeaning(ctx context.Context, content, projectID string, all []Memory) *Memory {
	s.mu.Lock()
	src := s.embedder
	s.mu.Unlock()
	if src == nil {
		return nil
	}
	emb, err := src(ctx)
	if err != nil || emb == nil {
		return nil
	}
	var near []Memory
	for _, m := range all {
		if m.Enabled && recalledIn(m, projectID) && strings.TrimSpace(m.Content) != "" {
			near = append(near, m)
		}
	}
	if len(near) == 0 {
		return nil
	}
	vecs, err := s.vectors(ctx, emb, near)
	if err != nil {
		return nil
	}
	got, err := emb.EmbedDocuments(ctx, []string{content})
	if err != nil || len(got) != 1 {
		return nil
	}
	v := decode(encode(got[0]))
	best, bestScore := -1, 0.0
	for i, m := range near {
		if mv, ok := vecs[m.ID]; ok {
			if sc := cosine(v, mv); sc > bestScore {
				best, bestScore = i, sc
			}
		}
	}
	if best < 0 || bestScore < meaningSame {
		return nil
	}
	return &near[best]
}
