package connectors

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Toskar installs Reolink's reolink-cli and its gateway itself (#1559), so
// speaking and listening through a camera needs nothing installed by hand.
// A copy installed by hand broke visits twice: a service's PATH that had
// neither program in it (#1498), then a reolink-cli copied to
// /usr/local/bin without the reolink-gateway it runs, so every visit ended
// with "No such file or directory".
//
// Toskar's own copy is a known version, pinned here with the SHA-256 of
// each release archive from checksums/v<version>.sha256 in
// github.com/reolink/reolink-cli, so a changed or replaced download isn't
// installed. It lives in the data folder, one folder per version; a newer
// Toskar installs its newer version over an older one by itself. Reolink's
// license lets installers download the unmodified release for their users,
// but not bundle it with a paid product, so Toskar downloads it from
// Reolink's own release when the person asks, and never ships it.

// ReolinkCLIVersion is the reolink-cli release Toskar installs.
const ReolinkCLIVersion = "0.24.1"

// ReolinkCLILicense is where Reolink describes reolink-cli's license (an EULA
// in each release archive), which the person
// agrees to when they install it.
const ReolinkCLILicense = "https://github.com/reolink/reolink-cli#license"

// reolinkCLISums are checksums/v0.24.1.sha256 from reolink/reolink-cli.
var reolinkCLISums = map[string]string{
	"reolink-cli-0.24.1-external-darwin-arm64.tar.gz":      "4aa33bafdf3afcf28971e7df0e4c0dc3b36aa5a635123f48fe48e88930b08454",
	"reolink-cli-0.24.1-external-linux-arm64-musl.tar.gz":  "d3fa03e626b9264aa03c03aaf4d268d52223421f5efc3d782206490307688998",
	"reolink-cli-0.24.1-external-linux-arm64.tar.gz":       "f7b0ea4ffaa59a14be4407bcb52b78f80ab2f34fa06d659d44a0d10364e9af18",
	"reolink-cli-0.24.1-external-linux-armv6.tar.gz":       "6508ee1ac96c995c1e7e4d57246abcde5b45c0c2f7d65b93651f63562a0b9c7a",
	"reolink-cli-0.24.1-external-linux-armv7.tar.gz":       "98d46ffe645ebc2c84f992045d923c780ee0e4f07e9c57dfff1312c0f3901dfa",
	"reolink-cli-0.24.1-external-linux-x86_64-musl.tar.gz": "f686e0508e436ddcdd3b9ed2e42c6e7148f8e9e9e16a84a998238bbf48bb7c82",
	"reolink-cli-0.24.1-external-linux-x86_64.tar.gz":      "39249dd99ca93326d876fab5508133c219c494bee1be200dc7850e92b4ea1bf2",
	"reolink-cli-0.24.1-external-windows-x86_64.zip":       "3946101331078f8f2dd7dd2f5c4d3fe42cdb9d0d02f36059326dca670431935c",
}

// reolinkTools is where Toskar keeps its copy, and whether it may install
// one: a sandboxed app (the Mac App Store's) can't run what it downloads.
var reolinkTools struct {
	mu         sync.Mutex // held while installing
	dir        string
	canInstall bool
	release    string // where the archives are downloaded; tests replace it
	client     *http.Client
	goos, arch string // tests replace them
	musl       bool
}

func init() {
	reolinkTools.release = "https://github.com/reolink/reolink-cli/releases/download/v" + ReolinkCLIVersion + "/"
	reolinkTools.client = &http.Client{Timeout: 10 * time.Minute}
	reolinkTools.goos, reolinkTools.arch = runtime.GOOS, runtime.GOARCH
	if runtime.GOOS == "linux" {
		m, _ := filepath.Glob("/lib/ld-musl-*.so.1")
		reolinkTools.musl = len(m) > 0
	}
}

// SetReolinkTools sets the folder Toskar installs reolink-cli in, normally
// <data>/tools, and whether it may.
func SetReolinkTools(dir string, canInstall bool) {
	reolinkTools.mu.Lock()
	defer reolinkTools.mu.Unlock()
	reolinkTools.dir, reolinkTools.canInstall = dir, canInstall && dir != ""
}

func exeName(name string) string {
	if reolinkTools.goos == "windows" {
		return name + ".exe"
	}
	return name
}

// reolinkAsset is the release archive for this computer.
func reolinkAsset() (string, error) {
	var plat string
	switch reolinkTools.goos + "/" + reolinkTools.arch {
	case "darwin/arm64":
		plat = "darwin-arm64"
	case "linux/amd64":
		plat = "linux-x86_64"
	case "linux/arm64":
		plat = "linux-arm64"
	case "linux/arm":
		plat = "linux-armv7"
	case "windows/amd64":
		plat = "windows-x86_64"
	default:
		return "", fmt.Errorf("reolink-cli isn't published by Reolink for %s/%s", reolinkTools.goos, reolinkTools.arch)
	}
	if reolinkTools.musl && (plat == "linux-x86_64" || plat == "linux-arm64") {
		plat += "-musl"
	}
	ext := ".tar.gz"
	if reolinkTools.goos == "windows" {
		ext = ".zip"
	}
	return "reolink-cli-" + ReolinkCLIVersion + "-external-" + plat + ext, nil
}

