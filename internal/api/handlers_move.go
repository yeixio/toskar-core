package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/auth"
)

// Moves move Toskar to a new computer (#1581): the new one asks a paired
// computer for everything it has, an Admin there allows it, and the new one
// copies the models and data and starts again as the old one, which then
// starts fresh with its own data set aside. Every route needs the Admin
// role: what moves is every person's chats and the secrets folder.
type Moves interface {
	Move(ctx context.Context) (MoveStatus, error)
	// StartMove asks a paired computer to move here.
	StartMove(ctx context.Context, in MoveInput) (MoveStatus, error)
	// StopMove stops a move to this computer, or takes back the permission
	// for one from it.
	StopMove(ctx context.Context) (MoveStatus, error)
	// AnswerMove allows or refuses the paired computer that asked.
	AnswerMove(ctx context.Context, in MoveAnswer) (MoveStatus, error)
	// TakeBackMove makes this computer's Toskar what it was before it moved.
	TakeBackMove(ctx context.Context) (MoveStatus, error)
	// DeleteMovedModels deletes the models this computer still has from
	// before it moved.
	DeleteMovedModels(ctx context.Context) (MoveStatus, error)
	// Change begins a change someone asked for, and done ends it. While
	// everything here is handed to another computer it isn't ok, and to
	// is that computer: the change would be lost (#1706).
	Change() (done func(), to string, ok bool)
}

// moveMiddleware refuses changes while everything here is handed to another
// computer. The move itself can still be stopped.
func (s *Server) moveMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Live voice is a GET that goes on as a WebSocket.
		change := unsafeMethod(r.Method) || r.Header.Get("Upgrade") != ""
		if s.moves == nil || !change || r.URL.Path == "/api/v1/move" || strings.HasPrefix(r.URL.Path, "/api/v1/move/") {
			next.ServeHTTP(w, r)
			return
		}
		done, to, ok := s.moves.Change()
		if !ok {
			w.Header().Set("Retry-After", "60")
			writeErr(w, http.StatusServiceUnavailable, "MOVING", "Toskar is moving to "+to+", so nothing can change here now. Use it there in a few minutes.", map[string]any{"name": to})
			return
		}
		defer done()
		next.ServeHTTP(w, r)
	})
}

// MoveInput is the paired computer to move from.
type MoveInput struct {
	From string `json:"from"`
	// SkipModels leaves the models to be downloaded again.
	SkipModels bool `json:"skip_models,omitempty"`
}

// MoveAnswer allows or refuses a paired computer's request.
type MoveAnswer struct {
	NodeID string `json:"node_id"`
	Allow  bool   `json:"allow"`
}

// MoveStatus is this computer's part in a move.
type MoveStatus struct {
	// Computers are the paired computers a move could come from.
	Computers []MoveComputer `json:"computers"`
	// Here is the last move to this computer since Toskar started.
	Here *MoveHere `json:"here,omitempty"`
	// Away is a paired computer that asked for what this one has.
	Away *MoveAway `json:"away,omitempty"`
	// Moved says where this computer's Toskar went, after it moved.
	Moved *MovedAway `json:"moved,omitempty"`
	// Restarting says Toskar is about to start again.
	Restarting bool `json:"restarting,omitempty"`
}

// MoveComputer is a paired computer.
type MoveComputer struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
}

// MoveHere is a move to this computer.
type MoveHere struct {
	From MoveComputer `json:"from"`
	// Status is asking (waiting for an Admin on the other computer),
	// models, data, restarting, refused, stopped or failed.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// BytesDone and BytesTotal are of the models, and Current the file
	// being copied.
	BytesDone  int64  `json:"bytes_done"`
	BytesTotal int64  `json:"bytes_total"`
	Current    string `json:"current,omitempty"`
}

// MoveAway is a paired computer's request for everything here.
type MoveAway struct {
	To      MoveComputer `json:"to"`
	AskedAt time.Time    `json:"asked_at"`
	Allowed bool         `json:"allowed"`
	// Handing says it's copying the chats, settings and the rest now, so
	// nothing here can change.
	Handing bool `json:"handing,omitempty"`
}

// MovedAway is where this computer's Toskar went.
type MovedAway struct {
	To string    `json:"to"`
	At time.Time `json:"at"`
	// Folder is where its data is kept on this computer.
	Folder string `json:"folder"`
	// ModelsBytes is the size of the models it copied that are still here
	// and not in use (#1706).
	ModelsBytes int64 `json:"models_bytes,omitempty"`
}

// BindMoves attaches the move routes.
func (s *Server) BindMoves(m Moves) { s.moves = m }

func (s *Server) moveRoutes(api *mux.Router) {
	h := func(status int, f func(r *http.Request) (MoveStatus, error)) http.HandlerFunc {
		return s.atLeast(auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
			if s.moves == nil {
				writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Moving to another computer is not available.", nil)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			out, err := f(r)
			if err != nil {
				writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
				return
			}
			writeJSON(w, status, out)
		})
	}
	api.HandleFunc("/move", h(http.StatusOK, func(r *http.Request) (MoveStatus, error) {
		return s.moves.Move(r.Context())
	})).Methods(http.MethodGet)
	api.HandleFunc("/move", h(http.StatusAccepted, func(r *http.Request) (MoveStatus, error) {
		var in MoveInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return MoveStatus{}, err
		}
		return s.moves.StartMove(r.Context(), in)
	})).Methods(http.MethodPost)
	api.HandleFunc("/move", h(http.StatusOK, func(r *http.Request) (MoveStatus, error) {
		return s.moves.StopMove(r.Context())
	})).Methods(http.MethodDelete)
	api.HandleFunc("/move/answer", h(http.StatusOK, func(r *http.Request) (MoveStatus, error) {
		var in MoveAnswer
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return MoveStatus{}, err
		}
		return s.moves.AnswerMove(r.Context(), in)
	})).Methods(http.MethodPost)
	api.HandleFunc("/move/models", h(http.StatusOK, func(r *http.Request) (MoveStatus, error) {
		return s.moves.DeleteMovedModels(r.Context())
	})).Methods(http.MethodDelete)
	api.HandleFunc("/move/take-back", h(http.StatusOK, func(r *http.Request) (MoveStatus, error) {
		return s.moves.TakeBackMove(r.Context())
	})).Methods(http.MethodPost)
}
