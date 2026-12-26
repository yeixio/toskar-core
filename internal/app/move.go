package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/hardware"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Moving Toskar to a new computer (#1581). The two are paired as any
// computers are, so each knows the other's key. The new one asks; an Admin
// on the old one allows it, since what moves is every person's chats and the
// saved keys. The new one copies the models first, which can take hours and
// carries on where it stopped, then the data, as a backup made for it, so
// what's newest comes last. It stages that as a restored backup, tells the
// old one it has everything, and starts again as the old computer's Toskar.
// The old one sets its data aside and starts fresh: two computers running
// the same Toskar would both run its automations and answer its phones.

const (
	// moveAskFor is how long the new computer waits for the answer.
	moveAskFor = 30 * time.Minute
	// moveAllowedFor is how long the old one's permission lasts: a big
	// model collection over Wi-Fi takes most of a day.
	moveAllowedFor = 24 * time.Hour
	// moveTries is how often a file that stops arriving is tried again.
	moveTries = 6
	// moveHeardFor is how long after it last asked a computer still counts
	// as waiting for an answer.
	moveHeardFor = time.Minute
	// movePackFor is how long the old computer may take to pack its data.
	movePackFor = 30 * time.Minute
	// moveStillFor is how long the old computer waits for what it's doing
	// to finish before it hands its data over, and moveHoldFor how long it
	// then takes no changes while the new one gets ready.
	moveStillFor = 10 * time.Minute
	moveHoldFor  = 30 * time.Minute
	// moveSpare is the free disk space left beside the models.
	moveSpare = 5 << 30
)

// moveAskEvery and moveStall are how often the new computer asks for the
// answer, and how long a copy may stand still. Tests shorten them.
var (
	moveAskEvery = 3 * time.Second
	moveStall    = time.Minute
	// moveQuiet is how long nothing may be under way before the old
	// computer's data is taken.
	moveQuiet = 2 * time.Second
)

// moving is this computer's part in a move, either way.
type moving struct {
	mu sync.Mutex
	// here is a move to this computer, and stop ends it.
	here *api.MoveHere
	stop context.CancelFunc
	// away is the paired computer that asked and heard when it last did;
	// until is how long it's allowed, and refused who was last refused.
	away    *api.MoveAway
	heard   time.Time
	until   time.Time
	refused string
	// held is until when nothing here may change, because it's handed to
	// away, and changes counts the ones under way (#1706).
	held    time.Time
	changes int
	// copied are the models the computer in away was given to copy.
	copied []backup.MovedFile
	// restarting is set once Toskar is about to start again.
	restarting bool
}

// asking is the paired computer that waits for an answer or was allowed; nil
// once it stopped asking. The caller holds mu.
func (m *moving) asking() *api.MoveAway {
	if w := m.away; w != nil && !w.Allowed && time.Since(m.heard) > moveHeardFor {
		m.away = nil
	}
	return m.away
}

// holding reports that nothing here may change. The caller holds mu.
func (m *moving) holding() bool { return m.away != nil && time.Now().Before(m.held) }

// end stops a move to this computer.
func (m *moving) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop != nil {
		m.stop()
	}
}

// moveFile is one file of the models, as the old computer offers it.
type moveFile struct {
	// Name is where it goes in the models folder, slash-separated.
	Name string `json:"name"`
	Size int64  `json:"size"`
	path string // where it is on the old computer
}

// moveOffer is what the old computer has.
type moveOffer struct {
	Files []moveFile `json:"files"`
	// Models are each installed model's main file, as named in Files.
	Models map[string]string `json:"models"`
}

// moveAnswer is the old computer's answer to being asked.
type moveAnswer struct {
	// Status is waiting, allowed or refused.
	Status   string `json:"status"`
	Version  string `json:"version"`
	Contract string `json:"contract"`
}

// ---- What the app shows, on both computers.

