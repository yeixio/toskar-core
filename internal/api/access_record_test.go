package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

type testAccess struct {
	*access.Log
	on bool
}

func (a *testAccess) Recording() bool { return a.on }
func (a *testAccess) AddAccess(ctx context.Context, e access.Entry) {
	if err := a.Add(ctx, e); err != nil {
		panic(err)
	}
}
func (a *testAccess) ListAccess(ctx context.Context, f access.Filter) ([]access.Entry, error) {
	return a.List(ctx, f)
}
func (a *testAccess) AccessSettings(context.Context) (AccessSettings, error) {
	return AccessSettings{On: a.on, KeepDays: 2190}, nil
}
func (a *testAccess) SetAccessSettings(_ context.Context, on bool, keep int, _ string) (AccessSettings, error) {
	a.on = on
	return AccessSettings{On: on, KeepDays: keep}, nil
}

// Every recorded route is one the API has, under the same name.
func TestRecordedRoutesAreServed(t *testing.T) {
	served := map[string]bool{}
	srv := NewServer(Dependencies{})
	_ = srv.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, _ := route.GetPathTemplate()
		methods, _ := route.GetMethods()
		for _, m := range methods {
			served[m+" "+strings.TrimPrefix(path, "/api/v1")] = true
		}
		return nil
	})
	for route, rec := range recordedRoutes {
		if !served[route] {
			t.Errorf("%s isn't served", route)
		}
		if !slices.Contains(access.Actions, rec.action) {
			t.Errorf("%s: action %q isn't in access.Actions", route, rec.action)
		}
	}
	for route := range signInRoutes {
		if !served[route] {
			t.Errorf("%s isn't served", route)
		}
	}
}

func TestAccessRecord(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Update(func(c *config.Config) { c.APIHost = "0.0.0.0" }); err != nil {
		t.Fatal(err)
	}
	people := auth.NewPeople(db.SQL)
	srv := NewServer(Dependencies{
		Config: mgr, People: people, Sessions: auth.NewSessions(db.SQL), Invites: auth.NewInvites(db.SQL), PeopleActivity: auth.NewActivity(db.SQL),
		UpdateSettings: func(context.Context, map[string]any) (contracts.SettingsView, error) {
			return contracts.SettingsView{}, nil
		},
	})
	rec := &testAccess{Log: access.New(db.SQL)}
	srv.BindAccessRecord(rec)

	call := func(cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host, r.RemoteAddr = "toskar.local:7331", "192.168.1.30:51000"
		r.Header.Set("Origin", "http://toskar.local:7331")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		return w
	}
	entries := func() []access.Entry {
		t.Helper()
		list, err := rec.List(context.Background(), access.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	newest := func(action, person, target string) {
		t.Helper()
		list := entries()
		if len(list) == 0 || list[0].Action != action || list[0].Person != person || list[0].Target != target {
			t.Fatalf("want %s by %q of %q, have %+v", action, person, target, list)
		}
	}
	ctx := context.Background()
	for name, role := range map[string]auth.Role{"Ada": auth.RoleAdmin, "=Mo": auth.RoleMember} {
		p, err := people.Create(ctx, name, role)
		if err != nil {
			t.Fatal(err)
		}
		if err := people.SetSignIn(ctx, p.ID, strings.ToLower(strings.TrimPrefix(name, "="))+"-user", "a long password"); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func(body string) (*http.Cookie, int) {
		w := call(nil, http.MethodPost, "/api/v1/session", body)
		for _, c := range w.Result().Cookies() {
			if c.Name == auth.SessionCookie {
				return c, w.Code
			}
		}
		return nil, w.Code
	}

	// Nothing is recorded while it's off.
	if _, code := signIn(`{"username":"ada-user","password":"a long password"}`); code != http.StatusOK || len(entries()) != 0 {
		t.Fatalf("off: %d %+v", code, entries())
	}
	rec.on = true
	ada, _ := signIn(`{"username":"ada-user","password":"a long password"}`)
	newest(access.SignedIn, "Ada", "")
	if e := entries()[0]; e.Via != auth.ViaSession || e.Address != "192.168.1.30" || e.PersonID == "" {
		t.Errorf("who and from where: %+v", e)
	}
	if _, code := signIn(`{"username":"mo-user","password":"wrong"}`); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	newest(access.SignInFailed, "=Mo", "")
	// A name nobody has may be a password, so it isn't kept.
	signIn(`{"username":"hunter2 my password","password":""}`)
	newest(access.SignInFailed, "", "")

	// A change says which settings, never what they were set to.
	if w := call(ada, http.MethodPatch, "/api/v1/settings", `{"node_name":"secret-name","advanced_mode":true}`); w.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", w.Code, w.Body)
	}
	newest(access.SettingsChanged, "Ada", "advanced_mode, node_name")

	mo, _ := signIn(`{"username":"mo-user","password":"a long password"}`)
	id := entries()[0].PersonID
	// What was refused didn't happen, and a Member can't read the record.
	before := len(entries())
	if w := call(mo, http.MethodPatch, "/api/v1/settings", `{"node_name":"x"}`); w.Code != http.StatusForbidden || len(entries()) != before {
		t.Errorf("refused: %d %+v", w.Code, entries()[0])
	}
	if w := call(mo, http.MethodGet, "/api/v1/access-record", ""); w.Code != http.StatusForbidden {
		t.Errorf("a Member read it: %d", w.Code)
	}

	if w := call(ada, http.MethodPatch, "/api/v1/people/"+id, `{"role":"visitor"}`); w.Code != http.StatusOK {
		t.Fatalf("role: %d %s", w.Code, w.Body)
	}
	newest(access.PeopleChanged, "Ada", "=Mo role member → visitor")

	if w := call(ada, http.MethodPost, "/api/v1/people", `{"name":"Leo","role":"member"}`); w.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	if e := entries()[0]; e.Action != access.PeopleChanged || !strings.HasPrefix(e.Target, "added Leo") {
		t.Errorf("added: %+v", e)
	}

	// Reading the record is in it too, and the file is safe in a spreadsheet.
	w := call(ada, http.MethodGet, "/api/v1/access-record?limit=2", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"next":`) || !strings.Contains(w.Body.String(), `"keep_days":2190`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	newest(access.RecordOpened, "Ada", "")
	w = call(ada, http.MethodGet, "/api/v1/access-record?format=csv", "")
	rows, err := csv.NewReader(w.Body).ReadAll()
	if err != nil || len(rows) != len(entries()) {
		t.Fatalf("file: %v, %d rows for %d entries", err, len(rows), len(entries()))
	}
	if !slices.ContainsFunc(rows, func(r []string) bool { return r[1] == "'=Mo" }) {
		t.Errorf("a name can be read as a formula: %v", rows)
	}
	newest(access.RecordOpened, "Ada", "csv")
	if w := call(ada, http.MethodGet, "/api/v1/access-record?action=nope", ""); w.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", w.Code)
	}

	call(ada, http.MethodDelete, "/api/v1/session", "")
	newest(access.SignedOut, "Ada", "")
}
