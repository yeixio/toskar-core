package connectors

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Turning a Reolink camera that can pan and tilt (#1476): a step at a time,
// to a position saved in the camera, and whether it follows who it sees.
// People do this, in Settings, and an automation can turn a camera to a
// saved position before it looks; no model is given it.

// CameraMotion is a camera that turns, and how it can.
type CameraMotion struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	// Pan is left and right, Tilt up and down, and Zoom closer and wider.
	Pan  bool `json:"pan"`
	Tilt bool `json:"tilt"`
	Zoom bool `json:"zoom"`
	// Positions are those saved in the camera, by Toskar or the Reolink
	// app; CanSave says it keeps any.
	Positions []CameraPosition `json:"positions"`
	CanSave   bool             `json:"can_save"`
	// Follows is whether it turns after a person, animal or vehicle by
	// itself; nil for a camera that can't.
	Follows *bool `json:"follows,omitempty"`
}

// CameraPosition is a place a camera turns to.
type CameraPosition struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// reolinkOps are the camera's own names for each direction.
var reolinkOps = map[string]string{
	"left": "Left", "right": "Right", "up": "Up", "down": "Down", "closer": "ZoomInc", "wider": "ZoomDec",
}

const (
	maxReolinkPosition = 64 // the camera's position IDs are 0 to 63
	maxPositionName    = 31 // characters, as in the Reolink app
)

// A step turns the camera for reolinkStep; reolinkTurn is how long a camera
// gets to reach a position before its picture is taken.
var (
	reolinkStep = 500 * time.Millisecond
	reolinkTurn = 5 * time.Second
)

// reolinkAbility is what a camera's channel can do: the version of each
// ability, 0 for one it lacks.
func reolinkAbility(ctx context.Context, m *Manager, cred Credential) (func(string) int, error) {
	var v struct {
		Ability struct {
			Channels []map[string]any `json:"abilityChn"`
		} `json:"Ability"`
	}
	param := map[string]any{"User": map[string]string{"userName": cred["username"]}}
	if err := reolinkCmd(ctx, m.client, cred, "GetAbility", param, &v); err != nil {
		return nil, err
	}
	ch := reolinkChannel(cred)
	if ch >= len(v.Ability.Channels) {
		return func(string) int { return 0 }, nil
	}
	return func(name string) int {
		a, _ := v.Ability.Channels[ch][name].(map[string]any)
		ver, _ := a["ver"].(float64)
		return int(ver)
	}, nil
}

// reolinkMotion is how a camera turns; ok is false for one that doesn't.
// The ptzType numbers are Reolink's: 1 zooms only, 2 and 5 turn and zoom, 3
// and 6 turn, and 7 only pans.
func reolinkMotion(ctx context.Context, m *Manager, cred Credential) (motion CameraMotion, ok bool, err error) {
	ability, err := reolinkAbility(ctx, m, cred)
	if errors.Is(err, errReolinkUnsupported) {
		return motion, false, nil
	}
	if err != nil {
		return motion, false, err
	}
	kind := ability("ptzType")
	motion.Pan = slices.Contains([]int{2, 3, 5, 6, 7}, kind)
	motion.Tilt = slices.Contains([]int{2, 3, 5, 6}, kind)
	motion.Zoom = slices.Contains([]int{1, 2, 5}, kind)
	motion.CanSave = motion.Pan && ability("ptzPreset") > 0
	motion.Positions = []CameraPosition{}
	if motion.CanSave {
		if motion.Positions, err = reolinkPositions(ctx, m, cred); err != nil {
			return motion, false, err
		}
	}
	if ability("aiTrack") > 0 {
		_, on, err := reolinkFollow(ctx, m, cred)
		if err != nil {
			return motion, false, err
		}
		motion.Follows = &on
	}
	return motion, motion.Pan || motion.Tilt || motion.Zoom || motion.Follows != nil, nil
}