// managedRoot is the folder of Toskar's copies, one folder per version.
func managedRoot() string {
	if reolinkTools.dir == "" {
		return ""
	}
	return filepath.Join(reolinkTools.dir, "reolink-cli")
}

// managedCLI is Toskar's own reolink-cli with its gateway beside it: this
// version's, or else the newest one installed before, and its version.
func managedCLI() (path, version string) {
	root := managedRoot()
	if root == "" {
		return "", ""
	}
	complete := func(v string) string {
		bin := filepath.Join(root, v, exeName("reolink-cli"))
		if isFile(bin) && isFile(filepath.Join(root, v, exeName("reolink-gateway"))) {
			return bin
		}
		return ""
	}
	if p := complete(ReolinkCLIVersion); p != "" {
		return p, ReolinkCLIVersion
	}
	for _, v := range installedVersions(root) {
		if p := complete(v); p != "" {
			return p, v
		}
	}
	return "", ""
}

// installedVersions are the version folders under root, newest first.
func installedVersions(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return versionLess(out[j], out[i]) })
	return out
}

// versionLess compares dotted versions such as 0.9.1 and 0.24.1.
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		var x, y int
		_, _ = fmt.Sscan(pa[i], &x)
		_, _ = fmt.Sscan(pb[i], &y)
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}

// systemCLI finds a reolink-cli installed by hand: on the PATH, or where
// its installer puts it, ~/.local/bin.
func systemCLI() string {
	if p, err := exec.LookPath("reolink-cli"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "bin", exeName("reolink-cli")); isFile(p) {
			return p
		}
	}
	return ""
}

// findReolinkCLI is the reolink-cli Toskar runs: its own copy, else one
// installed by hand that has its gateway.
func findReolinkCLI() (string, error) {
	if p, _ := managedCLI(); p != "" {
		return p, nil
	}
	p := systemCLI()
	if p != "" && gatewayBinary(filepath.Dir(p)) != "" {
		return p, nil
	}
	return "", reolinkCLIMissing(p)
}

// reolinkCLIMissing says what's wrong and what to do about it.
func reolinkCLIMissing(system string) error {
	fix := "Open Settings › Connections › Reolink camera and choose Install reolink-cli, so Toskar installs and updates it itself."
	if !reolinkTools.canInstall {
		fix = "Install it from github.com/reolink/reolink-cli, with reolink-gateway beside it."
	}
	if system != "" {
		return fmt.Errorf("reolink-cli at %s has no reolink-gateway beside it, so it can't reach the camera. %s", system, fix)
	}
	return fmt.Errorf("reolink-cli isn't installed on this computer, and Toskar needs it to speak and listen through the camera. %s", fix)
}

// ReolinkCLIHealth is what Settings shows about reolink-cli under a Reolink
// connection (#1559).
type ReolinkCLIHealth struct {
	Name string `json:"name"` // reolink-cli
	// State is ok, installing, missing (not installed, or without its gateway),
	// outdated (Toskar's own copy is an older version), or unavailable
	// (Toskar can't install one here).
	State   string `json:"state"`
	Managed bool   `json:"managed"` // Toskar's own copy, which it updates
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	// Gateway is running, stopped (Toskar starts it when a visit needs it),
	// remote (another computer's, left to whoever runs it), or unreachable
	// (another computer's, and nothing answers there).
	Gateway    string `json:"gateway,omitempty"`
	Problem    string `json:"problem,omitempty"`
	CanInstall bool   `json:"can_install"`
	// Latest is the version Install puts in.
	Latest  string `json:"latest"`
	License string `json:"license"`
}

// reolinkCLIHealth checks reolink-cli for a connection, without running it.
func reolinkCLIHealth(cred Credential) ReolinkCLIHealth {
	_, assetErr := reolinkAsset()
	h := ReolinkCLIHealth{Name: "reolink-cli", CanInstall: reolinkTools.canInstall && assetErr == nil, Latest: ReolinkCLIVersion, License: ReolinkCLILicense}
	if p, v := managedCLI(); p != "" {
		h.State, h.Managed, h.Version, h.Path = "ok", true, v, p
		if v != ReolinkCLIVersion {
			h.State = "outdated"
			h.Problem = "Toskar's copy of reolink-cli is " + v + "; " + ReolinkCLIVersion + " is ready to install."
		}
	} else if p := systemCLI(); p != "" && gatewayBinary(filepath.Dir(p)) != "" {
		h.State, h.Path = "ok", p
	} else {
		h.State, h.Path = "missing", p
		h.Problem = reolinkCLIMissing(p).Error()
		if !h.CanInstall {
			h.State = "unavailable"
			if assetErr != nil {
				h.Problem = assetErr.Error() + "."
			}
		}
	}
	if installing.Load() && h.State != "ok" {
		h.State, h.Problem = "installing", ""
	}
	if h.State == "ok" || h.State == "outdated" {
		addr := strings.TrimSpace(cred["talk_gateway"])
		if addr == "" {
			addr = DefaultGateway
		}
		switch {
		case !localGateway(addr) && !gatewayUp(addr):
			h.Gateway = "unreachable"
		case !localGateway(addr):
			h.Gateway = "remote"
		case gatewayUp(addr):
			h.Gateway = "running"
		default:
			h.Gateway = "stopped"
		}
	}
	return h
}

