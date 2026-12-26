package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/comfyui"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// mediaMaker is image.generate or video.generate: the built-in engine, or
// a ComfyUI workflow the Admin or the chat's profile chose for it (#1308).
// When ComfyUI is off or fails, the built-in engine makes it, and the
// answer says so.
type mediaMaker struct {
	*remotetools.Proxy
	app *App
	// use is what a workflow is for: comfyui.ForPictures or ForClips.
	use string
}

type mediaTurnKey struct{}

// mediaTurn is what decides who makes a picture or clip in a turn.
type mediaTurn struct {
	// choice is the profile's: "" the Admin's, the built-in engine, or a
	// workflow.
	choice map[string]string
	// local keeps the work on this computer.
	local bool
}

// withMediaTurn tells a picture or clip tool the turn's profile, and
// whether its work has to stay on this computer.
func withMediaTurn(ctx context.Context, p profiles.Profile, local bool) context.Context {
	return context.WithValue(ctx, mediaTurnKey{}, mediaTurn{
		choice: map[string]string{comfyui.ForPictures: p.Orchestration.PictureMaker, comfyui.ForClips: p.Orchestration.ClipMaker},
		local:  local || profileOffline(p),
	})
}

// comfyMaker is the workflow that makes new pictures or clips for a
// profile's choice, if one does. One that was removed, or can't take a
// description any more, leaves it to the Admin's choice.
func (a *App) comfyMaker(use, choice string) (comfyui.Workflow, bool) {
	if a.Comfy == nil || a.ComfyFlows == nil || choice == contracts.MakerBuiltIn || a.Comfy.Config().BaseURL == "" {
		return comfyui.Workflow{}, false
	}
	list, err := a.ComfyFlows.List()
	if err != nil {
		return comfyui.Workflow{}, false
	}
	if name, ok := strings.CutPrefix(choice, contracts.MakerComfyUI); ok {
		if i := slices.IndexFunc(list, func(w comfyui.Workflow) bool { return w.Name == name && w.CanMake() }); i >= 0 {
			return list[i], true
		}
	}
	if i := slices.IndexFunc(list, func(w comfyui.Workflow) bool { return w.UseFor == use && w.CanMake() }); i >= 0 {
		return list[i], true
	}
	return comfyui.Workflow{}, false
}

// Available reports the built-in engine or a workflow for it, whether the
// Admin's or one a profile names.
func (t *mediaMaker) Available() (bool, string) {
	ok, why := t.Proxy.Available()
	if ok {
		return true, ""
	}
	if _, found := t.app.comfyMaker(t.use, ""); found {
		return true, ""
	}
	if t.app.Profiles == nil || t.app.Comfy == nil || t.app.Comfy.Config().BaseURL == "" {
		return false, why
	}
	list, err := t.app.Profiles.List(context.Background())
	if err != nil {
		return false, why
	}
	for _, p := range list {
		choice := p.Orchestration.PictureMaker
		if t.use == comfyui.ForClips {
			choice = p.Orchestration.ClipMaker
		}
		if choice == "" {
			continue
		}
		if _, found := t.app.comfyMaker(t.use, choice); found {
			return true, ""
		}
	}
	return false, why
}

