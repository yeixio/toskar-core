package reqid

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestStartKeepsAUsableIDOnly(t *testing.T) {
	if _, id := Start(context.Background(), "phone-42.a_b"); id != "phone-42.a_b" {
		t.Errorf("a client's own ID became %q", id)
	}
	for _, sent := range []string{"", "two words", "line\nbreak", strings.Repeat("x", 65), `"},{"`} {
		if _, id := Start(context.Background(), sent); id == sent || len(id) != 36 {
			t.Errorf("%q gave %q", sent, id)
		}
	}
}

func TestHandlerAddsTheID(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(Handler(slog.NewTextHandler(&out, nil))).With("part", "x")
	ctx, _ := Start(context.Background(), "abc")
	if Seen(ctx) {
		t.Error("seen before anything carried it")
	}
	log.Info("without a request")
	if strings.Contains(out.String(), Key) {
		t.Errorf("an ID from nowhere: %s", out.String())
	}
	log.InfoContext(ctx, "with one")
	if !strings.Contains(out.String(), Key+"=abc") || !Seen(ctx) {
		t.Errorf("no ID, or not noted: %s", out.String())
	}
	if Use(context.Background()) != "" {
		t.Error("work without a request has an ID")
	}
}
