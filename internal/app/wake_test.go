package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/wake"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// sleepyApp is a Toskar paired with a computer that sleeps, has "big", and
// wakes after wakesAfter packets, or never at 0.
func sleepyApp(t *testing.T, wakesAfter int32) (a *App, sent *atomic.Int32) {
	t.Helper()
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	sent = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wakesAfter == 0 || sent.Load() < wakesAfter {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/health":
			_, _ = w.Write([]byte(`{"status":"ok","product":"Yggdrasil"}`))
		case "/internal/v1/models":
			_, _ = w.Write([]byte(`[{"id":"big","installed":true}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	for _, q := range []string{
		`INSERT INTO nodes (id, name, status, is_local, address) VALUES ('rig', 'Rig', 'offline', 0, '` + strings.TrimPrefix(srv.URL, "http://") + `')`,
		`INSERT INTO node_trust (node_id, fingerprint) VALUES ('rig', 'fp')`,
	} {
		if _, err := a.DB.SQL.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	info := nodes.WakeInfo{Cards: []wake.Card{{MAC: "02:1a:2b:3c:4d:5e", Wired: true, Ready: "on"}}, Models: []contracts.Model{{ID: "big", Installed: true}}}
	if err := a.Nodes.RememberWake(context.Background(), "rig", info); err != nil {
		t.Fatal(err)
	}
	a.wakes.wait, a.wakes.poll = time.Second, 10*time.Millisecond
	a.wakes.send = func(cards []wake.Card) error {
		if len(cards) != 1 || cards[0].MAC != "02:1a:2b:3c:4d:5e" {
			t.Errorf("sent to %+v", cards)
		}
		sent.Add(1)
		return nil
	}
	return a, sent
}

func placeBig(a *App, told *[]string) (string, error) {
	ctx := context.Background()
	if told != nil {
		ctx = withWaker(ctx, func(nodeID, state string) { *told = append(*told, nodeID+" "+state) })
	}
	return a.placeRoleWith(ctx, profiles.Profile{}, "assistant", "big", nil, nil, false)
}

func asAdmin(role auth.Role) context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "p", Role: role}})
}

// A turn whose model only a sleeping computer has wakes it, when an Admin
// said so (#1362).
func TestPlacementWakesAComputer(t *testing.T) {
	a, sent := sleepyApp(t, 1)
	var told []string
	if id, err := placeBig(a, &told); err == nil || sent.Load() != 0 {
		t.Fatalf("off: %s, %v, %d packets", id, err, sent.Load())
	}
	on := true
	n, err := a.updateNode(context.Background(), "rig", contracts.NodePatch{WakeWhenNeeded: &on})
	if err != nil || n.Wake == nil || !n.Wake.Enabled || !n.Wake.Known || n.Wake.Ready != "on" || !n.Wake.Wired {
		t.Fatalf("%+v, %v", n.Wake, err)
	}
	list, err := a.listModelsCluster(context.Background())
	if err != nil || !slices.ContainsFunc(list, func(m contracts.Model) bool { return m.ID == "big" && len(m.InstalledOn) == 1 }) {
		t.Fatalf("a sleeping computer's model can't be chosen: %v", err)
	}
	// Work nobody waits for, such as finding another computer after a
	// failure, doesn't.
	if _, err := placeBig(a, nil); err == nil || sent.Load() != 0 {
		t.Fatalf("woken for nobody: %v, %d packets", err, sent.Load())
	}
	id, err := placeBig(a, &told)
	if err != nil || id != "rig" || !slices.Equal(told, []string{"rig waking", "rig awake"}) {
		t.Fatalf("%s, %v, %v", id, err, told)
	}
	// It's awake now.
	if id, err := placeBig(a, &told); err != nil || id != "rig" || sent.Load() != 1 || len(told) != 2 {
		t.Fatalf("%s, %v, %v, %d packets", id, err, told, sent.Load())
	}
}

func TestAComputerThatDoesntWake(t *testing.T) {
	a, sent := sleepyApp(t, 0)
	if err := a.Nodes.SetWake(context.Background(), "rig", true); err != nil {
		t.Fatal(err)
	}
	a.wakes.wait = 50 * time.Millisecond
	var told []string
	_, err := placeBig(a, &told)
	if code, params := contracts.ErrorCode(err); code != "COMPUTER_DIDNT_WAKE" || params["computer"] != "Rig" || !slices.Equal(told, []string{"rig waking", "rig failed"}) {
		t.Fatalf("%v, %v", err, told)
	}
	// The next message doesn't wait for it again.
	if _, err := placeBig(a, &told); err == nil || len(told) != 2 || sent.Load() != 1 {
		t.Fatalf("%v, %v, %d packets", err, told, sent.Load())
	}
}

func TestWakeNow(t *testing.T) {
	a, sent := sleepyApp(t, 1)
	if code, _ := contracts.ErrorCode(a.wakeNode(asAdmin(auth.RoleMember), "rig")); code != "ROLE_REQUIRED" {
		t.Fatalf("a Member woke a computer nobody allowed: %q", code)
	}
	if code, _ := contracts.ErrorCode(a.wakeNode(asAdmin(auth.RoleAdmin), "nobody")); code != "NODE_NOT_FOUND" {
		t.Fatalf("%q", code)
	}
	if err := a.wakeNode(asAdmin(auth.RoleAdmin), "rig"); err != nil {
		t.Fatal(err)
	}
	a.wg.Wait()
	if n, err := a.Nodes.Get(context.Background(), "rig"); err != nil || n.Status != contracts.NodeStatusOnline || sent.Load() != 1 {
		t.Fatalf("%+v, %v, %d packets", n, err, sent.Load())
	}
	// Awake, it needs nothing.
	if err := a.wakeNode(asAdmin(auth.RoleAdmin), "rig"); err != nil || sent.Load() != 1 {
		t.Fatalf("%v, %d packets", err, sent.Load())
	}
	if err := a.Nodes.Revoke(context.Background(), "rig"); err != nil {
		t.Fatal(err)
	}
	if info, err := a.Nodes.WakeInfo(context.Background(), "rig"); err != nil || len(info.Cards) != 0 {
		t.Fatalf("a removed computer is still known: %+v, %v", info, err)
	}
}

// A computer that Toskar wakes goes offline every day, without a notice.
func TestNoOfflineNoticeForAComputerThatSleeps(t *testing.T) {
	a, _ := sleepyApp(t, 0)
	offline := events.New(events.NodeOffline, map[string]any{"node_id": "rig", "name": "Rig"})
	if err := a.Nodes.SetWake(context.Background(), "rig", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.healthNotice(context.Background(), offline); ok {
		t.Error("a notice for a computer that sleeps")
	}
	if err := a.Nodes.SetWake(context.Background(), "rig", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.healthNotice(context.Background(), offline); !ok {
		t.Error("no notice for one that should be on")
	}
}

func TestStayAwake(t *testing.T) {
	var held, released atomic.Int32
	s := stayAwake{after: 30 * time.Millisecond, keep: func() func() {
		held.Add(1)
		return func() { released.Add(1) }
	}}
	first, second := s.begin(), s.begin()
	first()
	first()
	time.Sleep(60 * time.Millisecond)
	if held.Load() != 1 || released.Load() != 0 {
		t.Fatalf("held %d, released %d during work", held.Load(), released.Load())
	}
	second()
	// More work before the time is up holds on.
	s.begin()()
	for i := 0; released.Load() == 0 && i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if held.Load() != 1 || released.Load() != 1 {
		t.Fatalf("held %d, released %d after work", held.Load(), released.Load())
	}
	s.begin()()
	s.close()
	if held.Load() != 2 || released.Load() != 2 {
		t.Fatalf("held %d, released %d after closing", held.Load(), released.Load())
	}
}
