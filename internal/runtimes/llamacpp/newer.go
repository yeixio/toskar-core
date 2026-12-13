package llamacpp

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// unknownArch is how llama.cpp says a model file is newer than it: its
// architecture, such as qwen4exp, isn't one this build knows.
var unknownArch = regexp.MustCompile(`unknown model architecture: '([^']+)'`)

// unknownArchitecture is the architecture a llama-server log says it
// couldn't read, or empty.
func unknownArchitecture(logPath string) string {
	if m := unknownArch.FindStringSubmatch(tailFile(logPath, 64<<10)); m != nil {
		return m[1]
	}
	return ""
}

// tooOldError is a model that needs a newer llama.cpp than the one installed.
type tooOldError struct {
	arch, version string
	// updateErr is why llama.cpp couldn't be updated for it, if it couldn't.
	updateErr error
}

func (e *tooOldError) Error() string {
	have := "This llama.cpp"
	if e.version != "" {
		have = "llama.cpp " + e.version
	}
	msg := fmt.Sprintf("%s can't read this model yet: it doesn't know the %s architecture, which is newer.", have, e.arch)
	if e.updateErr != nil {
		return msg + " Toskar couldn't update llama.cpp (" + e.updateErr.Error() + "). Install llama.cpp again from the Runtimes page."
	}
	return msg + " No newer llama.cpp release that Toskar installs knows it yet; try again in a few days."
}

// updateFor installs a newer llama.cpp for a model the installed one can't
// read, and reports whether it did.
func (r *Runtime) updateFor(ctx context.Context, _ *tooOldError) (bool, error) {
	return r.UpdateRelease(ctx)
}

// UpdateRelease installs the newest llama.cpp release Toskar may use (the
// canary's hold, hold.go, keeps back one that answers worse) when it's newer
// than the installed one, and reports whether it did. Toskar keeps llama.cpp
// up to date this way, as it would any dependency: new models need new
// releases. A build that ships its own llama-server, like the Mac App
// Store's, is left as it is, and so is a computer without llama.cpp.
//
// Models that are running keep the build they started with. On Windows a
// running llama-server's files can't be replaced, so it waits until none is.
func (r *Runtime) UpdateRelease(ctx context.Context) (bool, error) {
	if bundledLlamaServer() != "" || !r.Installed() {
		return false, nil
	}
	have := readVersion(r.binaryPath())
	asset, err := r.chooseAsset(ctx)
	if err != nil {
		return false, err
	}
	// A release that broke a model here stays off until a newer one (#1574).
	if !newerBuild(asset.Tag, have) || asset.Tag == r.heldRelease() {
		return false, nil
	}
	did, err := r.install(ctx, r.goos == "windows", true)
	if did && r.Updated != nil {
		r.Updated(ctx, have, asset.Tag)
	}
	return did, err
}

// newerBuild reports whether release tag, such as b13056, is newer than
// have: a release tag, or the date of a build installed before Toskar kept
// its tag, which is then counted as older.
func newerBuild(tag, have string) bool {
	n, ok := buildNumber(tag)
	if !ok {
		return false
	}
	h, ok := buildNumber(have)
	return !ok || n > h
}

func buildNumber(tag string) (int, bool) {
	rest, ok := strings.CutPrefix(tag, "b")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil
}
