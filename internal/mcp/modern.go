package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MCP from 2026-07-28 on has no handshake: every request says which version
// it speaks and what the client can do, and a server asks for more by
// answering a request with questions. Toskar asks a server which versions it
// has before anything else, and shakes hands the old way with one that
// doesn't know the question.

// ModernVersion is the newest version this client speaks.
const ModernVersion = "2026-07-28"

// What requests and answers carry in _meta from ModernVersion on.
const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaClient       = "io.modelcontextprotocol/clientInfo"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaLogLevel     = "io.modelcontextprotocol/logLevel"
	metaServer       = "io.modelcontextprotocol/serverInfo"
)

// Errors only a server that speaks ModernVersion or later answers with.
const (
	codeHeaderMismatch     = -32020
	codeMissingCapability  = -32021
	codeUnsupportedVersion = -32022
)

// probeWait is how long a server has to say which versions it speaks before
// Toskar tries the old way as well.
var probeWait = 15 * time.Second

// probeAgain is how long a server that couldn't be asked isn't asked again.
const probeAgain = 30 * 24 * time.Hour

// maxInputRounds is how often a server may answer one request with
// questions.
const maxInputRounds = 10

// errProbeEnded means the server stopped when asked for its versions, as
// some older ones do. A new connection has to start without asking.
type errProbeEnded struct{ err error }

func (e *errProbeEnded) Error() string { return e.err.Error() }
func (e *errProbeEnded) Unwrap() error { return e.err }

// errNotModern means an HTTP server refused the question without a
// modern server's error.
var errNotModern = errors.New("the server doesn't speak this version")

type discoverResult struct {
	SupportedVersions []string                   `json:"supportedVersions"`
	Capabilities      serverCapabilities         `json:"capabilities"`
	Instructions      string                     `json:"instructions,omitempty"`
	Meta              map[string]json.RawMessage `json:"_meta"`
}

func modernCode(code int) bool {
	return code == codeHeaderMismatch || code == codeMissingCapability || code == codeUnsupportedVersion
}

// probe is the question which versions a server speaks, and its answer.
type probe struct {
	c      *Client
	key    string
	answer chan message
}

func (p *probe) end() {
	p.c.mu.Lock()
	delete(p.c.pending, p.key)
	p.c.mu.Unlock()
}

// late takes an answer that came after Toskar stopped waiting for it, or is
// still to come within wait.
func (p *probe) late(ctx context.Context, wait time.Duration) (discoverResult, bool) {
	var m message
	select {
	case m = <-p.answer:
	default:
		select {
		case m = <-p.answer:
		case <-ctx.Done():
			return discoverResult{}, false
		case <-time.After(wait):
			return discoverResult{}, false
		}
	}
	d, modern, err := readDiscover(m)
	return d, modern && err == nil
}

// discover asks the server which versions it speaks. Without an error,
// modern says whether to go on with ModernVersion or shake hands. silent
// means it said nothing in time; its answer may still come.
func (c *Client) discover(ctx context.Context, p *probe) (d discoverResult, modern, silent bool, err error) {
	p.c, p.key, p.answer = c, strconv.FormatInt(c.nextID.Add(1), 10), make(chan message, 1)
	c.mu.Lock()
	c.pending[p.key] = p.answer
	c.mu.Unlock()
	sctx, cancel := context.WithCancel(ctx) // ends an HTTP request too
	defer cancel()
	slow := make(chan struct{})
	timer := time.AfterFunc(probeWait, func() { close(slow); cancel() })
	defer timer.Stop()
	err = c.t.Send(sctx, mustJSON(message{JSONRPC: "2.0", ID: json.RawMessage(p.key), Method: "server/discover", Params: mustJSON(c.withMeta(nil))}))
	if err != nil {
		var refused *rpcError
		select {
		case <-slow:
			return d, false, true, nil
		default:
		}
		switch {
		case ctx.Err() != nil:
			return d, false, false, ctx.Err()
		case errors.Is(err, errNotModern):
			return d, false, false, nil
		case errors.As(err, &refused):
			d, modern, err = readDiscover(message{Error: refused})
			return d, modern, false, err
		case !c.overHTTP():
			return d, false, false, &errProbeEnded{err}
		}
		return d, false, false, err
	}
	select {
	case <-ctx.Done():
		return d, false, false, ctx.Err()
	case <-slow:
		return d, false, true, nil
	case <-c.done:
		return d, false, false, &errProbeEnded{c.Err()}
	case m := <-p.answer:
		d, modern, err = readDiscover(m)
		return d, modern, false, err
	}
}

