package wake

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

func physical(name string) bool { return strings.HasPrefix(name, "en") && !virtualName(name) }

var wifiPortRe = regexp.MustCompile(`Hardware Port: Wi-Fi\s+Device: (\S+)`)

func isWireless(name string) bool {
	m := wifiPortRe.FindStringSubmatch(output("networksetup", "-listallhardwareports"))
	return m != nil && m[1] == name
}

var wompRe = regexp.MustCompile(`(?m)^\s*womp\s+([01])`)

// ready reads System Settings' "Wake for network access".
func ready(string) string {
	m := wompRe.FindStringSubmatch(output("pmset", "-g"))
	switch {
	case m == nil:
		return ""
	case m[1] == "1":
		return "on"
	}
	return "off"
}

func output(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, name, args...).Output()
	return string(out)
}
