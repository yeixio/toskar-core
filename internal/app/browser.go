package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/browser"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// registerBrowser adds web pages in an isolated browser (Gungnir §26): each
// chat gets its own headless Chrome, Edge, Chromium, or Brave with a fresh
// profile, which cannot reach this computer or the local network. Each page
// it opens is recorded in What left this computer.
func (a *App) registerBrowser(cfg config.Config) {
	a.browser = &browser.Manager{
		WorkDir:   filepath.Join(cfg.DataDir, "browser"),
		Guard:     &browser.Guard{},
		Sandboxed: a.python.Sandboxed,
		Opened: func(ctx context.Context, host, url string) {
			if a.Egress != nil {
				a.Egress.Add(ctx, egress.WebPage, host, url)
			}
		},
		// The other sites a page loads from, such as images, scripts,
		// fonts, and ads, once each per action (#1426).
		Loaded: func(ctx context.Context, page string, hosts []string) {
			if a.Egress == nil {
				return
			}
			for _, host := range hosts {
				a.Egress.Add(ctx, egress.WebPage, host, "loaded by the page "+page)
			}
		},
	}
	for _, t := range browser.Tools(a.browser, a.Artifacts) {
		a.Tools.Register(t)
	}
}

// BrowserView is what a chat's browser shows (#1370). With after, it waits
// up to wait for something newer. Like the others here, a chat that isn't
// this person's is an error.
func (a *App) BrowserView(ctx context.Context, conversationID string, after int64, wait time.Duration) (contracts.BrowserView, error) {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil || a.browser == nil {
		return contracts.BrowserView{}, err
	}
	return a.browser.View(ctx, conversationID, after, wait), nil
}

// TakeOverBrowser gives the page to the person; Toskar waits.
func (a *App) TakeOverBrowser(ctx context.Context, conversationID string) (contracts.BrowserView, error) {
	if err := a.mayBrowse(ctx, conversationID); err != nil {
		return contracts.BrowserView{}, err
	}
	return a.browser.TakeOver(ctx, conversationID)
}

// HandBackBrowser gives the page back to Toskar. done is false when the
// person didn't do what Toskar asked.
func (a *App) HandBackBrowser(ctx context.Context, conversationID string, done bool) (contracts.BrowserView, error) {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return contracts.BrowserView{}, err
	}
	if a.browser == nil {
		return contracts.BrowserView{}, browser.ErrNotOpen
	}
	return a.browser.HandBack(conversationID, done)
}

// BrowserInput sends the person's clicks and keys to the page they have.
// They're neither kept nor logged: a password may be among them.
func (a *App) BrowserInput(ctx context.Context, conversationID string, events []contracts.BrowserInput) error {
	if err := a.mayBrowse(ctx, conversationID); err != nil {
		return err
	}
	return a.browser.Input(conversationID, events)
}

// CloseBrowser ends the chat's turn, closes its browser, and forgets the
// page and its sign-ins.
func (a *App) CloseBrowser(ctx context.Context, conversationID string) error {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return err
	}
	a.StopChat(conversationID)
	if a.browser != nil {
		a.browser.Close(conversationID)
	}
	return nil
}

func (a *App) mayBrowse(ctx context.Context, conversationID string) error {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return err
	}
	if a.browser == nil {
		return browser.ErrNotOpen
	}
	if !a.personCapabilities(ctx).Allows(auth.CapWeb) {
		return a.capabilityOff(ctx, auth.CapWeb)
	}
	return nil
}
