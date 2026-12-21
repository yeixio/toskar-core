package llamacpp

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

const runtimeID = "llamacpp"

// Runtime implements the llama.cpp managed runtime.
type Runtime struct {
	runtimesDir string
	logsDir     string
	sup         *ProcessSupervisor

	// installMu keeps a model from starting while its files are replaced.
	installMu sync.RWMutex

	// starts keeps one start at a time per model, so agents asking for the
	// same model at once share one llama-server (#1135).
	starts keyedMutex

	// goos and goarch pick the release build; they are the host's.
	goos, goarch string
	// releases lists llama.cpp releases, newest first.
	releases func(ctx context.Context) ([]ghRelease, error)
	// releasePage lists a page of older releases, for a hold (hold.go).
	releasePage func(ctx context.Context, page int) ([]ghRelease, error)
	// hold reads which releases the llama.cpp canary holds back.
	hold func(ctx context.Context) (releaseHold, error)
	// vulkan reports whether the Vulkan build would use a GPU here.
	vulkan     func(ctx context.Context) bool
	vulkanOnce sync.Once
	// Updated, when set, is told of each llama.cpp release UpdateRelease
	// installed by itself, from the one it replaced.
	Updated func(ctx context.Context, from, to string)
	// RolledBack, when set, is told when a model that started before
	// didn't load on a new release, so the one before came back (#1574).
	RolledBack func(ctx context.Context, from, to string)
	vulkanOK   bool

	// nvidia reads this computer's NVIDIA cards, for the CUDA build (#1200).
	nvidia func(ctx context.Context) nvidiaCards
	// releaseTag finds one release by its tag.
	releaseTag func(ctx context.Context, tag string) (ghRelease, error)
	// CUDAAllowed, when set, says whether Toskar may download the CUDA
	// build, about 700 MB, by itself. Unset, it never does.
	CUDAAllowed func(ctx context.Context) bool
	// CUDAInstalled, when set, is told of a CUDA build it downloaded.
	CUDAInstalled func(ctx context.Context, tag string)
	cuda          cudaState
}

// New creates a llama.cpp runtime adapter.
func New(runtimesDir, logsDir string) *Runtime {
	return &Runtime{
		runtimesDir: runtimesDir,
		logsDir:     logsDir,
		goos:        runtime.GOOS,
		goarch:      runtime.GOARCH,
		releases:    githubReleases,
		releasePage: githubReleasePage,
		hold:        fetchHold,
		vulkan:      hostVulkanProbe().usable,
		nvidia:      nvidiaSMI,
		releaseTag:  githubReleaseTag,
	}
}

// vulkanUsable reports, once per run, whether this computer has a GPU the
// Vulkan build can use.
func (r *Runtime) vulkanUsable(ctx context.Context) bool {
	r.vulkanOnce.Do(func() {
		if r.goos == "linux" || r.goos == "windows" {
			r.vulkanOK = r.vulkan(ctx)
		}
	})
	return r.vulkanOK
}

// wantBuilds lists the release builds to install here, best first.
func (r *Runtime) wantBuilds(ctx context.Context) []string {
	return platformBuilds(r.goos, r.goarch, r.vulkanUsable(ctx))
}

// chooseAsset picks the release archive to install on this computer.
func (r *Runtime) chooseAsset(ctx context.Context) (assetInfo, error) {
	rels, err := r.releases(ctx)
	if err != nil {
		return assetInfo{}, fmt.Errorf("%w. %s", err, r.byHand())
	}
	if rels, err = r.holdReleases(ctx, rels); err != nil {
		return assetInfo{}, fmt.Errorf("%w. %s", err, r.byHand())
	}
	a, err := pickAsset(rels, r.wantBuilds(ctx))
	if err != nil {
		return assetInfo{}, fmt.Errorf("%w. %s", err, r.byHand())
	}
	return a, nil
}

// byHand says what to do when llama.cpp can't be installed for you (#64).
func (r *Runtime) byHand() string {
	return "Install llama-server by hand and put it in " + r.installDir() + " (docs/runtimes.md)"
}

