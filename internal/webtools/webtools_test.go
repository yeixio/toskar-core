package webtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/tools"
)

const petstore = `openapi: 3.0.0
info: {title: Shop orders}
servers: [{url: "SERVER"}]
components:
  securitySchemes:
    key: {type: apiKey, in: header, name: X-API-Key}
  schemas:
    NewOrder:
      type: object
      required: [sku]
      properties:
        sku: {type: string, description: the product}
        qty: {type: integer}
paths:
  /orders:
    get:
      operationId: listOrders
      summary: List recent orders
      parameters:
        - {name: status, in: query, schema: {type: string}}
    post:
      operationId: createOrder
      summary: Place an order
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: "#/components/schemas/NewOrder"}
  /orders/{id}:
    get:
      operationId: getOrder
      summary: One order
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
`

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Write(n, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[n] = v
	return nil
}
func (s *memSecrets) Read(n string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[n], nil
}
func (s *memSecrets) Delete(n string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, n)
	return nil
}

type memRegistry struct{ m map[string]tools.Tool }

func (r *memRegistry) Register(t tools.Tool) { r.m[t.ID()] = t }
func (r *memRegistry) Unregister(id string)  { delete(r.m, id) }

func newStore(t *testing.T) (*Store, *memRegistry, *memSecrets) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	reg, sec := &memRegistry{m: map[string]tools.Tool{}}, &memSecrets{m: map[string]string{}}
	return NewStore(db.SQL, sec, reg), reg, sec
}

func TestOpenAPIBecomesTools(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("X-API-Key")+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"orders":[{"id":"7","note":"secret-key-123 leaked"}]}`))
	}))
	defer srv.Close()
	s, reg, sec := newStore(t)
	ctx := context.Background()
	a, err := s.Add(ctx, Input{OpenAPI: strings.ReplaceAll(petstore, "SERVER", srv.URL), Key: "secret-key-123", LocalNetwork: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Shop orders" || a.AuthHeader != "X-API-Key" || len(a.Operations) != 3 || !a.HasKey {
		t.Fatalf("%+v", a)
	}
	if strings.Contains(mustJSON(a), "secret-key-123") || sec.m[secretName(a.ID)] != "secret-key-123" {
		t.Fatal("the key is kept apart")
	}
	defs := map[string]tools.Definition{}
	for _, d := range Definitions(a) {
		defs[d.ID] = d
	}
	list, post := defs["api.shop_orders.list_orders"], defs["api.shop_orders.create_order"]
	if list.Risk != tools.RiskRead || post.Risk != tools.RiskWrite || post.DefaultPolicy != tools.PolicyAsk || !strings.Contains(post.Schema, "sku") {
		t.Fatalf("list %+v post %+v", list, post)
	}
	if _, err := reg.m["api.shop_orders.get_order"].Execute(ctx, map[string]any{"id": "7/../x"}); err != nil {
		t.Fatal(err)
	}
	out, err := reg.m["api.shop_orders.list_orders"].Execute(ctx, map[string]any{"status": "open"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.m["api.shop_orders.create_order"].Execute(ctx, map[string]any{"sku": "A1", "qty": 2}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "GET /orders/7%2F..%2Fx secret-key-123 " || got[1] != "GET /orders?status=open secret-key-123 " || got[2] != `POST /orders secret-key-123 {"qty":2,"sku":"A1"}` {
		t.Fatalf("requests %q", got)
	}
	if strings.Contains(mustJSON(out), "secret-key-123") {
		t.Fatalf("the key never reaches the model: %v", out)
	}
	missing, _ := reg.m["api.shop_orders.get_order"].Execute(ctx, map[string]any{})
	if missing["error"] == nil {
		t.Fatalf("a missing path argument is asked for: %v", missing)
	}
	if _, err := s.Add(ctx, Input{OpenAPI: strings.ReplaceAll(petstore, "SERVER", srv.URL)}); err == nil {
		t.Fatal("a second API with the same name is refused")
	}
	if err := s.Delete(ctx, a.ID); err != nil || len(reg.m) != 0 || sec.m[secretName(a.ID)] != "" {
		t.Fatalf("delete: %v %v", err, reg.m)
	}
}

func TestSingleRequestAndLocalNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("stock: 4")) }))
	defer srv.Close()
	s, reg, _ := newStore(t)
	ctx := context.Background()
	a, err := s.Add(ctx, Input{Name: "Warehouse", Request: &Operation{Summary: "Stock of a product", Path: srv.URL + "/stock/{sku}"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Operations[0].Params) != 1 || a.Operations[0].Params[0].Name != "sku" {
		t.Fatalf("%+v", a.Operations)
	}
	// Not allowed on the local network: the guard refuses the test server.
	if _, err := reg.m["api.warehouse.stock_of_a_product"].Execute(ctx, map[string]any{"sku": "A1"}); err == nil || !strings.Contains(err.Error(), "local network") {
		t.Fatalf("a local address needs the Admin's say: %v", err)
	}
	if _, err := Build(Input{Request: &Operation{Path: "/relative"}}); err == nil {
		t.Fatal("a request needs a full address")
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// A description read from its address, a key in the query string, an
// operation marked read, and an edit that renames the API and its tools
// (#1593).
func TestFetchedDescriptionQueryKeyRisksAndEdit(t *testing.T) {
	var got []string
	spec := `openapi: 3.0.0
