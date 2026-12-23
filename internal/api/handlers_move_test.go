package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var noMove = MoveStatus{Computers: []MoveComputer{}}

type heldMoves struct {
	held  bool
	begun int
	ended int
}

func (m *heldMoves) Move(context.Context) (MoveStatus, error) { return noMove, nil }
func (m *heldMoves) StartMove(context.Context, MoveInput) (MoveStatus, error) {
	return noMove, nil
}
func (m *heldMoves) StopMove(context.Context) (MoveStatus, error) { return noMove, nil }
func (m *heldMoves) AnswerMove(context.Context, MoveAnswer) (MoveStatus, error) {
	return noMove, nil
}
func (m *heldMoves) TakeBackMove(context.Context) (MoveStatus, error)      { return noMove, nil }
func (m *heldMoves) DeleteMovedModels(context.Context) (MoveStatus, error) { return noMove, nil }
func (m *heldMoves) Change() (func(), string, bool) {
	if m.held {
		return nil, "New PC", false
	}
	m.begun++
	return func() { m.ended++ }, "", true
}

// Nothing changes here while everything is handed to another computer, but
// reading goes on and the move can be stopped (#1706).
func TestChangesWaitForAMove(t *testing.T) {
	moves := &heldMoves{}
	s := NewServer(Dependencies{})
	s.BindMoves(moves)
	ask := func(method, path string, upgrade bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Host = "127.0.0.1:7331"
		if upgrade {
			r.Header.Set("Upgrade", "websocket")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	const chat = "/v1/chat/completions"
	if w := ask(http.MethodPost, chat, false); strings.Contains(w.Body.String(), "MOVING") || moves.begun != 1 || moves.ended != 1 {
		t.Fatalf("before: %d %s, %+v", w.Code, w.Body, moves)
	}
	moves.held = true
	for _, c := range []struct {
		method, path string
		upgrade      bool
		refused      bool
	}{
		{http.MethodPost, chat, false, true},
		{http.MethodPost, "/hooks/abc", false, true},
		{http.MethodGet, "/api/v1/health", true, true},
		{http.MethodGet, "/api/v1/health", false, false},
		{http.MethodDelete, "/api/v1/move", false, false},
		{http.MethodPost, "/api/v1/move/answer", false, false},
	} {
		w := ask(c.method, c.path, c.upgrade)
		if refused := w.Code == http.StatusServiceUnavailable && strings.Contains(w.Body.String(), `"MOVING"`) && strings.Contains(w.Body.String(), "New PC"); refused != c.refused {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
}
