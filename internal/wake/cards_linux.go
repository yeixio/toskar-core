package wake

import (
	"os"
	"path/filepath"
	"strings"
)

// sysNet is where the kernel lists network cards; tests set another.
var sysNet = "/sys/class/net"

// physical reports a card with a device behind it, unlike a bridge's.
func physical(name string) bool {
	_, err := os.Stat(filepath.Join(sysNet, name, "device"))
	return err == nil && !virtualName(name)
}

func isWireless(name string) bool {
	_, err := os.Stat(filepath.Join(sysNet, name, "wireless"))
	return err == nil
}

// ready reads whether the kernel lets the card wake the computer, which
// turning Wake-on-LAN on sets.
func ready(name string) string {
	raw, err := os.ReadFile(filepath.Join(sysNet, name, "device", "power", "wakeup"))
	if err != nil {
		return ""
	}
	switch strings.TrimSpace(string(raw)) {
	case "enabled":
		return "on"
	case "disabled":
		return "off"
	}
	return ""
}