// Move is this computer's part in a move.
func (a *App) Move(ctx context.Context) (api.MoveStatus, error) {
	out := api.MoveStatus{Computers: []api.MoveComputer{}}
	if a.Nodes != nil {
		for _, n := range a.pairedPeers(ctx) {
			out.Computers = append(out.Computers, api.MoveComputer{NodeID: n.ID, Name: nodeDisplayName(n)})
		}
	}
	if m, ok := backup.MovedAway(a.startDataDir); ok {
		out.Moved = &api.MovedAway{To: m.To, At: m.At, Folder: filepath.Join(a.startDataDir, m.Folder)}
		if keep, err := a.modelsInUse(ctx, m.ModelsDir); err == nil {
			for _, f := range m.LeftModels(keep) {
				out.Moved.ModelsBytes += f.Size
			}
		}
	}
	a.moving.mu.Lock()
	defer a.moving.mu.Unlock()
	if h := a.moving.here; h != nil {
		here := *h
		out.Here = &here
	}
	if w := a.moving.asking(); w != nil {
		away := *w
		away.Handing = a.moving.holding()
		out.Away = &away
	}
	out.Restarting = a.moving.restarting
	return out, nil
}

// AnswerMove allows or refuses the paired computer that asked.
func (a *App) AnswerMove(ctx context.Context, in api.MoveAnswer) (api.MoveStatus, error) {
	a.moving.mu.Lock()
	w := a.moving.asking()
	if w == nil || w.To.NodeID != in.NodeID {
		a.moving.mu.Unlock()
		return api.MoveStatus{}, errors.New("that computer isn't asking to take over from this one anymore")
	}
	if in.Allow {
		w.Allowed, a.moving.until = true, time.Now().Add(moveAllowedFor)
	} else {
		a.moving.away, a.moving.refused = nil, in.NodeID
	}
	a.moving.mu.Unlock()
	a.Logger.InfoContext(ctx, "answered a move to another computer", "to", in.NodeID, "allowed", in.Allow)
	return a.Move(ctx)
}

// StopMove stops a move to this computer, or takes back the permission for
// one from it.
func (a *App) StopMove(ctx context.Context) (api.MoveStatus, error) {
	a.moving.mu.Lock()
	if !a.moving.restarting {
		if a.moving.stop != nil {
			a.moving.stop()
		}
		if w := a.moving.away; w != nil {
			a.moving.away, a.moving.refused = nil, w.To.NodeID
		}
	}
	a.moving.mu.Unlock()
	return a.Move(ctx)
}

// TakeBackMove makes this computer's Toskar what it was before it moved.
func (a *App) TakeBackMove(ctx context.Context) (api.MoveStatus, error) {
	if err := backup.TakeBack(a.startDataDir); err != nil {
		return api.MoveStatus{}, err
	}
	a.restartAfterMove()
	return a.Move(ctx)
}

// DeleteMovedModels deletes the models that were copied to the new computer
// and are still here (#1706).
func (a *App) DeleteMovedModels(ctx context.Context) (api.MoveStatus, error) {
	m, _ := backup.MovedAway(a.startDataDir)
	keep, err := a.modelsInUse(ctx, m.ModelsDir)
	if err != nil {
		return api.MoveStatus{}, err
	}
	if err := backup.DeleteLeftModels(a.startDataDir, keep); err != nil {
		return api.MoveStatus{}, err
	}
	a.Logger.InfoContext(ctx, "deleted the models left from a move", "to", m.To)
	return a.Move(ctx)
}

