package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/speech"
)

// settingKittenVersion is the kittenml version an update moved Kitten to,
// or "" for the one this Toskar was built with (#1574).
const settingKittenVersion = "kitten_version"

// kittenReleasesURL is where kittenml's newest release is read.
var kittenReleasesURL = "https://pypi.org/pypi/kittenml/json"

// loadKittenVersion puts the saved kittenml version in use.
func (a *App) loadKittenVersion(ctx context.Context) {
	if a.Settings == nil {
		return
	}
	if v, ok, err := a.Settings.Get(ctx, settingKittenVersion); err == nil && ok && newerVersion(v, speech.KittenPinned()) {
		speech.SetKittenVersion(v)
	}
}

// latestKitten is kittenml's newest release on PyPI.
func latestKitten(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, kittenReleasesURL, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("PyPI answered %s", res.Status)
	}
	var body struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", err
	}
	return strings.TrimSpace(body.Info.Version), nil
}

// newerVersion reports whether a is a release after b, comparing dotted
// numbers. A version with anything else in it, such as 1.0rc1, is never
// newer: pre-releases aren't installed on their own.
func newerVersion(a, b string) bool {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func versionParts(v string) ([]int, bool) {
	if v == "" {
		return nil, false
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// kittenUpdatable reports whether Toskar can update Kitten by itself.
func (a *App) kittenUpdatable() bool {
	if a.python == nil || a.voiceWorker == nil {
		return false
	}
	st := a.python.Status(speech.KittenSpec())
	return st.Installed && !st.Bundled
}

// updateKitten moves Kitten to kittenml's newest release when it reads a
// test sentence, and says whether it did.
func (a *App) updateKitten(ctx context.Context) (bool, error) {
	if !a.kittenUpdatable() {
		return false, nil
	}
	latest, err := latestKitten(ctx)
	if err != nil {
		return false, err
	}
	if !newerVersion(latest, speech.KittenVersion()) {
		return false, nil
	}
	if err := a.voiceWorker.UpdateKitten(ctx, latest); err != nil {
		return false, err
	}
	if a.Settings != nil {
		if err := a.Settings.Set(context.WithoutCancel(ctx), settingKittenVersion, latest); err != nil {
			return true, err
		}
	}
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "kitten updated", "version", latest)
	}
	return true, nil
}
