package models

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/dlmirror"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Downloader handles resumable HTTP downloads with integrity verification.
type Downloader struct {
	storage *Storage
	bus     *events.Bus
	db      *sql.DB
	client  *http.Client

	// QuotaLimitBytes returns the soft storage cap for models (0 = unlimited).
	QuotaLimitBytes func(ctx context.Context) (uint64, error)

	// Fetched is told of each file a download asks for, with the model
	// and the address, for What left this computer (#1415).
	Fetched func(ctx context.Context, modelID, url string)

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewDownloader(storage *Storage, bus *events.Bus, db *sql.DB) *Downloader {
	return &Downloader{
		storage: storage,
		bus:     bus,
		db:      db,
		client:  &http.Client{Timeout: 0},
		cancels: make(map[string]context.CancelFunc),
	}
}

// Download starts or resumes a model download. A vision model's projector
// and a model's draft are downloaded first, and alone when the model itself
// is already here.
func (d *Downloader) Download(ctx context.Context, entry CatalogEntry) error {
	if err := d.storage.EnsureDirs(); err != nil {
		return err
	}
	installed, finalPath, err := d.storage.IsInstalled(ctx, entry.ID)
	if err != nil {
		return err
	}
	var projector *ModelFile
	if p := entry.Projector; p != nil && !d.storage.HasProjector(entry.ID) {
		projector = p
	}
	var draft *ModelFile
	if f := entry.Draft; f != nil && !d.storage.HasDraft(entry.ID) {
		draft = f
	}
	if installed && projector == nil && draft == nil {
		return nil
	}

	// A model's size includes its projector and draft.
	need := entry.SizeBytes
	if installed {
		need = 0
		for _, f := range []*ModelFile{projector, draft} {
			if f != nil {
				need += f.SizeBytes
			}
		}
	}
	if need == 0 {
		need = 1
	}
	if err := d.checkSpace(ctx, need); err != nil {
		return err
	}

	downloadID := uuid.NewString()
	dctx, cancel := context.WithCancel(ctx)
	d.mu.Lock()
	d.cancels[entry.ID] = cancel
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.cancels, entry.ID)
		d.mu.Unlock()
	}()

	_, _ = d.db.ExecContext(ctx, `
		INSERT INTO downloads (id, model_id, status, temp_path, bytes_total)
		VALUES (?, ?, 'downloading', ?, ?)
		ON CONFLICT(id) DO NOTHING`,
		downloadID, entry.ID, d.storage.TempPath(entry.ID), need)

	d.bus.Publish(events.New(events.ModelDownloadStarted, map[string]any{
		"model_id": entry.ID,
	}))

	var done uint64
	if projector != nil {
		_, n, err := d.fetchAny(ctx, dctx, entry.ID, projector.URL, projector.SHA256,
			d.storage.ProjectorTempPath(entry.ID), d.storage.ProjectorPath(entry.ID), 0, need)
		if err != nil {
			return d.fail(ctx, entry.ID, downloadID, err)
		}
		done = n
	}
	if draft != nil {
		_, n, err := d.fetchAny(ctx, dctx, entry.ID, draft.URL, draft.SHA256,
			d.storage.DraftTempPath(entry.ID), d.storage.DraftPath(entry.ID), done, need)
		if err != nil {
			return d.fail(ctx, entry.ID, downloadID, err)
		}
		done += n
	}
	if !installed && len(entry.Parts) > 0 {
		// A split model (#1529): the later parts first, then the first,
		// so the model counts as installed only once every part is there.
		dir, tmp := d.storage.SplitDir(entry.ID), d.storage.SplitTempDir(entry.ID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return d.fail(ctx, entry.ID, downloadID, err)
		}
		var total uint64
		for _, part := range entry.Parts {
			name := partName(part.URL)
			_, n, err := d.fetchAny(ctx, dctx, entry.ID, part.URL, part.SHA256, filepath.Join(tmp, name+".part"), filepath.Join(dir, name), done, need)
			if err != nil {
				return d.fail(ctx, entry.ID, downloadID, err)
			}
			done += n
			total += n
		}
		finalPath = filepath.Join(dir, partName(entry.Source.URL))
		sum, n, err := d.fetchAny(ctx, dctx, entry.ID, entry.Source.URL, entry.Source.SHA256,
			filepath.Join(tmp, partName(entry.Source.URL)+".part"), finalPath, done, need)
		if err != nil {
			return d.fail(ctx, entry.ID, downloadID, err)
		}
		_ = os.RemoveAll(tmp)
		if err := d.storage.MarkInstalled(ctx, entry.ID, finalPath, sum, total+n); err != nil {
			return err
		}
	} else if !installed {
		finalPath = d.storage.ModelPath(entry.ID)
		sum, n, err := d.fetchAny(ctx, dctx, entry.ID, entry.Source.URL, entry.Source.SHA256,
			d.storage.TempPath(entry.ID), finalPath, done, need)
		if err != nil {
			return d.fail(ctx, entry.ID, downloadID, err)
		}
		if err := d.storage.MarkInstalled(ctx, entry.ID, finalPath, sum, n); err != nil {
			return err
		}
	}
	_, _ = d.db.ExecContext(ctx, `UPDATE downloads SET status = 'completed', updated_at = datetime('now') WHERE model_id = ?`, entry.ID)
	d.bus.Publish(events.New(events.ModelDownloadCompleted, map[string]any{
		"model_id": entry.ID,
		"path":     finalPath,
	}))
	return nil
}

