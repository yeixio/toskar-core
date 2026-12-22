package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A Reolink camera with an address of its own, beside the connection's
// camera or hub (#1476). Each is kept with the connection's stored values,
// and its devices have its ID after the @: camera@c1, and person@c1.4 for
// channel 4 when it's a hub too.

// reolinkMore and reolinkMoreLast are where the connection keeps them: the
// cameras, and the last ID given. An ID isn't given twice, so an automation
// for a camera that was removed never looks through another one.
const (
	reolinkMore     = "more"
	reolinkMoreLast = "more_last"
)

// maxMoreCameras is how many cameras or hubs a connection has beside its own.
const maxMoreCameras = 15

type reolinkExtra struct {
	ID      string     `json:"id"`
	Account string     `json:"account"`
	Error   string     `json:"error,omitempty"`
	Cred    Credential `json:"values"`
}

// CameraConnection is a camera beside the connection's own, as the app
// shows it: never its password.
type CameraConnection struct {
	ID      string            `json:"id"`
	Account string            `json:"account"`
	Error   string            `json:"error,omitempty"`
	Values  map[string]string `json:"values"`
}

func reolinkExtras(cred Credential) []reolinkExtra {
	var out []reolinkExtra
	if cred[reolinkMore] != "" {
		_ = json.Unmarshal([]byte(cred[reolinkMore]), &out)
	}
	return out
}

func setReolinkExtras(cred Credential, extras []reolinkExtra) error {
	if len(extras) == 0 {
		delete(cred, reolinkMore)
		return nil
	}
	raw, err := json.Marshal(extras)
	if err != nil {
		return err
	}
	cred[reolinkMore] = string(raw)
	return nil
}

// reolinkConnection is the connection a device's camera is reached by, and
// the ID in front of its channel: none for the connection's own.
func reolinkConnection(cred Credential, suffix string) (own Credential, id, channel string, err error) {
	if !strings.HasPrefix(suffix, "c") {
		return cred, "", suffix, nil
	}
	id, channel, _ = strings.Cut(suffix, ".")
	for _, e := range reolinkExtras(cred) {
		if e.ID == id {
			return e.Cred, id, channel, nil
		}
	}
	return nil, id, channel, errReolinkCameraGone
}

var errReolinkCameraGone = errors.New("that camera was removed from Settings › Tools")

// reolinkConnections are every connection: the own one first, with no ID.
func reolinkConnections(cred Credential) []reolinkExtra {
	return append([]reolinkExtra{{Cred: cred}}, reolinkExtras(cred)...)
}

// AddCamera connects another Reolink camera or hub beside the first, or,
// with an ID, changes one. A blank password keeps the stored one.
func (m *Manager) AddCamera(ctx context.Context, id string, values map[string]string) (Status, error) {
	s, err := m.service("reolink")
	if err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cred, err := m.credential("reolink")
	if err != nil {
		return Status{}, fmt.Errorf("%s is not connected", s.Name())
	}
	extras := reolinkExtras(cred)
	at := len(extras)
	var old Credential
	if id != "" {
		for at = range extras {
			if extras[at].ID == id {
				old = extras[at].Cred
				break
			}
		}
		if old == nil {
			return Status{}, errReolinkCameraGone
		}
	} else if len(extras) >= maxMoreCameras {
		return Status{}, fmt.Errorf("Toskar connects %d more cameras at most", maxMoreCameras) //nolint:staticcheck // starts with the product's name
	}
	next, err := fieldValues(s, values, old)
	if err != nil {
		return Status{}, err
	}
	account, err := s.Check(ctx, m.client, next)
	if err != nil {
		return Status{}, fmt.Errorf("could not connect to %s: %w", s.Name(), sanitizeErr(err, secretsOnly(s, next)))
	}
	for _, c := range reolinkConnections(cred) {
		if (id == "" || c.ID != id) && c.Cred["url"] == next["url"] {
			return Status{}, errors.New("that address is connected already. A hub's other cameras are found by themselves")
		}
	}
	if id == "" {
		last, _ := strconv.Atoi(cred[reolinkMoreLast])
		last++
		cred[reolinkMoreLast] = strconv.Itoa(last)
		extras = append(extras, reolinkExtra{ID: "c" + strconv.Itoa(last)})
	}
	extras[at].Account, extras[at].Error, extras[at].Cred = account, "", next
	return m.saveExtras(ctx, s, cred, extras)
}

