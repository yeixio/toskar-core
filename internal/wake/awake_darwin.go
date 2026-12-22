package wake

import (
	"os"
	"os/exec"
	"strconv"
)

// KeepAwake stops the computer sleeping while this program runs. A long run is
// usually left alone, and a sleeping computer takes the model with it.
func KeepAwake() func() {
	cmd := exec.Command("caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}
	}
	return func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
}
