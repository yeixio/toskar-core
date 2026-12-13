//go:build windows

package main

import (
	"os"
	"os/exec"
)

// startAgain starts this program again with the same arguments; this one
// then exits. Windows can't replace a running program in place.
func startAgain() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
