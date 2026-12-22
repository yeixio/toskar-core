package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Nearby downloads (#1084): joined computers on the local network copy a
// model from one that has it, as Steam does with games. Only paired
// computers can ask, and only for a file whose SHA-256 they already know, so
// nobody can list which models are here.

// settingNearby turns off both copying from other computers and letting them
// copy from this one.
const settingNearby = "nearby_downloads"

const (
	// How fast this computer sends a file, in bytes a second: most of what
	// a wired network carries, and little while a chat is answering.
	nearbyRate     = 80 << 20
	nearbyRateBusy = 8 << 20
	// nearbySends is how many files it sends at once.
	nearbySends = 2
	// nearbyAsk is how long the other computers have to say whether they
	// have a file.
	nearbyAsk = 3 * time.Second
)

func (a *App) nearbyOn(ctx context.Context) bool {
	if a.Settings == nil {
		return false
	}
	on, err := a.Settings.GetBool(ctx, settingNearby, true)
	return err == nil && on
}

// nearbyFiles are the joined computers on the local network that have the
// file with this SHA-256.
func (a *App) nearbyFiles(ctx context.Context, sum string) []models.NearbyFile {
	if a.Nodes == nil || !a.nearbyOn(ctx) {
		return nil
	}
	list, err := a.Nodes.List(ctx)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, nearbyAsk)
	defer cancel()
	found := make([]*models.NearbyFile, len(list))
	var wg sync.WaitGroup
	for i, n := range list {
		if n.IsLocal || !n.Paired || n.Address == "" || n.Status != contracts.NodeStatusOnline {
			continue
		}
		wg.Go(func() {
			if !onLocalNetwork(ctx, n.Address) {
				return
			}
			c := a.peerClient(n)
			// A computer from before nearby downloads answers 404 too.
			resp, err := c.Do(ctx, http.MethodHead, "/internal/v1/files/"+url.PathEscape(sum), nil)
			if err != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				found[i] = &models.NearbyFile{From: nodeDisplayName(n), Open: func(ctx context.Context, offset int64) (*http.Response, error) {
					return c.File(ctx, sum, offset)
				}}
			}
		})
	}
	wg.Wait()
	var out []models.NearbyFile
	for _, f := range found {
		if f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// onLocalNetwork reports an address on this network: a private or link-local
// one, by number or by name. One reached over the internet or a relay isn't
// nearer than the model's source.
func onLocalNetwork(ctx context.Context, address string) bool {
	host := address
	if u, err := url.Parse(normalizeNodeAddr(address)); err == nil {
		host = u.Hostname()
	}
	addrs := []string{host}
	if net.ParseIP(host) == nil {
		var err error
		if addrs, err = net.DefaultResolver.LookupHost(ctx, host); err != nil || len(addrs) == 0 {
			return false
		}
	}
	for _, addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil || (!ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()) {
			return false
		}
	}
	return true
}

// nearbyHandler serves GET and HEAD /files/{sha256} to paired computers: a
// model's file, or part of it. The internal server checks who asks.
func (a *App) nearbyHandler() http.Handler {
	sends := make(chan struct{}, nearbySends)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files/{sum}", func(w http.ResponseWriter, r *http.Request) {
		missing := func() {
			peerJSONError(w, http.StatusNotFound, "MODEL_NOT_FOUND", errors.New("this computer has no such file to share"))
		}
		if !a.nearbyOn(r.Context()) {
			missing()
			return
		}
		path, modelID, ok := a.Models.FileBySHA256(r.Context(), r.PathValue("sum"))
		if !ok {
			missing()
			return
		}
		f, err := os.Open(path)
		if err != nil {
			missing()
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			missing()
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.Method == http.MethodHead {
			http.ServeContent(w, r, "", st.ModTime(), f)
			return
		}
		select {
		case sends <- struct{}{}:
			defer func() { <-sends }()
		default:
			peerJSONError(w, http.StatusServiceUnavailable, "PEER_UNAVAILABLE", errors.New("this computer is already sending other files"))
			return
		}
		defer a.awake.begin()()
		if a.Egress != nil {
			a.Egress.Add(context.WithoutCancel(r.Context()), egress.PairedComputer, a.peerName(r.Context(), nodes.PeerFrom(r.Context())),
				fmt.Sprintf("the model file %s (%s)", filepath.Base(path), modelID))
		}
		http.ServeContent(w, r, "", st.ModTime(), &pacedFile{File: f, ctx: r.Context(), rate: func() int64 {
			if a.busy() {
				return nearbyRateBusy
			}
			return nearbyRate
		}})
	})
	return mux
}

// peerName is a paired computer's name, or its ID when it isn't known.
func (a *App) peerName(ctx context.Context, id string) string {
	if a.Nodes != nil {
		if list, err := a.Nodes.List(ctx); err == nil {
			for _, n := range list {
				if n.ID == id {
					return nodeDisplayName(n)
				}
			}
		}
	}
	return id
}

// pacedFile reads a file at no more than rate bytes a second, asked anew for
// each read, so answering a chat slows a copy already under way.
type pacedFile struct {
	*os.File
	ctx  context.Context
	rate func() int64
	next time.Time
}

func (p *pacedFile) Read(b []byte) (int, error) {
	if wait := time.Until(p.next); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-p.ctx.Done():
			return 0, p.ctx.Err()
		case <-t.C:
		}
	}
	n, err := p.File.Read(b)
	now := time.Now()
	if p.next.Before(now) {
		p.next = now
	}
	p.next = p.next.Add(time.Duration(float64(n) / float64(p.rate()) * float64(time.Second)))
	return n, err
}

// WriteTo hides os.File's, which would copy past the pace.
func (p *pacedFile) WriteTo(w io.Writer) (int64, error) {
	return io.Copy(w, struct{ io.Reader }{p})
}
