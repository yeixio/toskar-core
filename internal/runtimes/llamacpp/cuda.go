package llamacpp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/hardware"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// llama.cpp's CUDA build, for models bigger than an NVIDIA card (#1200).
//
// Toskar runs the Vulkan build on every graphics card. A model that fits an
// NVIDIA card runs about as fast on it as on CUDA, but one split between the
// card and system memory doesn't: on a 16 GB laptop card, Qwen 3.6 35B-A3B
// read 1.7 times as fast on CUDA and wrote 1.5 times as fast. So the first
// time such a model starts, Toskar downloads the CUDA build beside the
// Vulkan one, and uses it for those models from their next start. Whatever
// CUDA can't start, Vulkan does.

// cudaState is what the CUDA build's download and use keep between starts.
type cudaState struct {
	mu   sync.Mutex
	busy bool
	// tried is when a download was last begun, so one that fails isn't
	// tried again at every start.
	tried time.Time
	// failed are the models that didn't start on a CUDA build and did on
	// Vulkan, by the build's release and the model's file.
	failed map[string]bool
	// refresh asks for a newer build: a model needed one.
	refresh bool

	cardsMu sync.Mutex
	cards   nvidiaCards
}

const (
	// cudaRetryAfter is how long after a download began before the next.
	cudaRetryAfter = 24 * time.Hour
	// cudaKeepFor is how long a CUDA build is kept before a newer one
	// replaces it. It's a 700 MB download, so it doesn't follow every
	// weekly llama.cpp update.
	cudaKeepFor = 30 * 24 * time.Hour
	// cudaDiskBytes is the free disk space a download needs: both archives
	// and what they unpack to.
	cudaDiskBytes = 5 << 30
)

// nvidiaCards is what choosing a CUDA build needs to know.
type nvidiaCards struct {
	// Driver is the NVIDIA driver's major version, such as 580.
	Driver int
	// Compute is the oldest card's CUDA compute capability times ten: 86
	// for an RTX 30 card, 120 for an RTX 50 one.
	Compute int
	// MemoryBytes is the memory of every card together.
	MemoryBytes uint64
}

// nvidiaSMI reads this computer's NVIDIA cards; zero without any.
func nvidiaSMI(ctx context.Context) nvidiaCards {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=driver_version,compute_cap,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		if !errors.Is(err, exec.ErrNotFound) {
			slog.Warn("llama.cpp: nvidia-smi didn't answer, so models stay on the Vulkan build", "err", err)
		}
		return nvidiaCards{}
	}
	return parseNvidiaSMI(string(out))
}

// parseNvidiaSMI reads lines such as "580.95.05, 8.6, 16384".
func parseNvidiaSMI(out string) nvidiaCards {
	var c nvidiaCards
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 3 {
			continue
		}
		major, _, _ := strings.Cut(strings.TrimSpace(f[0]), ".")
		driver, derr := strconv.Atoi(major)
		compute, cerr := strconv.ParseFloat(strings.TrimSpace(f[1]), 64)
		mib, merr := strconv.ParseUint(strings.TrimSpace(f[2]), 10, 64)
		if derr != nil || cerr != nil || merr != nil {
			continue
		}
		c.Driver = driver
		if n := int(compute*10 + 0.5); c.Compute == 0 || n < c.Compute {
			c.Compute = n
		}
		c.MemoryBytes += mib << 20
	}
	return c
}

// cudaRuns reports whether a CUDA release, such as 12.4, runs on the cards
// with the driver they have: CUDA 12 from driver 528, and 13 from 580. An
// RTX 50 card needs 12.8 or newer, and 13 no longer runs on cards from
// before the RTX ones.
func (c nvidiaCards) cudaRuns(major, minor int) bool {
	switch major {
	case 12:
		if c.Compute >= 120 {
			return minor >= 8 && c.Driver >= 570
		}
		return c.Compute >= 50 && c.Driver >= 528
	case 13:
		return c.Compute >= 75 && c.Driver >= 580
	}
	return false
}

