package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/store"
)

type fakeLearning struct{ on bool }

func (f *fakeLearning) LearningOn(context.Context) bool              { return f.on }
func (f *fakeLearning) SetLearning(_ context.Context, on bool) error { f.on = on; return nil }

func (f *fakeLearning) LearnedServices(context.Context) ([]muninn.ServiceWords, error) {
	return []muninn.ServiceWords{{Service: "linear", Name: "Linear", Words: []muninn.ServiceWord{{Word: "tickets", InUse: true}}}}, nil
}

// The Memory page lists the services a person uses and forgets them (#192).
func TestLearnedServicesRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	memories := muninn.NewStore(db.SQL)
	srv := NewServer(Dependencies{})
	srv.BindMemory(memories)
	srv.BindLearning(&fakeLearning{on: true})
	if code, body := call(srv.handleLearnedServices, "o", auth.RoleOwner, http.MethodGet, "/", nil, nil); code != http.StatusOK || !strings.Contains(body, `"word":"tickets","in_use":true`) {
		t.Fatalf("get: %d %s", code, body)
	}
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "o", Role: auth.RoleOwner}})
	have := []string{"linear", "email"}
	if err := memories.LearnServices(ctx, "tickets", have, have); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		vars map[string]string
		left int
	}{{map[string]string{"service": "linear"}, 1}, {nil, 0}} {
		if code, body := call(srv.handleForgetServices, "o", auth.RoleOwner, http.MethodDelete, "/", c.vars, nil); code != http.StatusNoContent {
			t.Fatalf("forget %v: %d %s", c.vars, code, body)
		}
		if list, err := memories.LearnedServices(ctx); err != nil || len(list) != c.left {
			t.Fatalf("after forgetting %v: %+v %v", c.vars, list, err)
		}
	}
}

// The Memory page shows what was learned, undoes one, and goes back to an
// earlier day (#1371).
func TestMemoryLearningRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	memories := muninn.NewStore(db.SQL)
	srv := NewServer(Dependencies{})
	srv.BindMemory(memories)
	srv.BindLearning(&fakeLearning{on: true})
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "o", Role: auth.RoleOwner}})
	changes, err := memories.Learn(ctx, "", "c1", []string{"I lead the Berlin sales team."}, []muninn.Proposal{{Action: "add", Content: "The user leads the Berlin sales team.", Because: "I lead the Berlin sales team"}})
	if err != nil || changes[0].Status != muninn.StatusKept {
		t.Fatalf("%+v %v", changes, err)
	}
	code, body := call(srv.handleGetLearning, "o", auth.RoleOwner, http.MethodGet, "/", nil, nil)
	if code != http.StatusOK || !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, "Berlin") {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, body := call(srv.handlePutLearning, "o", auth.RoleOwner, http.MethodPut, "/", nil, map[string]any{"enabled": false}); code != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, body := call(srv.handleUndoMemoryChange, "o", auth.RoleOwner, http.MethodPost, "/", map[string]string{"id": changes[0].ID}, nil); code != http.StatusNoContent {
		t.Fatalf("undo: %d %s", code, body)
	}
	if code, _ := call(srv.handleUndoMemoryChange, "o", auth.RoleOwner, http.MethodPost, "/", map[string]string{"id": changes[0].ID}, nil); code != http.StatusBadRequest {
		t.Fatalf("a second undo: %d", code)
	}
	if code, body := call(srv.handleUndoMemoryChange, "someone", auth.RoleMember, http.MethodPost, "/", map[string]string{"id": changes[0].ID}, nil); code != http.StatusNotFound {
		t.Fatalf("another person's change: %d %s", code, body)
	}
	if code, body := call(srv.handleRestoreMemory, "o", auth.RoleOwner, http.MethodPost, "/", nil, map[string]any{"before": time.Now().Add(-time.Hour)}); code != http.StatusOK || !strings.Contains(body, `"undone":0`) {
		t.Fatalf("restore: %d %s", code, body)
	}
}
