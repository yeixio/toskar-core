// Package reqid gives each HTTP request an ID that its log lines and events
// carry (#71), so one failed chat can be followed through daemon.log.
package reqid

import (
	"context"
	"log/slog"
	"regexp"
	"sync/atomic"

	"github.com/google/uuid"
)

// Header is where a client sends its own ID, and where the answer says the
// one used.
const Header = "X-Request-Id"

// Key is the ID's name in a log line.
const Key = "request_id"

// valid keeps an ID someone sends short, and out of trouble in a log.
var valid = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type ctxKey struct{}

type request struct {
	id string
	// seen is whether a log line or an event carried the ID.
	seen atomic.Bool
}

// Start returns ctx with sent as its request ID, or a new one when sent
// isn't usable, and the ID.
func Start(ctx context.Context, sent string) (context.Context, string) {
	if !valid.MatchString(sent) {
		sent = uuid.NewString()
	}
	return context.WithValue(ctx, ctxKey{}, &request{id: sent}), sent
}

// Use is the request ID ctx's work belongs to, for a log line or an event,
// or "" for work no request asked for.
func Use(ctx context.Context) string {
	r := from(ctx)
	if r == nil {
		return ""
	}
	r.seen.Store(true)
	return r.id
}

// Seen is whether something carried ctx's ID, so the request's own log line
// has something to explain.
func Seen(ctx context.Context) bool {
	r := from(ctx)
	return r != nil && r.seen.Load()
}

func from(ctx context.Context) *request {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(ctxKey{}).(*request)
	return r
}

// Handler adds the request's ID to each line logged with a context that has
// one, as with InfoContext.
func Handler(h slog.Handler) slog.Handler { return handler{h} }

type handler struct{ slog.Handler }

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	if id := Use(ctx); id != "" {
		r = r.Clone()
		r.AddAttrs(slog.String(Key, id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return handler{h.Handler.WithAttrs(attrs)}
}

func (h handler) WithGroup(name string) slog.Handler { return handler{h.Handler.WithGroup(name)} }
