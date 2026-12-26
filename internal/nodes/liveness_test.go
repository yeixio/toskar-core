package nodes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
)

// A paired computer that never answers must not make every chat wait.
func TestOfflinePeerDoesNotDelayEveryChat(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hang := make(chan struct{})
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		<-hang
	}))
	defer srv.Close()
	defer close(hang)

	addr := strings.TrimPrefix(srv.URL, "http://")
	if _, err := db.SQL.Exec(`INSERT INTO nodes (id, name, status, is_local, address) VALUES ('peer', 'Studio', 'online', 0, ?)`, addr); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`INSERT INTO node_trust (node_id, fingerprint) VALUES ('peer', 'fp')`); err != nil {
		t.Fatal(err)
	}
	local, err := auth.LoadOrCreateIdentity(auth.NewSecretStore(dir), "local")
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(db.SQL, nil, auth.NewPairingManager(db.SQL, local), "local", "Local", nil)
	ctx := context.Background()

	// Only the cap ends this wait before the probe's own 5 seconds, so the
	// limit has room for a busy computer.
	m.health = NewHealthCheckerWithTimeout(time.Minute)
	start := time.Now()
	m.RefreshPairedLivenessIfStale(ctx)
	if d := time.Since(start); d > 4500*time.Millisecond {
		t.Fatalf("first placement waited %v for an unresponsive peer", d)
	}
	before := probes.Load()
	m.RefreshPairedLivenessIfStale(ctx)
	if n := probes.Load(); before == 0 || n != before {
		t.Fatalf("a fresh result should be reused: %d probes, then %d", before, n)
	}
	var status string
	_ = db.SQL.QueryRow(`SELECT status FROM nodes WHERE id = 'peer'`).Scan(&status)
	if status != "offline" {
		t.Fatalf("status = %s", status)
	}
}

// A paired computer's health answer says when it is training, and this
// computer's own training counts too (#111).
func TestTrainingComesFromHealthProbes(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	training := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","product":"Yggdrasil","training":` + map[bool]string{true: "true", false: "false"}[training] + `}`))
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if _, err := db.SQL.Exec(`INSERT INTO nodes (id, name, status, is_local, address) VALUES ('peer', 'Studio', 'online', 0, ?)`, addr); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`INSERT INTO node_trust (node_id, fingerprint) VALUES ('peer', 'fp')`); err != nil {
		t.Fatal(err)
	}
	local, err := auth.LoadOrCreateIdentity(auth.NewSecretStore(dir), "local")
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(db.SQL, nil, auth.NewPairingManager(db.SQL, local), "local", "Local", nil)
	localTraining := false
	m.SetLocalTraining(func() bool { return localTraining })
	ctx := context.Background()

	m.RefreshPairedLiveness(ctx)
	if got := m.TrainingNodes(); !got["peer"] || got["local"] {
		t.Fatalf("peer training: %v", got)
	}
	training, localTraining = false, true
	m.RefreshPairedLiveness(ctx)
	if got := m.TrainingNodes(); got["peer"] || !got["local"] {
		t.Fatalf("this computer training: %v", got)
	}
}

// It also says when a game or another program has its graphics card (#1363).
func TestSteppingAsideComesFromHealthProbes(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","product":"Yggdrasil","stepping_aside":true}`))
	}))
	defer srv.Close()
	if _, err := db.SQL.Exec(`INSERT INTO nodes (id, name, status, is_local, address) VALUES ('peer', 'PC', 'online', 0, ?)`, strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`INSERT INTO node_trust (node_id, fingerprint) VALUES ('peer', 'fp')`); err != nil {
		t.Fatal(err)
	}
	local, err := auth.LoadOrCreateIdentity(auth.NewSecretStore(dir), "local")
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(db.SQL, nil, auth.NewPairingManager(db.SQL, local), "local", "Local", nil)
	m.RefreshPairedLiveness(context.Background())
	if got := m.AsideNodes(); !got["peer"] || got["local"] || m.TrainingNodes()["peer"] {
		t.Fatalf("stepping aside: %v", got)
	}
}
