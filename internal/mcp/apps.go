package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yeixio/toskar-core/internal/outbound"
	"github.com/yeixio/toskar-core/internal/plugbox"
	"github.com/yeixio/toskar-core/internal/tools"
)

// MCP Apps (#587): a tool can name a page, a ui:// resource, that shows what
// it answered. The page is HTML from the source, so it runs in a frame with
// no access to Toskar, and asks for what it needs through Toskar.
const (
	uiExtension = "io.modelcontextprotocol/ui"
	pageMime    = "text/html;profile=mcp-app"

	maxPage       = 8 << 20
	maxPageResult = 4 << 20
)

// toolMeta is what Toskar uses of a tool's _meta.
type toolMeta struct {
	UI *toolUI `json:"ui,omitempty"`
}

type toolUI struct {
	ResourceURI string   `json:"resourceUri,omitempty"`
	Visibility  []string `json:"visibility,omitempty"`
}

// UnmarshalJSON also reads the older flat name for the page.
func (t *toolMeta) UnmarshalJSON(b []byte) error {
	var in struct {
		UI  json.RawMessage `json:"ui"`
		Old json.RawMessage `json:"ui/resourceUri"`
	}
	// What a server puts here never makes its tools unreadable.
	_ = json.Unmarshal(b, &in)
	var ui toolUI
	_ = json.Unmarshal(in.UI, &ui)
	if ui.ResourceURI == "" {
		_ = json.Unmarshal(in.Old, &ui.ResourceURI)
	}
	if ui.ResourceURI != "" || ui.Visibility != nil {
		t.UI = &ui
	}
	return nil
}

// page is the page that shows the tool's answers, empty for most tools.
func (t RemoteTool) page() string {
	if t.Meta == nil || t.Meta.UI == nil || !strings.HasPrefix(t.Meta.UI.ResourceURI, "ui://") {
		return ""
	}
	return t.Meta.UI.ResourceURI
}

// seenBy reports whether the tool is for the model, or for the app, which is
// the source's own page. A tool that doesn't say is for both.
func (t RemoteTool) seenBy(who string) bool {
	return t.Meta == nil || t.Meta.UI == nil || t.Meta.UI.Visibility == nil || slices.Contains(t.Meta.UI.Visibility, who)
}

// ToolAnswer is one call of a source's tool, as its page gets it.
type ToolAnswer struct {
	Source, SourceName string
	Tool, Title        string
	// Page is the ui:// address of the page for it, empty when it has none.
	Page   string
	Args   map[string]any
	Result json.RawMessage
}

type answersKey struct{}

// WithAnswers has told get each answer of a source's tool as the source gave
// it, besides what the model reads.
func WithAnswers(ctx context.Context, told func(ToolAnswer)) context.Context {
	return context.WithValue(ctx, answersKey{}, told)
}

// tellAnswer tells the caller what a tool answered, without the source's
// secrets.
func (m *Manager) tellAnswer(ctx context.Context, srv *server, name string, args map[string]any, res callToolResult, secrets []string) {
	told, ok := ctx.Value(answersKey{}).(func(ToolAnswer))
	if !ok {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil || len(raw) > maxPageResult {
		return
	}
	var plain any
	if json.Unmarshal(raw, &plain) != nil {
		return
	}
	if raw, err = json.Marshal(scrub(plain, secrets)); err != nil {
		return
	}
	a := ToolAnswer{Source: srv.id, Tool: name, Title: name, Args: args, Result: raw}
	m.mu.Lock()
	a.SourceName = srv.spec.Name
	for _, t := range srv.tools {
		if t.Name == name {
			a.Title, a.Page = displayName(t), t.page()
		}
	}
	m.mu.Unlock()
	told(a)
}

// PageTool is a source's tool that its page may call. The model isn't
// offered it when hidden is set, so no profile says how it's allowed.
func (m *Manager) PageTool(id, name string) (def tools.Definition, hidden bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	srv, ok := m.servers[id]
	if !ok {
		return def, false, fmt.Errorf("%w %q", ErrUnknown, id)
	}
	for _, t := range srv.tools {
		if t.Name == name && t.seenBy("app") {
			return m.definition(srv, t), !t.seenBy("model"), nil
		}
	}
	return def, false, fmt.Errorf("%s has no tool %q for its page", srv.spec.Name, name)
}

// PageResource reads one of a source's resources for its page, as the source
// gave it.
func (m *Manager) PageResource(ctx context.Context, id, uri string) (json.RawMessage, error) {
	c, err := m.liveByID(ctx, id)
	if err != nil {
		return nil, err
	}
	contents, err := c.ReadResource(ctx, uri)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]any{"contents": contents})
	if err == nil && len(raw) > maxPageResult*2 {
		err = errors.New("that resource is too big")
	}
	return raw, err
}

