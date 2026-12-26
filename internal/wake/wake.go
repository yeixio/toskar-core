// Package wake wakes a sleeping computer on the local network (Wake-on-LAN,
// #1362), says whether this one can be woken, and keeps it awake while it
// works for another.
package wake

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// Card is a network card a computer can be woken through.
type Card struct {
	MAC   string `json:"mac"`
	Wired bool   `json:"wired"`
	// Ready is "on" when the card is set to wake the computer, "off" when
	// it isn't, and "" when the system doesn't say.
	Ready string `json:"ready,omitempty"`
}

// maxCards bounds a computer's cards: a real one has one or two.
const maxCards = 4

// port is where wake packets go. The sleeping card looks for the packet's
// content, whatever the port; 9 (discard) is the custom.
const port = 9

// Packet is the magic packet for mac: six 0xFF bytes, then the address
// sixteen times.
func Packet(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return nil, err
	}
	if len(hw) != 6 || !usable(hw) {
		return nil, fmt.Errorf("%s isn't a network card's address", mac)
	}
	return append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(hw, 16)...), nil
}

// usable leaves out the empty address, and broadcast and multicast ones.
func usable(hw net.HardwareAddr) bool {
	return hw[0]&1 == 0 && !bytes.Equal(hw, make([]byte, 6))
}

// Send broadcasts a wake packet for each card on every local network this
// computer is on. It fails only when none could be sent.
func Send(cards []Card) error {
	if err := outbound.Program(); err != nil {
		return err
	}
	return send(cards, broadcasts())
}

// route is a network to broadcast on, from this computer's address there.
type route struct {
	from, to net.IP
	port     int
}

func send(cards []Card, routes []route) error {
	var last error
	sent := 0
	for _, r := range routes {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: r.from})
		if err != nil {
			last = err
			continue
		}
		for _, c := range cards {
			packet, err := Packet(c.MAC)
			if err != nil {
				last = err
				continue
			}
			if _, err := conn.WriteToUDP(packet, &net.UDPAddr{IP: r.to, Port: r.port}); err != nil {
				last = err
				continue
			}
			sent++
		}
		_ = conn.Close()
	}
	if sent > 0 {
		return nil
	}
	if last == nil {
		last = errors.New("no local network to send on")
	}
	return fmt.Errorf("send a wake packet: %w", last)
}

// broadcasts are the local IPv4 networks this computer is on.
func broadcasts() []route {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []route
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if to := broadcast(n); to != nil {
					out = append(out, route{from: n.IP.To4(), to: to, port: port})
				}
			}
		}
	}
	return out
}

// broadcast is the address that reaches every computer on n, or nil for
// one without: IPv6, or a link between two.
func broadcast(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	if ip == nil || len(n.Mask) < 4 {
		return nil
	}
	mask := n.Mask[len(n.Mask)-4:]
	if ones, bits := net.IPMask(mask).Size(); bits != 32 || ones > 30 {
		return nil
	}
	out := make(net.IP, 4)
	for i := range out {
		out[i] = ip[i] | ^mask[i]
	}
	return out
}

// Cards are this computer's network cards with a local address, those on a
// cable first.
func Cards() []Card {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var wired, wireless []Card
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || len(i.HardwareAddr) != 6 || !usable(i.HardwareAddr) || !physical(i.Name) || !onLocalNetwork(i) {
			continue
		}
		c := Card{MAC: i.HardwareAddr.String(), Wired: !isWireless(i.Name)}
		c.Ready = ready(i.Name)
		if c.Wired {
			wired = append(wired, c)
		} else {
			wireless = append(wireless, c)
		}
	}
	out := append(wired, wireless...)
	return out[:min(len(out), maxCards)]
}

func onLocalNetwork(i net.Interface) bool {
	addrs, err := i.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return true
		}
	}
	return false
}

// virtualNames start the names of cards that a program made.
var virtualNames = []string{"docker", "br-", "veth", "virbr", "vmnet", "vbox", "tailscale", "utun", "tun", "tap", "wg", "zt", "awdl", "llw", "anpi", "ap", "vethernet", "bridge"}

func virtualName(name string) bool {
	name = strings.ToLower(name)
	for _, v := range virtualNames {
		if strings.HasPrefix(name, v) {
			return true
		}
	}
	return false
}
