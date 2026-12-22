package wake

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxCards(t *testing.T) {
	dir := t.TempDir()
	defer func(was string) { sysNet = was }(sysNet)
	sysNet = dir
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("eth0/device/power/wakeup", "enabled\n")
	write("wlan0/device/power/wakeup", "disabled\n")
	write("wlan0/wireless/status", "")
	write("eth1/device/vendor", "")
	write("br0/address", "")
	for _, c := range []struct {
		name               string
		physical, wireless bool
		ready              string
	}{
		{"eth0", true, false, "on"}, {"wlan0", true, true, "off"}, {"eth1", true, false, ""}, {"br0", false, false, ""},
	} {
		if physical(c.name) != c.physical || isWireless(c.name) != c.wireless || ready(c.name) != c.ready {
			t.Errorf("%s: physical %v, wireless %v, ready %q", c.name, physical(c.name), isWireless(c.name), ready(c.name))
		}
	}
}
