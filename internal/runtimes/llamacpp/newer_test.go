package llamacpp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// llama.cpp says which architecture it doesn't know, as b12948 did for Qwen4.
func TestUnknownArchitecture(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "llamacpp.log")
	_ = os.WriteFile(log, []byte("load_model: loading model '/m.gguf'\n"+
		"llama_model_load: error loading model: error loading model architecture: unknown model architecture: 'qwen4exp'\n"+
		"main: exiting due to model loading error\n"), 0o600)
	if got := unknownArchitecture(log); got != "qwen4exp" {
		t.Fatalf("got %q", got)
	}
	_ = os.WriteFile(log, []byte("ggml_vulkan: out of device memory\n"), 0o600)
	if got := unknownArchitecture(log); got != "" {
		t.Fatalf("out of memory read as %q", got)
	}
	msg := (&tooOldError{arch: "qwen4exp", version: "b12900"}).Error()
	if !strings.Contains(msg, "b12900") || !strings.Contains(msg, "qwen4exp") {
		t.Fatal(msg)
	}
	msg = (&tooOldError{arch: "qwen4exp", updateErr: errors.New("offline")}).Error()
	if !strings.Contains(msg, "Runtimes page") {
		t.Fatal(msg)
	}
}

func TestNewerBuild(t *testing.T) {
	for _, tc := range []struct {
		tag, have string
		want      bool
	}{
		{"b13056", "b12900", true},
		{"b12900", "b12900", false},
		{"b12800", "b12900", false}, // a hold may pick an older one: keep what's there
		{"b13056", "2026-11-20", true},
		{"", "b12900", false},
	} {
		if got := newerBuild(tc.tag, tc.have); got != tc.want {
			t.Errorf("newerBuild(%q, %q) = %v", tc.tag, tc.have, got)
		}
	}
}

// Toskar keeps llama.cpp up to date: a newer release replaces the
// installed one, and the same release is left alone.
func TestUpdateRelease(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\necho llama-server\n")
	_ = tw.WriteHeader(&tar.Header{Name: "build/bin/llama-server", Mode: 0o755, Size: int64(len(body))})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads++
		_, _ = w.Write(archive.Bytes())
	}))
	defer srv.Close()

	r := New(t.TempDir(), t.TempDir())
	r.goos, r.goarch = "linux", "amd64"
	r.vulkan = func(context.Context) bool { return false }
	r.hold = func(context.Context) (releaseHold, error) { return releaseHold{}, nil }
	r.releases = func(context.Context) ([]ghRelease, error) {
		return []ghRelease{{Tag: "b13056", Assets: []ghAsset{{
			Name: "llama-b13056-bin-ubuntu-x64.tar.gz", BrowserDownloadURL: srv.URL + "/a.tar.gz",
		}}}}, nil
	}
	var told []string
	r.Updated = func(_ context.Context, from, to string) { told = append(told, from+">"+to) }

	// Not installed: nothing to update.
	if did, err := r.UpdateRelease(context.Background()); did || err != nil || downloads != 0 {
		t.Fatalf("not installed: %v %v, %d downloads", did, err, downloads)
	}
	dir := r.installDir()
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(r.binaryPath(), body, 0o755)
	_ = os.WriteFile(filepath.Join(dir, versionFile), []byte("b12900\n"), 0o644)

	did, err := r.UpdateRelease(context.Background())
	if !did || err != nil || readVersion(r.binaryPath()) != "b13056" {
		t.Fatalf("older install: %v %v, now %s", did, err, readVersion(r.binaryPath()))
	}
	if len(told) != 1 || told[0] != "b12900>b13056" {
		t.Fatalf("told %v", told)
	}
	if did, err := r.UpdateRelease(context.Background()); did || err != nil || downloads != 1 {
		t.Fatalf("up to date: %v %v, %d downloads", did, err, downloads)
	}

	// The update kept b12900 to go back to (#1574). A model that started
	// on it and doesn't load now brings it back, and b13056 stays off.
	if v := r.previousVersion(); v != "b12900" {
		t.Fatalf("kept %q", v)
	}
	loadErr := pluginapi.LoadFailed(errors.New("llama-server exited"))
	if r.shouldRollBack("/m/a.gguf", loadErr) {
		t.Fatal("a model that never started on b12900 isn't a reason to go back")
	}
	r.noteStarted("/m/a.gguf", "b12900")
	if r.shouldRollBack("/m/a.gguf", errors.New("no memory")) {
		t.Fatal("only a model that didn't load is")
	}
	if !r.shouldRollBack("/m/a.gguf", loadErr) {
		t.Fatal("a model that started on b12900 and doesn't load on b13056")
	}
	from, to, err := r.rollBack(context.Background())
	if err != nil || from != "b13056" || to != "b12900" || readVersion(r.binaryPath()) != "b12900" || r.heldRelease() != "b13056" {
		t.Fatalf("rolled back %s>%s: %v, now %s, held %q", from, to, err, readVersion(r.binaryPath()), r.heldRelease())
	}
	if did, err := r.UpdateRelease(context.Background()); did || err != nil || downloads != 1 {
		t.Fatalf("held release came back: %v %v, %d downloads", did, err, downloads)
	}
}
