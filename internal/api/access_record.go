package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/auth"
)

// AccessRecord is the record of who did what (#232, contract 1.190).
type AccessRecord interface {
	// Recording is whether it's on; asked for every request.
	Recording() bool
	AddAccess(ctx context.Context, e access.Entry)
	ListAccess(ctx context.Context, f access.Filter) ([]access.Entry, error)
	AccessSettings(ctx context.Context) (AccessSettings, error)
	// SetAccessSettings refuses days that aren't 0 or 30 to 3650.
	// address is where the request is from, for the entry this makes.
	SetAccessSettings(ctx context.Context, on bool, keepDays int, address string) (AccessSettings, error)
}

// AccessSettings is whether the record is on, and how long it's kept.
type AccessSettings struct {
	On bool `json:"on"`
	// KeepDays is how long an entry is kept; 0 keeps them all.
	KeepDays int `json:"keep_days"`
	// By and At are who last changed this, and when.
	By string     `json:"by,omitempty"`
	At *time.Time `json:"at,omitempty"`
}

// AccessRecordView is the record's settings with a page of its entries.
type AccessRecordView struct {
	AccessSettings
	Entries []access.Entry `json:"entries"`
	// Next is the before= that lists the entries after these; 0 at the end.
	Next int64 `json:"next,omitempty"`
}

// recorded is a route the record has an entry for. The entry's target is
// what, then the IDs in the route, then what the handler noted.
type recorded struct {
	action string
	what   string
}

// recordedRoutes are what a person opens, changes, or deletes. Lists,
// searches, status, and a chat's own turns aren't here: a chat is recorded
// when it's opened.
var recordedRoutes = map[string]recorded{
	"DELETE /session":      {access.SignedOut, ""},
	"POST /me/password":    {access.PasswordChanged, ""},
	"DELETE /me/device":    {access.SignedOut, "device"},
	"POST /settings/reset": {access.SettingsChanged, "reset"},

	"GET /conversations/{id}/messages":               {access.ChatOpened, ""},
	"GET /projects/{id}/chats/{chat}":                {access.ChatOpened, "project"},
	"GET /portals/{id}/conversations/{cid}/messages": {access.ChatOpened, "portal"},
	"DELETE /conversations/{id}":                     {access.ChatDeleted, ""},
	"POST /conversations/delete":                     {access.ChatDeleted, ""},
	"DELETE /imports/chats":                          {access.ChatDeleted, "imported"},
	"POST /conversations/{id}/share":                 {access.ChatShared, ""},

	"GET /artifacts/{id}/content":         {access.FileOpened, ""},
	"DELETE /artifacts/{id}":              {access.FileDeleted, ""},
	"DELETE /projects/{id}/files/{name}":  {access.FileDeleted, "project"},
	"GET /knowledge/sources/{id}/content": {access.KnowledgeOpened, ""},
	"POST /knowledge/sources":             {access.KnowledgeChanged, "added"},
	"PATCH /knowledge/sources/{id}":       {access.KnowledgeChanged, ""},
	"DELETE /knowledge/sources/{id}":      {access.KnowledgeDeleted, ""},
	"POST /memory":                        {access.MemoryChanged, "added"},
	"PATCH /memory/{id}":                  {access.MemoryChanged, ""},
	"DELETE /memory/{id}":                 {access.MemoryDeleted, ""},
	"DELETE /memory/services":             {access.MemoryDeleted, "services"},
	"DELETE /memory/services/{service}":   {access.MemoryDeleted, "services"},
	"DELETE /projects/{id}":               {access.ChatDeleted, "project"},

	"GET /training/ais/{id}/revisions/{rev}/export/file": {access.Exported, "ai"},
	"PUT /backup":            {access.Backup, "settings"},
	"POST /backup/run":       {access.Backup, "made"},
	"POST /backup/upload":    {access.Backup, "uploaded"},
	"POST /backup/restore":   {access.Backup, "restore"},
	"DELETE /backup/restore": {access.Backup, "restore canceled"},

	"PATCH /settings":               {access.SettingsChanged, ""},
	"PUT /settings":                 {access.SettingsChanged, ""},
	"POST /profiles":                {access.SettingsChanged, "profile added"},
	"PATCH /profiles/{id}":          {access.SettingsChanged, "profile"},
	"DELETE /profiles/{id}":         {access.SettingsChanged, "profile deleted"},
	"PUT /tools/access":             {access.SettingsChanged, "tool access"},
	"POST /tools/{id}/enabled":      {access.SettingsChanged, "tool"},
	"PUT /privacy":                  {access.SettingsChanged, "run records"},
	"PUT /privacy/nothing-leaves":   {access.NothingLeaves, ""},
	"POST /privacy/delete-runs":     {access.RecordsDeleted, ""},
	"DELETE /automations/{id}/runs": {access.RecordsDeleted, "automation"},

	"POST /people":                        {access.PeopleChanged, "added"},
	"PATCH /people/{id}":                  {access.PeopleChanged, ""},
	"DELETE /people/{id}":                 {access.PeopleChanged, "removed"},
	"POST /people/{id}/link":              {access.PeopleChanged, "sign-in link"},
	"PUT /people/{id}/capabilities":       {access.PeopleChanged, "capabilities"},
	"PUT /people/{id}/profiles":           {access.PeopleChanged, "profiles"},
	"PUT /roles/{role}/capabilities":      {access.PeopleChanged, "role"},
	"PUT /profile-pins/{role}":            {access.PeopleChanged, "role's profiles"},
	"PUT /projects/{id}/members":          {access.PeopleChanged, "project"},
	"POST /portals":                       {access.PeopleChanged, "portal added"},
	"PATCH /portals/{id}":                 {access.PeopleChanged, "portal"},
	"DELETE /portals/{id}":                {access.PeopleChanged, "portal deleted"},
	"POST /portals/{id}/visitors":         {access.PeopleChanged, "portal visitor added"},
	"DELETE /portals/{id}/visitors/{vid}": {access.PeopleChanged, "portal visitor removed"},

	"POST /api-keys":                    {access.KeysChanged, "added"},
	"DELETE /api-keys/{id}":             {access.KeysChanged, "deleted"},
	"POST /api-keys/{id}/rotate":        {access.KeysChanged, "replaced"},
	"PUT /api-keys/{id}/permissions":    {access.KeysChanged, "permissions"},
	"DELETE /people/{id}/keys/{key}":    {access.KeysChanged, "deleted"},
	"DELETE /people/{id}/devices/{key}": {access.KeysChanged, "device removed"},
	"POST /devices/pairing":             {access.KeysChanged, "device pairing"},
	"POST /me/devices":                  {access.KeysChanged, "device added"},
	"DELETE /me/devices/{id}":           {access.KeysChanged, "device removed"},

	"PUT /connectors/{id}":                    {access.ServicesChanged, "connected"},
	"DELETE /connectors/{id}":                 {access.ServicesChanged, "disconnected"},
	"PUT /external-server":                    {access.ServicesChanged, "external server"},
	"POST /mcp/servers":                       {access.ServicesChanged, "tool source added"},
	"PATCH /mcp/servers/{id}":                 {access.ServicesChanged, "tool source"},
	"PUT /mcp/servers/{id}":                   {access.ServicesChanged, "tool source"},
	"DELETE /mcp/servers/{id}":                {access.ServicesChanged, "tool source removed"},
	"PUT /mcp/plugin-rules":                   {access.ServicesChanged, "plugins allowed"},
	"POST /web-apis":                          {access.ServicesChanged, "web API added"},
	"PATCH /web-apis/{id}":                    {access.ServicesChanged, "web API"},
	"DELETE /web-apis/{id}":                   {access.ServicesChanged, "web API removed"},
	"POST /notifications/destinations":        {access.ServicesChanged, "notification destination added"},
	"PATCH /notifications/destinations/{id}":  {access.ServicesChanged, "notification destination"},
	"DELETE /notifications/destinations/{id}": {access.ServicesChanged, "notification destination removed"},
	"POST /nodes/pair":                        {access.ServicesChanged, "computer paired"},
	"POST /nodes/{id}/pair/approve":           {access.ServicesChanged, "computer paired"},
	"POST /nodes/{id}/revoke":                 {access.ServicesChanged, "computer removed"},

	"GET /access-record": {access.RecordOpened, ""},
}

