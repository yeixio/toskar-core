package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A model a joined computer has is copied from it, not downloaded; one that
// hasn't joined, or has the setting off, gives nothing.
func TestCopyAModelFromAJoinedComputer(t *testing.T) {
	ctx := context.Background()
	office, _, officeAddr := moveApp(t, "office-pc")
	laptop, _, laptopAddr := moveApp(t, "laptop")

	body := strings.Repeat("a model's weights ", 5000)
	raw := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(raw[:])
	path := filepath.Join(office.Config.Get().ModelsDir, "big.gguf")
	writeFile(t, path, body)
	if err := office.Models.Storage().UpsertCatalogEntry(ctx, models.CatalogEntry{ID: "big"}); err != nil {
		t.Fatal(err)
	}
	if err := office.Models.Storage().MarkInstalled(ctx, "big", path, sum, uint64(len(body))); err != nil {
		t.Fatal(err)
	}

	var asked, downloaded int
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked++; r.Method == http.MethodGet {
			downloaded++
		}
		_, _ = io.WriteString(w, body)
	}))
	defer source.Close()
	bus := events.NewBus(64)
	dl := models.NewDownloader(laptop.Models.Storage(), bus, laptop.DB.SQL)
	dl.Nearby = laptop.nearbyFiles
	install := func(id string) {
		t.Helper()
		entry := models.CatalogEntry{ID: id, SizeBytes: uint64(len(body)), Source: contracts.ModelSource{URL: source.URL, SHA256: sum}}
		if err := laptop.Models.Storage().UpsertCatalogEntry(ctx, entry); err != nil {
			t.Fatal(err)
		}
		asked, downloaded = 0, 0
		if err := dl.Download(ctx, entry); err != nil {
			t.Fatal(err)
		}
		_, p, _ := laptop.Models.Storage().IsInstalled(ctx, id)
		if got, _ := os.ReadFile(p); string(got) != body {
			t.Fatalf("%s holds %d bytes, want %d", id, len(got), len(body))
		}
	}

	// Not joined yet.
	install("before")
	if downloaded != 1 {
		t.Fatalf("copied from a computer that hasn't joined (%d downloads)", downloaded)
	}

	for _, p := range []struct {
		at, other *App
		addr      string
	}{{office, laptop, laptopAddr}, {laptop, office, officeAddr}} {
		if err := p.at.Pairing.Trust(ctx, p.other.Identity.NodeID, p.other.Identity.NodeID, p.addr, p.other.Identity.CertPEM); err != nil {
			t.Fatal(err)
		}
		if _, err := p.at.DB.SQL.Exec(`UPDATE nodes SET status = 'online' WHERE id = ?`, p.other.Identity.NodeID); err != nil {
			t.Fatal(err)
		}
	}
	_, ch := bus.Subscribe()
	install("copied")
	if downloaded != 0 || asked != 1 {
		t.Fatalf("downloaded %d times, asked the source %d times; want a copy after asking once", downloaded, asked)
	}
	from := ""
	for len(ch) > 0 {
		if e := <-ch; e.Type == events.ModelDownloadProgress {
			from, _ = e.Payload["from"].(string)
		}
	}
	if from != "office-pc" {
		t.Fatalf("the progress says it's from %q", from)
	}

	// Off on the computer that has it, then on the one that asks.
	if err := office.Settings.SetBool(ctx, settingNearby, false); err != nil {
		t.Fatal(err)
	}
	install("office-off")
	if downloaded != 1 {
		t.Fatal("copied from a computer that doesn't share")
	}
	_ = office.Settings.SetBool(ctx, settingNearby, true)
	_ = laptop.Settings.SetBool(ctx, settingNearby, false)
	install("laptop-off")
	if downloaded != 1 {
		t.Fatal("copied with the setting off")
	}
}

func TestOnLocalNetwork(t *testing.T) {
	for addr, want := range map[string]bool{
		"192.168.1.20:7332": true, "http://10.0.0.4:7332": true, "[fe80::1]:7332": true, "https://[fd12::4]:7332": true,
		"8.8.8.8:7332": false, "100.101.102.103:7332": false, "[2606:4700::1111]:7332": false, "": false,
	} {
		if got := onLocalNetwork(context.Background(), addr); got != want {
			t.Errorf("onLocalNetwork(%q) = %v, want %v", addr, got, want)
		}
	}
}

// Sending a file keeps to its pace, and slows when a chat starts.
func TestPacedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	writeFile(t, p, strings.Repeat("x", 100<<10))
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	n, err := io.Copy(io.Discard, &pacedFile{File: f, ctx: context.Background(), rate: func() int64 { return 400 << 10 }})
	if err != nil || n != 100<<10 {
		t.Fatalf("read %d: %v", n, err)
	}
	if took := time.Since(start); took < 150*time.Millisecond {
		t.Fatalf("sent 100 KB in %s at 400 KB a second", took)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&pacedFile{File: f, ctx: ctx, rate: func() int64 { return 1 }, next: time.Now().Add(time.Hour)}).Read(make([]byte, 1)); err == nil {
		t.Fatal("kept waiting for a computer that left")
	}
}
