package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ctlCommands are toskarctl commands people also type as "toskar <command>",
// the name the packaged app puts on the PATH (#1591).
var ctlCommands = map[string]bool{"code": true}

// forwardToCtl runs "toskar code ..." as "toskarctl code ...". It reports
// false when the arguments are the server's own.
func forwardToCtl(args []string) (int, bool) {
	if len(args) == 0 || !ctlCommands[args[0]] {
		return 0, false
	}
	exe, _ := os.Executable()
	ctl, err := ctlPath(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "toskar "+args[0]+": "+err.Error())
		return 1, true
	}
	cmd := exec.Command(ctl, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), true
		}
		fmt.Fprintln(os.Stderr, "toskar "+args[0]+": "+err.Error())
		return 1, true
	}
	return 0, true
}

// ctlPath finds toskarctl next to this binary first, so the copy from the
// same release answers, and then on the PATH.
func ctlPath(exe string) (string, error) {
	name := "toskarctl"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe != "" {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		next := filepath.Join(filepath.Dir(exe), name)
		if st, err := os.Stat(next); err == nil && !st.IsDir() {
			return next, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", errors.New("toskarctl is not installed next to toskar or on the PATH; reinstall Toskar to get it")
}
