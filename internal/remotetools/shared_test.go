package remotetools

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/internal/tools"
)

type fakeSharer struct {
	mu      sync.Mutex
	sources []SharedSource
	calls   []string
}

func (f *fakeSharer) SharedSources() []SharedSource {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sources
}

func (f *fakeSharer) CallShared(_ context.Context, id string, args map[string]any) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if id != "crm.find_customer" {
		return nil, errors.New("not shared")
	}
	return map[string]any{"customer": args["name"], "ran_on": "rig"}, nil
}

type fakeRegistry struct {
	tools map[string]tools.Tool
}

func (r *fakeRegistry) Register(t tools.Tool) { r.tools[t.ID()] = t }
func (r *fakeRegistry) Unregister(id string)  { delete(r.tools, id) }
func (r *fakeRegistry) Get(id string) (tools.Tool, error) {
	if t, ok := r.tools[id]; ok {
		return t, nil
	}
	return nil, errors.New("no tool")
}

type ownTool struct{ id string }

func (o ownTool) ID() string          { return o.id }
func (o ownTool) DisplayName() string { return o.id }
func (o ownTool) Description() string { return "" }
func (o ownTool) Execute(context.Context, map[string]any) (map[string]any, error) {
	return map[string]any{"here": true}, nil
}

// A tool source shared from one computer is offered on the paired ones,
// and the calls run where the source is (#1593).
func TestSharedSourcesAreOfferedOnPairedComputers(t *testing.T) {
	sharer := &fakeSharer{sources: []SharedSource{{ID: "crm", Name: "CRM", Tools: []tools.Definition{
		{ID: "crm.find_customer", Name: "Find customer", Description: "Finds a customer.", Risk: tools.RiskRead, DefaultPolicy: tools.PolicyAllow},
		{ID: "notes.search", Name: "Search notes"},
	}}}}
	srv := httptest.NewServer(Handler(nil, nil, sharer))
	defer srv.Close()
	rig := Peer{ID: "rig", Name: "Rig", Online: true, Client: httpDoer{srv.URL}}
	reg := &fakeRegistry{tools: map[string]tools.Tool{"notes.search": ownTool{"notes.search"}}}
	catalog := map[string][]tools.Definition{}
	var sent []string
	peers := []Peer{rig}
	ps := &PeerSources{Peers: func(context.Context) []Peer { return peers }, Registry: reg,
		Connected: func(source string, defs []tools.Definition) { catalog[source] = defs },
		Sent:      func(_ context.Context, p Peer, tool string) { sent = append(sent, p.Name+":"+tool) }}
	ps.Sync(context.Background())

	got, err := reg.Get("crm.find_customer")
	if err != nil {
		t.Fatal("the shared tool is offered here")
	}
	if _, own := reg.tools["notes.search"].(ownTool); !own {
		t.Fatal("this computer's own tool keeps its id")
	}
	defs := catalog["peer:rig"]
	if len(defs) != 1 || defs[0].Source != "peer:rig:crm" || defs[0].Name != "Find customer (on Rig)" || defs[0].DefaultPolicy != tools.PolicyAllow {
		t.Fatalf("catalog %+v", defs)
	}
	res, err := got.Execute(context.Background(), map[string]any{"name": "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if res["customer"] != "Ada" || res["computer"] != "Rig" || len(sent) != 1 || sent[0] != "Rig:crm.find_customer" {
		t.Fatalf("result %v sent %v", res, sent)
	}

	// Shared no more: taken away on the next look.
	sharer.mu.Lock()
	sharer.sources = nil
	sharer.mu.Unlock()
	ps.Sync(context.Background())
	if _, err := reg.Get("crm.find_customer"); err == nil || len(catalog["peer:rig"]) != 0 {
		t.Fatal("a source no longer shared is taken away")
	}

	// Offline: its tools go too.
	sharer.mu.Lock()
	sharer.sources = []SharedSource{{ID: "crm", Tools: []tools.Definition{{ID: "crm.find_customer"}}}}
	sharer.mu.Unlock()
	ps.Sync(context.Background())
	if _, err := reg.Get("crm.find_customer"); err != nil {
		t.Fatal("shared again")
	}
	peers = []Peer{{ID: "rig", Name: "Rig", Online: false}}
	ps.Sync(context.Background())
	if _, err := reg.Get("crm.find_customer"); err == nil {
		t.Fatal("an offline computer's tools are taken away")
	}
}

func TestSharedRunErrorsComeBack(t *testing.T) {
	srv := httptest.NewServer(Handler(nil, nil, &fakeSharer{}))
	defer srv.Close()
	_, err := RunShared(context.Background(), httpDoer{srv.URL}, "other.tool", nil)
	var re *RemoteError
	if !errors.As(err, &re) || re.Message != "not shared" {
		t.Fatalf("err %v", err)
	}
	// A computer with nothing shared answers with no sources.
	none := httptest.NewServer(Handler(nil, nil, nil))
	defer none.Close()
	list, err := FetchShared(context.Background(), httpDoer{none.URL})
	if err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
}