// modelsInUse reports the files in dir that belong to a model installed
// here now, by their names in it: the model's own, and those named after
// it, such as what lets it see pictures.
func (a *App) modelsInUse(ctx context.Context, dir string) (func(name string) bool, error) {
	if a.Models == nil {
		return func(string) bool { return false }, nil
	}
	installed, err := a.Models.Storage().ListInstalled(ctx)
	if err != nil {
		return nil, err
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	dir = real(dir)
	tops := map[string]bool{}
	for _, p := range installed {
		if rel, err := filepath.Rel(dir, real(p)); err == nil && filepath.IsLocal(rel) {
			top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
			tops[top] = true
		}
	}
	return func(name string) bool {
		top, _, _ := strings.Cut(name, "/")
		if tops[top] {
			return true
		}
		for id := range installed {
			if strings.HasPrefix(top, id) {
				return true
			}
		}
		return false
	}, nil
}

func (a *App) restartAfterMove() {
	a.moving.mu.Lock()
	a.moving.restarting = true
	a.moving.mu.Unlock()
	time.AfterFunc(restartDelay, a.Restart)
}

// ---- The new computer.

// StartMove asks a paired computer to move here, and copies what it has once
// an Admin there allows it.
func (a *App) StartMove(ctx context.Context, in api.MoveInput) (api.MoveStatus, error) {
	n, err := a.findPairedNode(ctx, in.From)
	if err != nil {
		return api.MoveStatus{}, err
	}
	run, stop := context.WithCancel(context.Background())
	a.moving.mu.Lock()
	if a.moving.stop != nil || a.moving.restarting {
		a.moving.mu.Unlock()
		stop()
		return api.MoveStatus{}, errors.New("a move to this computer is already under way")
	}
	a.moving.stop = stop
	a.moving.here = &api.MoveHere{From: api.MoveComputer{NodeID: n.ID, Name: nodeDisplayName(n)}, Status: "asking"}
	a.moving.mu.Unlock()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer stop()
		defer a.awake.begin()()
		err := a.moveFrom(run, n, in.SkipModels)
		a.moving.mu.Lock()
		h := a.moving.here
		a.moving.stop = nil
		switch {
		case err == nil:
			h.Status, h.Current, a.moving.restarting = "restarting", "", true
		case run.Err() != nil:
			h.Status = "stopped"
		case errors.Is(err, errMoveRefused):
			h.Status = "refused"
		default:
			h.Status, h.Error = "failed", err.Error()
			a.Logger.WarnContext(ctx, "move to this computer failed", "from", n.ID, "error", err)
		}
		a.moving.mu.Unlock()
		if err == nil {
			time.AfterFunc(restartDelay, a.Restart)
		}
	}()
	return a.Move(ctx)
}

var errMoveRefused = errors.New("the other computer refused")

func (a *App) moveStep(status string) {
	a.moving.mu.Lock()
	a.moving.here.Status = status
	a.moving.mu.Unlock()
}

func (a *App) moveFrom(ctx context.Context, n contracts.Node, skipModels bool) error {
	// Only over TLS checked against the key it paired with: never plainly,
	// as an older computer may be reached for other things (#175).
	link := a.peerLink(n.ID)
	if link.Pin == "" {
		return fmt.Errorf("%s has no key on record here; pair the two computers again", nodeDisplayName(n))
	}
	link.TLSSeen = true
	c := nodes.NewClient(normalizeNodeAddr(n.Address), a.Identity, n.ID).Secure(link)
	if err := a.askToMove(ctx, c); err != nil {
		return err
	}

	offer := moveOffer{}
	paths := map[string]string{}
	if !skipModels {
		a.moveStep("models")
		if err := moveCall(ctx, c, http.MethodGet, "/internal/v1/move/models", nil, &offer); err != nil {
			return err
		}
		if err := a.copyModels(ctx, c, offer); err != nil {
			return err
		}
		root := a.Config.Get().ModelsDir
		for id, name := range offer.Models {
			paths[id] = filepath.Join(root, filepath.FromSlash(name))
		}
	}

	a.moveStep("data")
	if err := a.copyData(ctx, c, paths); err != nil {
		// The other computer needn't wait for this one any longer.
		_ = moveCall(context.WithoutCancel(ctx), c, http.MethodPost, "/internal/v1/move/release", nil, nil)
		return err
	}
	if err := moveCall(ctx, c, http.MethodPost, "/internal/v1/move/done", nil, nil); err != nil {
		_ = backup.Unstage(a.startDataDir)
		return fmt.Errorf("the other computer didn't hand over: %w", err)
	}
	a.Logger.InfoContext(ctx, "everything moved to this computer", "from", n.ID)
	return nil
}