// fetchAny fetches url through the download mirror when one is set
// (TOSKAR_DOWNLOAD_MIRROR), and from url itself when the mirror fails or
// sends a file whose SHA-256 doesn't match.
func (d *Downloader) fetchAny(ctx, dctx context.Context, modelID, url, wantSum, tempPath, finalPath string, base, total uint64) (string, uint64, error) {
	urls := dlmirror.URLs(url)
	for i, u := range urls {
		sum, n, err := d.fetch(ctx, dctx, modelID, u, wantSum, tempPath, finalPath, base, total)
		if err == nil || dctx.Err() != nil || i == len(urls)-1 {
			return sum, n, err
		}
		slog.Warn("the download mirror failed; downloading from the source", "model", modelID, "err", err)
	}
	return "", 0, fmt.Errorf("no address to download %s from", modelID)
}

// fetch downloads url to finalPath, resuming tempPath, and checks its
// SHA-256 when one is given. Progress counts from base toward total, so a
// model and its projector show as one download.
func (d *Downloader) fetch(ctx, dctx context.Context, modelID, url, wantSum, tempPath, finalPath string, base, total uint64) (string, uint64, error) {
	if err := os.MkdirAll(filepath.Dir(tempPath), 0o755); err != nil {
		return "", 0, err
	}
	var offset int64
	if st, err := os.Stat(tempPath); err == nil {
		offset = st.Size()
	}

	req, err := http.NewRequestWithContext(dctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	if d.Fetched != nil {
		d.Fetched(ctx, modelID, url)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := d.client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", 0, fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 && resp.StatusCode == http.StatusPartialContent {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		offset = 0
	}
	if resp.ContentLength > 0 && base+uint64(resp.ContentLength)+uint64(offset) > total {
		total = base + uint64(resp.ContentLength) + uint64(offset)
	}

	f, err := os.OpenFile(tempPath, flags, 0o644)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	hasher := sha256.New()
	if offset > 0 {
		// Hash existing partial content.
		existing, err := os.ReadFile(tempPath)
		if err != nil {
			return "", 0, err
		}
		hasher.Write(existing)
	}

	buf := make([]byte, 32*1024)
	downloaded := uint64(offset)
	lastEmit := time.Now()

	for {
		select {
		case <-dctx.Done():
			return "", 0, dctx.Err()
		default:
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return "", 0, werr
			}
			hasher.Write(buf[:n])
			downloaded += uint64(n)
			_, _ = d.db.ExecContext(ctx, `
				UPDATE downloads SET bytes_downloaded = ?, bytes_total = ?, updated_at = datetime('now') WHERE model_id = ?`,
				base+downloaded, total, modelID)
			if time.Since(lastEmit) > 250*time.Millisecond {
				d.emitProgress(modelID, base+downloaded, total)
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", 0, readErr
		}
	}
	d.emitProgress(modelID, base+downloaded, total)

	sum := hex.EncodeToString(hasher.Sum(nil))
	if wantSum != "" && sum != wantSum {
		if sum, n, ok := finishedElsewhere(finalPath, wantSum); ok {
			return sum, n, nil
		}
		_ = os.Remove(tempPath)
		return "", 0, fmt.Errorf("sha256 mismatch: expected %s got %s", wantSum, sum)
	}
	if err := f.Close(); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if sum, n, ok := finishedElsewhere(finalPath, wantSum); ok {
				return sum, n, nil
			}
		}
		return "", 0, err
	}
	return sum, downloaded, nil
}

