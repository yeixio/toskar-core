package muninn

import (
	"slices"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
)

// A person's own word for a service is learned once it has gone with it
// twice, for them alone, and an everyday word is not (#192).
func TestLearnsWhichServiceAPersonUses(t *testing.T) {
	s := newStore(t)
	dana, sam := as("dana"), as("sam")
	have := []string{"linear", "email"}
	teach := func(message string, used ...string) {
		t.Helper()
		if err := s.LearnServices(dana, message, used, have); err != nil {
			t.Fatal(err)
		}
	}
	usual := func(message string) []string {
		t.Helper()
		got, err := s.UsualServices(dana, message, have)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, u := range got {
			out = append(out, u.Service)
		}
		return out
	}

	teach("What are my tickets about in Linear?", "linear")
	if got := usual("any new tickets?"); got != nil {
		t.Fatalf("after one turn, got %v", got)
	}
	teach("Show the tickets about billing in Linear", "linear")
	if got := usual("any new tickets?"); !slices.Equal(got, []string{"linear"}) {
		t.Fatalf("after two turns, got %v", got)
	}
	// "about" went with Linear twice too, until other messages used it.
	teach("Tell me about whales")
	teach("Write a poem about rain")
	if got := usual("a question about cooking"); got != nil {
		t.Fatalf("an everyday word means %v", got)
	}
	if got := usual("any new tickets?"); !slices.Equal(got, []string{"linear"}) {
		t.Fatalf("tickets no longer means linear: %v", got)
	}
	// Someone else's words are their own.
	if got, _ := s.UsualServices(sam, "any new tickets?", have); len(got) != 0 {
		t.Fatalf("sam got %v", got)
	}
	// A service that's gone isn't offered.
	if got, _ := s.UsualServices(dana, "any new tickets?", []string{"email"}); len(got) != 0 {
		t.Fatalf("a disconnected service was offered: %v", got)
	}

	// With two services for the same word, the one used more comes first.
	teach("tickets from my mail", "email")
	teach("tickets from the mail", "email")
	teach("tickets", "linear")
	teach("tickets", "linear", "email")
	teach("tickets", "linear")
	if got := usual("tickets"); !slices.Equal(got, []string{"linear", "email"}) {
		t.Fatalf("order = %v", got)
	}

	list, err := s.LearnedServices(dana)
	if err != nil || len(list) != 2 || list[1].Service != "linear" || list[1].Words[0] != (ServiceWord{Word: "tickets", InUse: true}) || list[1].UsedAt.IsZero() {
		t.Fatalf("list = %+v %v", list, err)
	}
	if err := s.ForgetServices(dana, "linear"); err != nil {
		t.Fatal(err)
	}
	if got := usual("tickets"); !slices.Equal(got, []string{"email"}) {
		t.Fatalf("after forgetting linear, got %v", got)
	}
	if err := s.ForgetServices(dana, ""); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.LearnedServices(dana); len(list) != 0 {
		t.Fatalf("after forgetting all: %+v", list)
	}
}

// Words that name one thing, short words, and a message with a secret teach
// nothing.
func TestServiceWordsAreKindsOfThings(t *testing.T) {
	for _, c := range []struct {
		message string
		want    []string
	}{
		{"Open the Tickets, please: ABC-1234 for sam@example.com", []string{"open", "tickets", "please"}},
		{"Zeig mir die Aufträge", []string{"zeig", "aufträge"}},
		{"会議の予定を見せて", []string{"会議", "予定"}},
		{"회의 일정", []string{"회의", "일정"}},
	} {
		if got := serviceWords(c.message); !slices.Equal(got, c.want) {
			t.Errorf("%q = %q, want %q", c.message, got, c.want)
		}
	}
	s := newStore(t)
	owner := as(auth.OwnerID)
	for range 3 {
		if err := s.LearnServices(owner, "my password for tickets is hunter", []string{"linear"}, []string{"linear"}); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := s.LearnedServices(owner); len(list) != 0 {
		t.Fatalf("learned from a secret: %+v", list)
	}
}

// A word not used in months is forgotten.
func TestServiceWordsAge(t *testing.T) {
	s := newStore(t)
	owner := as(auth.OwnerID)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	have := []string{"linear"}
	_ = s.LearnServices(owner, "tickets", have, have)
	at = at.Add(serviceWordsFor + time.Hour)
	_ = s.LearnServices(owner, "sprint", have, have)
	list, err := s.LearnedServices(owner)
	if err != nil || len(list) != 1 || len(list[0].Words) != 1 || list[0].Words[0].Word != "sprint" {
		t.Fatalf("list = %+v %v", list, err)
	}
}
