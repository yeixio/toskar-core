package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCtlPathPrefersTheCopyNextToToskar(t *testing.T) {
	dir := t.TempDir()
	name := "toskarctl"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	ctl := filepath.Join(dir, name)
	if err := os.WriteFile(ctl, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ctlPath(filepath.Join(dir, "toskar"))
	if err != nil || got != ctl {
		t.Fatalf("ctlPath = %q, %v; want %q", got, err, ctl)
	}
}

func TestOnlyCtlCommandsAreForwarded(t *testing.T) {
	if _, forwarded := forwardToCtl([]string{"-data-dir", "/tmp/x"}); forwarded {
		t.Fatal("server flags were forwarded")
	}
	if _, forwarded := forwardToCtl(nil); forwarded {
		t.Fatal("no arguments were forwarded")
	}
}