// RemoveCamera forgets a camera beside the connection's own.
func (m *Manager) RemoveCamera(ctx context.Context, id string) (Status, error) {
	s, err := m.service("reolink")
	if err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cred, err := m.credential("reolink")
	if err != nil {
		return Status{}, fmt.Errorf("%s is not connected", s.Name())
	}
	var kept []reolinkExtra
	for _, e := range reolinkExtras(cred) {
		if e.ID == id {
			reolinkForget(e.Cred)
			continue
		}
		kept = append(kept, e)
	}
	return m.saveExtras(ctx, s, cred, kept)
}

func (m *Manager) saveExtras(ctx context.Context, s Service, cred Credential, extras []reolinkExtra) (Status, error) {
	if err := setReolinkExtras(cred, extras); err != nil {
		return Status{}, err
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return Status{}, err
	}
	if err := m.secrets.Write(secretName(s.ID()), string(raw)); err != nil {
		return Status{}, err
	}
	return m.statusLocked(ctx, s)
}

// checkExtrasLocked asks each camera beside the connection's own whether
// it still answers, and keeps what's wrong.
func (m *Manager) checkExtrasLocked(ctx context.Context, s Service, cred Credential) error {
	extras := reolinkExtras(cred)
	if len(extras) == 0 {
		return nil
	}
	var wg sync.WaitGroup
	for i := range extras {
		wg.Go(func() {
			account, err := s.Check(ctx, m.client, extras[i].Cred)
			extras[i].Error = ""
			if err != nil {
				extras[i].Error = sanitizeErr(err, secretsOnly(s, extras[i].Cred)).Error()
				return
			}
			extras[i].Account = account
		})
	}
	wg.Wait()
	_, err := m.saveExtras(ctx, s, cred, extras)
	return err
}

// reolinkRetry is how long a camera that stopped answering is left alone
// while others are watched.
var reolinkRetry = 10 * time.Second

// reolinkWatchAll watches devices on every connection they're on, each by
// itself, so a camera that's off holds up no other. It ends when ctx does,
// or once none can be reached; the caller connects again.
func reolinkWatchAll(ctx context.Context, m *Manager, cred Credential, devices []string, onChange func(DeviceChange)) error {
	by := map[string][]string{}
	for _, d := range devices {
		_, suffix, _ := strings.Cut(d, "@")
		_, id, _, err := reolinkConnection(cred, suffix)
		if err != nil {
			continue // removed since the automation was made
		}
		by[id] = append(by[id], d)
	}
	if len(by) == 0 {
		return errReolinkCameraGone
	}
	if len(by) == 1 {
		for _, list := range by {
			return reolinkWatch(ctx, m.client, cred, list, func() {}, onChange)
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var mu sync.Mutex
	failing := map[string]bool{}
	one := func(ch DeviceChange) {
		mu.Lock()
		defer mu.Unlock()
		onChange(ch)
	}
	var wg sync.WaitGroup
	for id, list := range by {
		wg.Go(func() {
			for ctx.Err() == nil {
				err := reolinkWatch(ctx, m.client, cred, list, func() {
					mu.Lock()
					delete(failing, id)
					mu.Unlock()
				}, one)
				if ctx.Err() != nil {
					return
				}
				mu.Lock()
				failing[id] = true
				all := len(failing) == len(by)
				mu.Unlock()
				if all {
					cancel(err)
					return
				}
				select {
				case <-ctx.Done():
				case <-time.After(reolinkRetry):
				}
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
