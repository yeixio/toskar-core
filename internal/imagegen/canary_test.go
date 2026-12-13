package imagegen

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewerRelease(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"master-957-abc1234", "master-956-1b0ba10", true}, {"master-1000-abc1234", "master-956-1b0ba10", true},
		{"master-956-1b0ba10", "master-956-1b0ba10", false}, {"master-955-abc1234", "master-956-1b0ba10", false},
		{"v1.0", "master-956-1b0ba10", false}} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestLatestReadsThisComputersBuilds(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the release below has Linux x86-64 builds")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"master-990-aaaaaaa","assets":[
			{"name":"sd-master-aaaaaaa-bin-Linux-Ubuntu-24.04-x86_64-vulkan.zip","size":10,"digest":"sha256:aa"},
			{"name":"sd-master-aaaaaaa-bin-Linux-Ubuntu-24.04-x86_64-rocm.zip","size":10,"digest":"sha256:cc"},
			{"name":"sd-master-aaaaaaa-bin-Linux-Ubuntu-24.04-x86_64.zip","size":20,"digest":"sha256:bb"}]}`))
	}))
	defer srv.Close()
	was := latestURL
	latestURL = srv.URL
	t.Cleanup(func() { latestURL = was })
	rel, err := Latest(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Name != "master-990-aaaaaaa" || len(rel.Archives) != 2 || rel.Archives[0].Build != BuildVulkan || rel.Archives[1].SHA256 != "bb" ||
		rel.Archives[1].URL() != "https://github.com/leejet/stable-diffusion.cpp/releases/download/master-990-aaaaaaa/sd-master-aaaaaaa-bin-Linux-Ubuntu-24.04-x86_64.zip" {
		t.Fatalf("release: %+v", rel)
	}
}

// A newer release that can't render is removed and the one before keeps
// drawing; one that renders replaces it (#1574).
func TestUpdateToKeepsOnlyARendererThatWorks(t *testing.T) {
	f, eng, _, _ := setupTools(t)
	t.Cleanup(func() { SetRelease("", nil) })
	broken := zipWith(t, "#!/bin/sh\necho 'error: unknown argument' >&2\nexit 1\n")
	works := zipWith(t, fakeCLI)
	f.files["broken.zip"], f.files["works.zip"] = broken, works
	ctx := context.Background()

	err := eng.UpdateTo(ctx, NewRelease{Name: "master-990-bbbbbbb", Archives: []Archive{{Name: "broken.zip", Size: int64(len(broken)), SHA256: sum(broken), Build: BuildCPU}}})
	if !errors.Is(err, ErrCanary) {
		t.Fatalf("a release that can't render: %v", err)
	}
	if ActiveRelease() != Release || f.setup.CLI() == "" {
		t.Fatalf("the pinned release stays: %s %q", ActiveRelease(), f.setup.CLI())
	}
	if _, err := os.Stat(filepath.Join(f.setup.ProgramDir, "master-990-bbbbbbb")); !os.IsNotExist(err) {
		t.Fatalf("the broken release is still there: %v", err)
	}
	if _, err := eng.Generate(ctx, Request{Prompt: "a dog"}); err != nil {
		t.Fatalf("after a failed update: %v", err)
	}

	if err := eng.UpdateTo(ctx, NewRelease{Name: "master-991-ccccccc", Archives: []Archive{{Name: "works.zip", Size: int64(len(works)), SHA256: sum(works), Build: BuildCPU}}}); err != nil {
		t.Fatal(err)
	}
	if ActiveRelease() != "master-991-ccccccc" || filepath.Base(filepath.Dir(filepath.Dir(f.setup.CLI()))) != "master-991-ccccccc" {
		t.Fatalf("the new release is in use: %s %q", ActiveRelease(), f.setup.CLI())
	}
	if _, err := os.Stat(filepath.Join(f.setup.ProgramDir, Release)); !os.IsNotExist(err) {
		t.Fatalf("the old release is still there: %v", err)
	}
	if _, err := eng.Generate(ctx, Request{Prompt: "a dog"}); err != nil {
		t.Fatalf("after the update: %v", err)
	}
}
