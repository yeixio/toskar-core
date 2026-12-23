package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/comfyui"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// builtInMaker stands for the built-in engine.
type builtInMaker struct {
	id    string
	ready bool
	ran   int
}

func (b *builtInMaker) ID() string          { return b.id }
func (b *builtInMaker) DisplayName() string { return b.id }
func (b *builtInMaker) Description() string { return b.id }
func (b *builtInMaker) Available() (bool, string) {
	return b.ready, map[bool]string{false: "isn't set up yet"}[b.ready]
}
func (b *builtInMaker) Provider() remotetools.Provider {
	if b.ready {
		return remotetools.Provider{Tool: b.id, State: remotetools.Healthy}
	}
	return remotetools.Provider{Tool: b.id, State: remotetools.Unavailable}
}
func (b *builtInMaker) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	return remotetools.Execute(ctx, b, args)
}
func (b *builtInMaker) Prepare(_ context.Context, args map[string]any) (remotetools.Job, error) {
	return remotetools.Job{Args: args}, nil
}
func (b *builtInMaker) Run(context.Context, remotetools.Job) (remotetools.Output, error) {
	b.ran++
	return remotetools.Output{Result: map[string]any{"model": "built in"}}, nil
}
func (b *builtInMaker) Finish(_ context.Context, out remotetools.Output) (map[string]any, error) {
	return out.Result, nil
}

func makerFor(t *testing.T, base string, ready bool) (*App, context.Context, *mediaMaker, *builtInMaker) {
	t.Helper()
	a, ctx := comfyApp(t, base)
	for name, use := range map[string]string{"portraits": comfyui.ForPictures, "sketches": ""} {
		if _, err := a.SaveComfyWorkflow(ctx, api.ComfyWorkflowInput{Name: name, Graph: readFixture(t, "txt2img.json"), UseFor: use}); err != nil {
			t.Fatal(err)
		}
	}
	b := &builtInMaker{id: "image.generate", ready: ready}
	net := &remotetools.Network{}
	return a, ctx, &mediaMaker{Proxy: net.Proxy(b), app: a, use: comfyui.ForPictures}, b
}

func profileWith(o contracts.OrchestrationPolicy) contracts.AIProfile {
	return contracts.AIProfile{ID: "p", Orchestration: o}
}

func TestAWorkflowMakesNewPictures(t *testing.T) {
	a, ctx, tool, builtIn := makerFor(t, fakeComfy(t).URL, true)
	args := map[string]any{"prompt": "a red fox in snow", "seed": float64(9)}
	out, err := tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{}), false), args)
	if err != nil || out["model"] != "portraits (ComfyUI)" || out["name"] != "a-red-fox-in-snow.png" || out["seed"] != int64(9) || builtIn.ran != 0 {
		t.Fatalf("out = %+v, %v, built in ran %d", out, err, builtIn.ran)
	}
	// A profile can name another, or keep the built-in engine.
	out, err = tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{PictureMaker: "comfyui:sketches"}), false), args)
	if err != nil || out["model"] != "sketches (ComfyUI)" {
		t.Fatalf("named: %+v, %v", out, err)
	}
	out, err = tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{PictureMaker: contracts.MakerBuiltIn}), false), args)
	if err != nil || out["model"] != "built in" || out["comfyui_fallback"] != nil {
		t.Fatalf("built in: %+v, %v", out, err)
	}
	// One that was removed leaves it to the Admin's choice.
	if err := a.DeleteComfyWorkflow(ctx, "sketches"); err != nil {
		t.Fatal(err)
	}
	out, err = tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{PictureMaker: "comfyui:sketches"}), false), args)
	if err != nil || out["model"] != "portraits (ComfyUI)" {
		t.Fatalf("removed: %+v, %v", out, err)
	}
	// Clips have their own choice, and none was made.
	if a.madeByComfy(profileWith(contracts.OrchestrationPolicy{}), "video") || !a.madeByComfy(profileWith(contracts.OrchestrationPolicy{}), "image") {
		t.Error("madeByComfy")
	}
}

func TestTheBuiltInEngineStepsInForComfyUI(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/system_stats" {
			http.Error(w, "missing model", http.StatusBadRequest)
		}
	}))
	defer broken.Close()
	args := map[string]any{"prompt": "a fox"}
	for reason, base := range map[string]string{"off": down.URL, "failed": broken.URL} {
		_, ctx, tool, builtIn := makerFor(t, base, true)
		out, err := tool.Execute(ctx, args)
		if err != nil || builtIn.ran != 1 || out["comfyui_fallback"] != reason {
			t.Fatalf("%s: %+v, %v", reason, out, err)
		}
		if said := mediaLimitNotice("en", "image.generate", out); !strings.Contains(said, "portraits") || !strings.Contains(said, "built-in engine") {
			t.Errorf("%s: notice = %q", reason, said)
		}
		// With no built-in engine, it's ComfyUI's own reason.
		_, ctx, tool, _ = makerFor(t, base, false)
		if ok, why := tool.Available(); !ok {
			t.Errorf("not available: %s", why)
		}
		if _, err := tool.Execute(ctx, args); err == nil || !strings.Contains(err.Error(), "ComfyUI at") {
			t.Errorf("%s, nothing built in: %v", reason, err)
		}
	}
	// A stopped chat doesn't start over on the built-in engine.
	_, ctx, tool, builtIn := makerFor(t, down.URL, true)
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := tool.Execute(ctx, args); !errors.Is(err, context.Canceled) || builtIn.ran != 0 {
		t.Errorf("stopped: %v, ran %d", err, builtIn.ran)
	}
}

// A chat that keeps its work here doesn't send it to ComfyUI elsewhere.
func TestPrivateChatsKeepPicturesHere(t *testing.T) {
	a, ctx, tool, builtIn := makerFor(t, "http://192.0.2.7:8188", true)
	out, err := tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{}), true), map[string]any{"prompt": "a fox"})
	if err != nil || builtIn.ran != 1 || out["comfyui_fallback"] != nil {
		t.Fatalf("out = %+v, %v", out, err)
	}
	builtIn.ready = false
	if _, err := tool.Execute(withMediaTurn(ctx, profileWith(contracts.OrchestrationPolicy{}), true), map[string]any{"prompt": "a fox"}); err == nil || !strings.Contains(err.Error(), "192.0.2.7") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := a.Egress.List(context.Background(), egress.Filter{}); len(got) != 0 {
		t.Fatalf("egress = %+v", got)
	}
}