// finishedElsewhere is whether another Toskar sharing this models folder
// has put the same file in place first (#1395). Toskars on one computer,
// such as CI jobs on a self-hosted runner, can share a models folder, and
// with it the partial file one of them renames away while the other still
// writes to it. The file counts when its SHA-256 is the one wanted, or,
// with none to check, when it's there and not empty.
func finishedElsewhere(finalPath, wantSum string) (string, uint64, bool) {
	f, err := os.Open(finalPath)
	if err != nil {
		return "", 0, false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n == 0 {
		return "", 0, false
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if wantSum != "" && sum != wantSum {
		return "", 0, false
	}
	slog.Info("another Toskar sharing the models folder installed this file first", "path", finalPath)
	return sum, uint64(n), true
}

func (d *Downloader) Cancel(modelID string) {
	d.mu.Lock()
	cancel, ok := d.cancels[modelID]
	d.mu.Unlock()
	if ok {
		cancel()
	}
}

func (d *Downloader) emitProgress(modelID string, downloaded, total uint64) {
	pct := float64(0)
	if total > 0 {
		pct = float64(downloaded) / float64(total) * 100
	}
	d.bus.Publish(events.New(events.ModelDownloadProgress, map[string]any{
		"model_id":         modelID,
		"bytes_downloaded": downloaded,
		"bytes_total":      total,
		"percent":          pct,
	}))
}

func (d *Downloader) fail(ctx context.Context, modelID, downloadID string, err error) error {
	_, _ = d.db.ExecContext(ctx, `UPDATE downloads SET status = 'failed', error = ?, updated_at = datetime('now') WHERE model_id = ?`,
		err.Error(), modelID)
	failure := contracts.FailureOf(err, "INSTALL_FAILED")
	d.bus.Publish(events.New(events.ModelDownloadFailed, map[string]any{
		"model_id":      modelID,
		"error":         failure.Text,
		"error_code":    failure.Code,
		"error_details": failure.Details,
	}))
	return err
}

// partName is a split model's part's file name, from its address, as
// llama.cpp expects it beside the first (name-00002-of-00003.gguf).
func partName(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil {
		rawURL = u.Path
	}
	return path.Base(rawURL)
}

var splitFirst = regexp.MustCompile(`^(.*)-00001-of-(\d{5})\.gguf$`)

// SplitParts are the addresses of the parts after the first of a model
// split into files, from the first's address (name-00001-of-00003.gguf),
// or nil when it isn't the first part of a split model (#1529).
func SplitParts(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	m := splitFirst.FindStringSubmatch(u.Path)
	if m == nil {
		return nil
	}
	count, err := strconv.Atoi(m[2])
	if err != nil || count < 2 || count > 999 {
		return nil
	}
	var out []string
	for i := 2; i <= count; i++ {
		v := *u
		v.Path = fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[2])
		v.RawPath = ""
		out = append(out, v.String())
	}
	return out
}
