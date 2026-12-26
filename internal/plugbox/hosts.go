// Package plugbox keeps a plugin's program apart from the rest of the
// computer (#587, docs/plugins.md). It sees its own folders and the ones the
// person chose, and has no network but a proxy here, which lets through the
// addresses it was granted and refuses the rest.
package plugbox

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// Host is an address a plugin may reach.
type Host struct {
	// Name is a host, *.example.com for the ones under it, or * for any
	// site on the internet.
	Name string `json:"name"`
	// Port is 0 when none was given: any port for one the person typed, and
	// the web's two for one a plugin asked for.
	Port int `json:"port,omitempty"`
	// Typed is set when a person gave the address, rather than the plugin.
	Typed bool `json:"typed,omitempty"`
}

func (h Host) String() string {
	if h.Port == 0 {
		return h.Name
	}
	return net.JoinHostPort(h.Name, strconv.Itoa(h.Port))
}

// ParseHost reads an address as a manifest or a person writes it: a name, one
// with a port, or a web address, which is taken for its host and port.
func ParseHost(raw string, typed bool) (Host, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "*" {
		return Host{Name: "*", Typed: typed}, nil
	}
	bad := fmt.Errorf("%q isn't an address: write a name such as api.example.com, *.example.com, or 192.168.1.20:8080", raw)
	if _, err := netip.ParsePrefix(s); err == nil {
		return Host{}, bad
	}
	h := Host{Typed: typed}
	port := ""
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return Host{}, bad
		}
		s, port = u.Hostname(), u.Port()
		if port == "" {
			port = map[string]string{"https": "443", "wss": "443", "http": "80", "ws": "80"}[u.Scheme]
		}
	} else {
		s, _, _ = strings.Cut(s, "/")
		if name, p, err := net.SplitHostPort(s); err == nil {
			s, port = name, p
		}
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return Host{}, bad
		}
		h.Port = n
	}
	under, wild := strings.CutPrefix(s, "*.")
	name, err := outbound.Normalize(under)
	if err != nil || strings.Contains(name, "/") || wild && !strings.Contains(name, ".") {
		return Host{}, bad
	}
	if h.Name = name; wild {
		h.Name = "*." + name
	}
	return h, nil
}

func (h Host) matches(host string, port int) bool {
	switch {
	case h.Name == "*":
		return true
	case strings.HasPrefix(h.Name, "*."):
		if !strings.HasSuffix(host, h.Name[1:]) {
			return false
		}
	case h.Name != host:
		return false
	}
	if h.Port != 0 {
		return h.Port == port
	}
	return h.Typed || port == 80 || port == 443
}

// May reports whether these hosts let a plugin reach an address.
func May(hosts []Host, host string, port int) bool {
	return reaches(hosts, host, port) != reachNone
}

// HomeName is a name only a home or office network has.
func HomeName(name string) bool { return homeName(name) }

// reach is how close to home a granted address may lead.
type reach int

const (
	reachNone reach = iota
	// reachPublic is the internet only. A name a plugin asked for could
	// lead to a home network, so where it leads is checked.
	reachPublic
	// reachNetwork is also the networks this computer is on.
	reachNetwork
	// reachThis is also this computer.
	reachThis
)

// reaches says how far an address goes for a plugin with these hosts.
func reaches(hosts []Host, host string, port int) reach {
	best := reachNone
	for _, h := range hosts {
		if !h.matches(host, port) {
			continue
		}
		r := reachPublic
		_, err := netip.ParseAddr(h.Name)
		switch {
		case err == nil || h.Name == "localhost":
			// Asked for by its address, so the person saw what it is.
			r = reachThis
		case h.Name != "*" && (h.Typed || homeName(h.Name)):
			r = reachNetwork
		}
		best = max(best, r)
	}
	return best
}

// homeName is a name only a home or office network has.
func homeName(name string) bool {
	if !strings.Contains(name, ".") {
		return true
	}
	for _, end := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

var (
	sharedNet = netip.MustParsePrefix("100.64.0.0/10")
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	thisNet   = netip.MustParsePrefix("0.0.0.0/8")
)

// needs is how far an address has to be let to be reached.
func needs(a netip.Addr) reach {
	a = a.Unmap().WithZone("")
	switch {
	case a.IsLinkLocalUnicast(), thisNet.Contains(a), outbound.Local(a.String()):
		// 169.254.169.254 answers with a cloud server's own keys.
		return reachThis
	case a.IsPrivate(), a.IsMulticast(), sharedNet.Contains(a), nat64.Contains(a):
		return reachNetwork
	}
	return reachPublic
}