// installDir is where Install puts llama-server and its libraries.
func (r *Runtime) installDir() string {
	return filepath.Join(r.runtimesDir, "llamacpp")
}

// UpgradeAvailable reports an install of the CPU build on a computer where
// the GPU build would run: one installed before the GPU build was chosen, or
// before a graphics driver was.
func (r *Runtime) UpgradeAvailable(ctx context.Context) bool {
	path := r.binaryPath()
	if filepath.Dir(path) != r.installDir() {
		return false
	}
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return false
	}
	if len(installedGPUBackends(r.installDir())) > 0 {
		return false
	}
	builds := r.wantBuilds(ctx)
	return len(builds) > 0 && buildHasGPU(builds[0])
}

// UpgradeBuild replaces a CPU install with the GPU build when
// UpgradeAvailable says so, and reports whether it did. It waits for a
// moment when no model is running, so a llama-server is never left without
// its files.
func (r *Runtime) UpgradeBuild(ctx context.Context) (bool, error) {
	if !r.UpgradeAvailable(ctx) {
		return false, nil
	}
	return r.install(ctx, true, false)
}

func (r *Runtime) ID() string          { return runtimeID }
func (r *Runtime) DisplayName() string { return "llama.cpp (llama-server)" }

func (r *Runtime) binaryPath() string {
	// The Mac App Store sandbox rejects fork/exec of a binary downloaded into
	// the app container. A store build ships a signed llama-server beside the daemon.
	if bundled := bundledLlamaServer(); bundled != "" {
		return bundled
	}
	name := "llama-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(r.runtimesDir, "llamacpp", name)
}

// Tool returns a llama.cpp program installed beside llama-server, such as
// llama-export-lora. Builds that ship only llama-server, like the Mac App
// Store build, do not have one.
func (r *Runtime) Tool(name string) (string, error) {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	server := r.binaryPath()
	if resolved, err := filepath.EvalSymlinks(server); err == nil {
		server = resolved
	}
	path := filepath.Join(filepath.Dir(server), name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return "", fmt.Errorf("this llama.cpp install has no %s. Reinstall llama.cpp from the Runtimes page", name)
	}
	return path, nil
}

func bundledLlamaServer() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return bundledLlamaServerBeside(exe)
}

func bundledLlamaServerBeside(exe string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	candidate := filepath.Join(filepath.Dir(exe), "llamacpp", "llama-server")
	st, err := os.Stat(candidate)
	if err != nil || st.IsDir() {
		return ""
	}
	return candidate
}

// Installed reports whether llama-server is in place: one stat, cheap
// enough to check before every model start (#610), unlike Detect.
func (r *Runtime) Installed() bool {
	st, err := os.Stat(r.binaryPath())
	return err == nil && !st.IsDir()
}

func (r *Runtime) Detect(ctx context.Context) (pluginapi.RuntimeDetection, error) {
	path := r.binaryPath()
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		det := pluginapi.RuntimeDetection{
			Installed: true,
			Path:      path,
			Version:   readVersion(path),
			Backends:  capabilities(runtime.GOOS, installedGPUBackends(filepath.Dir(path))).Backends,
		}
		if cuda, _, _ := r.cudaInstalled(); cuda != "" {
			det.Backends = append(det.Backends, "cuda")
		}
		if r.UpgradeAvailable(ctx) {
			det.Message = "This llama.cpp runs on the CPU only, but this computer has a GPU it can use. Install llama.cpp again from the Runtimes page to get the GPU build."
		}
		return det, nil
	}
	return pluginapi.RuntimeDetection{
		Installed: false,
		Message:   "llama-server is not installed. Install from the Runtimes page or place llama-server in " + r.installDir(),
	}, nil
}

func (r *Runtime) Install(ctx context.Context, opts pluginapi.InstallOptions) error {
	_, err := r.install(ctx, false, false)
	return err
}

