package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/notes"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// storedNotes is the notes without the models: what the routes need.
type storedNotes struct {
	*notes.Store
}

func (s storedNotes) Delete(ctx context.Context, id string) error {
	_, err := s.Store.Delete(ctx, id)
	return err
}

func (s storedNotes) Record(ctx context.Context, id, artifactID string) (contracts.Note, error) {
	if err := s.Store.Record(ctx, id, artifactID); err != nil {
		return contracts.Note{}, err
	}
	return s.Get(ctx, id)
}

func (s storedNotes) DeleteRecording(ctx context.Context, id string) (contracts.Note, error) {
	if _, err := s.Forget(ctx, id); err != nil {
		return contracts.Note{}, err
	}
	return s.Get(ctx, id)
}

func (s storedNotes) Summarize(ctx context.Context, id string) (contracts.Note, error) {
	if err := s.Queue(ctx, id); err != nil {
		return contracts.Note{}, err
	}
	return s.Get(ctx, id)
}

func (s storedNotes) Chat(context.Context, string) (contracts.Conversation, error) {
	return contracts.Conversation{ID: "chat"}, nil
}

// A note is its person's alone, and a Visitor has none.
func TestNotesAreOnesOwn(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('kim', 'Kim', 'member'), ('sam', 'Sam', 'admin'), ('gus', 'Gus', 'visitor')`); err != nil {
		t.Fatal(err)
	}
	mgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Update(func(c *config.Config) { c.APIHost = "0.0.0.0" }); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Dependencies{
		Config: mgr,
		People: auth.NewPeople(db.SQL),
		VerifyAPIKey: func(_ context.Context, secret string) (auth.APIKeyRecord, error) {
			id := strings.TrimPrefix(secret, "ygg_key_")
			return auth.APIKeyRecord{ID: "k-" + id, PersonID: id}, nil
		},
	})
	srv.BindNotes(storedNotes{notes.NewStore(db.SQL)})
	call := func(want int, person, method, path, body string, out any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/notes"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer ygg_key_"+person)
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s %s %s: status %d, want %d: %s", person, method, path, rec.Code, want, rec.Body)
		}
		if out != nil {
			if err := json.NewDecoder(rec.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(http.StatusForbidden, "gus", http.MethodGet, "", "", nil)
	call(http.StatusForbidden, "gus", http.MethodPost, "", "{}", nil)

	var n contracts.Note
	call(http.StatusCreated, "kim", http.MethodPost, "", `{}`, &n)
	at := "/" + n.ID
	call(http.StatusBadRequest, "kim", http.MethodPost, at+"/summarize", "", nil) // nothing in it yet
	call(http.StatusOK, "kim", http.MethodPatch, at, `{"text": "Call the plumber"}`, &n)
	if n.Text != "Call the plumber" || n.Title != "" {
		t.Fatalf("note %+v", n)
	}

	// Sam is an Admin, and still can't reach Kim's.
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, at, ""},
		{http.MethodPatch, at, `{"text": "mine"}`},
		{http.MethodDelete, at, ""},
		{http.MethodPost, at + "/recording", `{"artifact_id": "a1"}`},
		{http.MethodDelete, at + "/recording", ""},
		{http.MethodPost, at + "/summarize", ""},
	} {
		call(http.StatusNotFound, "sam", c.method, c.path, c.body, nil)
	}
	var list []contracts.Note
	call(http.StatusOK, "sam", http.MethodGet, "", "", &list)
	if list == nil || len(list) != 0 {
		t.Fatalf("Sam sees %+v", list)
	}
	call(http.StatusOK, "kim", http.MethodGet, "?q=plumb", "", &list)
	if len(list) != 1 {
		t.Fatalf("Kim finds %+v", list)
	}

	call(http.StatusBadRequest, "kim", http.MethodPost, at+"/recording", `{}`, nil)
	call(http.StatusAccepted, "kim", http.MethodPost, at+"/recording", `{"artifact_id": "a1"}`, &n)
	if n.Status != contracts.NoteWaiting || n.RecordingID != "a1" {
		t.Fatalf("recorded %+v", n)
	}
	call(http.StatusConflict, "kim", http.MethodDelete, at+"/recording", "", nil) // still to be written out
	call(http.StatusCreated, "kim", http.MethodPost, at+"/chat", "", nil)
	call(http.StatusNoContent, "kim", http.MethodDelete, at, "", nil)
	call(http.StatusNotFound, "kim", http.MethodGet, at, "", nil)
}