info: {title: Search}
servers: [{url: /v2}]
components:
  securitySchemes:
    key: {type: apiKey, in: query, name: api_key}
paths:
  /search:
    post:
      operationId: search
      summary: Search the catalog
      requestBody: {content: {application/json: {schema: {type: object, properties: {q: {type: string}}}}}}
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.yaml" {
			_, _ = w.Write([]byte(spec))
			return
		}
		got = append(got, r.Method+" "+r.URL.RequestURI())
		_, _ = w.Write([]byte(`{"error":"bad key k-123"}`))
	}))
	defer srv.Close()
	s, reg, _ := newStore(t)
	ctx := context.Background()
	a, err := s.Add(ctx, Input{OpenAPIURL: srv.URL + "/openapi.yaml", Key: "k-123", LocalNetwork: true, Risks: map[string]string{"search": "read"}})
	if err != nil {
		t.Fatal(err)
	}
	if a.BaseURL != srv.URL+"/v2" || a.AuthQuery != "api_key" || a.AuthHeader != "" {
		t.Fatalf("%+v", a)
	}
	if d := Definitions(a)[0]; d.Risk != tools.RiskRead || d.DefaultPolicy != tools.PolicyAllow {
		t.Fatalf("a POST marked read: %+v", d)
	}
	out, err := reg.m["api.search.search"].Execute(ctx, map[string]any{"q": "boots"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "POST /v2/search?api_key=k-123" {
		t.Fatalf("requests %q", got)
	}
	if strings.Contains(mustJSON(out), "k-123") {
		t.Fatalf("the key reached the model: %v", out)
	}
	if _, err := s.Add(ctx, Input{OpenAPIURL: srv.URL + "/openapi.yaml", Name: "Other", Risks: map[string]string{"nope": "read"}, LocalNetwork: true}); err == nil {
		t.Fatal("a risk for an unknown operation was taken")
	}

	name, write := "Catalog", map[string]string{"search": "write"}
	a, err = s.Update(ctx, a.ID, Patch{Name: &name, Risks: write, Key: "-"})
	if err != nil {
		t.Fatal(err)
	}
	if a.HasKey || reg.m["api.search.search"] != nil || reg.m["api.catalog.search"] == nil {
		t.Fatalf("after the edit: %+v %v", a, reg.m)
	}
	if d := Definitions(a)[0]; d.Risk != tools.RiskWrite {
		t.Fatalf("marked write: %+v", d)
	}
	if again, _ := s.Get(ctx, a.ID); again.Name != "Catalog" || again.Version != 2 || again.UpdatedBy == "" {
		t.Fatalf("the edit wasn't saved: %+v", again)
	}
}
