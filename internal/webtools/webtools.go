// Package webtools turns a web API into tools with no code (#1139): an
// OpenAPI description, or a single request with {placeholders}. Each
// operation is a tool: a GET reads, anything else asks first. The API's
// key is kept in the secrets directory and added only when a call is sent,
// and never reaches the model.
package webtools

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/netguard"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Param is one argument of an operation.
type Param struct {
	Name        string `json:"name"`
	In          string `json:"in"` // path, query, or body
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// Operation is one call the API offers, and one tool.
type Operation struct {
	ID          string  `json:"id"`
	Method      string  `json:"method"`
	Path        string  `json:"path"`
	Summary     string  `json:"summary"`
	Description string  `json:"description,omitempty"`
	Params      []Param `json:"params,omitempty"`
	// Risk overrides what the method says, read or write: an Admin marks a
	// POST that only searches as read, or a GET that changes things as
	// write (#1593).
	Risk string `json:"risk,omitempty"`
}

// API is a web API and its operations.
type API struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	// AuthHeader is the header the key goes in, such as Authorization or
	// X-API-Key. Its value is a secret.
	AuthHeader string `json:"auth_header,omitempty"`
	// AuthQuery, when set, is the query parameter the key goes in instead.
	AuthQuery string `json:"auth_query,omitempty"`
	HasKey    bool   `json:"has_key"`
	// OAuth, when set, gets each call's token instead of a key (#1593).
	OAuth *OAuth `json:"oauth,omitempty"`
	// LocalNetwork allows an address on the local network, such as a
	// company's own server. The Admin who adds the API says so.
	LocalNetwork bool        `json:"local_network,omitempty"`
	Operations   []Operation `json:"operations"`
	Source       string      `json:"source"` // openapi or request
	CreatedBy    string      `json:"created_by,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
	// Version counts the changes since it was added; UpdatedBy and
	// UpdatedAt are the last one's (#1593).
	Version   int        `json:"version"`
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// MaxOperations is the most tools one API makes.
const MaxOperations = 40

// maxResult is how much of a response the model gets.
const maxResult = 16000

// ErrNotFound is an unknown API.
var ErrNotFound = contracts.NewError("WEB_TOOL_NOT_FOUND", nil, errors.New("no such web API"))

// Secrets keeps keys. *auth.SecretStore is one.
type Secrets interface {
	Write(name, value string) error
	Read(name string) (string, error)
	Delete(name string) error
}

// Registry is the tool registry.
type Registry interface {
	Register(t tools.Tool)
	Unregister(id string)
}

// Store keeps web APIs and registers their tools.
type Store struct {
	db       *sql.DB
	secrets  Secrets
	registry Registry
	// Client sends calls to the public internet; Local, to an API allowed
	// on the local network.
	Client, Local *http.Client
	// Reached is told of each call, for What left this computer.
	Reached func(ctx context.Context, to, detail string)
	now     func() time.Time
	mu      sync.Mutex
	ids     map[string][]string
	signIns map[string]pendingSignIn
}

// NewStore returns a store.
func NewStore(db *sql.DB, secrets Secrets, registry Registry) *Store {
	return &Store{db: db, secrets: secrets, registry: registry, now: time.Now, ids: map[string][]string{},
		Client: (&netguard.Guard{}).Client(30 * time.Second), Local: &http.Client{Timeout: 30 * time.Second}}
}

func secretName(id string) string { return "webapi-" + id + ".key" }

// Load registers every stored API's tools.
func (s *Store) Load(ctx context.Context) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, a := range list {
		s.register(a)
	}
	return nil
}

// List returns the APIs, by name.
func (s *Store) List(ctx context.Context) ([]API, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT def_json FROM web_apis`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []API{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var a API
		if json.Unmarshal([]byte(raw), &a) == nil {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, rows.Err()
}

// Get returns one API.
func (s *Store) Get(ctx context.Context, id string) (API, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT def_json FROM web_apis WHERE id = ?`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return API{}, ErrNotFound
		}
		return API{}, err
	}
	var a API
	return a, json.Unmarshal([]byte(raw), &a)
}

// Input is what an Admin gives to add an API.
type Input struct {
	Name string `json:"name"`
	// OpenAPI is the description's text, JSON or YAML.
	OpenAPI string `json:"openapi,omitempty"`
	// OpenAPIURL is where to read the description, when OpenAPI is empty.
	OpenAPIURL string `json:"openapi_url,omitempty"`
	// Operations picks which of the description's operations become
	// tools, by id; empty takes them all, up to MaxOperations.
	Operations []string `json:"operations,omitempty"`
	// BaseURL overrides the description's server.
	BaseURL string `json:"base_url,omitempty"`
	// Request is a single request, without a description.
	Request      *Operation `json:"request,omitempty"`
	AuthHeader   string     `json:"auth_header,omitempty"`
	AuthQuery    string     `json:"auth_query,omitempty"`
	Key          string     `json:"key,omitempty"`
	LocalNetwork bool       `json:"local_network,omitempty"`
	// Risks marks operations read or write, by id.
	Risks map[string]string `json:"risks,omitempty"`
	// OAuth sets up OAuth 2.0 instead of a key (#1593).
	OAuth *OAuthInput `json:"oauth,omitempty"`
}

var placeholderRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Build makes the API an Input describes, without saving it.
func Build(in Input) (API, error) {
	a := API{Name: strings.TrimSpace(in.Name), AuthHeader: strings.TrimSpace(in.AuthHeader), AuthQuery: strings.TrimSpace(in.AuthQuery), LocalNetwork: in.LocalNetwork}
	switch {
	case strings.TrimSpace(in.OpenAPI) != "":
		spec, err := ParseOpenAPI([]byte(in.OpenAPI))
		if err != nil {
			return API{}, err
		}
		a.Source, a.BaseURL = "openapi", spec.BaseURL
		if a.Name == "" {
			a.Name = spec.Title
		}
		keep := map[string]bool{}
		for _, id := range in.Operations {
			keep[id] = true
		}
		for _, op := range spec.Operations {
			if len(keep) == 0 || keep[op.ID] {
				a.Operations = append(a.Operations, op)
			}
		}
		if a.AuthHeader == "" && a.AuthQuery == "" {
			a.AuthHeader, a.AuthQuery = spec.AuthHeader, spec.AuthQuery
		}
		// A server given as a path is on the description's own host.
		if strings.HasPrefix(a.BaseURL, "/") && in.OpenAPIURL != "" {
			if u, err := url.Parse(in.OpenAPIURL); err == nil && u.Host != "" {
				a.BaseURL = u.Scheme + "://" + u.Host + a.BaseURL
			}
		}
		if a.BaseURL == "" && in.OpenAPIURL != "" {
			if u, err := url.Parse(in.OpenAPIURL); err == nil && u.Host != "" {
				a.BaseURL = u.Scheme + "://" + u.Host
			}
		}
	case in.Request != nil:
		op := *in.Request
		op.Method = strings.ToUpper(strings.TrimSpace(op.Method))
		if op.Method == "" {
			op.Method = http.MethodGet
		}
		u, err := url.Parse(strings.TrimSpace(op.Path))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return API{}, fmt.Errorf("the request needs a full address, such as https://<host>/orders/{id}")
		}
		a.Source = "request"
		a.BaseURL = u.Scheme + "://" + u.Host
		op.Path = strings.TrimPrefix(strings.TrimSpace(op.Path), a.BaseURL)
		if op.ID == "" {
			op.ID = slug(op.Summary)
		}
		// Placeholders the person didn't describe are path arguments.
		have := map[string]bool{}
		for _, p := range op.Params {
			have[p.Name] = true
		}
		for _, m := range placeholderRe.FindAllStringSubmatch(op.Path, -1) {
			if !have[m[1]] {
				op.Params = append(op.Params, Param{Name: m[1], In: "path", Type: "string", Required: true})
			}
		}
		a.Operations = []Operation{op}
		if a.Name == "" {
			a.Name = u.Host
		}
	default:
		return API{}, errors.New("give an OpenAPI description or a single request")
	}
	if in.BaseURL != "" {
		a.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	}
	if u, err := url.Parse(a.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return API{}, errors.New("the API needs an address that starts with https:// (set the base address)")
	}
	if a.Name == "" {
		return API{}, errors.New("give the API a name")
	}
	if len(a.Operations) == 0 {
		return API{}, errors.New("none of the operations were picked")
	}
	if len(a.Operations) > MaxOperations {
		return API{}, fmt.Errorf("the description has %d operations; pick at most %d", len(a.Operations), MaxOperations)
	}
	for i := range a.Operations {
		op := &a.Operations[i]
		if op.ID = slug(op.ID); op.ID == "" {
			op.ID = slug(op.Method + " " + op.Path)
		}
		if strings.TrimSpace(op.Summary) == "" {
			op.Summary = op.Method + " " + op.Path
		}
	}
	if err := applyRisks(a.Operations, in.Risks); err != nil {
		return API{}, err
	}
	return a, nil
}

// applyRisks marks operations read or write by id.
func applyRisks(ops []Operation, risks map[string]string) error {
	for id, risk := range risks {
		if risk != "" && risk != tools.RiskRead && risk != tools.RiskWrite {
			return fmt.Errorf("an operation is read or write, not %q", risk)
		}
		found := false
		for i := range ops {
			if ops[i].ID == id {
				ops[i].Risk, found = risk, true
			}
		}
		if !found {
			return fmt.Errorf("there's no operation %s", id)
		}
	}
	return nil
}

// Add saves an API and registers its tools.
func (s *Store) Add(ctx context.Context, in Input) (API, error) {
	if strings.TrimSpace(in.OpenAPI) == "" && strings.TrimSpace(in.OpenAPIURL) != "" {
		text, err := s.Fetch(ctx, in.OpenAPIURL, in.LocalNetwork)
		if err != nil {
			return API{}, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
		}
		in.OpenAPI = text
	}
	a, err := Build(in)
	if err != nil {
		return API{}, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
	}
	existing, err := s.List(ctx)
	if err != nil {
		return API{}, err
	}
	for _, e := range existing {
		if slug(e.Name) == slug(a.Name) {
			err := fmt.Errorf("an API called %s is already added; remove it first or pick another name", e.Name)
			return API{}, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
		}
	}
	a.ID, a.CreatedBy, a.CreatedAt, a.Version = uuid.NewString()[:8], auth.PersonID(ctx), s.now().UTC(), 1
	if key := strings.TrimSpace(in.Key); key != "" {
		if a.AuthHeader == "" && a.AuthQuery == "" {
			a.AuthHeader = "Authorization"
		}
		if err := s.secrets.Write(secretName(a.ID), key); err != nil {
			return API{}, err
		}
		a.HasKey = true
	}
	if in.OAuth != nil {
		if err := s.setOAuth(&a, in.OAuth); err != nil {
			s.dropOAuth(a.ID)
			return API{}, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
		}
	}
	raw, _ := json.Marshal(a)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO web_apis (id, def_json, created_by, created_at) VALUES (?, ?, ?, ?)`, a.ID, string(raw), a.CreatedBy, a.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		return API{}, err
	}
	s.register(a)
	if a.OAuth != nil && a.OAuth.Grant == GrantClientCredentials {
		// A wrong client secret isn't added.
		connected, err := s.connectClient(ctx, a)
		if err != nil {
			_ = s.Delete(ctx, a.ID)
		}
		return connected, err
	}
	return a, nil
}

// maxDescription is the largest description read from an address.
const maxDescription = 4 << 20

// Fetch reads an OpenAPI description from its address, such as
// https://<host>/openapi.json (#1593). local allows the local network.
func (s *Store) Fetch(ctx context.Context, address string, local bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("the description's address needs to start with https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json, application/yaml, text/yaml;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", "Toskar")
	client := s.Client
	if local {
		client = s.Local
	}
	if s.Reached != nil {
		s.Reached(ctx, u.Hostname(), "read an API description")
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrPrivate) {
			return "", fmt.Errorf("%s is on the local network; allow the local network to read it", u.Hostname())
		}
		return "", fmt.Errorf("couldn't read the description: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("the description's address answered %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDescription+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxDescription {
		return "", errors.New("the description is over 4 MB")
	}
	return string(raw), nil
}

// Patch changes an added API (#1593). Empty fields stay as they are; Key
// "-" removes the key.
type Patch struct {
	Name         *string           `json:"name,omitempty"`
	BaseURL      *string           `json:"base_url,omitempty"`
	AuthHeader   *string           `json:"auth_header,omitempty"`
	AuthQuery    *string           `json:"auth_query,omitempty"`
	Key          string            `json:"key,omitempty"`
	LocalNetwork *bool             `json:"local_network,omitempty"`
	Risks        map[string]string `json:"risks,omitempty"`
	// OAuth sets OAuth up again; NoOAuth goes back to a key (#1593).
	OAuth   *OAuthInput `json:"oauth,omitempty"`
	NoOAuth bool        `json:"no_oauth,omitempty"`
}

// Update changes an added API and registers its tools again.
func (s *Store) Update(ctx context.Context, id string, p Patch) (API, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return API{}, err
	}
	invalid := func(err error) (API, error) {
		return API{}, contracts.NewError("WEB_TOOL_INVALID", map[string]any{"reason": err.Error()}, err)
	}
	if p.Name != nil {
		name := strings.TrimSpace(*p.Name)
		if name == "" || slug(name) == "" {
			return invalid(errors.New("give the API a name"))
		}
		existing, err := s.List(ctx)
		if err != nil {
			return API{}, err
		}
		for _, e := range existing {
			if e.ID != a.ID && slug(e.Name) == slug(name) {
				return invalid(fmt.Errorf("an API called %s is already added", e.Name))
			}
		}
		a.Name = name
	}
	if p.BaseURL != nil {
		base := strings.TrimRight(strings.TrimSpace(*p.BaseURL), "/")
		if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return invalid(errors.New("the API needs an address that starts with https://"))
		}
		a.BaseURL = base
	}
	if p.AuthHeader != nil {
		a.AuthHeader = strings.TrimSpace(*p.AuthHeader)
	}
	if p.AuthQuery != nil {
		a.AuthQuery = strings.TrimSpace(*p.AuthQuery)
	}
	if p.LocalNetwork != nil {
		a.LocalNetwork = *p.LocalNetwork
	}
	if err := applyRisks(a.Operations, p.Risks); err != nil {
		return invalid(err)
	}
	switch key := strings.TrimSpace(p.Key); key {
	case "":
	case "-":
		_ = s.secrets.Delete(secretName(a.ID))
		a.HasKey = false
	default:
		if a.AuthHeader == "" && a.AuthQuery == "" {
			a.AuthHeader = "Authorization"
		}
		if err := s.secrets.Write(secretName(a.ID), key); err != nil {
			return API{}, err
		}
		a.HasKey = true
	}
	if p.NoOAuth {
		s.dropOAuth(a.ID)
		a.OAuth = nil
	} else if p.OAuth != nil {
		// Without a new client secret the one kept from before stays.
		if err := s.setOAuth(&a, p.OAuth); err != nil {
			return invalid(err)
		}
	}
	now := s.now().UTC()
	a.Version, a.UpdatedBy, a.UpdatedAt = max(a.Version, 1)+1, auth.PersonID(ctx), &now
	raw, _ := json.Marshal(a)
	if _, err := s.db.ExecContext(ctx, `UPDATE web_apis SET def_json = ? WHERE id = ?`, string(raw), a.ID); err != nil {
		return API{}, err
	}
	s.unregister(a.ID)
	s.register(a)
	if p.OAuth != nil && a.OAuth.Grant == GrantClientCredentials {
		return s.connectClient(ctx, a)
	}
	return a, nil
}