func reolinkPositions(ctx context.Context, m *Manager, cred Credential) ([]CameraPosition, error) {
	var v struct {
		Presets []struct {
			ID     int    `json:"id"`
			Enable int    `json:"enable"`
			Name   string `json:"name"`
		} `json:"PtzPreset"`
	}
	if err := reolinkCmd(ctx, m.client, cred, "GetPtzPreset", map[string]any{"channel": reolinkChannel(cred)}, &v); err != nil {
		return nil, err
	}
	out := []CameraPosition{}
	for _, p := range v.Presets {
		if p.Enable != 0 {
			out = append(out, CameraPosition{ID: p.ID, Name: p.Name})
		}
	}
	return out, nil
}

// reolinkFollow reads whether the camera follows what it sees, and the
// setting that says so, which differs between models.
func reolinkFollow(ctx context.Context, m *Manager, cred Credential) (key string, on bool, err error) {
	var v struct {
		SmartTrack *int `json:"bSmartTrack"`
		AITrack    int  `json:"aiTrack"`
	}
	if err := reolinkCmd(ctx, m.client, cred, "GetAiCfg", map[string]any{"channel": reolinkChannel(cred)}, &v); err != nil {
		return "", false, err
	}
	if v.SmartTrack != nil {
		return "bSmartTrack", *v.SmartTrack == 1, nil
	}
	return "aiTrack", v.AITrack != 0, nil
}

// reolinkCamera is the stored connection for a camera device such as
// camera@4, and what turns its errors into ones that hold no password.
func (m *Manager) reolinkCamera(device string) (Credential, func(error) error, error) {
	s, err := m.service("reolink")
	if err != nil {
		return nil, nil, err
	}
	cred, err := m.credential("reolink")
	if err != nil {
		return nil, nil, fmt.Errorf("%s is not connected. Connect it in Settings", s.Name())
	}
	cam, name, err := reolinkDevice(cred, device)
	if err != nil {
		return nil, nil, err
	}
	if name != ReolinkCamera {
		return nil, nil, fmt.Errorf("%q isn't a camera", device)
	}
	clean := func(err error) error { return sanitizeErr(err, secretsOnly(s, cred)) }
	return cam, clean, nil
}

// CameraMotions are the connected cameras that turn. One that doesn't
// answer is left out.
func (m *Manager) CameraMotions(ctx context.Context) ([]CameraMotion, error) {
	s, err := m.service("reolink")
	if err != nil {
		return nil, err
	}
	cred, err := m.credential("reolink")
	if err != nil {
		return []CameraMotion{}, nil
	}
	devices, err := reolinkDeviceList(ctx, m.client, cred)
	if err != nil {
		return nil, sanitizeErr(err, secretsOnly(s, cred))
	}
	devices = slices.DeleteFunc(devices, func(d Device) bool { return d.Kind != KindCamera })
	found := make([]*CameraMotion, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() {
			cam, _, err := reolinkDevice(cred, d.Device)
			if err != nil {
				return
			}
			if motion, ok, err := reolinkMotion(ctx, m, cam); err == nil && ok {
				motion.Device, motion.Name = d.Device, d.Name
				found[i] = &motion
			}
		})
	}
	wg.Wait()
	out := []CameraMotion{}
	for _, motion := range found {
		if motion != nil {
			out = append(out, *motion)
		}
	}
	return out, nil
}

