package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Connecting a phone (#216): the computer shows a 6-digit code, and the
// phone sends it with its name to get a key of its own, limited to what the
// phone uses. Only the code's hash is kept, in memory: a code lives ten
// minutes, so a restart may as well end it.

const (
	deviceCodeTTL = 10 * time.Minute
	// maxDeviceMisses wrong codes cancel the code being shown; the computer
	// then shows a new one.
	maxDeviceMisses = 5
	// maxDeviceTriesPerAddress attempts from one address in
	// deviceTryWindow are allowed, right or wrong.
	maxDeviceTriesPerAddress = 10
	deviceTryWindow          = 10 * time.Minute
	maxDeviceNameRunes       = 60
)

// Errors the pairing endpoint returns, with stable codes for the phone.
var (
	ErrNoDeviceCode      = contracts.NewError("PAIRING_NOT_STARTED", nil, errors.New("this computer isn't showing a code; choose Connect a device on it first"))
	ErrWrongDeviceCode   = contracts.NewError("PAIRING_WRONG_CODE", nil, errors.New("that code isn't the one this computer shows"))
	ErrDeviceCodeExpired = contracts.NewError("PAIRING_EXPIRED", nil, errors.New("the code has expired; choose Connect a device on the computer again"))
	ErrDeviceThrottled   = contracts.NewError("PAIRING_THROTTLED", nil, errors.New("too many tries; wait a few minutes, then try again"))
	ErrNotLocalNetwork   = contracts.NewError("PAIRING_NOT_LOCAL", nil, errors.New("a device can connect only from this computer's local network"))
)

// DevicePairing is the code being shown, and what became of it.
type DevicePairing struct {
	// Code is the 6 digits, returned only when the code is made.
	Code      string    `json:"code,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	// State is waiting, connected, expired, or cancelled.
	State string `json:"state"`
	// Device names the phone that connected with the code.
	Device *APIKeyRecord `json:"device,omitempty"`
}

// DevicePairer makes pairing codes and exchanges them for device keys.
type DevicePairer struct {
	// CreateKey makes the phone's key; *APIKeyManager.CreateDevice.
	CreateKey func(ctx context.Context, name string) (APIKeyRecord, string, error)
	// CreateCompanion makes a watch's key, tied to its phone's (#766);
	// *APIKeyManager.CreateCompanion. Without it, CreateKey is used.
	CreateCompanion func(ctx context.Context, name, parentID string) (APIKeyRecord, string, error)
	// Companions lists a device's companions' keys; *APIKeyManager.Companions.
	Companions func(ctx context.Context, parentID string) ([]string, error)
	// SetPermissions gives an editor's key raw access (#960);
	// *APIKeyManager.SetPermissions. Without it, no key gets raw access.
	SetPermissions func(ctx context.Context, id string, p APIKeyPermissions) (APIKeyRecord, error)
	// Now is the clock; tests replace it.
	Now func() time.Time

	mu      sync.Mutex
	hash    [32]byte
	expires time.Time
	misses  int
	state   string
	device  *APIKeyRecord
	tries   map[string][]time.Time
	// starter is who showed the code: the phone's key is theirs (#206).
	starter Person
}

func (p *DevicePairer) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Start shows a new code, replacing any other.
func (p *DevicePairer) Start() (DevicePairing, error) {
	return p.StartFor(Person{ID: OwnerID, Name: "Owner", Role: RoleOwner})
}

// StartFor shows a new code for person, whose the phone's key will be.
func (p *DevicePairer) StartFor(person Person) (DevicePairing, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return DevicePairing{}, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hash = sha256.Sum256([]byte(code))
	p.expires = p.now().Add(deviceCodeTTL)
	p.misses, p.state, p.device, p.starter = 0, "waiting", nil, person
	return DevicePairing{Code: code, ExpiresAt: p.expires, State: p.state}, nil
}

// Status is the code's state: waiting, connected, expired, cancelled, or
// "" when none was made.
func (p *DevicePairer) Status() DevicePairing {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "waiting" && !p.now().Before(p.expires) {
		p.state = "expired"
	}
	return DevicePairing{ExpiresAt: p.expires, State: p.state, Device: p.device}
}

// Cancel stops showing the code.
func (p *DevicePairer) Cancel() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "waiting" {
		p.state = "cancelled"
	}
}

// StatusFor is the code's state for the person who showed it; anyone
// else sees none (#206).
func (p *DevicePairer) StatusFor(person string) DevicePairing {
	p.mu.Lock()
	starter := p.starter.ID
	p.mu.Unlock()
	if starter != person {
		return DevicePairing{}
	}
	return p.Status()
}

// CancelFor stops showing the code, when person showed it.
func (p *DevicePairer) CancelFor(person string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "waiting" && p.starter.ID == person {
		p.state = "cancelled"
	}
}

// Pair exchanges a code for a key named after the phone. address is where
// the request came from, for the per-address limit.
func (p *DevicePairer) Pair(ctx context.Context, code, deviceName, address string) (APIKeyRecord, string, error) {
	return p.PairWith(ctx, code, deviceName, address, false)
}

// PairWith is Pair for a device that may ask for raw access, such as an
// editor whose coding agent drives a model itself (#960): the key gets it
// when the person who showed the code is an Admin or the Owner, who could
// give it in API Access anyway, and not otherwise.
func (p *DevicePairer) PairWith(ctx context.Context, code, deviceName, address string, raw bool) (APIKeyRecord, string, error) {
	code = strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, code)
	name := CleanDeviceName(deviceName)

	p.mu.Lock()
	now := p.now()
	if !p.allowTry(address, now) {
		p.mu.Unlock()
		return APIKeyRecord{}, "", ErrDeviceThrottled
	}
	switch {
	case p.state != "waiting":
		p.mu.Unlock()
		if p.state == "expired" {
			return APIKeyRecord{}, "", ErrDeviceCodeExpired
		}
		return APIKeyRecord{}, "", ErrNoDeviceCode
	case !now.Before(p.expires):
		p.state = "expired"
		p.mu.Unlock()
		return APIKeyRecord{}, "", ErrDeviceCodeExpired
	}
	got := sha256.Sum256([]byte(code))
	if len(code) != 6 || subtle.ConstantTimeCompare(got[:], p.hash[:]) != 1 {
		p.misses++
		if p.misses >= maxDeviceMisses {
			p.state = "cancelled"
		}
		p.mu.Unlock()
		return APIKeyRecord{}, "", ErrWrongDeviceCode
	}
	// Single use: the code is spent before the key is made.
	p.state = "connecting"
	starter := p.starter
	p.mu.Unlock()

	rec, secret, err := p.CreateKey(AsPerson(ctx, starter), name)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.state = "cancelled"
		return APIKeyRecord{}, "", err
	}
	if raw && (starter.Role == RoleOwner || starter.Role == RoleAdmin) && p.SetPermissions != nil {
		perms := rec.Permissions
		perms.Raw = true
		// The key works without raw access, so a failure here leaves it
		// connected; the answer's permissions say which it has.
		if withRaw, err := p.SetPermissions(AsPerson(ctx, starter), rec.ID, perms); err == nil {
			rec = withRaw
		}
	}
	p.state, p.device = "connected", &rec
	return rec, secret, nil
}

// allowTry counts an attempt from address; false once it has made too many.
func (p *DevicePairer) allowTry(address string, now time.Time) bool {
	if p.tries == nil {
		p.tries = map[string][]time.Time{}
	}
	var recent []time.Time
	for _, t := range p.tries[address] {
		if now.Sub(t) < deviceTryWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) >= maxDeviceTriesPerAddress {
		p.tries[address] = recent
		return false
	}
	p.tries[address] = append(recent, now)
	return true
}

// CleanDeviceName is a phone's name as a key's name: printable, trimmed, and
// at most 60 characters; "Device" when it gives none.
func CleanDeviceName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > maxDeviceNameRunes {
		name = string(r[:maxDeviceNameRunes])
	}
	if name == "" {
		name = "Device"
	}
	return name
}

// FromLocalNetwork reports whether a request comes from this computer or a
// private address on its network: 10/8, 172.16/12, 192.168/16, 100.64/10
// (carrier-grade and Tailscale), link-local, or IPv6 unique-local. A request
// through a proxy isn't, since the proxy's address says nothing about the
// caller, as in FromThisComputer.
func FromLocalNetwork(r *http.Request) bool {
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Real-IP"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || cgnat.Contains(addr)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// deviceRoutes are what a phone's key may reach: chat, its conversations,
// the live events, answering a tool's question, and the lists the phone
// reads. Its Activity tab reads automations and notifications, runs or
// pauses an automation, and opens a result in chat; its Settings manage
// the computer's memories and personalization and show what left the
// computer; its share sheet saves a page or file to Knowledge
// (yeixio/toskar-apps#23). The person's role still applies, so a Member's
// phone can't read what left the computer or add knowledge. Everything
// else, such as API keys, settings changes, models, computers, editing
// automations, and files on disk, needs a key made in API Access.
var deviceRoutes = map[string]bool{
	// One's own private items (#453); deleting them all is the browser's.
	"GET /api/v1/private":               true,
	"PUT /api/v1/private/passphrase":    true,
	"DELETE /api/v1/private/passphrase": true,
	"POST /api/v1/private/unlock":       true,
	"POST /api/v1/private/lock":         true,
	"GET /api/v1/private/items":         true,
	"POST /api/v1/private/items":        true,
	"POST /api/v1/private/items/delete": true,
	"GET /api/v1/private/items/{id}":    true,
	"PUT /api/v1/private/items/{id}":    true,
	"DELETE /api/v1/private/items/{id}": true,
	// Push to the app (#460): the device's own registration.
	"GET /api/v1/me/push":             true,
	"PUT /api/v1/me/push":             true,
	"DELETE /api/v1/me/push":          true,
	"GET /api/v1/remote-access/route": true,
	// The device token alone, from anywhere, so a device away from home
	// keeps finding the computer after it renews (yeixio/toskar-apps#451).
	"GET /api/v1/remote-access/device-token": true,
	"PUT /api/v1/remote-access/relay-token":  true,
	// Whether devices away from home reach the computer, and Check now,
	// for an Admin's phone (#546); a Member's gets ROLE_REQUIRED.
	"GET /api/v1/remote-access":        true,
	"POST /api/v1/remote-access/check": true,
	"GET /api/v1/health":               true,
	// The certificate that replaces one naming the computer (#1263).
	"GET /api/v1/tls/next": true,
	"GET /api/v1/version":  true,
	// A watch going along with the phone gets a key of its own
	// (yeixio/toskar-apps#213).
	"POST /api/v1/me/devices": true,
	// One's own thinking sound and avatar, for voice mode and the car
	// (#1484, #1477, yeixio/toskar-apps#547).
	"GET /api/v1/me/thinking-sound":           true,
	"GET /api/v1/me/avatar":                   true,
	"GET /api/v1/me/avatar/car":               true,
	"DELETE /api/v1/me/device":                true,
	"GET /api/v1/settings":                    true,
	"GET /api/v1/profiles":                    true,
	"GET /api/v1/models":                      true,
	"GET /api/v1/models/running":              true,
	"GET /api/v1/nodes":                       true,
	"POST /api/v1/nodes/{id}/wake":            true,
	"GET /api/v1/events":                      true,
	"POST /api/v1/chat":                       true,
	"POST /api/v1/models/warm":                true,
	"POST /api/v1/chat/stop":                  true,
	"POST /api/v1/tools/decide":               true,
	"GET /api/v1/conversations":               true,
	"POST /api/v1/conversations":              true,
	"PATCH /api/v1/conversations/{id}":        true,
	"DELETE /api/v1/conversations/{id}":       true,
	"POST /api/v1/conversations/delete":       true,
	"GET /api/v1/conversations/{id}/messages": true,
	// An answer started on another device, followed on this one.
	"GET /api/v1/conversations/{id}/turn": true,
	// The person's projects, to list them and their chats and start a chat
	// in one (#1136); changing a project is on the computer.
	"GET /api/v1/projects":      true,
	"GET /api/v1/projects/{id}": true,
	// The shared lists, such as the shopping list (#1364); making and
	// deleting one is on the computer.
	"GET /api/v1/lists":                      true,
	"POST /api/v1/lists/{id}/items":          true,
	"PATCH /api/v1/lists/{id}/items/{item}":  true,
	"DELETE /api/v1/lists/{id}/items/{item}": true,
	"DELETE /api/v1/lists/{id}/done":         true,
	// One's own notes: recording, reading, and asking about them.
	"GET /api/v1/notes":                   true,
	"POST /api/v1/notes":                  true,
	"GET /api/v1/notes/{id}":              true,
	"PATCH /api/v1/notes/{id}":            true,
	"DELETE /api/v1/notes/{id}":           true,
	"POST /api/v1/notes/{id}/recording":   true,
	"DELETE /api/v1/notes/{id}/recording": true,
	"POST /api/v1/notes/{id}/summarize":   true,
	"POST /api/v1/notes/{id}/chat":        true,
	// Swarms (#1135): start a question swarm, and read and stop its lanes;
	// deleting one is on the computer. The person's role still applies.
	"GET /api/v1/swarms":            true,
	"POST /api/v1/swarms":           true,
	"GET /api/v1/swarms/{id}":       true,
	"POST /api/v1/swarms/{id}/stop": true,
	// Auto-compact, for the phone's computer chats (#342).
	"GET /api/v1/conversations/{id}/summary":       true,
	"PUT /api/v1/conversations/{id}/summary":       true,
	"POST /api/v1/conversations/{id}/compact":      true,
	"POST /api/v1/conversations/{id}/from-summary": true,
	"GET /api/v1/artifacts/{id}":                   true,
	"GET /api/v1/artifacts/{id}/content":           true,
	// Attaching a photo, file, or recording to a chat, and taking one off
	// before it's sent (yeixio/toskar-apps#155).
	"POST /api/v1/artifacts":        true,
	"DELETE /api/v1/artifacts/{id}": true,
	// Speaking a message: the recording, attached above, as text (#155).
	"POST /api/v1/speech/transcribe": true,
	// An answer read in the computer's voice, a sentence at a time, on the
	// phone, the car, and the TV (#795).
	"POST /api/v1/speech/say": true,
	// Live voice mode (#795).
	"GET /api/v1/voice/realtime": true,
	// A watch's tap-to-talk turn (#1509).
	"POST /api/v1/voice/turn": true,
	// A setup offer in a chat (yeixio/toskar-apps#198): set up what the
	// request needed, follow it, or stop it. Admins only, by role, as on
	// the computer; a Member's phone gets ROLE_REQUIRED.
	"GET /api/v1/images/setup":         true,
	"POST /api/v1/images/setup":        true,
	"DELETE /api/v1/images/setup":      true,
	"GET /api/v1/video/setup":          true,
	"POST /api/v1/video/setup":         true,
	"DELETE /api/v1/video/setup":       true,
	"POST /api/v1/models/{id}/install": true,

	"GET /api/v1/automations":                          true,
	"GET /api/v1/automations/{id}":                     true,
	"GET /api/v1/automations/{id}/runs":                true,
	"DELETE /api/v1/automations/{id}/runs":             true,
	"DELETE /api/v1/automations/{id}/runs/{run_id}":    true,
	"POST /api/v1/automations/{id}/run":                true,
	"POST /api/v1/automations/{id}/pause":              true,
	"POST /api/v1/automations/{id}/resume":             true,
	"POST /api/v1/automations/{id}/runs/{run_id}/chat": true,
	// The automation an answer drafted, made as it was drafted: a phone
	// can't make any other.
	"POST /api/v1/conversations/{id}/automation-drafts/{draft_id}": true,
	"GET /api/v1/notifications":                                    true,
	"GET /api/v1/notifications/{id}":                               true,
	"POST /api/v1/notifications/read":                              true,
	"POST /api/v1/notifications/{id}/dismiss":                      true,
	"GET /api/v1/memory":                                           true,
	"PATCH /api/v1/memory/{id}":                                    true,
	"DELETE /api/v1/memory/{id}":                                   true,
	"GET /api/v1/personalization":                                  true,
	"PUT /api/v1/personalization":                                  true,
	"GET /api/v1/egress":                                           true,
	// Report this on a phone, tablet, or TV (#588): the computer's part of
	// a report, and sending it through the computer, so an Admin's switch
	// and What left this computer cover it too.
	"GET /api/v1/diagnostics/report":  true,
	"POST /api/v1/diagnostics/report": true,
	"GET /api/v1/privacy":             true,
	"POST /api/v1/knowledge/sources":  true,
}

// DeviceMayReach reports whether a phone's key may make a request, by its
// method and route template, such as "GET /api/v1/conversations/{id}".
func DeviceMayReach(method, route string) bool {
	return deviceRoutes[strings.ToUpper(method)+" "+route]
}
