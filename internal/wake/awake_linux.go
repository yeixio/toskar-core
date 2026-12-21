package wake

import "os/exec"

// KeepAwake stops the computer sleeping while this program runs, where systemd
// can say so. A long run is usually left alone.
func KeepAwake() func() {
	cmd := exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=Toskar", "--why=Working", "sleep", "infinity")
	if cmd.Start() != nil {
		return func() {}
	}
	return func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
}