// install downloads the build chosen for this computer and swaps it in. With
// idleOnly it gives up, reporting false, when a model is running. With keep
// it first keeps the installed build, to roll back to (#1574).
func (r *Runtime) install(ctx context.Context, idleOnly, keep bool) (bool, error) {
	asset, err := r.chooseAsset(ctx)
	if err != nil {
		return false, fmt.Errorf("find llama.cpp release: %w", err)
	}
	destDir := r.installDir()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return false, err
	}
	// Unpack beside the install, then swap it in, so a reinstall replaces
	// every file and a failed one leaves the old install as it was.
	staging, err := os.MkdirTemp(destDir, ".staging-*")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(staging)
	if err := r.fetchArchive(ctx, asset, destDir, staging); err != nil {
		return false, err
	}
	// Some archives nest binaries one level deep; promote llama-server (+ libs) to destDir.
	found, err := findBinary(staging, filepath.Base(r.binaryPath()))
	if err != nil {
		return false, err
	}

	r.installMu.Lock()
	defer r.installMu.Unlock()
	if idleOnly {
		if running, err := r.ListRunning(ctx); err != nil || len(running) > 0 {
			return false, err
		}
	}
	if keep {
		if err := r.keepPrevious(); err != nil {
			return false, fmt.Errorf("keep the installed llama.cpp to go back to: %w", err)
		}
	}
	if err := removeBackendLibs(destDir); err != nil {
		return false, err
	}
	if err := flattenRuntimeDir(filepath.Dir(found), destDir); err != nil {
		return false, err
	}
	if err := os.Chmod(r.binaryPath(), 0o755); err != nil {
		return false, err
	}
	if asset.Tag != "" {
		// Its release, for the Runtimes page and the quality results (#1066).
		_ = os.WriteFile(filepath.Join(destDir, versionFile), []byte(asset.Tag+"\n"), 0o644)
	}
	return true, nil
}

// fetchArchive downloads a release archive into tmpDir, checks it against
// its published checksum, and unpacks it into staging.
func (r *Runtime) fetchArchive(ctx context.Context, asset assetInfo, tmpDir, staging string) error {
	tmp, err := os.CreateTemp(tmpDir, "download-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download llama.cpp %s: %w", asset.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download llama.cpp %s: HTTP %d %s. %s", asset.Name, resp.StatusCode, http.StatusText(resp.StatusCode), r.byHand())
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hasher), resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Check the archive against the checksum GitHub publishes for it (#1209).
	if got := hex.EncodeToString(hasher.Sum(nil)); asset.SHA256 != "" && !strings.EqualFold(got, asset.SHA256) {
		return fmt.Errorf("download llama.cpp %s: the file doesn't match its published checksum (got sha256 %s, want %s); nothing was changed", asset.Name, got, asset.SHA256)
	}

	lower := strings.ToLower(asset.Name)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		if err := extractZipAll(tmpPath, staging); err != nil {
			return err
		}
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		if err := extractTarGzAll(tmpPath, staging); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported release archive: %s (install llama-server manually to %s)", asset.Name, r.installDir())
	}
	return nil
}

