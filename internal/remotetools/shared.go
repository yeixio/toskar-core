package remotetools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/tools"
)

// Shared tool sources (#1593): a source an Admin shares, such as a program
// that runs on one computer, is offered on every paired computer. Its
// calls run on the computer that has it; the one that asked keeps the
// approval and the audit, as for portable tools.

// SharedSource is one shared source and its tools.
type SharedSource struct {
	ID    string             `json:"id"`
	Name  string             `json:"name"`
	Tools []tools.Definition `json:"tools"`
}

// Sharer is this computer's shared sources.
type Sharer interface {
	SharedSources() []SharedSource
	CallShared(ctx context.Context, id string, args map[string]any) (map[string]any, error)
}

type sharedResponse struct {
	Protocol int            `json:"protocol"`
	Sources  []SharedSource `json:"sources"`
}

type sharedRunRequest struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

func serveShared(mux *http.ServeMux, sharer Sharer, enter Enter) {
	mux.HandleFunc("GET /tools/shared", func(w http.ResponseWriter, r *http.Request) {
		out := sharedResponse{Protocol: Protocol, Sources: []SharedSource{}}
		if sharer != nil {
			out.Sources = append(out.Sources, sharer.SharedSources()...)
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /tools/shared/run", func(w http.ResponseWriter, r *http.Request) {
		var req sharedRunRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, MaxBody)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "the call could not be read: " + err.Error()})
			return
		}
		if sharer == nil {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: req.Tool + " isn't shared from this computer", NotReady: true})
			return
		}
		if enter != nil {
			done, err := enter(r.Context(), "Running "+req.Tool+" for another computer")
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: err.Error(), NotReady: true})
				return
			}
			defer done()
		}
		res, err := sharer.CallShared(r.Context(), req.Tool, req.Args)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
}

// FetchShared asks a paired computer which tool sources it shares.
func FetchShared(ctx context.Context, peer Doer) ([]SharedSource, error) {
	resp, err := peer.Do(ctx, http.MethodGet, internalPrefix+"/tools/shared", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrOldPeer
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out sharedResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if out.Protocol != Protocol {
		return nil, ErrOldPeer
	}
	return out.Sources, nil
}

// RunShared runs a shared source's tool on the paired computer that has it.
func RunShared(ctx context.Context, peer Doer, tool string, args map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(sharedRunRequest{Tool: tool, Args: args})
	if err != nil {
		return nil, err
	}
	resp, err := peer.Do(ctx, http.MethodPost, internalPrefix+"/tools/shared/run", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, MaxBody)
	if resp.StatusCode != http.StatusOK {
		var e errorResponse
		if json.NewDecoder(body).Decode(&e) != nil || e.Error == "" {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil, &RemoteError{Message: e.Error, NotReady: e.NotReady}
	}
	out := map[string]any{}
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the result could not be read: %w", err)
	}
	return out, nil
}

// Registry is where the paired computers' shared tools are offered.
type Registry interface {
	Register(t tools.Tool)
	Unregister(id string)
	Get(id string) (tools.Tool, error)
}

// PeerSources offers the tools the paired computers share, keeping them
// in step with what each shares now.
type PeerSources struct {
	Peers    func(ctx context.Context) []Peer
	Registry Registry
	// Connected tells the catalog which tools a computer's sources offer:
	// tools.SetConnected in Toskar.
	Connected func(source string, defs []tools.Definition)
	// Sent records a call sent to another computer, for What left this
	// computer.
	Sent func(ctx context.Context, peer Peer, tool string)

	mu sync.Mutex
	// offered is each computer's tools registered here, by tool id.
	offered map[string][]string
}

// SourcePrefix starts the catalog source of a paired computer's tool:
// peer:<computer id>:<source id>.
const SourcePrefix = "peer:"

// Sync asks each online paired computer what it shares and offers it
// here. A tool this computer has of its own keeps its own; a computer that
// is offline or shares nothing more has its tools taken away.
func (s *PeerSources) Sync(ctx context.Context) {
	if s.Peers == nil || s.Registry == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.offered == nil {
		s.offered = map[string][]string{}
	}
	seen := map[string]bool{}
	for _, p := range s.Peers(ctx) {
		if !p.Online || p.Client == nil {
			continue
		}
		fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		list, err := FetchShared(fctx, p.Client)
		cancel()
		if err != nil {
			// Unreachable now: keep what it shared until it is offline.
			if !errors.Is(err, ErrOldPeer) {
				seen[p.ID] = true
			}
			continue
		}
		seen[p.ID] = true
		s.offerLocked(p, list)
	}
	for id := range s.offered {
		if !seen[id] {
			s.offerLocked(Peer{ID: id}, nil)
		}
	}
}

func (s *PeerSources) offerLocked(p Peer, list []SharedSource) {
	for _, id := range s.offered[p.ID] {
		s.Registry.Unregister(id)
	}
	delete(s.offered, p.ID)
	var defs []tools.Definition
	var ids []string
	for _, src := range list {
		for _, def := range src.Tools {
			if def.ID == "" || slices.Contains(ids, def.ID) || s.takenLocked(p.ID, def.ID) {
				continue
			}
			def.Source = SourcePrefix + p.ID + ":" + src.ID
			def.Capability = def.Source
			if p.Name != "" && !strings.HasSuffix(def.Name, ")") {
				def.Name += " (on " + p.Name + ")"
			}
			def.Description = strings.TrimSpace(def.Description + " Runs on " + nameOr(p) + ".")
			s.Registry.Register(&peerTool{sources: s, peer: p, def: def})
			ids = append(ids, def.ID)
			defs = append(defs, def)
		}
	}
	if len(ids) > 0 {
		s.offered[p.ID] = ids
	}
	if s.Connected != nil {
		s.Connected(SourcePrefix+p.ID, defs)
	}
}

// takenLocked reports a tool id this computer, or another paired computer,
// already offers.
func (s *PeerSources) takenLocked(peer, id string) bool {
	for other, ids := range s.offered {
		if other != peer && slices.Contains(ids, id) {
			return true
		}
	}
	_, err := s.Registry.Get(id)
	return err == nil
}

func nameOr(p Peer) string {
	if p.Name != "" {
		return p.Name
	}
	return "a paired computer"
}

// Run keeps the shared tools in step every interval until ctx ends.
func (s *PeerSources) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Sync(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// peerTool is a paired computer's shared tool, offered here.
type peerTool struct {
	sources *PeerSources
	peer    Peer
	def     tools.Definition
}

func (t *peerTool) ID() string          { return t.def.ID }
func (t *peerTool) DisplayName() string { return t.def.Name }
func (t *peerTool) Description() string { return t.def.Description }

func (t *peerTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.sources.Sent != nil {
		t.sources.Sent(ctx, t.peer, t.def.ID)
	}
	res, err := RunShared(ctx, t.peer.Client, t.def.ID, args)
	if err != nil {
		var re *RemoteError
		if !errors.As(err, &re) {
			return nil, fmt.Errorf("%s could not be reached to run %s: %w", nameOr(t.peer), t.def.Name, err)
		}
		return nil, err
	}
	res["computer"] = t.peer.Name
	return res, nil
}
