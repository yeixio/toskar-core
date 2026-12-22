package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/internal/mlxmodel/mlxtest"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// moveApp is a Toskar with what a move needs, listening for paired
// computers.
func moveApp(t *testing.T, id string) (a *App, data, addr string) {
	t.Helper()
	a, data = backupApp(t)
	a.startDataDir, a.restart = data, make(chan struct{}, 1)
	a.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	a.awake.keep = func() func() { return func() {} }
	a.awake.after = time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if err := a.Config.Update(func(c *config.Config) {
		c.NodeID, c.NodeName, c.InternalPort, c.APIPort = id, id, port, port+1
	}); err != nil {
		t.Fatal(err)
	}
	if a.Identity, err = auth.LoadOrCreateIdentity(auth.NewSecretStore(data), id); err != nil {
		t.Fatal(err)
	}
	pairing := auth.NewPairingManager(a.DB.SQL, a.Identity)
	a.Pairing = pairing
	a.Nodes = nodes.NewManager(a.DB.SQL, nil, pairing, id, id, func(context.Context) (contracts.HardwareInventory, error) {
		return contracts.HardwareInventory{}, nil
	})
	storage := models.NewStorage(a.DB.SQL, a.Config.Get().ModelsDir)
	a.Models = models.NewManager(&models.Catalog{}, storage, nil, nil)
	srv := nodes.NewInternalServer(nodes.InternalDeps{
		Config: a.Config.Get(), Identity: a.Identity, Pairing: pairing, Logger: a.Logger, Move: a.moveHandler(), Files: a.nearbyHandler(),
	})
	addr = ln.Addr().String()
	go func() { _ = srv.ListenAndServe(addr) }()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = srv.Shutdown(ctx)
		http.DefaultClient.CloseIdleConnections()
		a.wg.Wait()
	})
	return a, data, addr
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// waitMove waits until ok says so of a's part in the move.
func waitMove(t *testing.T, a *App, what string, ok func(api.MoveStatus) bool) api.MoveStatus {
	t.Helper()
	var st api.MoveStatus
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if st, _ = a.Move(context.Background()); ok(st) {
			return st
		}
	}
	t.Fatalf("%s: %+v, here %+v, away %+v", what, st, st.Here, st.Away)
	return st
}