// askToMove asks until an Admin on the other computer answers.
func (a *App) askToMove(ctx context.Context, c *nodes.Client) error {
	for deadline := time.Now().Add(moveAskFor); ; {
		var ans moveAnswer
		if err := moveCall(ctx, c, http.MethodPost, "/internal/v1/move/ask", nil, &ans); err != nil {
			return err
		}
		switch ans.Status {
		case "allowed":
			// Its data has to be readable here: an older Toskar can't open a
			// newer one's database.
			if newerVersion(ans.Contract, contracts.ContractVersion) || newerVersion(ans.Version, version.Version) {
				return fmt.Errorf("the other computer runs a newer Toskar (%s); update Toskar here first", ans.Version)
			}
			return nil
		case "refused":
			return errMoveRefused
		}
		if time.Now().After(deadline) {
			return errors.New("nobody answered on the other computer")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(moveAskEvery):
		}
	}
}

// moveCall makes one small request of the other computer.
func moveCall(ctx context.Context, c *nodes.Client, method, path string, body io.Reader, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	resp, err := c.Do(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := moveError(resp); err != nil || out == nil {
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

func moveError(resp *http.Response) error {
	if resp.StatusCode < 300 {
		return nil
	}
	var body struct {
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(raw, &body) == nil && body.Error != "" {
		return errors.New(body.Error)
	}
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("the other computer needs a newer Toskar; update it, then try again")
	}
	return fmt.Errorf("the other computer answered HTTP %d", resp.StatusCode)
}

// copyModels copies the files that aren't here yet.
func (a *App) copyModels(ctx context.Context, c *nodes.Client, offer moveOffer) error {
	root := a.Config.Get().ModelsDir
	var total, have int64
	for _, f := range offer.Files {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) || f.Size < 0 {
			return fmt.Errorf("the other computer named a file outside the models folder: %q", f.Name)
		}
		total += f.Size
		for _, p := range []string{f.Name, movePartial(f.Name)} {
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil && st.Size() <= f.Size {
				have += st.Size()
				break
			}
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if free, err := hardware.FreeDisk(root); err == nil && int64(free) < total-have+moveSpare {
		return fmt.Errorf("the models need %.0f GB of free disk space here and there is %.0f GB; free some, or move without the models", float64(total-have+moveSpare)/1e9, float64(free)/1e9)
	}
	a.moving.mu.Lock()
	a.moving.here.BytesTotal = total
	a.moving.mu.Unlock()
	var before int64
	for _, f := range offer.Files {
		if err := a.copyModel(ctx, c, root, f, before); err != nil {
			return fmt.Errorf("copy %s: %w", f.Name, err)
		}
		before += f.Size
	}
	return nil
}

// movePartial is where a file is kept, in the models folder, until it's whole.
func movePartial(name string) string { return ".partial/move/" + name }

// copyModel copies one file, going on from what's here of it.
func (a *App) copyModel(ctx context.Context, c *nodes.Client, root string, f moveFile, before int64) error {
	final := filepath.Join(root, filepath.FromSlash(f.Name))
	at := func(n int64) {
		a.moving.mu.Lock()
		a.moving.here.BytesDone, a.moving.here.Current = before+n, path.Base(f.Name)
		a.moving.mu.Unlock()
	}
	if st, err := os.Stat(final); err == nil && st.Size() == f.Size {
		at(f.Size)
		return nil
	}
	part := filepath.Join(root, filepath.FromSlash(movePartial(f.Name)))
	for _, p := range []string{part, final} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
	}
	var err error
	for try := range moveTries {
		if try > 0 {
			a.Logger.InfoContext(ctx, "copying a model again from where it stopped", "file", f.Name, "error", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(try) * moveAskEvery):
			}
		}
		if err = a.copyPart(ctx, c, part, f, at); err == nil {
			return os.Rename(part, final)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return err
}

func (a *App) copyPart(ctx context.Context, c *nodes.Client, part string, f moveFile, at func(int64)) error {
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	have, err := out.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if have > f.Size { // another file by the same name
		if err := out.Truncate(0); err != nil {
			return err
		}
		have, _ = out.Seek(0, io.SeekStart)
	}
	at(have)
	if have < f.Size {
		body, _ := json.Marshal(map[string]any{"name": f.Name, "from": have})
		n, err := moveStream(ctx, c, "/internal/v1/move/file", body, moveStall, out, func(n int64) { at(have + n) })
		if err != nil {
			return err
		}
		if have+n != f.Size {
			return fmt.Errorf("%d of %d bytes arrived", have+n, f.Size)
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return out.Close()
}

// moveStream copies an answer's body into w. It gives up when the answer
// doesn't start within first, or then stands still for moveStall.
func moveStream(ctx context.Context, c *nodes.Client, path string, body []byte, first time.Duration, w io.Writer, at func(int64)) (int64, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(first, func() { cancel(errors.New("the other computer stopped answering")) })
	defer stalled.Stop()
	resp, err := c.Do(ctx, http.MethodPost, path, strings.NewReader(string(body)))
	if err != nil {
		return 0, causeOr(ctx, err)
	}
	defer resp.Body.Close()
	if err := moveError(resp); err != nil {
		return 0, err
	}
	var n int64
	buf := make([]byte, 1<<20)
	for {
		r, err := resp.Body.Read(buf)
		if r > 0 {
			stalled.Reset(moveStall)
			if _, werr := w.Write(buf[:r]); werr != nil {
				return n, werr
			}
			n += int64(r)
			at(n)
		}
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, causeOr(ctx, err)
		}
	}
}

// causeOr is why ctx was cancelled, when it was, rather than err.
func causeOr(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

// copyData fetches the other computer's data and stages it to take this
// one's place at the next start.
func (a *App) copyData(ctx context.Context, c *nodes.Client, modelPaths map[string]string) error {
	dir := filepath.Join(a.startDataDir, uploadsForRestore)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, "move"+backup.Ext)
	defer os.Remove(file)
	out, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	pass := uuid.NewString()
	body, _ := json.Marshal(map[string]string{"passphrase": pass})
	if _, err := moveStream(ctx, c, "/internal/v1/move/data", body, movePackFor, out, func(int64) {}); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if _, err := backup.Stage(file, pass, a.startDataDir); err != nil {
		return err
	}
	cfg := a.Config.Get()
	err = backup.EditStaged(ctx, a.startDataDir, backup.StagedEdit{
		ModelPaths: modelPaths,
		ForgetNode: cfg.NodeID,
		// What belongs to this computer rather than to the data.
		Config: map[string]any{
			"models_dir": cfg.ModelsDir, "runtimes_dir": cfg.RuntimesDir, "logs_dir": cfg.LogsDir, "web_ui_dir": cfg.WebUIDir,
			"api_port": cfg.APIPort, "internal_host": cfg.InternalHost, "internal_port": cfg.InternalPort,
			"advertise_host": cfg.AdvertiseHost,
		},
	})
	if err != nil {
		_ = backup.Unstage(a.startDataDir)
	}
	return err
}

// ---- The old computer.

// moveHandler answers the paired computer this Toskar moves to. The peer in
// the request is the one whose key signed it (nodes.PeerFrom).
func (a *App) moveHandler() http.Handler {
	mux := http.NewServeMux()
	allowed := func(f func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !a.moveAllowed(r) {
				peerJSONError(w, http.StatusForbidden, "PEER_FAILED", errors.New("the other computer hasn't allowed this, or took it back"))
				return
			}
			defer a.awake.begin()()
			f(w, r)
		}
	}
	mux.HandleFunc("POST /move/ask", a.handleMoveAsk)
	mux.HandleFunc("GET /move/models", allowed(func(w http.ResponseWriter, r *http.Request) {
		offer, err := a.offerModels(r.Context())
		if err != nil {
			peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
			return
		}
		root := a.Config.Get().ModelsDir
		var copied []backup.MovedFile
		for _, f := range offer.Files {
			// Not another app's.
			if p, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(f.Name))); err == nil && p == f.path {
				copied = append(copied, backup.MovedFile{Name: f.Name, Size: f.Size})
			}
		}
		a.moving.mu.Lock()
		a.moving.copied = copied
		a.moving.mu.Unlock()
		writeJSONStatus(w, http.StatusOK, offer)
	}))
	mux.HandleFunc("POST /move/file", allowed(a.handleMoveFile))
	mux.HandleFunc("POST /move/data", allowed(a.handleMoveData))
	mux.HandleFunc("POST /move/done", allowed(a.handleMoveDone))
	// The new computer couldn't use the data, so this one goes on.
	mux.HandleFunc("POST /move/release", allowed(func(w http.ResponseWriter, _ *http.Request) {
		a.letGo()
		w.WriteHeader(http.StatusNoContent)
	}))
	return mux
}

// moveAllowed reports a request from the computer an Admin here allowed,
// over TLS.
func (a *App) moveAllowed(r *http.Request) bool {
	peer := nodes.PeerFrom(r.Context())
	a.moving.mu.Lock()
	defer a.moving.mu.Unlock()
	w := a.moving.away
	return r.TLS != nil && peer != "" && w != nil && w.Allowed && w.To.NodeID == peer &&
		time.Now().Before(a.moving.until) && !a.moving.restarting
}

func (a *App) handleMoveAsk(w http.ResponseWriter, r *http.Request) {
	peer := nodes.PeerFrom(r.Context())
	if peer == "" || r.TLS == nil {
		peerJSONError(w, http.StatusForbidden, "PEER_FAILED", errors.New("pair the two computers first"))
		return
	}
	name := peer
	if n, err := a.findPairedNode(r.Context(), peer); err == nil {
		name = nodeDisplayName(n)
	}
	ans := moveAnswer{Status: "waiting", Version: version.Version, Contract: contracts.ContractVersion}
	fresh := false
	a.moving.mu.Lock()
	switch cur := a.moving.asking(); {
	case a.moving.refused == peer:
		ans.Status, a.moving.refused = "refused", "" // asked again later, it's a new request
	case cur != nil && cur.To.NodeID == peer:
		if a.moving.held, a.moving.copied = (time.Time{}), nil; cur.Allowed && time.Now().Before(a.moving.until) {
			ans.Status = "allowed" // and a move that stopped starts over
		} else if cur.Allowed {
			cur.Allowed, cur.AskedAt, fresh = false, time.Now().UTC(), true
		}
	case cur != nil && cur.Allowed && time.Now().Before(a.moving.until):
		ans.Status = "refused" // it's moving to another computer
	case cur != nil && !cur.Allowed:
		// Another computer asked first; this one waits its turn.
	default:
		a.moving.away = &api.MoveAway{To: api.MoveComputer{NodeID: peer, Name: name}, AskedAt: time.Now().UTC()}
		fresh = true
	}
	if w := a.moving.away; w != nil && w.To.NodeID == peer {
		a.moving.heard = time.Now()
	}
	a.moving.mu.Unlock()
	if fresh {
		a.Logger.InfoContext(r.Context(), "a paired computer asks to take over from this one", "node_id", peer)
		if a.Notifications != nil {
			_, _ = a.Notifications.Notify(r.Context(), gjallarhorn.Request{
				SourceType: "backup", Category: gjallarhorn.CategorySystem, Severity: gjallarhorn.SeverityWarning,
				Message: &locale.Message{
					Title: locale.Key("notifications:notices.moveAsked", map[string]any{"name": name}),
					Body:  []locale.Text{locale.Key("notifications:notices.moveAskedBody", nil)},
				},
				Link: "/settings/computers", Channels: []string{"desktop"},
			})
		}
	}
	writeJSONStatus(w, http.StatusOK, ans)
}

// offerModels lists the models folder, and files used in place from
// elsewhere, such as another app's (#467).
func (a *App) offerModels(ctx context.Context) (moveOffer, error) {
	offer := moveOffer{Files: []moveFile{}, Models: map[string]string{}}
	root := a.Config.Get().ModelsDir
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel == ".partial" {
				return fs.SkipDir
			}
			return nil
		}
		st, err := os.Stat(p) // a link's file
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		offer.Files = append(offer.Files, moveFile{Name: filepath.ToSlash(rel), Size: st.Size(), path: p})
		return nil
	})
	if err != nil {
		return offer, err
	}
	installed, err := a.Models.Storage().ListInstalled(ctx)
	if err != nil {
		return offer, err
	}
	for id, p := range installed {
		if rel, err := filepath.Rel(a.Config.Get().ModelsDir, p); err == nil && filepath.IsLocal(rel) {
			offer.Models[id] = filepath.ToSlash(rel)
			continue
		}
		// A model split into files goes into a folder with all of them, as
		// a download of one does (#1706), and an MLX model is a folder.
		mlx := mlxmodel.Is(p)
		files, folder := models.SplitFiles(p), ""
		if mlx {
			folder = id + ".mlx"
			if files, err = folderFiles(p); err != nil {
				continue
			}
		} else if len(files) > 1 {
			folder = filepath.Base(a.Models.Storage().SplitDir(id))
		}
		var add []moveFile
		for _, f := range files {
			st, err := os.Stat(f)
			if err != nil || !st.Mode().IsRegular() {
				add = nil // without all of it, it doesn't work here either
				break
			}
			name := filepath.Base(a.Models.Storage().ModelPath(id))
			if folder != "" {
				name = folder + "/" + filepath.Base(f)
			}
			add = append(add, moveFile{Name: name, Size: st.Size(), path: f})
		}
		if len(add) == 0 {
			continue
		}
		offer.Files = append(offer.Files, add...)
		if offer.Models[id] = add[0].Name; mlx {
			offer.Models[id] = folder
		}
	}
	return offer, nil
}

