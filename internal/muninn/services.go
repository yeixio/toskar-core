package muninn

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yeixio/toskar-core/internal/auth"
	"golang.org/x/text/unicode/norm"
)

// Which connected service a person uses for what (#192). A service is
// offered to the model when a message names it or its subject; this adds
// the person's own words for it, such as "tickets" for their tracker. Only
// words are kept, from messages a service helped answer. A word counts for
// a service once it has gone with it twice, and mostly: every turn with the
// word that used no service counts against it, which drops everyday
// words in any language without a list of them.

const (
	// wordHits is how many turns make a word the person's for a service.
	wordHits = 2
	// maxServiceWords caps the words one message teaches, and
	// maxTeachRunes how far into it they're read: past that it's usually
	// pasted text, not the person asking.
	maxServiceWords = 16
	maxTeachRunes   = 300
	// serviceWordsFor is how long a word that isn't used again is kept.
	serviceWordsFor = 180 * 24 * time.Hour
)

// UsualService is a service a message's words usually go with.
type UsualService struct {
	Service string
	// Word is the word that says so the most.
	Word string
	hits int
}

// ServiceWord is one learned word. InUse is one that has gone with the
// service often enough to offer it.
type ServiceWord struct {
	Word  string `json:"word"`
	InUse bool   `json:"in_use"`
}

// ServiceWords is what was learned about one service.
type ServiceWords struct {
	Service string        `json:"service"`
	Name    string        `json:"name"`
	Words   []ServiceWord `json:"words"`
	UsedAt  time.Time     `json:"used_at"`
}

func wordCounts(hits, misses int) bool { return hits >= wordHits && hits >= 2*misses }

// serviceWords are the words of a message that could say which service it's
// for: letters only, four or more, or pairs of characters where words aren't
// written apart.
func serviceWords(message string) []string {
	if utf8.RuneCountInString(message) > maxTeachRunes {
		message = string([]rune(message)[:maxTeachRunes])
	}
	var out []string
	add := func(w string) {
		if len(out) < maxServiceWords && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	// Pieces with a digit or an address's marks in them are left out: they
	// name one thing, such as an order or a person, not a kind of thing.
	for _, piece := range strings.Fields(strings.ToLower(norm.NFKC.String(message))) {
		if strings.ContainsAny(piece, "@/\\0123456789") {
			continue
		}
		for _, w := range strings.FieldsFunc(piece, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.Is(unicode.M, r) }) {
			r := []rune(w)
			switch {
			case unicode.In(r[0], unicode.Han, unicode.Hiragana, unicode.Katakana):
				for i := 0; i+1 < len(r); i++ {
					// Hiragana is mostly grammar.
					if !unicode.Is(unicode.Hiragana, r[i]) && !unicode.Is(unicode.Hiragana, r[i+1]) {
						add(string(r[i : i+2]))
					}
				}
			case unicode.Is(unicode.Hangul, r[0]) && len(r) >= 2, len(r) >= 4:
				add(w)
			}
		}
	}
	return out
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// UsualServices are the available services a message's words usually go
// with, the most used first.
func (s *Store) UsualServices(ctx context.Context, message string, available []string) ([]UsualService, error) {
	words := serviceWords(message)
	if len(words) == 0 || len(available) == 0 {
		return nil, nil
	}
	args := []any{auth.PersonID(ctx)}
	for _, w := range words {
		args = append(args, w)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT service, word, hits, misses FROM service_words
		WHERE person_id = ? AND word IN (`+placeholders(len(words))+`) ORDER BY hits DESC, service, word`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsualService
	for rows.Next() {
		var u UsualService
		var misses int
		if err := rows.Scan(&u.Service, &u.Word, &u.hits, &misses); err != nil {
			return nil, err
		}
		if !wordCounts(u.hits, misses) || !slices.Contains(available, u.Service) ||
			slices.ContainsFunc(out, func(o UsualService) bool { return o.Service == u.Service }) {
			continue
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// LearnServices notes which of the available services helped answer a
// message.
func (s *Store) LearnServices(ctx context.Context, message string, used, available []string) error {
	words := serviceWords(message)
	if len(words) == 0 || len(available) == 0 || LooksSensitive(message) {
		return nil
	}
	person, now := auth.PersonID(ctx), s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, service := range available {
		if slices.Contains(used, service) {
			for _, w := range words {
				if _, err := tx.ExecContext(ctx, `INSERT INTO service_words (person_id, service, word, hits, misses, used_at) VALUES (?, ?, ?, 1, 0, ?)
					ON CONFLICT (person_id, service, word) DO UPDATE SET hits = hits + 1, used_at = excluded.used_at`,
					person, service, w, now.Format(time.RFC3339)); err != nil {
					return err
				}
			}
			continue
		}
		if len(used) > 0 {
			// Another service was the one for this. Both keep the word, and
			// the one used more comes first.
			continue
		}
		args := []any{person, service}
		for _, w := range words {
			args = append(args, w)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE service_words SET misses = misses + 1
			WHERE person_id = ? AND service = ? AND word IN (`+placeholders(len(words))+`)`, args...); err != nil {
			return err
		}
	}
	// An everyday word, or one not used in months, isn't kept.
	if _, err := tx.ExecContext(ctx, `DELETE FROM service_words WHERE person_id = ? AND (used_at < ? OR misses > 2 * hits + 2)`,
		person, now.Add(-serviceWordsFor).Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// LearnedServices lists what was learned, by service, each one's words the
// most used first.
func (s *Store) LearnedServices(ctx context.Context) ([]ServiceWords, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT service, word, hits, misses, used_at FROM service_words
		WHERE person_id = ? ORDER BY service, hits DESC, word`, auth.PersonID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceWords{}
	for rows.Next() {
		var service, word, used string
		var hits, misses int
		if err := rows.Scan(&service, &word, &hits, &misses, &used); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Service != service {
			out = append(out, ServiceWords{Service: service, Name: service})
		}
		last := &out[len(out)-1]
		last.Words = append(last.Words, ServiceWord{Word: word, InUse: wordCounts(hits, misses)})
		if at, err := time.Parse(time.RFC3339, used); err == nil && at.After(last.UsedAt) {
			last.UsedAt = at
		}
	}
	return out, rows.Err()
}

// ForgetServices forgets what was learned about a service, or about every
// one when service is "".
func (s *Store) ForgetServices(ctx context.Context, service string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM service_words WHERE person_id = ? AND (? = '' OR service = ?)`, auth.PersonID(ctx), service, service)
	return err
}
