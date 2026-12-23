package app

import (
	"context"
	"net/url"

	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/huginn"
)

// researchInBackground reports whether a chat turn is deep research that
// keeps going after the page that asked for it closes (#1583): research
// effort in a saved chat, unless it only answers with the plan to edit.
func researchInBackground(ctx context.Context, conversationID string) bool {
	return conversationID != "" && huginn.EffortFrom(ctx) == huginn.EffortResearch && !huginn.ResearchPlanFrom(ctx).First
}

// researchReadyNotice tells the person their report is ready when the page
// that asked for it was closed before it was: in the notification center, on
// their phones, and on the desktop.
func (a *App) researchReadyNotice(ctx context.Context, conversationID, title string) {
	if a.Notifications == nil {
		return
	}
	m := notice("researchReadyUntitled", nil, "researchReadyBody", nil)
	if title != "" {
		m = notice("researchReady", map[string]any{"title": title}, "researchReadyBody", nil)
	}
	_, _ = a.Notifications.Notify(context.WithoutCancel(ctx), gjallarhorn.Request{
		SourceType: "research",
		SourceID:   conversationID,
		Category:   gjallarhorn.CategoryAutomation,
		Severity:   gjallarhorn.SeveritySuccess,
		Link:       chatLink(conversationID),
		Message:    m,
		Channels:   []string{"desktop"},
	})
}

// chatLink opens a chat in the web app.
func chatLink(conversationID string) string {
	return "/chat?c=" + url.QueryEscape(conversationID)
}
