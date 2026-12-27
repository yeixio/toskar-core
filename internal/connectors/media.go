package connectors

import (
	"context"
	"strings"
	"time"
)

// mediaSession is something playing on a media server such as Jellyfin or
// Plex (#1309): who plays what, and where.
type mediaSession struct {
	user, device, id, title string
	paused                  bool
}

// line is who watches what, in words.
func (s mediaSession) line() string {
	verb := " is playing "
	if s.paused {
		verb = " paused "
	}
	who := clip(s.user, 60)
	if who == "" {
		who = "Someone"
	}
	return who + verb + s.title + " on " + clip(s.device, 60)
}

func playingNow(list []mediaSession) []string {
	out := []string{}
	for _, s := range list {
		out = append(out, s.line())
	}
	return out
}

// mediaDevice is what an automation can wait for: something playing in the
// app with id, or without one, anywhere.
func mediaDevice(service, id, name string) Device {
	device := service + "/playing"
	if id != "" {
		device += "/" + id
	}
	return Device{Connector: service, Device: device, Name: name, Kind: KindSensor, State: "off"}
}

// mediaID reports whether an app's ID can name a device.
func mediaID(id string) bool {
	return id != "" && len(id) <= 300 && !strings.ContainsAny(id, "/?# ")
}

// mediaPoll is how often a watch asks what's playing: often enough for
// lights to dim as a film starts.
var mediaPoll = 4 * time.Second

// mediaState is a device's state and what's said of it.
type mediaState struct{ state, line string }

// mediaStates are the watched devices' states: on, paused, or off.
func mediaStates(service string, playing []mediaSession, devices []string) map[string]mediaState {
	out := map[string]mediaState{}
	for _, d := range devices {
		out[d] = mediaState{state: "off"}
	}
	for _, s := range playing {
		now := mediaState{"on", s.line()}
		if s.paused {
			now.state = "paused"
		}
		for _, d := range []string{service + "/playing", service + "/playing/" + s.id} {
			// Of several, one that plays counts over one that's paused.
			if had, watched := out[d]; watched && (had.state == "off" || now.state == "on" && had.state == "paused") {
				out[d] = now
			}
		}
	}
	return out
}

// watchMedia tells onChange as devices start, pause, and stop playing. One
// that stops counts only when it's still stopped the next time, so the
// moment between two episodes doesn't bring the lights up.
func watchMedia(ctx context.Context, service string, devices []string, read func() ([]mediaSession, error), onChange func(DeviceChange)) error {
	var before map[string]mediaState
	stopping := map[string]bool{}
	tick := time.NewTicker(mediaPoll)
	defer tick.Stop()
	for {
		playing, err := read()
		if err != nil {
			return err
		}
		now := mediaStates(service, playing, devices)
		if before == nil {
			before = now // what plays already isn't news
		}
		for _, d := range devices {
			from, to := before[d], now[d]
			if from.state == to.state {
				delete(stopping, d)
				before[d] = to
				continue
			}
			if to.state == "off" {
				if !stopping[d] {
					stopping[d] = true
					continue
				}
				to.line = "It stopped. Before that: " + from.line
			}
			delete(stopping, d)
			before[d] = to
			onChange(DeviceChange{Device: d, From: from.state, To: to.state, At: time.Now(), Detail: to.line})
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
