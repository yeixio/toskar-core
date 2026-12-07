package voice

import (
	"context"
	"testing"
)

// hears answers "See." when left to guess and "Sí." told it's Spanish.
type hears struct{ calls []string }

func (h *hears) Transcribe(_ context.Context, _ []byte, language string) (string, error) {
	h.calls = append(h.calls, language)
	if language == "es" {
		return "Sí.", nil
	}
	return "See.", nil
}

type asks struct{ lang string }

func (a asks) Respond(context.Context, string, func(string)) error { return nil }
func (a asks) AskedLanguage(context.Context) string                { return a.lang }

// A short reply to "Did you want to switch to Spanish?" is heard in
// Spanish (#1494).
func TestHearReplyHearsTheLanguageAsked(t *testing.T) {
	h := &hears{}
	text, heard, err := HearReply(context.Background(), h, asks{"es"}, nil, "")
	if err != nil || text != "Sí." || heard != "es" {
		t.Fatalf("HearReply = %q, %q, %v", text, heard, err)
	}
	// Nothing asked: heard once, as it is.
	h = &hears{}
	if text, _, _ := HearReply(context.Background(), h, asks{}, nil, ""); text != "See." || len(h.calls) != 1 {
		t.Fatalf("unasked = %q after %v", text, h.calls)
	}
	// A pinned language stays pinned.
	h = &hears{}
	if text, _, _ := HearReply(context.Background(), h, asks{"es"}, nil, "en"); text != "See." || len(h.calls) != 1 {
		t.Fatalf("pinned = %q after %v", text, h.calls)
	}
}
