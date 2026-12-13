package imagegen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// A newer stable-diffusion.cpp release is installed beside the one in use
// and kept only when it renders a test picture with the model set up here.
// One that doesn't is removed and the release before keeps drawing (#1574).

// NewRelease is a stable-diffusion.cpp release and this computer's builds
// of it.
type NewRelease struct {
	Name     string    `json:"name"`
	Archives []Archive `json:"archives"`
}

// ErrCanary is a newer release that didn't render the test picture.
var ErrCanary = errors.New("the newer stable-diffusion.cpp didn't render a test picture")

// latestURL is stable-diffusion.cpp's newest release on GitHub.
var latestURL = "https://api.github.com/repos/leejet/stable-diffusion.cpp/releases/latest"

// assetPatterns find each build in a release's files, by GOOS/GOARCH. The
// names carry the commit and the OS version the build was made on, which
// change from release to release.
var assetPatterns = map[string][]struct {
	re    *regexp.Regexp
	build string
}{
	"darwin/arm64": {{regexp.MustCompile(`^sd-.+-bin-Darwin-macOS-[\d.]+-arm64\.zip$`), BuildMetal}},
	"linux/amd64": {
		{regexp.MustCompile(`^sd-.+-bin-Linux-Ubuntu-[\d.]+-x86_64-vulkan\.zip$`), BuildVulkan},
		{regexp.MustCompile(`^sd-.+-bin-Linux-Ubuntu-[\d.]+-x86_64\.zip$`), BuildCPU},
	},
	"windows/amd64": {
		{regexp.MustCompile(`^sd-.+-bin-win-vulkan-x64\.zip$`), BuildVulkan},
		{regexp.MustCompile(`^sd-.+-bin-win-cpu-x64\.zip$`), BuildCPU},
	},
}

// releaseNumber reads master-956-1b0ba10 as 956.
var releaseNumber = regexp.MustCompile(`^master-(\d+)-[0-9a-f]+$`)

// Newer reports whether release a comes after b. Releases not named
// master-<n>-<commit> are never newer.
func Newer(a, b string) bool {
	ma, mb := releaseNumber.FindStringSubmatch(a), releaseNumber.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return false
	}
	return len(ma[1]) > len(mb[1]) || (len(ma[1]) == len(mb[1]) && ma[1] > mb[1])
}

// Latest reads stable-diffusion.cpp's newest release and this computer's
// builds of it, with each file's checksum from GitHub. A release missing a
// build Toskar uses here, or a checksum, isn't offered.
func Latest(ctx context.Context, client *http.Client) (NewRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return NewRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" && req.URL.Host == "api.github.com" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return NewRelease{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return NewRelease{}, fmt.Errorf("GitHub answered %s", res.Status)
	}
	var body struct {
		Tag        string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return NewRelease{}, err
	}
	if body.Prerelease {
		return NewRelease{}, errors.New("the newest release is a pre-release")
	}
	out := NewRelease{Name: body.Tag}
	for _, p := range assetPatterns[runtime.GOOS+"/"+runtime.GOARCH] {
		found := false
		for _, a := range body.Assets {
			sha, ok := strings.CutPrefix(a.Digest, "sha256:")
			if !ok || !p.re.MatchString(a.Name) {
				continue
			}
			out.Archives = append(out.Archives, Archive{Name: a.Name, Size: a.Size, SHA256: sha, Build: p.build, Release: body.Tag})
			found = true
			break
		}
		if !found {
			return NewRelease{}, fmt.Errorf("release %s has no %s build for this computer", body.Tag, p.build)
		}
	}
	if len(out.Archives) == 0 {
		return NewRelease{}, errors.New("stable-diffusion.cpp has no build for this kind of computer")
	}
	return out, nil
}

// UpdateTo installs rel beside the release in use, the same kind of build,
// renders a small test picture with it, and keeps it when that works.
// Otherwise the release before comes back and rel's program is removed.
// Pictures must be set up already.
func (e *Engine) UpdateTo(ctx context.Context, rel NewRelease) error {
	s := e.Setup
	old := ActiveRelease()
	if rel.Name == "" || rel.Name == old {
		return nil
	}
	if s.CLI() == "" || s.ActiveModel() == "" {
		return errors.New("pictures aren't set up here")
	}
	var oldBuilds []Archive
	oldBuilds = append(oldBuilds, s.archives()...)
	wantBuild := s.InstalledBuild()
	var archive Archive
	found := false
	for _, a := range rel.Archives {
		if a.Build == wantBuild {
			archive, found = a, true
		}
	}
	if !found {
		return fmt.Errorf("release %s has no %s build", rel.Name, wantBuild)
	}
	archive.Release = rel.Name
	restore := func() {
		SetRelease(old, oldBuilds)
		_ = os.RemoveAll(filepath.Join(s.ProgramDir, rel.Name))
	}
	SetRelease(rel.Name, rel.Archives)
	if err := s.installProgram(ctx, archive, func(int64) {}); err != nil {
		restore()
		return fmt.Errorf("couldn't install stable-diffusion.cpp %s: %w", rel.Name, err)
	}
	res, err := e.Generate(ctx, Request{Prompt: "a red apple on a white table", Width: 256, Height: 256, Seed: 1, Quality: "fast"})
	if err == nil && len(res.PNG) == 0 {
		err = errors.New("no picture")
	}
	if err != nil {
		restore()
		return fmt.Errorf("%w (%s, so %s stays): %v", ErrCanary, rel.Name, old, err)
	}
	_ = os.RemoveAll(filepath.Join(s.ProgramDir, old))
	if s.Changed != nil {
		s.Changed()
	}
	return nil
}