// removeBackendLibs deletes the ggml backend libraries in dir. llama-server
// loads every one it finds there, so a library the new build lacks, such as
// the Vulkan one when going back to the CPU build, must not stay behind.
func removeBackendLibs(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !isBackendLib(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) Update(ctx context.Context) error {
	return r.Install(ctx, pluginapi.InstallOptions{Force: true})
}

func (r *Runtime) Capabilities(ctx context.Context) (pluginapi.RuntimeCapabilities, error) {
	return capabilities(r.goos, installedGPUBackends(filepath.Dir(r.binaryPath()))), nil
}

type ghRelease struct {
	// Tag is the release's tag, such as b6500.
	Tag    string    `json:"tag_name"`
	Assets []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	// Digest is GitHub's "sha256:<hex>" of the file, on releases made
	// since mid-2025 (#1209).
	Digest string `json:"digest"`
}

type assetInfo struct {
	Name string
	URL  string
	// Build is what follows "-bin-" in the name, such as ubuntu-vulkan-x64.
	Build string
	// Tag is its release, such as b12361.
	Tag string
	// SHA256 is the archive's checksum from GitHub, in hex, when it gave one.
	SHA256 string
}

// releasesURL lists llama.cpp's newest releases; tests point it elsewhere.
var releasesURL = "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=20"

func githubReleases(ctx context.Context) ([]ghRelease, error) {
	return listReleases(ctx, releasesURL)
}

func listReleases(ctx context.Context, url string) ([]ghRelease, error) {
	var rels []ghRelease
	if err := getGitHub(ctx, url, &rels); err != nil {
		return nil, err
	}
	return rels, nil
}

// getGitHub reads a GitHub API answer about llama.cpp's releases into out.
func getGitHub(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "toskar-daemon")
	// GitHub limits who doesn't sign in, by address, and shared addresses such as
	// CI runners' hit that. It's only ever sent to GitHub's own API.
	if token := os.Getenv("GITHUB_TOKEN"); token != "" && req.URL.Host == "api.github.com" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("list llama.cpp releases on GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		why := ""
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			// GitHub limits how often an address may ask without signing in.
			why = " (GitHub's rate limit; try again in an hour)"
		}
		return fmt.Errorf("list llama.cpp releases on GitHub: HTTP %d %s%s", resp.StatusCode, http.StatusText(resp.StatusCode), why)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func extractZipAll(archivePath, destDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		if err := writeFile(target, rc, f.Mode()); err != nil {
			_ = rc.Close()
			return err
		}
		_ = rc.Close()
	}
	return nil
}

func extractTarGzAll(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, 'A': // tar.TypeRegA, still a regular file
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode)
			if mode == 0 {
				mode = 0o644
			}
			if err := writeFile(target, tr, mode); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.RemoveAll(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return fmt.Errorf("symlink %s -> %s: %w", target, hdr.Linkname, err)
			}
		case tar.TypeLink:
			linkTarget, err := safeJoin(destDir, hdr.Linkname)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.RemoveAll(target)
			if err := os.Link(linkTarget, target); err != nil {
				return fmt.Errorf("hardlink %s -> %s: %w", target, linkTarget, err)
			}
		}
	}
	return nil
}

func safeJoin(base, name string) (string, error) {
	clean := filepath.Clean("/" + name)
	clean = strings.TrimPrefix(clean, "/")
	target := filepath.Join(base, clean)
	if !strings.HasPrefix(target, filepath.Clean(base)+string(os.PathSeparator)) && target != filepath.Clean(base) {
		return "", fmt.Errorf("invalid archive path: %s", name)
	}
	return target, nil
}

func writeFile(path string, r io.Reader, mode os.FileMode) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, r)
	return err
}

func findBinary(root, binName string) (string, error) {
	var found string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if info.Name() == binName {
			found = path
			return io.EOF
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("%s not found after extract", binName)
	}
	return found, nil
}

func flattenRuntimeDir(srcDir, destDir string) error {
	if filepath.Clean(srcDir) == filepath.Clean(destDir) {
		return nil
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from := filepath.Join(srcDir, e.Name())
		to := filepath.Join(destDir, e.Name())
		_ = os.RemoveAll(to)
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	return nil
}

// versionFile, beside llama-server, holds the release Toskar installed.
const versionFile = "VERSION"

// readVersion is the llama.cpp release at path, such as b12361 (#1066), as
// Toskar wrote it when it installed it; the binary's date for one installed
// before, or placed by hand. Detect runs before every model start, so it
// reads a file and doesn't run llama-server to ask.
func readVersion(path string) string {
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), versionFile)); err == nil {
		if tag := strings.TrimSpace(string(raw)); tag != "" {
			return tag
		}
	}
	if st, err := os.Stat(path); err == nil {
		return st.ModTime().Format("2006-01-02")
	}
	return ""
}
