package app

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// Deep research keeps going when the page that asked closes (#1583): the
// report is saved and the person is told it's ready. Other turns stop with
// the page.
func TestResearchKeepsGoingWhenThePageCloses(t *testing.T) {
	t.Setenv("TOSKAR_STUB_INFERENCE", "1")
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	ctx := context.Background()
	conv, err := a.Conversations.Create(ctx, "Cold brew", "general-assistant", "auto")
	if err != nil {
		t.Fatal(err)
	}
	// Knowledge only, so the test never searches the web.
	page, closePage := context.WithCancel(huginn.WithResearchSources(huginn.WithEffort(ctx, huginn.EffortResearch), huginn.ResearchKnowledge))
	var once sync.Once
	a.StubReply = func(string, []pluginapi.ChatMessage) string {
		// The page closes while the research is working.
		once.Do(closePage)
		return "Cold brew is coffee steeped in cold water."
	}
	stream, err := a.RunChat(page, "general-assistant", conv.ID, "Research cold brew", true, "auto", "")
	if err != nil {
		t.Fatal(err)
	}
	for range stream {
	}
	msgs, err := a.Conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || last.Content != "Cold brew is coffee steeped in cold water." {
		t.Fatalf("last message %s: %q", last.Role, last.Content)
	}
	list, _, err := a.Notifications.List(ctx, false, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range list {
		if n.SourceType == "research" && n.SourceID == conv.ID {
			found = n.Title == "Your research is ready: Cold brew" && n.Link == "/chat?c="+conv.ID
			if !found {
				t.Fatalf("notice %+v", n)
			}
		}
	}
	if !found {
		t.Fatalf("no research notice in %+v", list)
	}

	if researchInBackground(huginn.WithEffort(ctx, huginn.EffortThorough), conv.ID) ||
		researchInBackground(huginn.WithResearchPlan(huginn.WithEffort(ctx, huginn.EffortResearch), huginn.ResearchPlan{First: true}), conv.ID) ||
		researchInBackground(huginn.WithEffort(ctx, huginn.EffortResearch), "") {
		t.Fatal("only research in a saved chat, past its plan, keeps going")
	}
}
