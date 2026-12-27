package models

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Nearby downloads (#1084): a model another joined computer already has is
// copied from there over the local network instead of downloaded again. The
// checksum always comes from the catalog or the model's source, never from
// the other computer, and the copy is checked against it like a download.

// NearbyFile is another computer's copy of a file, by its SHA-256.
type NearbyFile struct {
	// From is the computer's name, for the progress line.
	From string
	// Open reads the file from offset on. Like a web server, it answers
	// 206 when it starts there and 200 when it starts over.
	Open func(ctx context.Context, offset int64) (*http.Response, error)
}

// A copy slower than nearbySlowest bytes a second for nearbyPatience is left
// for the internet, which carries on where it stopped. Tests shorten it.
var (
	nearbyPatience       = 10 * time.Second
	nearbySlowest  int64 = 1 << 20
)

// errChecksum is a whole file that isn't the one asked for.
type errChecksum struct{ want, got string }

func (e errChecksum) Error() string {
	return fmt.Sprintf("sha256 mismatch: expected %s got %s", e.want, e.got)
}

// fetchNearby copies the file from the first joined computer that has it.
// ok is false when none does, or when the copy didn't finish: what arrived
// stays in tempPath for the download to go on from.
func (d *Downloader) fetchNearby(ctx, dctx context.Context, modelID, url, wantSum, tempPath, finalPath string, base, total uint64) (sum string, n uint64, ok bool) {
	if d.Nearby == nil || wantSum == "" {
		return "", 0, false
	}
	files := d.Nearby(dctx, wantSum)
	// A model whose license has to be accepted answers no here to someone
	// who hasn't, and a neighbor's copy doesn't get around that.
	if len(files) == 0 || !d.sourceAllows(ctx, dctx, modelID, url) {
		return "", 0, false
	}
	for _, f := range files {
		cctx, cancel := context.WithCancel(dctx)
		open := func(offset int64) (*http.Response, error) {
			resp, err := f.Open(cctx, offset)
			if err == nil {
				resp.Body = newPatientBody(resp.Body, cancel)
			}
			return resp, err
		}
		sum, n, err := d.fetchFrom(ctx, dctx, modelID, f.From, open, wantSum, tempPath, finalPath, base, total)
		cancel()
		if err == nil {
			return sum, n, true
		}
		if dctx.Err() != nil {
			return "", 0, false
		}
		nearbyFailed(modelID, f.From, err)
	}
	return "", 0, false
}

// sourceAllows asks the model's source whether this person may download it.
func (d *Downloader) sourceAllows(ctx, dctx context.Context, modelID, url string) bool {
	hctx, cancel := context.WithTimeout(dctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodHead, url, nil)
	if err != nil {
		return false
	}
	if d.Fetched != nil {
		d.Fetched(ctx, modelID, url)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// patientBody ends a copy that stalls or crawls.
type patientBody struct {
	io.ReadCloser
	n    atomic.Int64
	stop chan struct{}
	once sync.Once
}

func newPatientBody(rc io.ReadCloser, giveUp func()) *patientBody {
	b := &patientBody{ReadCloser: rc, stop: make(chan struct{})}
	go func() {
		t := time.NewTicker(nearbyPatience)
		defer t.Stop()
		for {
			select {
			case <-b.stop:
				return
			case <-t.C:
				if b.n.Swap(0) < int64(nearbyPatience.Seconds()*float64(nearbySlowest)) {
					giveUp()
					return
				}
			}
		}
	}()
	return b
}

func (b *patientBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

func (b *patientBody) Close() error {
	b.once.Do(func() { close(b.stop) })
	return b.ReadCloser.Close()
}

// FileBySHA256 is where an installed model's file with this checksum is, and
// the model it belongs to: the model itself, its projector, its draft, or one
// of a split or MLX model's files. ok is false when no installed model has one.
func (m *Manager) FileBySHA256(ctx context.Context, sum string) (path, modelID string, ok bool) {
	sum = strings.ToLower(sum)
	if len(sum) != 64 {
		return "", "", false
	}
	regular := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.Mode().IsRegular()
	}
	err := m.storage.db.QueryRowContext(ctx, `SELECT path, model_id FROM installed_models WHERE sha256 = ? AND status = 'installed' LIMIT 1`, sum).Scan(&path, &modelID)
	if err == nil && regular(path) {
		return path, modelID, true
	}
	installed, err := m.storage.ListInstalled(ctx)
	if err != nil {
		return "", "", false
	}
	for id := range installed {
		entry, found := m.catalog.Get(id)
		if !found {
			continue
		}
		var p string
		switch {
		case entry.Projector != nil && strings.EqualFold(entry.Projector.SHA256, sum):
			p = m.storage.ProjectorPath(id)
		case entry.Draft != nil && strings.EqualFold(entry.Draft.SHA256, sum):
			p = m.storage.DraftPath(id)
		default:
			for _, part := range entry.Parts {
				if strings.EqualFold(part.SHA256, sum) {
					p = m.storage.partPath(entry, part.URL)
				}
			}
		}
		if p != "" && regular(p) {
			return p, id, true
		}
	}
	return "", "", false
}

// isChecksum reports a file that arrived whole and isn't the one asked for.
func isChecksum(err error) bool {
	var e errChecksum
	return errors.As(err, &e)
}