var cudaBuildRe = regexp.MustCompile(`^(ubuntu|win)-cuda-(\d+)\.(\d+)-x64$`)

// pickCUDA returns a release's CUDA build for this computer and the pack of
// NVIDIA's libraries it needs. CUDA 12 comes before 13, as the one measured.
func pickCUDA(rel ghRelease, goos string, cards nvidiaCards) (build, pack assetInfo, ok bool) {
	system := map[string]string{"linux": "ubuntu", "windows": "win"}[goos]
	best := [2]int{}
	for _, a := range rel.Assets {
		name, isBuild := assetBuild(a.Name)
		m := cudaBuildRe.FindStringSubmatch(name)
		if !isBuild || m == nil || m[1] != system {
			continue
		}
		major, _ := strconv.Atoi(m[2])
		minor, _ := strconv.Atoi(m[3])
		if !cards.cudaRuns(major, minor) {
			continue
		}
		if ok && (major > best[0] || (major == best[0] && minor < best[1])) {
			continue
		}
		p, found := cudaPack(rel, name)
		if !found {
			continue
		}
		best = [2]int{major, minor}
		build, pack, ok = assetOf(a, name, rel.Tag), p, true
	}
	return build, pack, ok
}

// cudaPack finds the cudart archive for a build: named with the release on
// Linux and without it on Windows.
func cudaPack(rel ghRelease, build string) (assetInfo, bool) {
	for _, a := range rel.Assets {
		if strings.HasPrefix(a.Name, "cudart-") && strings.Contains(a.Name, "-bin-"+build+".") {
			return assetOf(a, build, rel.Tag), true
		}
	}
	return assetInfo{}, false
}

func assetOf(a ghAsset, build, tag string) assetInfo {
	return assetInfo{Name: a.Name, URL: a.BrowserDownloadURL, Build: build, Tag: tag, SHA256: strings.TrimPrefix(a.Digest, "sha256:")}
}

func githubReleaseTag(ctx context.Context, tag string) (ghRelease, error) {
	var rel ghRelease
	err := getGitHub(ctx, "https://api.github.com/repos/ggml-org/llama.cpp/releases/tags/"+tag, &rel)
	return rel, err
}

// nvidiaCards reads the cards once. A read that found none is tried again at
// the next start: the driver may only have been busy, or still loading.
func (r *Runtime) nvidiaCards(ctx context.Context) nvidiaCards {
	if r.goarch != "amd64" || (r.goos != "linux" && r.goos != "windows") {
		return nvidiaCards{}
	}
	r.cuda.cardsMu.Lock()
	defer r.cuda.cardsMu.Unlock()
	if r.cuda.cards.MemoryBytes == 0 {
		r.cuda.cards = r.nvidia(context.WithoutCancel(ctx))
	}
	return r.cuda.cards
}

// wantsCUDA reports whether a model runs faster on the CUDA build: a chat
// model whose files, with the margin --fit leaves, are bigger than this
// computer's NVIDIA cards, so part of it runs from system memory.
func (r *Runtime) wantsCUDA(ctx context.Context, cfg pluginapi.ModelStartConfig) bool {
	// A main install without Vulkan is the CPU build, or one placed by hand
	// for this card: neither is swapped for CUDA.
	if cfg.Mode != "" || !slices.Contains(installedGPUBackends(filepath.Dir(r.binaryPath())), "vulkan") {
		return false
	}
	card := r.nvidiaCards(ctx).MemoryBytes
	return card > 0 && modelBytes(cfg)+fitMarginMiB<<20 > card
}

var splitPartRe = regexp.MustCompile(`-00001-of-(\d{5})\.gguf$`)