// InstallReolinkCLI downloads this version of reolink-cli and its gateway
// from Reolink's release, checks them, and puts them in Toskar's tools
// folder. A gateway Toskar ran from an older copy is stopped, so the next
// visit starts the new one; older copies are removed.
func InstallReolinkCLI(ctx context.Context) error {
	installing.Store(true)
	defer installing.Store(false)
	reolinkTools.mu.Lock()
	defer reolinkTools.mu.Unlock()
	if !reolinkTools.canInstall {
		return errors.New("programs can't be installed here, so install reolink-cli by hand from github.com/reolink/reolink-cli, with reolink-gateway beside it")
	}
	asset, err := reolinkAsset()
	if err != nil {
		return err
	}
	want, ok := reolinkCLISums[asset]
	if !ok {
		return fmt.Errorf("no checksum for %s", asset)
	}
	root := managedRoot()
	dest := filepath.Join(root, ReolinkCLIVersion)
	if isFile(filepath.Join(dest, exeName("reolink-cli"))) && isFile(filepath.Join(dest, exeName("reolink-gateway"))) {
		removeOlder(root)
		return nil
	}
	archive, err := fetchRelease(ctx, asset)
	if err != nil {
		return fmt.Errorf("couldn't download reolink-cli %s: %w", ReolinkCLIVersion, err)
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("reolink-cli's download doesn't match Reolink's published checksum (got %s), so it wasn't installed", got)
	}
	// The archive unpacks to one folder named after itself, with the
	// programs in its bin folder; nothing else in it is used.
	top := strings.TrimSuffix(strings.TrimSuffix(asset, ".tar.gz"), ".zip")
	names := []string{exeName("reolink-cli"), exeName("reolink-gateway")}
	files, err := extractFiles(asset, archive, top+"/bin/", names)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(tmp, n), files[n], 0o755); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(dest)
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	slog.Info("installed reolink-cli", "version", ReolinkCLIVersion, "path", dest)
	stopOwnGateway()
	removeOlder(root)
	return nil
}

// installing is set while a connection's first install runs.
var installing atomic.Bool

func installReolinkCLIInBackground() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := InstallReolinkCLI(ctx); err != nil {
		slog.Warn("couldn't install reolink-cli", "version", ReolinkCLIVersion, "error", err)
	}
}

// UpdateReolinkCLI installs this version where Toskar installed an older
// one, as Toskar starts. It does nothing where Toskar never installed one.
func UpdateReolinkCLI(ctx context.Context) {
	if _, v := managedCLI(); v == "" || v == ReolinkCLIVersion {
		return
	}
	if err := InstallReolinkCLI(ctx); err != nil {
		slog.Warn("couldn't update reolink-cli", "version", ReolinkCLIVersion, "error", err)
	}
}

// removeOlder removes copies other than this version's.
func removeOlder(root string) {
	for _, v := range installedVersions(root) {
		if v != ReolinkCLIVersion {
			_ = os.RemoveAll(filepath.Join(root, v))
		}
	}
}

func fetchRelease(ctx context.Context, asset string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reolinkTools.release+asset, nil)
	if err != nil {
		return nil, err
	}
	resp, err := reolinkTools.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from Reolink's release", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 200<<20))
}

// extractFiles reads the regular files dir+name from a .tar.gz or .zip.
func extractFiles(asset string, archive []byte, dir string, names []string) (map[string][]byte, error) {
	want := map[string]string{}
	for _, n := range names {
		want[dir+n] = n
	}
	out := map[string][]byte{}
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			n, ok := want[f.Name]
			if !ok || !f.Mode().IsRegular() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(io.LimitReader(rc, 200<<20))
			rc.Close()
			if err != nil {
				return nil, err
			}
			out[n] = b
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			n, ok := want[hdr.Name]
			if !ok || hdr.Typeflag != tar.TypeReg {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(tr, 200<<20))
			if err != nil {
				return nil, err
			}
			out[n] = b
		}
	}
	for _, n := range names {
		if _, ok := out[n]; !ok {
			return nil, fmt.Errorf("%s isn't at %s%s in Reolink's release", n, dir, n)
		}
	}
	return out, nil
}

// ReolinkCLIInstalled is the version of Toskar's own reolink-cli, "" when
// Toskar hasn't installed one, and whether Toskar can install one here
// (#1564).
func ReolinkCLIInstalled() (version string, canInstall bool) {
	_, version = managedCLI()
	_, assetErr := reolinkAsset()
	return version, reolinkTools.canInstall && assetErr == nil
}