// StepCamera turns a camera a little: left, right, up, down, closer or
// wider. It's always told to stop, also when the caller went away.
func (m *Manager) StepCamera(ctx context.Context, device, direction string) error {
	op, ok := reolinkOps[direction]
	if !ok {
		return fmt.Errorf("a camera turns left, right, up, down, closer or wider, not %q", direction)
	}
	cam, clean, err := m.reolinkCamera(device)
	if err != nil {
		return err
	}
	move := func(ctx context.Context, op string) error {
		return reolinkCmd(ctx, m.client, cam, "PtzCtrl", map[string]any{"channel": reolinkChannel(cam), "op": op}, nil)
	}
	moved := move(ctx, op)
	if moved == nil {
		select {
		case <-ctx.Done():
		case <-time.After(reolinkStep):
		}
	}
	// A failed start may still have reached the camera, so it's stopped too.
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	stopped := move(stop, "Stop")
	// A caller who left before the camera answered isn't a failed start.
	if moved != nil && ctx.Err() == nil {
		return clean(moved)
	}
	return clean(stopped)
}

// PointCamera turns a camera to a saved position.
func (m *Manager) PointCamera(ctx context.Context, device string, position int) error {
	cam, clean, err := m.reolinkCamera(device)
	if err != nil {
		return err
	}
	saved, err := reolinkPositions(ctx, m, cam)
	if err != nil {
		return clean(err)
	}
	if !slices.ContainsFunc(saved, func(p CameraPosition) bool { return p.ID == position }) {
		return errors.New("that position is no longer saved in the camera")
	}
	return clean(reolinkCmd(ctx, m.client, cam, "PtzCtrl", map[string]any{"channel": reolinkChannel(cam), "op": "ToPos", "id": position, "speed": 32}, nil))
}

// PointCameraAndWait turns a camera to a saved position and gives it time
// to get there.
func (m *Manager) PointCameraAndWait(ctx context.Context, device string, position int) error {
	if err := m.PointCamera(ctx, device, position); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(reolinkTurn):
		return nil
	}
}

// SavePosition keeps where a camera points now, by a name.
func (m *Manager) SavePosition(ctx context.Context, device, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPositionName {
		return fmt.Errorf("a position's name is 1 to %d characters", maxPositionName)
	}
	cam, clean, err := m.reolinkCamera(device)
	if err != nil {
		return err
	}
	m.moving.Lock()
	defer m.moving.Unlock()
	saved, err := reolinkPositions(ctx, m, cam)
	if err != nil {
		return clean(err)
	}
	id := 1
	for slices.ContainsFunc(saved, func(p CameraPosition) bool { return p.ID == id }) {
		id++
	}
	if id >= maxReolinkPosition {
		return errors.New("the camera has no room for another position. Remove one first")
	}
	return clean(reolinkSetPosition(ctx, m, cam, id, name, true))
}

// RemovePosition forgets a saved position.
func (m *Manager) RemovePosition(ctx context.Context, device string, position int) error {
	cam, clean, err := m.reolinkCamera(device)
	if err != nil {
		return err
	}
	m.moving.Lock()
	defer m.moving.Unlock()
	saved, err := reolinkPositions(ctx, m, cam)
	if err != nil {
		return clean(err)
	}
	for _, p := range saved {
		if p.ID == position {
			return clean(reolinkSetPosition(ctx, m, cam, p.ID, p.Name, false))
		}
	}
	return nil
}

func reolinkSetPosition(ctx context.Context, m *Manager, cam Credential, id int, name string, enable bool) error {
	on := 0
	if enable {
		on = 1
	}
	return reolinkCmd(ctx, m.client, cam, "SetPtzPreset", map[string]any{
		"PtzPreset": map[string]any{"channel": reolinkChannel(cam), "enable": on, "id": id, "name": name}}, nil)
}

// SetFollow has a camera turn after who it sees by itself, or not.
func (m *Manager) SetFollow(ctx context.Context, device string, on bool) error {
	cam, clean, err := m.reolinkCamera(device)
	if err != nil {
		return err
	}
	key, _, err := reolinkFollow(ctx, m, cam)
	if err != nil {
		return clean(err)
	}
	v := 0
	if on {
		v = 1
	}
	return clean(reolinkCmd(ctx, m.client, cam, "SetAiCfg", map[string]any{"channel": reolinkChannel(cam), key: v}, nil))
}
