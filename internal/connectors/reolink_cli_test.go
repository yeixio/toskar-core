package connectors

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease serves a reolink-cli release archive for linux/amd64 laid
// out as Reolink's are, and sets Toskar to install from it into a new
// folder. It returns the folder.
func fakeRelease(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	asset := "reolink-cli-" + ReolinkCLIVersion + "-external-linux-x86_64.tar.gz"
	top := strings.TrimSuffix(asset, ".tar.gz")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: top + "/" + name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	archive := buf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/"+asset) {
			_, _ = w.Write(archive)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(archive)

	dir := t.TempDir()
	old := reolinkTools.release
	oldSums := reolinkCLISums
	oldOS, oldArch, oldMusl := reolinkTools.goos, reolinkTools.arch, reolinkTools.musl
	reolinkTools.release = srv.URL + "/v" + ReolinkCLIVersion + "/"
	reolinkTools.goos, reolinkTools.arch, reolinkTools.musl = "linux", "amd64", false
	reolinkCLISums = map[string]string{asset: hex.EncodeToString(sum[:])}
	SetReolinkTools(dir, true)
	t.Cleanup(func() {
		reolinkTools.release, reolinkCLISums = old, oldSums
		reolinkTools.goos, reolinkTools.arch, reolinkTools.musl = oldOS, oldArch, oldMusl
		SetReolinkTools("", false)
	})
	return dir, asset
}

// Toskar installs reolink-cli with its gateway from Reolink's release, and
// runs its own copy from then on (#1559).
func TestReolinkInstallsItsOwnReolinkCLI(t *testing.T) {
	dir, _ := fakeRelease(t, map[string]string{
		"bin/reolink-cli":     "cli",
		"bin/reolink-gateway": "gateway",
		"install.sh":          "not used",
	})
	// An older copy, which the install replaces.
	old := filepath.Join(dir, "reolink-cli", "0.9.0")
	_ = os.MkdirAll(old, 0o755)
	_ = os.WriteFile(filepath.Join(old, "reolink-cli"), []byte("old"), 0o755)
	_ = os.WriteFile(filepath.Join(old, "reolink-gateway"), []byte("old"), 0o755)
	if h := reolinkCLIHealth(Credential{}); h.State != "outdated" || h.Version != "0.9.0" || !h.Managed {
		t.Fatalf("before: %+v", h)
	}

	if err := InstallReolinkCLI(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "reolink-cli", ReolinkCLIVersion, "reolink-cli")
	if got, err := findReolinkCLI(); err != nil || got != want {
		t.Fatalf("reolink-cli = %q, %v; want %q", got, err, want)
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(want), "reolink-gateway")); string(b) != "gateway" {
		t.Fatalf("gateway = %q", b)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the older copy is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(want), "install.sh")); !os.IsNotExist(err) {
		t.Fatal("installed more than the two programs")
	}
	oldUp := gatewayUp
	t.Cleanup(func() { gatewayUp = oldUp })
	gatewayUp = func(string) bool { return false }
	// Regression: toskar-core#1500
	if h := reolinkCLIHealth(Credential{"talk_gateway": "27.0.0.1:9100"}); h.Gateway != "unreachable" {
		t.Fatalf("a mistyped gateway: %+v", h)
	}
	gatewayUp = func(string) bool { return true }
	h := reolinkCLIHealth(Credential{"talk_gateway": "192.168.1.5:9000"})
	if h.State != "ok" || !h.Managed || h.Version != ReolinkCLIVersion || h.Gateway != "remote" || h.Problem != "" {
		t.Fatalf("after: %+v", h)
	}
}

// A download that doesn't match Reolink's checksum isn't installed.
func TestReolinkCLIChecksumMismatchInstallsNothing(t *testing.T) {
	dir, asset := fakeRelease(t, map[string]string{"bin/reolink-cli": "cli", "bin/reolink-gateway": "gateway"})
	reolinkCLISums = map[string]string{asset: strings.Repeat("0", 64)}
	err := InstallReolinkCLI(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v", err)
	}
	if p, _ := managedCLI(); p != "" {
		t.Fatalf("installed %s", p)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "reolink-cli")); len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
}

// An archive without the gateway isn't installed: reolink-cli alone can't
// reach a camera.
func TestReolinkCLIArchiveWithoutGatewayInstallsNothing(t *testing.T) {
	fakeRelease(t, map[string]string{"bin/reolink-cli": "cli", "reolink-gateway": "not in bin"})
	if err := InstallReolinkCLI(context.Background()); err == nil || !strings.Contains(err.Error(), "reolink-gateway") {
		t.Fatalf("err = %v", err)
	}
}

