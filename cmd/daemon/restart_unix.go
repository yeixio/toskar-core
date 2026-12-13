//go:build !windows

package main

import (
	"os"
	"syscall"
)

// startAgain runs this program again in this process, with the same
// arguments, so a service manager or the app that started Toskar keeps it.
func startAgain() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, os.Environ())
}