// Delete removes an API, its key, and its tools.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM web_apis WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_ = s.secrets.Delete(secretName(id))
	s.dropOAuth(id)
	s.unregister(id)
	tools.SetConnected(source(id), nil)
	return nil
}

// unregister removes an API's tools from the registry.
func (s *Store) unregister(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.ids[id] {
		s.registry.Unregister(t)
	}
	delete(s.ids, id)
}

func source(id string) string { return "webapi:" + id }

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	// camelCase operation ids read better split: listOrders → list_orders.
	var b strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	out := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(b.String()), "_"), "_")
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

// ToolID is an operation's tool id.
func ToolID(a API, op Operation) string { return "api." + slug(a.Name) + "." + op.ID }

// Reads reports an operation that only reads.
func Reads(op Operation) bool { return op.Method == http.MethodGet || op.Method == http.MethodHead }

// Definitions are an API's tools as the catalog lists them.
func Definitions(a API) []tools.Definition {
	var defs []tools.Definition
	cues := strings.Fields(strings.ToLower(a.Name))
	for _, op := range a.Operations {
		schema := map[string]string{}
		var required []string
		for _, p := range op.Params {
			t := p.Type
			if t == "" {
				t = "string"
			}
			if p.Description != "" {
				t += " (" + p.Description + ")"
			}
			schema[p.Name] = t
			if p.Required {
				required = append(required, p.Name)
			}
		}
		raw, _ := json.Marshal(schema)
		desc := strings.TrimSpace(op.Summary)
		if op.Description != "" && op.Description != op.Summary {
			desc += ". " + strings.TrimSpace(op.Description)
		}
		desc = truncate(desc, 600) + " (" + a.Name + ": " + op.Method + " " + op.Path + ")"
		if len(required) > 0 {
			desc += " Required: " + strings.Join(required, ", ") + "."
		}
		def := tools.Definition{ID: ToolID(a, op), Name: a.Name + ": " + truncate(op.Summary, 60), Description: desc, Summary: truncate(op.Summary, 120),
			Capability: source(a.ID), Source: source(a.ID), Schema: string(raw), Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow, Cues: cues}
		if risk := op.Risk; risk == tools.RiskWrite || (risk == "" && !Reads(op)) {
			def.Risk, def.DefaultPolicy = tools.RiskWrite, tools.PolicyAsk
		}
		defs = append(defs, def)
	}
	return defs
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func (s *Store) register(a API) {
	defs := Definitions(a)
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for i, op := range a.Operations {
		s.registry.Register(&callTool{s: s, api: a, op: op, def: defs[i]})
		ids = append(ids, defs[i].ID)
	}
	s.ids[a.ID] = ids
	tools.SetConnected(source(a.ID), defs)
}

type callTool struct {
	s   *Store
	api API
	op  Operation
	def tools.Definition
}

func (t *callTool) ID() string          { return t.def.ID }
func (t *callTool) DisplayName() string { return t.def.Name }
func (t *callTool) Description() string { return t.def.Description }

func (t *callTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	return t.s.Call(ctx, t.api, t.op, args)
}

// Call sends one operation's request and returns what came back.
func (s *Store) Call(ctx context.Context, a API, op Operation, args map[string]any) (map[string]any, error) {
	path := op.Path
	q := url.Values{}
	body := map[string]any{}
	var rawBody any
	for _, p := range op.Params {
		v, ok := args[p.Name]
		if !ok || v == nil || v == "" {
			if p.Required {
				return map[string]any{"error": "missing " + p.Name, "status": "Ask the user for " + p.Name + ", or find it with another call, then call again."}, nil
			}
			continue
		}
		switch p.In {
		case "path":
			path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(fmt.Sprint(v)))
		case "query":
			q.Set(p.Name, fmt.Sprint(v))
		case "body":
			if p.Name == "body" {
				rawBody = v
			} else {
				body[p.Name] = v
			}
		}
	}
	if placeholderRe.MatchString(path) {
		return map[string]any{"error": "missing " + placeholderRe.FindString(path), "status": "Fill in every part of the address, then call again."}, nil
	}
	target := strings.TrimRight(a.BaseURL, "/") + path
	if len(q) > 0 {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + q.Encode()
	}
	var rd io.Reader
	if rawBody == nil && len(body) > 0 {
		rawBody = body
	}
	if rawBody != nil && !Reads(op) {
		raw, err := json.Marshal(rawBody)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, op.Method, target, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", "Toskar")
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	key := ""
	if a.OAuth != nil {
		key, err = s.oauthToken(ctx, a)
		if err != nil {
			return map[string]any{"error": err.Error(), "status": "Tell the user " + a.Name + " needs an Admin to sign in to it again in Tools › Web APIs."}, nil
		}
		header := a.AuthHeader
		if header == "" {
			header = "Authorization"
		}
		if strings.EqualFold(header, "Authorization") {
			req.Header.Set(header, "Bearer "+key)
		} else {
			req.Header.Set(header, key)
		}
	} else if a.HasKey {
		key, err = s.secrets.Read(secretName(a.ID))
		if err != nil {
			return nil, fmt.Errorf("%s's key is missing: add it again in Tools", a.Name)
		}
	}
	switch {
	case a.OAuth != nil:
		// Its token is set above.
	case key != "" && a.AuthQuery != "":
		qs := req.URL.Query()
		qs.Set(a.AuthQuery, key)
		req.URL.RawQuery = qs.Encode()
	case key != "":
		v := key
		if strings.EqualFold(a.AuthHeader, "Authorization") && !strings.Contains(key, " ") {
			v = "Bearer " + key
		}
		req.Header.Set(a.AuthHeader, v)
	}
	client := s.Client
	if a.LocalNetwork {
		client = s.Local
	}
	if s.Reached != nil {
		s.Reached(ctx, a.Name+" ("+req.URL.Hostname()+")", op.Method+" "+op.Path)
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrPrivate) {
			return nil, fmt.Errorf("%s is on the local network; an Admin can allow that when adding the API", req.URL.Hostname())
		}
		return nil, errors.New(redact(err.Error(), key))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	out := map[string]any{"status_code": resp.StatusCode, "api": a.Name, "request": op.Method + " " + path}
	text := redact(string(raw), key)
	var parsed any
	if len(text) <= maxResult && json.Unmarshal([]byte(text), &parsed) == nil {
		out["data"] = parsed
	} else {
		out["text"] = truncate(text, maxResult)
		if utf8.RuneCountInString(text) > maxResult {
			out["truncated"] = true
		}
	}
	if resp.StatusCode >= 400 {
		out["status"] = "The API answered with an error. Say what it said, briefly."
	}
	return out, nil
}

func redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[key]")
}