// A reolink-cli copied somewhere without its gateway, as on Mike's server
// (#1559), is reported as missing it, with what to do.
func TestReolinkCLIWithoutGatewayIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH lookup of a script")
	}
	fakeRelease(t, nil)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "reolink-cli"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	_, err := findReolinkCLI()
	if err == nil || !strings.Contains(err.Error(), "no reolink-gateway beside it") || !strings.Contains(err.Error(), "Install reolink-cli") {
		t.Fatalf("err = %v", err)
	}
	h := reolinkCLIHealth(Credential{})
	if h.State != "missing" || !h.CanInstall || h.Path != filepath.Join(bin, "reolink-cli") {
		t.Fatalf("health: %+v", h)
	}
	// With its gateway beside it, a copy installed by hand is used.
	if err := os.WriteFile(filepath.Join(bin, "reolink-gateway"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := findReolinkCLI(); err != nil || p != filepath.Join(bin, "reolink-cli") {
		t.Fatalf("reolink-cli = %q, %v", p, err)
	}
	if h := reolinkCLIHealth(Credential{}); h.State != "ok" || h.Managed {
		t.Fatalf("health: %+v", h)
	}
}

// Where Toskar can't install programs, Settings says to install it by hand.
func TestReolinkCLIUnavailableWhenSandboxed(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	SetReolinkTools(t.TempDir(), false)
	t.Cleanup(func() { SetReolinkTools("", false) })
	h := reolinkCLIHealth(Credential{})
	if h.State != "unavailable" || h.CanInstall || !strings.Contains(h.Problem, "github.com/reolink/reolink-cli") {
		t.Fatalf("health: %+v", h)
	}
	if err := InstallReolinkCLI(context.Background()); err == nil {
		t.Fatal("installed while sandboxed")
	}
}

func TestReolinkAssetPerPlatform(t *testing.T) {
	oldOS, oldArch, oldMusl := reolinkTools.goos, reolinkTools.arch, reolinkTools.musl
	t.Cleanup(func() { reolinkTools.goos, reolinkTools.arch, reolinkTools.musl = oldOS, oldArch, oldMusl })
	for _, c := range []struct {
		goos, arch string
		musl       bool
		want       string
	}{
		{"darwin", "arm64", false, "darwin-arm64.tar.gz"},
		{"linux", "amd64", false, "linux-x86_64.tar.gz"},
		{"linux", "amd64", true, "linux-x86_64-musl.tar.gz"},
		{"linux", "arm64", false, "linux-arm64.tar.gz"},
		{"windows", "amd64", false, "windows-x86_64.zip"},
	} {
		reolinkTools.goos, reolinkTools.arch, reolinkTools.musl = c.goos, c.arch, c.musl
		got, err := reolinkAsset()
		if err != nil || got != "reolink-cli-"+ReolinkCLIVersion+"-external-"+c.want {
			t.Errorf("%s/%s musl=%v: %q, %v", c.goos, c.arch, c.musl, got, err)
		}
		if _, ok := reolinkCLISums[got]; !ok {
			t.Errorf("no checksum for %s", got)
		}
	}
	reolinkTools.goos, reolinkTools.arch = "darwin", "amd64"
	if _, err := reolinkAsset(); err == nil {
		t.Error("Intel Macs have no reolink-cli")
	}
}

// reolink-cli with no reolink-gateway to run says only "No such file or
// directory"; the visit's error says what's missing and what to do, as on
// Mike's server (#1559).
func TestReolinkGatewayMissingSaysWhatToDo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake reolink-cli is a shell script")
	}
	dir := t.TempDir()
	cli := "#!/bin/sh\necho '{\"ok\":false,\"command\":\"gateway\",\"error\":{\"code\":\"NETWORK_ERROR\",\"message\":\"No such file or directory (os error 2)\"}}'\nexit 2\n"
	if err := os.WriteFile(filepath.Join(dir, "reolink-cli"), []byte(cli), 0o755); err != nil {
		t.Fatal(err)
	}
	oldUp := gatewayUp
	gatewayUp = func(string) bool { return false }
	t.Cleanup(func() {
		gatewayUp = oldUp
		stopOwnGateway()
	})
	t.Setenv("PATH", "/usr/bin:/bin")
	ensureGateway(context.Background(), filepath.Join(dir, "reolink-cli"), DefaultGateway, false)
	err := gatewayFailure()
	if err == nil || !strings.Contains(err.Error(), "No such file or directory") || !strings.Contains(err.Error(), "no reolink-gateway beside it") {
		t.Fatalf("err = %v", err)
	}
}