// modelBytes is the size of a model's files: each part of a split one, its
// image encoder, and its draft.
func modelBytes(cfg pluginapi.ModelStartConfig) uint64 {
	files := []string{cfg.ModelPath, cfg.Projector, cfg.Draft}
	if m := splitPartRe.FindStringSubmatch(cfg.ModelPath); m != nil {
		n, _ := strconv.Atoi(m[1])
		stem := strings.TrimSuffix(cfg.ModelPath, m[0])
		for i := 2; i <= n; i++ {
			files = append(files, fmt.Sprintf("%s-%05d-of-%s.gguf", stem, i, m[1]))
		}
	}
	var total uint64
	for _, f := range files {
		if f == "" {
			continue
		}
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			total += uint64(st.Size())
		}
	}
	return total
}

// cudaDir holds a folder for each CUDA release, such as b13056. A newer one
// is unpacked beside the one in use, which a running model keeps.
func (r *Runtime) cudaDir() string { return filepath.Join(r.runtimesDir, "llamacpp-cuda") }

// cudaInstalled is the newest CUDA llama-server here, its release, and when
// it was installed; empty without one.
func (r *Runtime) cudaInstalled() (path, tag string, at time.Time) {
	entries, _ := os.ReadDir(r.cudaDir())
	newest := -1
	for _, e := range entries {
		n, ok := buildNumber(e.Name())
		if !ok || !e.IsDir() || n <= newest {
			continue
		}
		p := filepath.Join(r.cudaDir(), e.Name(), serverName())
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			continue
		}
		newest, path, tag = n, p, e.Name()
		if info, err := e.Info(); err == nil {
			at = info.ModTime()
		}
	}
	return path, tag, at
}

func serverName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

// cudaFor returns the CUDA llama-server to start a model on, or empty for
// the main install's. When the model wants one that isn't here, or the one
// here is old, it's downloaded in the background for a later start.
func (r *Runtime) cudaFor(ctx context.Context, cfg pluginapi.ModelStartConfig) (path, tag string) {
	// An update swapping the main install takes its Vulkan library away for
	// a moment, which would read as a build CUDA isn't for.
	r.installMu.RLock()
	defer r.installMu.RUnlock()
	if !r.wantsCUDA(ctx, cfg) {
		return "", ""
	}
	path, tag, at := r.cudaInstalled()
	r.cuda.mu.Lock()
	failed, refresh := r.cuda.failed[tag+" "+cfg.ModelPath], r.cuda.refresh
	r.cuda.mu.Unlock()
	slog.Info("llama.cpp: this model is bigger than the NVIDIA card", "model", cfg.ModelID, "cuda", tag, "failed_on_it", failed)
	if path == "" || refresh || time.Since(at) > cudaKeepFor {
		r.fetchCUDA(ctx, tag)
	}
	if failed {
		return "", ""
	}
	return path, tag
}

// noteCUDAFailed keeps a model that started on Vulkan after CUDA couldn't
// load it on Vulkan, until there's another CUDA release. A model newer than
// the CUDA build asks for a newer one.
func (r *Runtime) noteCUDAFailed(tag, modelPath string, tooOld bool) {
	r.cuda.mu.Lock()
	defer r.cuda.mu.Unlock()
	if r.cuda.failed == nil {
		r.cuda.failed = map[string]bool{}
	}
	r.cuda.failed[tag+" "+modelPath] = true
	r.cuda.refresh = r.cuda.refresh || tooOld
}

// fetchCUDA downloads the CUDA build of the installed llama.cpp's release in
// the background, unless that's the one here, have.
func (r *Runtime) fetchCUDA(ctx context.Context, have string) {
	if r.CUDAAllowed == nil || bundledLlamaServer() != "" {
		return
	}
	want := readVersion(r.binaryPath())
	if !newerBuild(want, have) {
		return
	}
	if !r.CUDAAllowed(ctx) {
		slog.Info("llama.cpp: the CUDA build isn't downloaded, as llama.cpp's automatic updates are off")
		return
	}
	r.cuda.mu.Lock()
	defer r.cuda.mu.Unlock()
	if r.cuda.busy || (!r.cuda.tried.IsZero() && time.Since(r.cuda.tried) < cudaRetryAfter) {
		return
	}
	r.cuda.busy, r.cuda.tried = true, time.Now()
	slog.Info("llama.cpp: downloading the CUDA build in the background", "release", want)
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Hour)
		defer cancel()
		err := r.installCUDA(ctx, want)
		r.cuda.mu.Lock()
		r.cuda.busy = false
		if err == nil {
			r.cuda.refresh = false
		}
		r.cuda.mu.Unlock()
		if err != nil {
			slog.Warn("llama.cpp: the CUDA build wasn't installed; Vulkan runs the model", "release", want, "err", err)
			return
		}
		slog.Info("llama.cpp: the CUDA build is installed, for models bigger than the graphics card", "release", want)
		if r.CUDAInstalled != nil {
			r.CUDAInstalled(ctx, want)
		}
	}()
}

