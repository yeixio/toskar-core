package app

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/locale"
)

// Every turn knows the date and time where the person is.
func TestTurnKnowsDateAndTime(t *testing.T) {
	juneau, err := time.LoadLocation("America/Juneau")
	if err != nil {
		t.Skip("no time zone data")
	}
	at := time.Date(2026, 10, 3, 1, 42, 0, 0, time.UTC)
	if got, want := nowLine(at, juneau), "Friday, October 2, 2026 (AKDT, UTC-08:00, America/Juneau)"; !strings.Contains(got, want) {
		t.Fatalf("line = %q, want %q", got, want)
	}
	// The minute isn't in the system prompt, so it stays the same all day
	// and the model server's cache holds (#1524); it goes with the question.
	if later := nowLine(at.Add(3*time.Hour), juneau); later != nowLine(at, juneau) {
		t.Fatalf("the system line changed within the day: %q", later)
	}
	if got := timeNote(at, juneau); !strings.Contains(got, "5:42 PM AKDT") || !strings.Contains(got, "Friday") {
		t.Fatalf("time note = %q", got)
	}
	ctx := locale.WithTimeZone(context.Background(), "America/Juneau")
	env := &chatExecEnv{ctx: ctx, startedAt: at}
	if got := env.TurnInstructions(ctx, "what day is it?"); !strings.Contains(got, "Friday, October 2, 2026") || strings.Contains(got, "5:42") {
		t.Fatalf("instructions = %q", got)
	}
	if got := env.TimeNote(ctx); !strings.Contains(got, "5:42 PM") {
		t.Fatalf("time note = %q", got)
	}
	// An unknown zone keeps this computer's.
	if locale.TimeZone(locale.WithTimeZone(context.Background(), "Mars/Olympus")) != time.Local {
		t.Fatal("an unknown zone was used")
	}
}

// noTimeNote is a message as the person wrote it, without the time sent
// with it (#1524).
func noTimeNote(s string) string {
	return timeNoteRE.ReplaceAllString(s, "")
}

var timeNoteRE = regexp.MustCompile(`\(Current time for the user: [^)]*\)\n\n`)
