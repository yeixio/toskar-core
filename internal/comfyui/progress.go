package comfyui

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/websocket"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// Progress is how far a workflow has got, from ComfyUI's messages.
type Progress struct {
	// Stage is loading (before the first step), drawing (a node counting
	// its steps), or finishing (the nodes after it).
	Stage string
	// Step and Steps are the drawing node's step and how many it has.
	Step, Steps int
	// SecondsLeft is an estimate for the drawing node, 0 when not known.
	SecondsLeft int
}

// watch reports a run's progress from ComfyUI's /ws, until stop is called.
// It only adds to what a person sees: the history says when a run is done,
// so a ComfyUI whose messages can't be read still works.
func (c *Client) watch(ctx context.Context, clientID string, report func(Progress)) (stop func()) {
	if report == nil {
		return func() {}
	}
	cfg := c.Config()
	ws, err := websocket.NewConfig("ws"+strings.TrimPrefix(cfg.BaseURL, "http")+"/ws?clientId="+url.QueryEscape(clientID), cfg.BaseURL)
	if err != nil {
		return func() {}
	}
	if cfg.Token != "" {
		ws.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	if outbound.CheckURL(cfg.BaseURL) != nil {
		return func() {}
	}
	ws.Dialer = &net.Dialer{Timeout: 5 * time.Second}
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := ws.DialContext(dctx)
	if err != nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := progressReader{report: report}
		for {
			var data []byte
			if err := websocket.Message.Receive(conn, &data); err != nil {
				return
			}
			r.message(data, time.Now())
		}
	}()
	return func() {
		_ = conn.Close()
		<-done
	}
}

// progressReader turns ComfyUI's messages into Progress. The connection is
// for one client ID, which queued one workflow, so every message is its.
type progressReader struct {
	report func(Progress)
	last   Progress
	// first is when the drawing node's first step ended; the first step
	// includes loading, so the estimate starts after it.
	first     time.Time
	firstStep int
}

func (r *progressReader) message(data []byte, now time.Time) {
	var m struct {
		Type string `json:"type"`
		Data struct {
			Node  any     `json:"node"`
			Value float64 `json:"value"`
			Max   float64 `json:"max"`
		} `json:"data"`
	}
	// Previews are binary, not JSON.
	if json.Unmarshal(data, &m) != nil {
		return
	}
	next := r.last
	switch m.Type {
	case "execution_start":
		next = Progress{Stage: "loading"}
	case "executing":
		// A node starting: once something has been drawn, it's what turns
		// that into a file, unless it counts steps of its own.
		if m.Data.Node == nil {
			return
		}
		next = Progress{Stage: "loading"}
		if r.last.Stage == "drawing" || r.last.Stage == "finishing" {
			next = Progress{Stage: "finishing"}
		}
	case "progress":
		step, steps := int(m.Data.Value), int(m.Data.Max)
		// One step is a node saying it's done, not something to count.
		if steps <= 1 {
			return
		}
		if r.last.Stage != "drawing" || r.last.Steps != steps || step < r.last.Step {
			r.first, r.firstStep = time.Time{}, 0
		}
		next = Progress{Stage: "drawing", Step: step, Steps: steps}
		if r.first.IsZero() {
			r.first, r.firstStep = now, step
		} else if step > r.firstStep && step < steps {
			each := now.Sub(r.first).Seconds() / float64(step-r.firstStep)
			next.SecondsLeft = max(int(each*float64(steps-step)+0.5), 1)
		}
	default:
		return
	}
	if next.Stage == r.last.Stage && next.Step == r.last.Step && next.Steps == r.last.Steps {
		return
	}
	r.last = next
	r.report(next)
}