func (t *mediaMaker) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	turn, _ := ctx.Value(mediaTurnKey{}).(mediaTurn)
	w, ok := t.app.comfyMaker(t.use, turn.choice[t.use])
	ref, _ := args["image"].(string)
	ref = strings.TrimSpace(ref)
	if t.use == comfyui.ForPictures {
		ref = ""
	}
	// A workflow that brings a picture to life needs one, and one that
	// makes a clip from words alone has no place for it.
	if !ok || (ref != "") != (w.Inputs.Image != nil) {
		return t.Proxy.Execute(ctx, args)
	}
	builtIn, _ := t.Proxy.Available()
	if host := t.app.Comfy.Host(); turn.local && !localHost(host) {
		if builtIn {
			return t.Proxy.Execute(ctx, args)
		}
		return nil, fmt.Errorf("this chat keeps work on this computer, and the ComfyUI that makes %s is on %s", t.use, host)
	}
	reason, err := "off", t.app.Comfy.Answers(ctx)
	if err == nil {
		var res map[string]any
		if res, err = t.withComfy(ctx, w, args, ref); err == nil {
			return res, nil
		}
		reason = "failed"
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !builtIn {
		return nil, err
	}
	if t.app.Logger != nil {
		t.app.Logger.WarnContext(ctx, "ComfyUI didn't make it; using the built-in engine", "workflow", w.Name, "error", err)
	}
	res, builtInErr := t.Proxy.Execute(ctx, args)
	if builtInErr != nil {
		return nil, fmt.Errorf("%w (ComfyUI was tried first: %s)", builtInErr, err)
	}
	res["comfyui_fallback"], res["workflow"] = reason, w.Name
	return res, nil
}

// withComfy makes it with the workflow and attaches what comes back.
func (t *mediaMaker) withComfy(ctx context.Context, w comfyui.Workflow, args map[string]any, ref string) (map[string]any, error) {
	prompt, _ := args["prompt"].(string)
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, errors.New("prompt required: describe what to make")
	}
	v := comfyui.Values{Prompt: prompt, Seed: int64(numArg(args["seed"])), Width: int(numArg(args["width"])), Height: int(numArg(args["height"]))}
	var pic *comfyui.Picture
	if ref != "" {
		a, data, err := imagegen.FindImage(ctx, t.app.Artifacts, ref)
		if err != nil {
			return nil, err
		}
		pic = &comfyui.Picture{Name: a.Name, Data: data}
	}
	start := time.Now()
	files, seed, err := t.app.runComfy(ctx, w, v, pic)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"model": w.Name + " (ComfyUI)", "prompt": prompt, "seconds": time.Since(start).Round(time.Second).Seconds()}
	if seed > 0 {
		res["seed"] = seed
	}
	details := imagegen.Details(res)
	details["workflow"], details["made_with"] = w.Name, "ComfyUI"
	name, _ := args["name"].(string)
	for i, f := range files {
		file := imagegen.FileName(name, prompt, strings.ToLower(filepath.Ext(f.Name)))
		if i > 0 {
			ext := filepath.Ext(file)
			file = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(file, ext), i+1, ext)
		}
		a, err := t.app.Artifacts.Save(ctx, artifacts.Input{ConversationID: artifacts.ConversationFrom(ctx), Name: artifacts.CleanName(file),
			Producer: artifacts.ProducerAssistant, Data: f.Data, Details: details})
		if err != nil {
			return nil, err
		}
		if i == 0 {
			res["id"], res["name"], res["kind"] = a.ID, a.Name, a.Kind
		}
	}
	res["note"] = "It is attached to your answer, where it is shown. Do not describe it as if you can see it."
	if _, asked := args["seconds"]; asked {
		res["note"] = res["note"].(string) + " The workflow sets its own length, so it may not be the length asked for; say so."
	}
	return res, nil
}

// clipsOnlyByComfy is whether a profile's clips need ComfyUI: a workflow
// makes them and the built-in engine, which joins shots into a longer
// video, isn't set up.
func (a *App) clipsOnlyByComfy(p profiles.Profile) bool {
	if a.videoEngine == nil || !a.madeByComfy(p, "video") {
		return false
	}
	ready, _ := a.videoEngine.Available()
	return !ready
}

// madeByComfy is whether a workflow makes a profile's new pictures or
// clips, so this computer's own speed at them doesn't matter.
func (a *App) madeByComfy(p profiles.Profile, kind string) bool {
	use, choice := comfyui.ForPictures, p.Orchestration.PictureMaker
	switch kind {
	case "edit":
		return false
	case "video":
		use, choice = comfyui.ForClips, p.Orchestration.ClipMaker
	}
	_, ok := a.comfyMaker(use, choice)
	return ok
}