// accessNote is what a handler adds to the entry for its request.
type accessNote struct {
	// person is who signed in, or whose sign-in failed.
	person *auth.Person
	action string
	// who is the person it was done to.
	who    string
	detail string
	// always records the request though it was refused.
	always bool
}

type accessNoteKey struct{}

// noteAccess changes the entry for the request ctx is of, when it has one.
func noteAccess(ctx context.Context, change func(*accessNote)) {
	if n, ok := ctx.Value(accessNoteKey{}).(*accessNote); ok {
		change(n)
	}
}

// noteDetail adds detail to the entry's target.
func noteDetail(ctx context.Context, detail string) {
	noteAccess(ctx, func(n *accessNote) { n.detail = detail })
}

// noteSignIn has the entry say who signed in, unless the route has an
// action of its own, such as a new password's.
func noteSignIn(ctx context.Context, person auth.Person) {
	noteAccess(ctx, func(n *accessNote) {
		n.person = &person
		if n.action == "" {
			n.action = access.SignedIn
		}
	})
}

// noteFailedSignIn records a sign-in that was refused. A username nobody has
// isn't kept, since it may be a password typed in the wrong field.
func (s *Server) noteFailedSignIn(ctx context.Context, username string) {
	person, _ := s.deps.People.Named(ctx, username)
	noteAccess(ctx, func(n *accessNote) {
		n.action, n.always, n.person = access.SignInFailed, true, &person
	})
}

