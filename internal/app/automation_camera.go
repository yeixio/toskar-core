package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/egress"
)

// lookAtCameras takes the pictures an automation's cameras show as its run
// starts (#667), through the services they're connected with, and keeps
// them like photos attached in chat, so a model that can see is shown them.
func (a *App) lookAtCameras(ctx context.Context, automation automations.Automation) ([]artifacts.Artifact, error) {
	if a.Connectors == nil || a.Artifacts == nil {
		return nil, fmt.Errorf("cameras aren't available on this computer")
	}
	if err := a.mayLook(ctx, automation); err != nil {
		return nil, err
	}
	if err := a.pointCameras(ctx, automation.Cameras); err != nil {
		return nil, err
	}
	var out []artifacts.Artifact
	for _, cam := range automation.Cameras {
		data, mime, err := a.Connectors.CameraPicture(ctx, cam.Connector, cam.Device)
		if err != nil {
			return nil, fmt.Errorf("couldn't look at %s: %w", cam.Device, err)
		}
		a.tookPicture(ctx, cam.Connector, cam.Device)
		art, err := a.saveCameraPicture(ctx, automation, cam, data, mime)
		if err != nil {
			return nil, err
		}
		out = append(out, art)
	}
	return out, nil
}

// pointCameras turns the cameras that look from a saved position there
// first (#1476), all at once, so several take no longer than one.
func (a *App) pointCameras(ctx context.Context, cams []automations.Camera) error {
	errs := make([]error, len(cams))
	var wg sync.WaitGroup
	for i, cam := range cams {
		if cam.Position == nil {
			continue
		}
		wg.Go(func() {
			if err := a.Connectors.PointCameraAndWait(ctx, cam.Device, *cam.Position); err != nil {
				errs[i] = fmt.Errorf("couldn't turn %s: %w", cam.Device, err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// mayLook refuses an automation whose person isn't an Admin: one made by
// someone who is no longer an Admin stops looking at cameras (#667).
func (a *App) mayLook(ctx context.Context, automation automations.Automation) error {
	if a.People != nil && automation.PersonID != "" {
		if p, err := a.People.Get(ctx, automation.PersonID); err != nil || !p.Role.AtLeast(auth.RoleAdmin) {
			return fmt.Errorf("looking at cameras needs an Admin's automation")
		}
	}
	return nil
}

// tookPicture lists a camera's picture in What left this computer: the
// request for it goes to the camera, or its service.
func (a *App) tookPicture(ctx context.Context, service, device string) {
	if a.Egress != nil {
		a.Egress.Add(ctx, egress.Connector, a.Connectors.ServiceName(service), "camera picture: "+device)
	}
}

// saveCameraPicture keeps a camera's picture with its automation's files.
func (a *App) saveCameraPicture(ctx context.Context, automation automations.Automation, cam automations.Camera, data []byte, mime string) (artifacts.Artifact, error) {
	ext := ".jpg"
	if mime == "image/png" {
		ext = ".png"
	}
	return a.Artifacts.Save(ctx, artifacts.Input{
		Name:     cameraName(cam.Device) + " " + time.Now().Format("2006-01-02 15.04.05") + ext,
		Producer: "automation", SourceTask: "automation:" + automation.ID, Data: data,
		Details: map[string]any{"camera": cam.Device, "connector": cam.Connector},
	})
}

// cameraName is a camera's name for its picture's file: Home Assistant's
// without its domain.
func cameraName(device string) string {
	return strings.TrimPrefix(device, "camera.")
}

// camerasNote tells the run about the pictures it's shown. It names each
// camera as a person would, not by its service's ID, and says the picture,
// not the camera's status, is what's there: a small model given
// camera.front_door asked Home Assistant for it and answered "idle".
func camerasNote(cams []automations.Camera) string {
	if len(cams) == 0 {
		return ""
	}
	names := make([]string, len(cams))
	for i, c := range cams {
		names[i] = spokenCamera(c.Device)
		// A Reolink connection is one camera, named camera (#667).
		if c.Connector == automations.CameraReolink {
			names[i] = "Reolink"
		}
	}
	shown := "A picture from the " + names[0] + " camera, taken as this run started, is shown with this message."
	if len(names) > 1 {
		shown = "Pictures from the " + strings.Join(names, ", ") + " cameras, in that order, taken as this run started, are shown with this message."
	}
	return shown + " They are what the cameras see now: answer from them. A camera's status, such as idle or recording, says nothing about what is in front of it."
}

// spokenCamera is a camera's name as a person says it: camera.front_door_fluent
// is "front door", without its domain and a stream name such as fluent.
func spokenCamera(device string) string {
	name := strings.TrimPrefix(device, "camera.")
	for _, stream := range []string{"_fluent", "_clear", "_sub", "_main", "_snapshots", "_high", "_low"} {
		name = strings.TrimSuffix(name, stream)
	}
	return strings.ReplaceAll(name, "_", " ")
}