// readDiscover reads the answer to server/discover.
func readDiscover(m message) (d discoverResult, modern bool, err error) {
	if m.Error != nil {
		if !modernCode(m.Error.Code) {
			return d, false, nil
		}
		if m.Error.Code != codeUnsupportedVersion {
			return d, false, m.Error
		}
		var data struct {
			Supported []string `json:"supported"`
		}
		_ = json.Unmarshal(m.Error.Data, &data)
		d.SupportedVersions = data.Supported
	} else if json.Unmarshal(m.Result, &d) != nil {
		return d, false, nil
	}
	switch {
	case m.Error == nil && slices.Contains(d.SupportedVersions, ModernVersion):
		return d, true, nil
	case len(d.SupportedVersions) == 0 || slices.ContainsFunc(d.SupportedVersions, func(v string) bool { return supportedVersions[v] }):
		return d, false, nil
	}
	return d, false, unsupportedVersion(strings.Join(d.SupportedVersions, ", "))
}

// settle goes on with ModernVersion.
func (c *Client) settle(ctx context.Context, d discoverResult) {
	c.modern, c.Version, c.Instructions = true, ModernVersion, d.Instructions
	_ = json.Unmarshal(d.Meta[metaServer], &c.Server)
	c.logs = d.Capabilities.Logging != nil
	c.have(d.Capabilities)
	c.speak(ModernVersion)
	// Changes to the tool list have to be asked for. Over HTTP that would
	// keep a request open the whole time, so there the list is read again
	// when it's needed.
	if t := d.Capabilities.Tools; t != nil && t.ListChanged && c.hooks.ToolsChanged != nil && !c.overHTTP() {
		id := strconv.FormatInt(c.nextID.Add(1), 10)
		_ = c.t.Send(ctx, mustJSON(message{JSONRPC: "2.0", ID: json.RawMessage(id), Method: "subscriptions/listen",
			Params: mustJSON(c.withMeta(map[string]any{"notifications": map[string]any{"toolsListChanged": true}}))}))
	}
}

// speak tells the transport which version its requests are in.
func (c *Client) speak(version string) {
	if v, ok := c.t.(interface{ SetProtocolVersion(string) }); ok {
		v.SetProtocolVersion(version)
	}
}

func (c *Client) overHTTP() bool {
	_, ok := c.t.(*streamable)
	return ok
}

// withMeta is a request's params with what every request says from
// ModernVersion on.
func (c *Client) withMeta(params any) map[string]any {
	out := map[string]any{}
	if p, ok := params.(map[string]any); ok {
		maps.Copy(out, p)
	}
	meta := map[string]any{metaVersion: ModernVersion, metaClient: c.info, metaCapabilities: c.caps}
	if c.logs {
		meta[metaLogLevel] = "info"
	}
	out["_meta"] = meta
	return out
}

// params are a request's params in the version the server speaks.
func (c *Client) params(params any) json.RawMessage {
	if c.modern {
		return mustJSON(c.withMeta(params))
	}
	if params == nil {
		return nil
	}
	return mustJSON(params)
}

// cancelled tells the server to stop working on a request. Over HTTP a
// modern server sees the request end instead.
func (c *Client) cancelled(ctx context.Context, id int64) {
	if c.modern && c.overHTTP() {
		return
	}
	_ = c.notify(context.WithoutCancel(ctx), "notifications/cancelled", map[string]any{"requestId": id, "reason": "cancelled"})
}

// inputRequired is an answer that asks for something first.
type inputRequired struct {
	ResultType    string                     `json:"resultType"`
	InputRequests map[string]json.RawMessage `json:"inputRequests"`
	RequestState  *string                    `json:"requestState"`
}

// more reads what a server wants before it answers, gathers it, and returns
// the params to ask again with, or nil when the answer is complete.
func (c *Client) more(ctx context.Context, method string, params any, result json.RawMessage, round int) (map[string]any, error) {
	var in inputRequired
	if !c.modern || json.Unmarshal(result, &in) != nil || in.ResultType == "" || in.ResultType == "complete" {
		return nil, nil
	}
	asks := method == "tools/call" || method == "resources/read" || method == "prompts/get"
	if in.ResultType != "input_required" || !asks || in.InputRequests == nil && in.RequestState == nil {
		return nil, fmt.Errorf("the server sent a reply Toskar could not read: a result of type %q", truncate(in.ResultType, 40))
	}
	if round >= maxInputRounds {
		return nil, errors.New("the server kept asking for more instead of answering")
	}
	next := map[string]any{}
	if p, ok := params.(map[string]any); ok {
		maps.Copy(next, p)
	}
	// Both belong to this one answer.
	delete(next, "inputResponses")
	delete(next, "requestState")
	if in.RequestState != nil {
		next["requestState"] = *in.RequestState
	}
	if len(in.InputRequests) == 0 {
		// It only wants to be asked again, as a busy server does.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(round+1) * 200 * time.Millisecond):
		}
		return next, nil
	}
	answers := map[string]any{}
	for key, raw := range in.InputRequests {
		var req message
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, fmt.Errorf("the server sent a reply Toskar could not read: %w", err)
		}
		res, rerr := c.serve(ctx, req)
		if rerr != nil {
			return nil, rerr
		}
		answers[key] = res
	}
	next["inputResponses"] = answers
	return next, nil
}