// accessMiddleware adds what a person did to the access record, once it was
// done. It runs after controlAuthMiddleware, which says who the person is.
func (s *Server) accessMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.access == nil || !s.access.Recording() || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		route := strings.TrimPrefix(routeTemplate(r), "/api/v1")
		rec, ok := recordedRoutes[r.Method+" "+route]
		if !ok && !signInRoutes[r.Method+" "+route] {
			next.ServeHTTP(w, r)
			return
		}
		note := &accessNote{action: rec.action}
		target := s.accessTarget(r, rec.what, route)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), accessNoteKey{}, note)))
		if note.action == "" || (sw.status >= 400 && !note.always) {
			return
		}
		p := auth.PrincipalFrom(r.Context())
		if note.person != nil {
			p = auth.Principal{Person: *note.person, Via: auth.ViaSession}
		}
		if note.who != "" && note.who != p.Person.Name && !slices.Contains(target, note.who) {
			target = append(target, note.who)
		}
		if note.detail != "" {
			target = append(target, note.detail)
		}
		s.access.AddAccess(r.Context(), access.Entry{
			PersonID: p.Person.ID, Person: p.Person.Name, Via: p.Via, Address: remoteIP(r),
			Action: note.action, Target: strings.Join(target, " "),
		})
	})
}

// signInRoutes sign a person in. OIDC's callback is one, so it's a GET.
var signInRoutes = map[string]bool{
	"POST /session":         true,
	"POST /invites/{token}": true,
	"GET /oidc/callback":    true,
}

// accessTarget is what the route is about, read before the handler runs,
// since it may delete it.
func (s *Server) accessTarget(r *http.Request, what, route string) []string {
	var out []string
	if what != "" {
		out = append(out, what)
	}
	vars := mux.Vars(r)
	for _, part := range strings.Split(route, "/") {
		if !strings.HasPrefix(part, "{") {
			continue
		}
		name := strings.Trim(part, "{}")
		// An invite's token is a password.
		if name == "token" {
			continue
		}
		value := vars[name]
		if name == "id" && strings.HasPrefix(route, "/people/") && s.deps.People != nil {
			if p, err := s.deps.People.Get(r.Context(), value); err == nil {
				value = p.Name
			}
		}
		out = append(out, value)
	}
	return out
}

// statusWriter remembers the status written.
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(status int) {
	if !w.wrote {
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// BindAccessRecord attaches the access record.
func (s *Server) BindAccessRecord(a AccessRecord) { s.access = a }

func (s *Server) accessRoutes(api *mux.Router) {
	ready := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if s.access == nil {
				writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "The access record is not available.", nil)
				return
			}
			h(w, r)
		}
	}
	api.HandleFunc("/access-record", ready(s.handleGetAccessRecord)).Methods(http.MethodGet)
	api.HandleFunc("/access-record", ready(s.handlePutAccessRecord)).Methods(http.MethodPut)
}

// handleGetAccessRecord lists the record, newest first. ?person_id= and
// ?action= narrow it, ?limit= and ?before= page it, and ?format=csv is all of
// it as a file.
func (s *Server) handleGetAccessRecord(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := access.Filter{PersonID: q.Get("person_id"), Action: q.Get("action")}
	if f.Action != "" && !slices.Contains(access.Actions, f.Action) {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "unknown action", nil)
		return
	}
	if q.Get("format") == "csv" {
		noteDetail(r.Context(), "csv")
		s.writeAccessCSV(w, r, f)
		return
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Before, _ = strconv.ParseInt(q.Get("before"), 10, 64)
	settings, err := s.access.AccessSettings(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	f.Limit = min(f.Limit, access.MaxLimit)
	list, err := s.access.ListAccess(r.Context(), f)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	view := AccessRecordView{AccessSettings: settings, Entries: list}
	if len(list) == f.Limit {
		view.Next = list[len(list)-1].ID
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) writeAccessCSV(w http.ResponseWriter, r *http.Request, f access.Filter) {
	f.Limit = access.MaxLimit
	list, err := s.access.ListAccess(r.Context(), f)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="access-record.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	out := csv.NewWriter(w)
	_ = out.Write([]string{"time", "person", "person_id", "via", "address", "action", "target"})
	for len(list) > 0 {
		for _, e := range list {
			_ = out.Write([]string{e.At.UTC().Format(time.RFC3339), csvText(e.Person), e.PersonID, e.Via, e.Address, e.Action, csvText(e.Target)})
		}
		if len(list) < f.Limit {
			break
		}
		f.Before = list[len(list)-1].ID
		if list, err = s.access.ListAccess(r.Context(), f); err != nil {
			// The file has begun, so it ends broken rather than looking whole.
			panic(http.ErrAbortHandler)
		}
	}
	out.Flush()
}

// csvText keeps a name a person chose from being read as a formula by a
// spreadsheet.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handlePutAccessRecord turns the record on or off, and sets how long it's
// kept: {"on": true, "keep_days": 2190}.
func (s *Server) handlePutAccessRecord(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On       *bool `json:"on"`
		KeepDays *int  `json:"keep_days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.On == nil || in.KeepDays == nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", `Send {"on": true or false, "keep_days": n}.`, nil)
		return
	}
	out, err := s.access.SetAccessSettings(r.Context(), *in.On, *in.KeepDays, remoteIP(r))
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "INVALID_RETENTION", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
