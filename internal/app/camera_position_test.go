package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/connectors/reolinktest"
	"github.com/yeixio/toskar-core/internal/egress"
)

// An automation's camera points to its saved position before its picture is
// taken, and one whose position is gone says so instead of looking the
// wrong way (#1476).
func TestCameraPointsBeforeItLooks(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	connectors.SetReolinkTools("", false)
	hub := reolinktest.New(false)
	t.Cleanup(hub.Close)
	hub.Cams = []reolinktest.Cam{{Channel: 4, Name: "Driveway 360", Online: true, Turns: true}}
	hub.SavePosition(4, 3, "Gate")
	ctx := context.Background()
	if _, err := a.Connectors.Connect(ctx, "reolink", map[string]string{"url": hub.URL, "username": "admin", "password": hub.Password, "channel": "0"}); err != nil {
		t.Fatal(err)
	}
	look := func(position int) error {
		_, err := a.lookAtCameras(ctx, automations.Automation{ID: "a", Cameras: []automations.Camera{{Connector: automations.CameraReolink, Device: "camera@4", Position: &position}}})
		return err
	}
	if err := look(3); err != nil {
		t.Fatal(err)
	}
	if got := hub.Moves(4); !slices.Equal(got, []string{"ToPos 3"}) {
		t.Fatalf("the camera was told %v", got)
	}
	calls := hub.Calls()
	if slices.Index(calls, "Snap") < slices.Index(calls, "PtzCtrl") {
		t.Fatalf("the picture came first: %v", calls)
	}
	if err := look(9); err == nil {
		t.Fatal("a position that's gone was looked from")
	}
}

// A picture taken by hand is listed in What left this computer, and one
// that couldn't be taken isn't (#1710).
func TestPictureByHandIsListed(t *testing.T) {
	t.Setenv("TOSKAR_DISCOVERY_ENABLED", "false")
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.wg.Wait(); _ = a.DB.Close() })
	connectors.SetReolinkTools("", false)
	hub := reolinktest.New(false)
	t.Cleanup(hub.Close)
	hub.Cams = []reolinktest.Cam{{Channel: 4, Name: "Driveway 360", Online: true, Turns: true}}
	ctx := context.Background()
	if _, err := a.Connectors.Connect(ctx, "reolink", map[string]string{"url": hub.URL, "username": "admin", "password": hub.Password, "channel": "0"}); err != nil {
		t.Fatal(err)
	}
	pictures := func() (n int) {
		recs, err := a.Egress.List(ctx, egress.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.Detail == "camera picture: camera@4" {
				n++
			}
		}
		return n
	}
	look := func() int {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/picture?device=camera@4", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:5000", "127.0.0.1"
		w := httptest.NewRecorder()
		a.API.Handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := look(); code != http.StatusOK || pictures() != 1 {
		t.Fatalf("a picture: %d, %d listed", code, pictures())
	}
	hub.Close()
	if code := look(); code == http.StatusOK || pictures() != 1 {
		t.Fatalf("no picture: %d, %d listed", code, pictures())
	}
}