// The new computer takes everything over once the old one allows it, and
// the old one sets its data aside (#1581).
func TestMoveToANewComputer(t *testing.T) {
	defer func(was time.Duration) { moveAskEvery = was }(moveAskEvery)
	moveAskEvery = 20 * time.Millisecond
	ctx := context.Background()
	old, oldData, oldAddr := moveApp(t, "old-pc")
	fresh, freshData, freshAddr := moveApp(t, "new-pc")
	for _, p := range []struct {
		at, other *App
		addr      string
	}{{old, fresh, freshAddr}, {fresh, old, oldAddr}} {
		if err := p.at.Pairing.Trust(ctx, p.other.Identity.NodeID, p.other.Identity.NodeID, p.addr, p.other.Identity.CertPEM); err != nil {
			t.Fatal(err)
		}
	}
	oldNode := contracts.Node{ID: "old-pc", Name: "old-pc", Address: oldAddr, Paired: true}

	// What the old one has: a chat model, one another app keeps, and a
	// download that isn't whole.
	theirs := filepath.Join(t.TempDir(), "theirs.gguf")
	writeFile(t, filepath.Join(oldData, "models", "big.split", "one.gguf"), strings.Repeat("model", 100))
	writeFile(t, filepath.Join(oldData, "models", ".partial", "half.gguf.part"), "half")
	writeFile(t, theirs, "another app's")
	// And two of the other app's that are more than one file (#1706).
	parts := filepath.Join(t.TempDir(), "Large-00001-of-00002.gguf")
	writeFile(t, parts, "first")
	writeFile(t, filepath.Join(filepath.Dir(parts), "Large-00002-of-00002.gguf"), "second")
	apple := filepath.Join(t.TempDir(), "Apple-4bit")
	mlxtest.Model(t, apple)
	writeFile(t, filepath.Join(oldData, "artifacts", "letter.txt"), "Dear Ada")
	for id, p := range map[string]string{"big": filepath.Join(oldData, "models", "big.split", "one.gguf"), "theirs": theirs, "parts": parts, "apple": apple} {
		if err := old.Models.Storage().UpsertCatalogEntry(ctx, models.CatalogEntry{ID: id}); err != nil {
			t.Fatal(err)
		}
		if err := old.Models.Storage().MarkInstalled(ctx, id, p, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	// Part of it came before the last try stopped.
	writeFile(t, filepath.Join(freshData, "models", ".partial", "move", "big.split", "one.gguf"), "modelmod")

	start := func() chan error {
		t.Helper()
		fresh.moving.mu.Lock()
		fresh.moving.here = &api.MoveHere{Status: "asking"}
		fresh.moving.mu.Unlock()
		done := make(chan error, 1)
		go func() { done <- fresh.moveFrom(ctx, oldNode, false) }()
		waitMove(t, old, "the old computer hears of it", func(s api.MoveStatus) bool { return s.Away != nil })
		return done
	}

	// Without an answer nothing is given out, and no is no.
	done := start()
	c := nodes.NewClient("http://"+oldAddr, fresh.Identity, "old-pc").Secure(fresh.peerLink("old-pc"))
	for _, path := range []string{"/internal/v1/move/data", "/internal/v1/move/file", "/internal/v1/move/done"} {
		if err := moveCall(ctx, c, http.MethodPost, path, strings.NewReader(`{"passphrase":"0123456789abcdef0123"}`), nil); err == nil || !strings.Contains(err.Error(), "hasn't allowed") {
			t.Fatalf("%s before it's allowed: %v", path, err)
		}
	}
	if _, err := old.AnswerMove(ctx, api.MoveAnswer{NodeID: "new-pc"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != errMoveRefused {
		t.Fatalf("refused: %v", err)
	}

	done = start()
	if _, err := old.AnswerMove(ctx, api.MoveAnswer{NodeID: "someone-else", Allow: true}); err == nil {
		t.Fatal("allowed a computer that didn't ask")
	}
	if _, err := old.AnswerMove(ctx, api.MoveAnswer{NodeID: "new-pc", Allow: true}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Once handed over, nothing more goes out.
	if err := moveCall(ctx, c, http.MethodGet, "/internal/v1/move/models", nil, nil); err == nil {
		t.Fatal("the old computer still gives its models out")
	}
	<-old.restart

	// Each starts again.
	for _, a := range []*App{old, fresh} {
		a.wg.Wait()
		_ = a.DB.Close()
	}
	if ok, err := backup.SetAsideMoved(oldData); !ok || err != nil {
		t.Fatalf("the old computer kept its data: %v %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(oldData, "toskar.db")); !os.IsNotExist(err) {
		t.Fatalf("the old computer's database is still in use: %v", err)
	}
	if m, ok := backup.MovedAway(oldData); !ok || m.To != "new-pc" {
		t.Fatalf("where it went: %+v %v", m, ok)
	}
	if ok, _, err := backup.ApplyStaged(freshData, time.Now()); !ok || err != nil {
		t.Fatalf("nothing was staged: %v %v", ok, err)
	}
	cfg, err := config.NewManager(freshData)
	if err != nil {
		t.Fatal(err)
	}
	if got, own := cfg.Get(), fresh.Config.Get(); got.NodeID != "old-pc" || got.InternalPort != own.InternalPort || got.ModelsDir != own.ModelsDir || got.APIPort != own.APIPort {
		t.Errorf("config %+v", got)
	}
	db, err := store.Open(cfg.Get().DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	installed, err := models.NewStorage(db.SQL, cfg.Get().ModelsDir).ListInstalled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"big": strings.Repeat("model", 100), "theirs": "another app's"} {
		body, _ := os.ReadFile(installed[id])
		if string(body) != want || !strings.HasPrefix(installed[id], freshData) {
			t.Errorf("%s at %q holds %q", id, installed[id], body)
		}
	}
	if got := installed["parts"]; filepath.Base(got) != "Large-00001-of-00002.gguf" || !strings.HasPrefix(got, freshData) {
		t.Errorf("the split model is at %q", got)
	} else if body, _ := os.ReadFile(filepath.Join(filepath.Dir(got), "Large-00002-of-00002.gguf")); string(body) != "second" {
		t.Errorf("its second file holds %q", body)
	}
	if got := installed["apple"]; !strings.HasPrefix(got, freshData) || !mlxmodel.Is(got) {
		t.Errorf("the MLX model is at %q", got)
	} else if _, err := mlxmodel.Inspect(got); err != nil {
		t.Errorf("the MLX model didn't come whole: %v", err)
	}
	if _, err := os.Stat(filepath.Join(freshData, "models", ".partial", "half.gguf.part")); err == nil {
		t.Error("a download that wasn't whole came along")
	}
	if body, _ := os.ReadFile(filepath.Join(freshData, "artifacts", "letter.txt")); string(body) != "Dear Ada" {
		t.Errorf("the letter: %q", body)
	}
	var known int
	if err := db.SQL.QueryRow(`SELECT count(*) FROM node_trust WHERE node_id = 'new-pc'`).Scan(&known); err != nil || known != 0 {
		t.Errorf("it's still paired with itself: %d %v", known, err)
	}

	// The old one can have it back.
	if err := backup.TakeBack(oldData); err != nil {
		t.Fatal(err)
	}
	if ok, _, err := backup.ApplyStaged(oldData, time.Now()); !ok || err != nil {
		t.Fatalf("take back: %v %v", ok, err)
	}
	if body, _ := os.ReadFile(filepath.Join(oldData, "artifacts", "letter.txt")); string(body) != "Dear Ada" {
		t.Errorf("taken back: %q", body)
	}
	if _, ok := backup.MovedAway(oldData); ok {
		t.Error("it still says it moved")
	}
}

// A computer can't be told to write outside its models folder.
func TestMoveKeepsToTheModelsFolder(t *testing.T) {
	a, _ := backupApp(t)
	a.moving.here = &api.MoveHere{}
	for _, name := range []string{"../toskar.db", "/etc/passwd", "a/../../b"} {
		if err := a.copyModels(context.Background(), nil, moveOffer{Files: []moveFile{{Name: name, Size: 1}}}); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