// Page is a source's page, ready to show in a frame.
type Page struct {
	HTML string
	// Policy is the Content-Security-Policy that keeps it apart: it can't
	// reach Toskar, and reaches only Domains.
	Policy  string
	Domains []string
	// Border is set when the page asks to be shown with a border or without.
	Border *bool
}

type pageMeta struct {
	UI struct {
		CSP struct {
			Connect  []string `json:"connectDomains"`
			Resource []string `json:"resourceDomains"`
			Frame    []string `json:"frameDomains"`
		} `json:"csp"`
		PrefersBorder *bool `json:"prefersBorder"`
	} `json:"ui"`
}

// ReadPage reads a source's page.
func (m *Manager) ReadPage(ctx context.Context, id, uri string) (Page, error) {
	if !strings.HasPrefix(uri, "ui://") {
		return Page{}, errors.New("that isn't a page")
	}
	c, err := m.liveByID(ctx, id)
	if err != nil {
		return Page{}, err
	}
	contents, err := c.ReadResource(ctx, uri)
	if err != nil {
		return Page{}, err
	}
	for _, ct := range contents {
		if strings.ReplaceAll(strings.ToLower(ct.MimeType), " ", "") != pageMime {
			continue
		}
		html := ct.Text
		if html == "" {
			raw, err := base64.StdEncoding.DecodeString(ct.Blob)
			if err != nil {
				return Page{}, errors.New("its page can't be read")
			}
			html = string(raw)
		}
		if len(html) > maxPage {
			return Page{}, errors.New("its page is too big to show")
		}
		var meta pageMeta
		_ = json.Unmarshal(ct.Meta, &meta)
		m.mu.Lock()
		var hosts []plugbox.Host
		boxed := false
		if srv, ok := m.servers[id]; ok && srv.spec.Bundle != nil {
			boxed, hosts = srv.spec.Bundle.Sandboxed, srv.spec.Bundle.Hosts
		}
		m.mu.Unlock()
		csp := meta.UI.CSP
		p := Page{HTML: html, Border: meta.UI.PrefersBorder}
		may := func(domains []string) []string {
			var out []string
			for _, d := range domains {
				source, host, port, ok := pageDomain(d)
				// Nothing Toskar can't see leaves while nothing may, and a
				// page gets no further than its plugin.
				if !ok || outbound.On() || boxed && !plugbox.May(hosts, host, port) || slices.Contains(out, source) || len(out) == 50 {
					continue
				}
				out = append(out, source)
				if !slices.Contains(p.Domains, host) {
					p.Domains = append(p.Domains, host)
				}
			}
			return out
		}
		p.Policy = pagePolicy(may(csp.Connect), may(csp.Resource), may(csp.Frame))
		return p, nil
	}
	return Page{}, errors.New("its page isn't in the format for pages")
}

var publicNameRe = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

// pageDomain reads an address a page says it needs. Only encrypted
// connections to names on the internet are taken: a page runs in the
// person's browser, which could otherwise reach the home network and Toskar.
func pageDomain(raw string) (source, host string, port int, ok bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "wss" || u.User != nil {
		return "", "", 0, false
	}
	host, port = u.Hostname(), 443
	if !publicNameRe.MatchString(host) || plugbox.HomeName(host) {
		return "", "", 0, false
	}
	source = u.Scheme + "://" + host
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
			return "", "", 0, false
		}
		source += net.JoinHostPort("", p)
	}
	return source, host, port, true
}

// pagePolicy keeps a page apart. The sandbox gives it an origin of its own,
// also when it's opened by itself, and nothing here names Toskar's address,
// so it can't load or send anything there.
func pagePolicy(connect, resource, frame []string) string {
	list := func(name, always string, more []string) string {
		all := strings.TrimSpace(always + " " + strings.Join(more, " "))
		if all == "" {
			all = "'none'"
		}
		return name + " " + all
	}
	return strings.Join([]string{
		"sandbox allow-scripts allow-forms",
		"default-src 'none'",
		list("script-src", "'unsafe-inline' 'unsafe-eval' blob: data:", resource),
		list("style-src", "'unsafe-inline' blob: data:", resource),
		list("img-src", "blob: data:", resource),
		list("font-src", "blob: data:", resource),
		list("media-src", "blob: data:", resource),
		list("worker-src", "blob:", resource),
		list("connect-src", "", connect),
		list("frame-src", "", frame),
		"object-src 'none'", "base-uri 'none'", "form-action 'none'", "frame-ancestors 'self'",
	}, "; ")
}
