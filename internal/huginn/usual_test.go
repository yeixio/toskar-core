package huginn

import (
	"context"
	"slices"
	"testing"

	"github.com/yeixio/toskar-core/internal/tools"
)

// A service the person usually uses for a request is offered without being
// named, but its changes only when the message asks for one (#192).
func TestUsualServicesAreOffered(t *testing.T) {
	tools.SetConnected("mcp:tracker", []tools.Definition{
		{ID: "tracker.list", Risk: tools.RiskRead},
		{ID: "tracker.create", Risk: tools.RiskWrite},
		{ID: "tracker.now", Risk: tools.RiskRead, Prefetch: true},
	})
	t.Cleanup(func() { tools.SetConnected("mcp:tracker", nil) })
	available := []string{"internet.search", "tracker.create", "tracker.list", "tracker.now"}
	ctx := WithUsual(context.Background(), []string{"tracker", "gone"})

	const ask = "any tickets for me?"
	if got := ToolsFor(Chat, ask, available); len(got) != 0 {
		t.Fatalf("offered without learning: %v", got)
	}
	got, on := WithUsualTools(ctx, ask, nil, available)
	if !slices.Equal(got, []string{"tracker.list"}) || !slices.Equal(on, []string{"tracker"}) {
		t.Fatalf("a question got %v, %v", got, on)
	}
	if got, _ = WithUsualTools(ctx, "create a ticket about the door", nil, available); !slices.Equal(got, []string{"tracker.create", "tracker.list"}) {
		t.Fatalf("a request for a change got %v", got)
	}
	if got, on = WithUsualTools(context.Background(), ask, []string{"internet.search"}, available); !slices.Equal(got, []string{"internet.search"}) || on != nil {
		t.Fatalf("with nothing learned, got %v, %v", got, on)
	}
}