// folderFiles are the files right inside dir, such as an MLX model's. A
// link counts as the file it's to.
func folderFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			out = append(out, p)
		}
	}
	return out, nil
}

func (a *App) handleMoveFile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		From int64  `json:"from"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil {
		peerJSONError(w, http.StatusBadRequest, "INVALID_BODY", errors.New("invalid body"))
		return
	}
	// Only a file on the list goes out, whatever name is asked for.
	offer, err := a.offerModels(r.Context())
	if err != nil {
		peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
		return
	}
	for _, f := range offer.Files {
		if f.Name != in.Name {
			continue
		}
		file, err := os.Open(f.path)
		if err != nil {
			peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
			return
		}
		defer file.Close()
		if _, err := file.Seek(in.From, io.SeekStart); err != nil {
			peerJSONError(w, http.StatusBadRequest, "INVALID_BODY", err)
			return
		}
		a.streamMove(w, r, file)
		return
	}
	peerJSONError(w, http.StatusGone, "PEER_FAILED", fmt.Errorf("%s was removed from the other computer", in.Name))
}

// streamMove sends src until it ends or the permission is taken back.
func (a *App) streamMove(w http.ResponseWriter, r *http.Request, src io.Reader) {
	w.Header().Set("Content-Type", "application/octet-stream")
	buf := make([]byte, 1<<20)
	for a.moveAllowed(r) {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			break
		}
	}
	panic(http.ErrAbortHandler) // cut short, so it isn't taken for the end
}

func (a *App) handleMoveData(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil || len(in.Passphrase) < 16 {
		peerJSONError(w, http.StatusBadRequest, "INVALID_BODY", errors.New("invalid body"))
		return
	}
	// Nothing changes here from now on, so nothing is left behind (#1706).
	sent := false
	defer func() {
		if !sent {
			a.letGo()
		}
	}()
	if err := a.holdStill(r.Context()); err != nil {
		peerJSONError(w, http.StatusConflict, "PEER_FAILED", err)
		return
	}
	cfg := a.Config.Get()
	dir, err := os.MkdirTemp(cfg.DataDir, ".restore-move-*")
	if err != nil {
		peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
		return
	}
	defer os.RemoveAll(dir)
	info, err := backup.Create(r.Context(), backup.Options{
		DataDir: cfg.DataDir, Folder: dir, Passphrase: in.Passphrase,
		Version: version.Version, Node: cfg.NodeName, DBPath: cfg.DBPath,
		Exclude: []string{cfg.ModelsDir, cfg.RuntimesDir, cfg.LogsDir},
	})
	if err != nil {
		peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
		return
	}
	file, err := os.Open(info.Path)
	if err != nil {
		peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
		return
	}
	defer file.Close()
	a.streamMove(w, r, file)
	sent = true
	a.moving.mu.Lock()
	if a.moving.holding() {
		a.moving.held = time.Now().Add(moveHoldFor)
	}
	a.moving.mu.Unlock()
}

// Change begins a change someone here asked for, unless everything is being
// handed to another computer (api.Moves).
func (a *App) Change() (done func(), to string, ok bool) {
	a.moving.mu.Lock()
	defer a.moving.mu.Unlock()
	if a.moving.holding() {
		return nil, a.moving.away.To.Name, false
	}
	a.moving.changes++
	return func() {
		a.moving.mu.Lock()
		a.moving.changes--
		a.moving.mu.Unlock()
	}, "", true
}

// handingOver reports that nothing here may change.
func (a *App) handingOver() bool {
	a.moving.mu.Lock()
	defer a.moving.mu.Unlock()
	return a.moving.holding()
}

// letGo lets things change here again.
func (a *App) letGo() {
	a.moving.mu.Lock()
	a.moving.held = time.Time{}
	a.moving.mu.Unlock()
}

// holdStill stops anything new from changing here, and waits for the
// answers and automations under way to finish.
func (a *App) holdStill(ctx context.Context) error {
	a.moving.mu.Lock()
	a.moving.held = time.Now().Add(moveAllowedFor) // handleMoveData ends it
	a.moving.mu.Unlock()
	still := time.Now()
	for deadline := still.Add(moveStillFor); time.Since(still) < moveQuiet; {
		a.moving.mu.Lock()
		held, changes := a.moving.holding(), a.moving.changes
		a.moving.mu.Unlock()
		if !held {
			return errors.New("the move was stopped on the other computer")
		}
		if changes > 0 || a.busy() || (a.AutomationRunner != nil && a.AutomationRunner.Busy()) {
			still = time.Now()
		}
		if time.Now().After(deadline) {
			return errors.New("the other computer is still working on an answer or an automation; stop it there, then choose Move here again")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(moveQuiet / 4):
		}
	}
	return nil
}

// handleMoveDone hears that the new computer has everything: this one sets
// its data aside and starts fresh.
func (a *App) handleMoveDone(w http.ResponseWriter, r *http.Request) {
	a.moving.mu.Lock()
	to, held, copied := a.moving.away.To, a.moving.holding(), a.moving.copied
	if held {
		a.moving.held = time.Now().Add(moveHoldFor) // until it starts again
	}
	a.moving.mu.Unlock()
	if !held {
		peerJSONError(w, http.StatusConflict, "PEER_FAILED", errors.New("it took too long, and things may have changed there since; choose Move here again"))
		return
	}
	if err := backup.MoveAway(a.startDataDir, backup.Moved{To: to.Name, At: time.Now().UTC(), ModelsDir: a.Config.Get().ModelsDir, Models: copied}); err != nil {
		peerJSONError(w, http.StatusInternalServerError, "PEER_FAILED", err)
		return
	}
	a.Logger.InfoContext(r.Context(), "everything moved to another computer; starting fresh", "to", to.NodeID)
	a.restartAfterMove()
	w.WriteHeader(http.StatusNoContent)
}
