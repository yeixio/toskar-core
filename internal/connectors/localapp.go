package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// localApp is an app someone runs on their own network and opens in a
// browser, such as Sonarr or Jellyfin (#1309): how to find it at the
// address typed, ask its API with a key, and say what went wrong.
type localApp struct {
	name, port string
	// where its API key is, in its own pages.
	where string
}

func (a localApp) unreachable() error {
	return contracts.NewError("LOCAL_APP_UNREACHABLE", map[string]any{"field": "url", "service": a.name, "port": a.port},
		fmt.Errorf("couldn't reach %s at that address. Check the address, such as 192.168.1.20:%s, and that %s is running", a.name, a.port, a.name))
}

func (a localApp) refused() error {
	return contracts.NewError("LOCAL_APP_KEY", map[string]any{"field": "key", "service": a.name, "where": a.where},
		fmt.Errorf("%s didn't accept the API key. Copy it again from its %s", a.name, a.where))
}

// another is that a different app answered, by the name it gave.
func (a localApp) another(name string) error {
	if name == "" {
		return a.unreachable()
	}
	return contracts.NewError("LOCAL_APP_OTHER", map[string]any{"field": "url", "service": a.name, "other": clip(name, 40)},
		fmt.Errorf("that's %s, not %s", clip(name, 40), a.name))
}

// addresses are where the app may be, for the address typed.
func (a localApp) addresses(raw string) ([]string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	list := []string{raw}
	if !strings.Contains(raw, "://") {
		// It may have a path of its own behind a proxy, such as nas/sonarr.
		host, _, proxied := strings.Cut(raw, "/")
		if _, _, err := net.SplitHostPort(host); err != nil && !proxied {
			list = []string{"http://" + host + ":" + a.port, "https://" + host, "http://" + host}
		} else {
			list = []string{"http://" + raw, "https://" + raw}
		}
	}
	for _, s := range list {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, a.unreachable()
		}
	}
	return list, nil
}

// find tries check at each address the one typed could mean, and leaves the
// one that worked in cred.
func (a localApp) find(cred Credential, check func() (string, error)) (string, error) {
	typed := cred["url"]
	list, err := a.addresses(typed)
	if err != nil {
		return "", err
	}
	for _, base := range list {
		cred["url"] = base
		var account string
		if account, err = check(); err == nil {
			return account, nil
		}
		// It answered, so another address wouldn't do better.
		if code, _ := contracts.ErrorCode(err); code != "LOCAL_APP_UNREACHABLE" {
			break
		}
	}
	cred["url"] = typed
	return "", err
}

// maxAppBody is the largest answer read: a library of thousands of shows
// lists every season and picture address.
const maxAppBody = 64 << 20

// call asks the app's API at u, with its key in header.
func (a localApp) call(ctx context.Context, c *http.Client, method, u string, query url.Values, header map[string]string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return a.unreachable()
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Toskar")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	// A redirect takes the key along, so only one on the same host is
	// followed, such as to the app's own base path.
	own := *c
	own.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Host != req.URL.Host || next.URL.Scheme != req.URL.Scheme || len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := own.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return a.unreachable()
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAppBody+1))
	switch {
	case err != nil:
		return a.unreachable()
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return a.refused()
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusConflict || resp.StatusCode >= 500:
		if why := appMessage(raw); why != "" {
			return fmt.Errorf("%s said: %s", a.name, clip(why, 300))
		}
		return fmt.Errorf("%s answered %d; its own log says why", a.name, resp.StatusCode)
	case resp.StatusCode >= 300:
		return a.unreachable() // something else is at that address
	case len(raw) > maxAppBody:
		return fmt.Errorf("%s's answer was over %d MB", a.name, maxAppBody>>20)
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return a.unreachable()
	}
	return nil
}

// appMessage is what an app says is wrong: a message, or the first of a
// list of what's wrong with each field.
func appMessage(raw []byte) string {
	var one struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &one) == nil && one.Message != "" {
		return one.Message
	}
	var list []struct {
		Message string `json:"errorMessage"`
	}
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		return list[0].Message
	}
	return ""
}

// newsItem is something an app did, by what an automation waits for, such
// as ready, in a line of words.
type newsItem struct{ what, line string }

// newsPlace is how far a watch has read: the newest event, and the problems
// there were.
type newsPlace struct {
	event    int
	problems []string
	at       time.Time
}

// newsReader reads what's new since place, and the place after it.
type newsReader func(place newsPlace) ([]newsItem, newsPlace, error)

// newsPoll is how often a watch asks what's new, newsHold the longest it
// keeps news while more comes, so a season's episodes start one run, and
// newsRemember how long a watch that stopped keeps its place.
var (
	newsPoll     = 35 * time.Second
	newsHold     = 2 * time.Minute
	newsRemember = 10 * time.Minute
)

// watchNews tells onChange of what service did, for the devices named,
// until ctx ends or the service stops answering. It goes on from where the
// last watch stopped, when that was just now: every service's watch starts
// again when one drops, and nothing that finished meanwhile should be lost.
func (m *Manager) watchNews(ctx context.Context, service string, devices []string, read newsReader, onChange func(DeviceChange)) error {
	keep := func(p newsPlace) {
		p.at = time.Now()
		m.newsMu.Lock()
		defer m.newsMu.Unlock()
		if m.newsPlaces == nil {
			m.newsPlaces = map[string]newsPlace{}
		}
		m.newsPlaces[service] = p
	}
	m.newsMu.Lock()
	place, known := m.newsPlaces[service]
	m.newsMu.Unlock()
	if !known || time.Since(place.at) >= newsRemember {
		// What happened before isn't news.
		_, now, err := read(newsPlace{})
		if err != nil {
			return err
		}
		place = now
		keep(place)
	}
	held := map[string][]string{}
	var since time.Time
	tick := time.NewTicker(newsPoll)
	defer tick.Stop()
	for {
		items, now, err := read(place)
		if err != nil {
			return err
		}
		place = now
		fresh := false
		for _, item := range items {
			device := service + "/" + item.what
			if !slices.Contains(devices, device) {
				continue
			}
			if len(held) == 0 {
				since = time.Now()
			}
			if !slices.Contains(held[device], item.line) {
				held[device] = append(held[device], item.line)
			}
			fresh = true
		}
		if len(held) > 0 && (!fresh || time.Since(since) >= newsHold) {
			for _, device := range devices {
				if lines := held[device]; len(lines) > 0 {
					onChange(DeviceChange{Device: device, From: "off", To: "on", At: time.Now(), Detail: newsDetail(lines)})
				}
			}
			held = map[string][]string{}
		}
		// News still held is read again if the watch stops here.
		if len(held) == 0 {
			keep(place)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// maxNews is how many lines a run is told.
const maxNews = 25

// newsDetail lists what happened, short enough for a small model.
func newsDetail(lines []string) string {
	if more := len(lines) - maxNews; more > 0 {
		lines = append(slices.Clone(lines[:maxNews]), fmt.Sprintf("and %d more", more))
	}
	return "- " + strings.Join(lines, "\n- ")
}
