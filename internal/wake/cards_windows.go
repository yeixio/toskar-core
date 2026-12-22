package wake

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func physical(name string) bool { return !virtualName(name) }

func isWireless(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "wi-fi") || strings.Contains(name, "wifi") || strings.Contains(name, "wlan") || strings.Contains(name, "wireless")
}

// ready reads the card's "Wake on Magic Packet".
func ready(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	quoted := "'" + strings.ReplaceAll(name, "'", "''") + "'"
	out, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"[int](Get-NetAdapterPowerManagement -Name "+quoted+" -ErrorAction Stop).WakeOnMagicPacket").Output()
	if err != nil {
		return ""
	}
	// Unsupported is 0, Disabled 1, Enabled 2.
	switch strings.TrimSpace(string(out)) {
	case "2":
		return "on"
	case "0", "1":
		return "off"
	}
	return ""
}
