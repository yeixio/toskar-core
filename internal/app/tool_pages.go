package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A plugin's page under an answer (#587): the answer keeps which page, and
// the chat keeps what the tool was asked and answered. The page's HTML comes
// from the source each time it's shown, in a frame at an address of its own.

const (
	maxAnswerPages = 4
	frameKept      = 10 * time.Minute
	maxFrames      = 24
)

// pageFrames are the pages about to be shown, each at an address nobody can
// guess, since a frame can't send a key.
type pageFrames struct {
	mu   sync.Mutex
	list []pageFrame
}

type pageFrame struct {
	token string
	page  mcp.Page
	until time.Time
}

func (f *pageFrames) add(p mcp.Page, now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.list[:0]
	for _, x := range f.list {
		if now.Before(x.until) {
			kept = append(kept, x)
		}
	}
	if len(kept) >= maxFrames {
		kept = append(kept[:0], kept[len(kept)-maxFrames+1:]...)
	}
	clear(f.list[len(kept):])
	token := rand.Text()
	f.list = append(kept, pageFrame{token: token, page: p, until: now.Add(frameKept)})
	return token
}

func (f *pageFrames) get(token string, now time.Time) (mcp.Page, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.list {
		if x.token == token && now.Before(x.until) {
			return x.page, true
		}
	}
	return mcp.Page{}, false
}

// keepPage keeps what a tool answered for its page, and adds the page to the
// answer.
func (e *chatExecEnv) keepPage(ctx context.Context, ans mcp.ToolAnswer) {
	if ans.Page == "" || e.conversationID == "" || e.trace == nil || !e.trace.roomForPage() {
		return
	}
	if save, _ := e.app.Settings.GetBool(ctx, "save_chat_history", true); !save {
		return
	}
	if ans.Args == nil {
		ans.Args = map[string]any{}
	}
	args, err := json.Marshal(ans.Args)
	if err != nil {
		return
	}
	id := uuid.NewString()
	if _, err := e.app.DB.SQL.ExecContext(ctx, `INSERT INTO tool_pages (id, conversation_id, profile_id, source_id, source_name, tool, title, uri, args, result, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, e.conversationID, e.profile.ID, ans.Source, ans.SourceName, ans.Tool, ans.Title, ans.Page, string(args), string(ans.Result), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		if e.app.Logger != nil {
			e.app.Logger.WarnContext(ctx, "keep a tool's page", "err", err)
		}
		return
	}
	e.trace.page(contracts.AnswerPage{ID: id, Title: ans.Title, Source: ans.SourceName})
}

type keptPage struct {
	profile, source, sourceName, tool, title, uri, args, result string
}

// keptPage is one of the caller's chat's pages.
func (a *App) keptPage(ctx context.Context, conversationID, id string) (keptPage, error) {
	if _, err := a.Conversations.Get(ctx, conversationID); err != nil {
		return keptPage{}, api.ErrPageNotFound
	}
	var p keptPage
	err := a.DB.SQL.QueryRowContext(ctx, `SELECT profile_id, source_id, source_name, tool, title, uri, args, result FROM tool_pages WHERE id = ? AND conversation_id = ?`, id, conversationID).
		Scan(&p.profile, &p.source, &p.sourceName, &p.tool, &p.title, &p.uri, &p.args, &p.result)
	if errors.Is(err, sql.ErrNoRows) {
		err = api.ErrPageNotFound
	}
	// Someone who no longer gets the source's tools doesn't get its page.
	if rule, limited := a.toolAccessRules(ctx)["mcp:"+p.source]; err == nil && limited && !mayUseSource(rule, auth.PrincipalFrom(ctx), p.profile) {
		err = api.ErrPageNotFound
	}
	return p, err
}

// ToolPage is a page to show, with what its tool was asked and answered.
func (a *App) ToolPage(ctx context.Context, conversationID, id string) (contracts.ToolPage, error) {
	p, err := a.keptPage(ctx, conversationID, id)
	if err != nil {
		return contracts.ToolPage{}, err
	}
	page, err := a.MCP.ReadPage(ctx, p.source, p.uri)
	if err != nil {
		return contracts.ToolPage{}, err
	}
	// The browser goes there, where Toskar can't see it.
	for _, d := range page.Domains {
		a.Egress.Add(context.WithoutCancel(ctx), egress.Connector, d, "a page from "+p.sourceName+" may load from there")
	}
	out := contracts.ToolPage{ID: id, Source: p.sourceName, Tool: p.tool, Title: p.title, Args: map[string]any{}, Result: map[string]any{}, Border: page.Border}
	if err := errors.Join(json.Unmarshal([]byte(p.args), &out.Args), json.Unmarshal([]byte(p.result), &out.Result)); err != nil {
		return contracts.ToolPage{}, err
	}
	out.Frame = "/api/v1/page-frames/" + a.toolFrames.add(page, time.Now())
	return out, nil
}

// PageFrame is a page's HTML, and the policy that keeps it apart.
func (a *App) PageFrame(token string) (html, policy string, ok bool) {
	p, ok := a.toolFrames.get(token, time.Now())
	return p.HTML, p.Policy, ok
}

// CallPageTool runs a tool of the page's own source for it, with the
// permission it has in the chat, and answers as the source did.
func (a *App) CallPageTool(ctx context.Context, conversationID, id, name string, args map[string]any) (json.RawMessage, error) {
	p, err := a.keptPage(ctx, conversationID, id)
	if err != nil {
		return nil, err
	}
	def, hidden, err := a.MCP.PageTool(p.source, name)
	if err != nil {
		return nil, err
	}
	profile, err := a.Profiles.Get(ctx, p.profile)
	if err != nil {
		if profile, err = a.Profiles.Get(ctx, a.defaultProfileID(ctx)); err != nil {
			return nil, err
		}
	}
	// A tool the model isn't offered is in no profile's list.
	policy := def.DefaultPolicy
	if !hidden {
		policy = tools.PolicyForProfile(a.withToolAccess(ctx, tools.WithConnected(profile)), def.ID)
	}
	if publicAudience(profile) && !tools.Contained(def.Risk) {
		policy = tools.PolicyDeny
	}
	var answer json.RawMessage
	ctx = mcp.WithAnswers(ctx, func(ans mcp.ToolAnswer) { answer = ans.Result })
	ctx = withChatProfile(artifacts.WithConversation(ctx, conversationID), profile.ID)
	_, err = a.Tools.Execute(ctx, def.ID, args, policy, "a page from "+p.sourceName+" asks for this", map[string]any{
		"conversation_id": conversationID, "page": id, "page_source": p.sourceName, "tool_name": def.Name,
	})
	if answer != nil {
		// A tool's own error is an answer too.
		return answer, nil
	}
	if err == nil {
		err = errors.New("the answer is too big for a page")
	}
	return nil, err
}

// ReadPageResource reads a resource of the page's own source for it.
func (a *App) ReadPageResource(ctx context.Context, conversationID, id, uri string) (json.RawMessage, error) {
	p, err := a.keptPage(ctx, conversationID, id)
	if err != nil {
		return nil, err
	}
	return a.MCP.PageResource(ctx, p.source, uri)
}