// installCUDA downloads release tag's CUDA build and NVIDIA's libraries for
// it, and removes older ones that aren't in use.
func (r *Runtime) installCUDA(ctx context.Context, tag string) error {
	rel, err := r.releaseTag(ctx, tag)
	if err != nil {
		return err
	}
	build, pack, ok := pickCUDA(rel, r.goos, r.nvidiaCards(ctx))
	if !ok {
		return fmt.Errorf("release %s has no CUDA build for this computer's card and driver", tag)
	}
	dir := r.cudaDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// What an install that was cut short left behind.
	for _, pattern := range []string{".staging-*", "download-*"} {
		old, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, p := range old {
			_ = os.RemoveAll(p)
		}
	}
	if free, err := hardware.FreeDisk(dir); err == nil && free < cudaDiskBytes {
		return fmt.Errorf("it needs %d GB of free disk space", cudaDiskBytes>>30)
	}
	staging, err := os.MkdirTemp(dir, ".staging-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	ready := filepath.Join(staging, "ready")
	if err := os.Mkdir(ready, 0o755); err != nil {
		return err
	}
	for i, a := range []assetInfo{build, pack} {
		part := filepath.Join(staging, strconv.Itoa(i))
		if err := os.Mkdir(part, 0o755); err != nil {
			return err
		}
		if err := r.fetchArchive(ctx, a, dir, part); err != nil {
			return err
		}
		if err := gatherFiles(part, ready); err != nil {
			return err
		}
	}
	server := filepath.Join(ready, serverName())
	if err := os.Chmod(server, 0o755); err != nil {
		return fmt.Errorf("%s not found after extract", serverName())
	}
	if err := os.WriteFile(filepath.Join(ready, versionFile), []byte(tag+"\n"), 0o644); err != nil {
		return err
	}

	r.installMu.Lock()
	defer r.installMu.Unlock()
	dest := filepath.Join(dir, tag)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.Rename(ready, dest); err != nil {
		return err
	}
	r.removeOldCUDA(tag)
	return nil
}

// removeOldCUDA deletes the CUDA releases other than keep that no model is
// running on; the next install gets the rest.
func (r *Runtime) removeOldCUDA(keep string) {
	r.ensureSupervisor()
	inUse := map[string]bool{}
	r.sup.mu.Lock()
	for _, p := range r.sup.procs {
		if p.cmd != nil {
			inUse[filepath.Dir(p.cmd.Path)] = true
		}
	}
	r.sup.mu.Unlock()
	entries, _ := os.ReadDir(r.cudaDir())
	for _, e := range entries {
		dir := filepath.Join(r.cudaDir(), e.Name())
		if _, ok := buildNumber(e.Name()); !ok || e.Name() == keep || inUse[dir] {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// gatherFiles moves every file under from, however deep an archive nests
// them, into the folder to.
func gatherFiles(from, to string) error {
	return filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Rename(path, filepath.Join(to, d.Name()))
	})
}

// cudaEnv lets the CUDA build find NVIDIA's libraries beside it. Windows
// looks there by itself.
func cudaEnv(goos, dir string) []string {
	if goos != "linux" {
		return nil
	}
	path := dir
	if old := os.Getenv("LD_LIBRARY_PATH"); old != "" {
		path += ":" + old
	}
	return []string{"LD_LIBRARY_PATH=" + path}
}
