package wake

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestPacket(t *testing.T) {
	got, err := Packet("00:1a:2B:3c:4d:5e")
	if err != nil {
		t.Fatal(err)
	}
	mac := []byte{0x00, 0x1a, 0x2b, 0x3c, 0x4d, 0x5e}
	if len(got) != 102 || !bytes.Equal(got[:6], bytes.Repeat([]byte{0xff}, 6)) || !bytes.Equal(got[6:], bytes.Repeat(mac, 16)) {
		t.Fatalf("% x", got)
	}
	for _, bad := range []string{"", "nonsense", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "02:00:5e:10:00:00:00:01"} {
		if _, err := Packet(bad); err == nil {
			t.Errorf("%q made a packet", bad)
		}
	}
}

func TestSendReachesTheNetwork(t *testing.T) {
	loop := net.IPv4(127, 0, 0, 1)
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loop})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	to := route{from: loop, to: loop, port: listener.LocalAddr().(*net.UDPAddr).Port}
	// One bad address, or one network that's gone, doesn't stop the rest.
	gone := route{from: net.IPv4(192, 0, 2, 1), to: loop, port: 9}
	if err := send([]Card{{MAC: "bad"}, {MAC: "02:1a:2b:3c:4d:5e"}}, []route{gone, to}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 200)
	_ = listener.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := listener.Read(buf)
	want, _ := Packet("02:1a:2b:3c:4d:5e")
	if err != nil || !bytes.Equal(buf[:n], want) {
		t.Fatalf("% x, %v", buf[:n], err)
	}
	if err := send([]Card{{MAC: "bad"}}, []route{to}); err == nil {
		t.Error("nothing sent, and no error")
	}
	if err := send([]Card{{MAC: "02:1a:2b:3c:4d:5e"}}, nil); err == nil {
		t.Error("no network, and no error")
	}
}

func TestBroadcast(t *testing.T) {
	for cidr, want := range map[string]string{
		"192.168.1.20/24": "192.168.1.255", "10.1.2.3/8": "10.255.255.255", "172.16.5.9/22": "172.16.7.255",
		"10.0.0.1/32": "<nil>", "10.0.0.1/31": "<nil>", "fe80::1/64": "<nil>",
	} {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		if got := broadcast(n).String(); got != want {
			t.Errorf("%s: %s, want %s", cidr, got, want)
		}
	}
}

func TestVirtualName(t *testing.T) {
	for _, name := range []string{"docker0", "br-1a2b", "veth12", "tailscale0", "utun3", "vEthernet (WSL)", "awdl0"} {
		if !virtualName(name) {
			t.Errorf("%s is a program's", name)
		}
	}
	for _, name := range []string{"eth0", "enp5s0", "en0", "wlan0", "Ethernet", "Wi-Fi"} {
		if virtualName(name) {
			t.Errorf("%s is a real card", name)
		}
	}
}

func TestKeepAwakeEnds(t *testing.T) { KeepAwake()() }