// headerParam is a tool's argument that also goes in a header.
type headerParam struct {
	name string
	path []string
}

// know takes the tools a server is known to have, so that calls carry the
// headers they ask for. It leaves out the ones that ask for headers in a way
// that isn't allowed.
func (c *Client) know(list []RemoteTool) []RemoteTool {
	t, ok := c.t.(*streamable)
	if !ok || !c.modern {
		return list
	}
	out := make([]RemoteTool, 0, len(list))
	headers := map[string][]headerParam{}
	for _, tool := range list {
		params, err := headerParams(tool.InputSchema)
		if err != nil {
			if c.hooks.Log != nil {
				c.hooks.Log("warning", fmt.Sprintf("Left out the tool %s: %v", tool.Name, err))
			}
			continue
		}
		if len(params) > 0 {
			headers[tool.Name] = params
		}
		out = append(out, tool)
	}
	t.mu.Lock()
	t.headers = headers
	t.mu.Unlock()
	return out
}

const headerKeyword = "x-mcp-header"

var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// headerParams finds the arguments a tool wants in headers.
func headerParams(schema json.RawMessage) ([]headerParam, error) {
	if !strings.Contains(string(schema), headerKeyword) {
		return nil, nil
	}
	var root any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, err
	}
	var out []headerParam
	seen := map[string]bool{}
	// reachable is whether only properties lead here from the top.
	var walk func(v any, path []string, reachable bool) error
	walk = func(v any, path []string, reachable bool) error {
		if list, ok := v.([]any); ok {
			for _, e := range list {
				if err := walk(e, nil, false); err != nil {
					return err
				}
			}
			return nil
		}
		s, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		if h, ok := s[headerKeyword]; ok {
			name, _ := h.(string)
			switch {
			case !headerToken.MatchString(name):
				return fmt.Errorf("%q can't be the name of a header", name)
			case !reachable || len(path) == 0:
				return fmt.Errorf("it wants the header %q from a place in its settings that isn't allowed", name)
			case seen[strings.ToLower(name)]:
				return fmt.Errorf("it wants the header %q twice", name)
			case !slices.Contains([]any{"string", "integer", "boolean"}, plainType(s["type"])):
				return fmt.Errorf("the header %q can only be text, a whole number, or yes or no", name)
			}
			seen[strings.ToLower(name)] = true
			out = append(out, headerParam{name: name, path: path})
		}
		for key, sub := range s {
			switch key {
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
				props, _ := sub.(map[string]any)
				for name, p := range props {
					if err := walk(p, append(slices.Clone(path), name), reachable && key == "properties"); err != nil {
						return err
					}
				}
			case "default", "const", "enum", "examples": // values, not schemas
			default:
				if err := walk(sub, nil, false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, nil, true); err != nil {
		return nil, err
	}
	return out, nil
}

// plainType is a schema's type, also when it may be null.
func plainType(v any) any {
	if list, ok := v.([]any); ok {
		list = slices.DeleteFunc(slices.Clone(list), func(e any) bool { return e == "null" })
		if len(list) == 1 {
			return list[0]
		}
		return nil
	}
	return v
}

// requestHeaders repeats in headers what a request is about, so that a
// server's own network can route it unread.
func requestHeaders(h http.Header, msg []byte, headers map[string][]headerParam) {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Name      string         `json:"name"`
			URI       string         `json:"uri"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	dec := json.NewDecoder(strings.NewReader(string(msg)))
	dec.UseNumber()
	if dec.Decode(&m) != nil || m.Method == "" {
		return
	}
	h.Set("Mcp-Method", m.Method)
	switch {
	case m.Method == "resources/read":
		h.Set("Mcp-Name", headerValue(m.Params.URI))
	case m.Method == "tools/call" || m.Method == "prompts/get" || strings.HasPrefix(m.Method, "events/") && m.Params.Name != "":
		h.Set("Mcp-Name", headerValue(m.Params.Name))
	}
	if m.Method != "tools/call" {
		return
	}
	for _, p := range headers[m.Params.Name] {
		var v any = m.Params.Arguments
		for _, key := range p.path {
			sub, _ := v.(map[string]any)
			v = sub[key]
		}
		switch v := v.(type) {
		case string:
			h.Set("Mcp-Param-"+p.name, headerValue(v))
		case bool:
			h.Set("Mcp-Param-"+p.name, strconv.FormatBool(v))
		case json.Number:
			s := v.String()
			if f, err := v.Float64(); err == nil && strings.ContainsAny(s, ".eE") {
				s = strconv.FormatFloat(f, 'f', -1, 64)
			}
			h.Set("Mcp-Param-"+p.name, s)
		}
	}
}

// headerValue is text as a header's value, in Base64 when it can't be sent as
// it is.
func headerValue(s string) string {
	if strings.TrimSpace(s) != s || strings.HasPrefix(s, "=?base64?") || strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) {
		return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
	}
	return s
}
