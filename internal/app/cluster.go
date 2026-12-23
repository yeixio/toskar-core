package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/runtimes/external"
	"github.com/yeixio/toskar-core/internal/scheduler"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/internal/structured"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

func (a *App) peerClient(n contracts.Node) *nodes.Client {
	return nodes.NewClient(normalizeNodeAddr(n.Address), a.Identity, n.ID).Secure(a.peerLink(n.ID))
}

// peerLink is how a paired computer is reached securely (#175): over TLS
// checked against the key it paired with.
func (a *App) peerLink(nodeID string) nodes.Link {
	if a.Nodes == nil {
		return nodes.Link{}
	}
	pairing := a.Nodes.Pairing()
	if pairing == nil {
		return nodes.Link{}
	}
	pin, seen, err := pairing.Link(context.Background(), nodeID)
	if err != nil {
		return nodes.Link{}
	}
	return nodes.Link{Pin: pin, TLSSeen: seen, MarkTLS: func() {
		if err := pairing.MarkTLS(context.Background(), nodeID); err != nil && a.Logger != nil {
			a.Logger.Warn("record peer tls", "node_id", nodeID, "error", err)
		}
	}}
}

// listNodesWithHardware returns the cluster node list with fresh hardware (incl. disk)
// from online paired peers so Computers can show free space and block tight deploys.
func (a *App) listNodesWithHardware(ctx context.Context) ([]contracts.Node, error) {
	if a.Nodes != nil {
		a.Nodes.RefreshPairedLiveness(ctx)
	}
	list, err := a.Nodes.List(ctx)
	if err != nil {
		return nil, err
	}
	a.enrichRemoteHardware(ctx, list)
	return list, nil
}

func (a *App) enrichRemoteHardware(ctx context.Context, list []contracts.Node) {
	if a.Identity == nil || len(list) == 0 {
		return
	}
	var wg sync.WaitGroup
	for i := range list {
		n := &list[i]
		if n.IsLocal || !n.Paired || n.Address == "" || n.Status == contracts.NodeStatusOffline {
			continue
		}
		wg.Add(1)
		go func(n *contracts.Node) {
			defer wg.Done()
			client := a.peerClient(*n)
			inv, err := client.Hardware(ctx)
			if err != nil {
				return
			}
			cp := inv
			n.Hardware = &cp
			if inv.OS != "" {
				n.OS = inv.OS
			}
			if inv.Arch != "" {
				n.Arch = inv.Arch
			}
			if a.Nodes != nil && a.Nodes.Pairing() != nil {
				_ = a.Nodes.Pairing().SetNodeHardware(ctx, n.ID, inv)
			}
		}(n)
	}
	wg.Wait()
}

func (a *App) syncInternalBind() error {
	return a.Config.Update(func(c *config.Config) {
		if c.DiscoveryEnabled {
			c.InternalHost = "0.0.0.0"
		} else {
			c.InternalHost = config.DefaultBindLoopback
		}
	})
}

func (a *App) bifrostAdvertiseAddr() string {
	cfg := a.Config.Get()
	host := cfg.AdvertiseHost
	if host == "" {
		host = firstNonLoopbackIPv4()
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(cfg.InternalPort))
}

// phoneAddress is where a phone on the local network reaches the API, and
// whether it can yet: not while the API answers only on this computer (#216).
func (a *App) phoneAddress() (string, bool) {
	cfg := a.Config.Get()
	host := cfg.AdvertiseHost
	if host == "" {
		host = firstNonLoopbackIPv4()
	}
	if host == "" {
		return "", false
	}
	return net.JoinHostPort(host, strconv.Itoa(cfg.APIPort)), config.ListensBeyondLoopback(cfg.APIHost)
}

func firstNonLoopbackIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip = ip.To4()
			if ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

// buildInstalledMap finds the computers that have modelID, and those that
// keep it running (#966), from the lists placement reads anyway.
func (a *App) buildInstalledMap(ctx context.Context, nodeList []contracts.Node, modelID string) (map[string][]string, map[string]bool) {
	installed := map[string][]string{}
	kept := map[string]bool{}
	if modelID == "" {
		return installed, kept
	}
	for _, n := range nodeList {
		if n.IsLocal {
			if a.Models != nil {
				if m, err := a.Models.Get(ctx, modelID); err == nil && m.Installed {
					installed[n.ID] = []string{modelID}
					kept[n.ID] = a.alwaysRunning(ctx, modelID)
				}
			}
			continue
		}
		if !n.Paired || n.Address == "" {
			continue
		}
		if asleep(n) {
			if hasModel(a.sleepingModels(ctx, n), modelID) {
				installed[n.ID] = []string{modelID}
			}
			continue
		}
		client := a.peerClient(n)
		models, err := client.ListModels(ctx)
		if err != nil {
			continue
		}
		a.noteRemoteSlots(n.ID, models)
		for _, m := range models {
			if m.ID == modelID && m.Installed {
				installed[n.ID] = []string{modelID}
				kept[n.ID] = m.AlwaysRunning
				break
			}
		}
	}
	return installed, kept
}

func (a *App) placeRole(ctx context.Context, profile profiles.Profile, role, modelID string) (string, error) {
	return a.placeRoleAvoiding(ctx, profile, role, modelID, nil)
}

func (a *App) placeRoleAvoiding(ctx context.Context, profile profiles.Profile, role, modelID string, avoidNodeIDs []string) (string, error) {
	return a.placeRoleWith(ctx, profile, role, modelID, avoidNodeIDs, nil, false)
}

// placeRoleWith places a role, never on an excluded computer, and only on
// one that has the model when requireModel is set.
func (a *App) placeRoleWith(ctx context.Context, profile profiles.Profile, role, modelID string, avoidNodeIDs, excludeNodeIDs []string, requireModel bool) (string, error) {
	nodeID, _, err := a.placeRoleNoting(ctx, profile, role, modelID, avoidNodeIDs, excludeNodeIDs, requireModel)
	return nodeID, err
}

// placeRoleNoting is placeRoleWith, and how a game or another program on a
// computer's graphics card changed it (#1363).
func (a *App) placeRoleNoting(ctx context.Context, profile profiles.Profile, role, modelID string, avoidNodeIDs, excludeNodeIDs []string, requireModel bool) (string, asidePlacement, error) {
	if a.Nodes != nil {
		// A chat must not wait on a full probe of every paired computer.
		a.Nodes.RefreshPairedLivenessIfStale(ctx)
	}
	nodeList, err := a.Nodes.List(ctx)
	if err != nil {
		return "", asidePlacement{}, err
	}
	installed, kept := a.buildInstalledMap(ctx, nodeList, modelID)
	var noRoom map[string]bool
	if a.noRoomBesidePinned(ctx, modelID) {
		noRoom = map[string]bool{a.Config.Get().NodeID: true}
	}
	tell := wakerFrom(ctx)
	sleeping := map[string]bool{}
	missed := ""
	for i, n := range nodeList {
		if tell == nil || !asleep(n) {
			continue
		}
		if a.didntWake(n.ID) {
			if len(installed[n.ID]) > 0 {
				missed = nodeDisplayName(n)
			}
			continue
		}
		// Placement may choose it; it's woken then.
		sleeping[n.ID] = true
		nodeList[i].Status = contracts.NodeStatusOnline
	}
	candidates := scheduler.BuildCandidates(nodeList, installed, nil)
	req := placementRequestFrom(ctx)
	aside := a.Nodes.AsideNodes()
	input := scheduler.ScoreInput{
		Role: role, ModelID: modelID, Profile: profile, Nodes: candidates,
		AvoidNodeIDs:   a.rememberUnstable(profile.NodePolicy.Mode, modelID, avoidNodeIDs),
		ExcludeNodeIDs: excludeNodeIDs,
		RequireModel:   requireModel,
		ActiveTasks:    a.activeWork(),
		Training:       a.Nodes.TrainingNodes(),
		Aside:          aside,
		Asleep:         sleeping,
		KeptRunning:    kept,
		NoRoom:         noRoom,
		Speeds:         &a.speeds,
		PromptTokens:   req.promptTokens,
		InFlightTokens: a.inFlightTokens(),
		Previous:       req.previous,
	}
	decision, err := a.Scheduler.PlaceRole(ctx, input)
	if err != nil {
		if missed != "" {
			err = didntWakeErr(missed)
		}
		return "", asidePlacement{}, err
	}
	if sleeping[decision.NodeID] {
		if err := a.wakeFor(ctx, decision.NodeID, tell); err != nil && ctx.Err() != nil {
			return "", asidePlacement{}, err
		}
		// Place again: another computer answers if this one didn't wake.
		return a.placeRoleNoting(ctx, profile, role, modelID, avoidNodeIDs, excludeNodeIDs, requireModel)
	}
	var note asidePlacement
	switch {
	case len(aside) == 0:
	case aside[decision.NodeID]:
		if !kept[decision.NodeID] {
			note.Busy = decision.NodeID
		}
	default:
		// Where it would have run with the card free.
		input.Aside = nil
		if free, err := scheduler.Place(input); err == nil && aside[free.NodeID] {
			note = asidePlacement{Busy: free.NodeID, Moved: true}
		}
	}
	return decision.NodeID, note, nil
}

// generateOnNode streams a turn from modelID on a node. adapter applies a
// specialized AI's LoRA adapter; adapters exist only on this computer.
func (a *App) generateOnNode(ctx context.Context, nodeID, modelID, role, adapter string, messages []pluginapi.ChatMessage) (<-chan pluginapi.ChatChunk, error) {
	if external.IsModel(modelID) {
		return a.generateExternal(ctx, modelID, messages)
	}
	// A temperature or a token cap set for this call, such as a draft's
	// (#459), goes with it to whichever computer runs it.
	opts := pluginapi.GenerateOptionsFrom(ctx)
	opts.NoThinking = a.thinkingOff(modelID, opts)
	cfg := a.Config.Get()
	if adapter != "" && nodeID != "" && nodeID != cfg.NodeID {
		return nil, fmt.Errorf("specialized AIs run on the computer that trained them")
	}
	if nodeID == "" || nodeID == cfg.NodeID {
		if a.stubInference {
			return a.stubGenerate(modelID, messages), nil
		}
		loadStarted := time.Now()
		endpoint, err := a.ensureLocalModel(ctx, modelID)
		if err != nil {
			return nil, err
		}
		// A model that was already running answers at once; count only a
		// real start as load time (§35).
		if d := time.Since(loadStarted); d >= minLoad {
			runlog.From(ctx).Loaded(modelID, d)
		}
		ch, err := a.Runtimes.Chat(ctx, a.withNativeTools(ctx, modelID, pluginapi.ChatRequest{
			ModelEndpoint:   endpoint,
			Messages:        a.forTemplate(modelID, messages),
			Stream:          true,
			Adapter:         adapter,
			ResponseSchema:  structured.SchemaFrom(ctx),
			Temperature:     opts.Temperature,
			MaxTokens:       opts.MaxTokens,
			NoThinking:      opts.NoThinking,
			ReasoningEffort: opts.ReasoningEffort,
			Sampling:        opts.Sampling,
		}))
		if err != nil {
			return nil, err
		}
		return countWorkMeasured(ctx, a.guardLocalChat(ctx, endpoint, ch), a.beginWorkOf(cfg.NodeID, promptTokens(messages)),
			func(m *pluginapi.GenerationMetrics) { a.observeSpeed(ctx, cfg.NodeID, modelID, m) }), nil
	}
	n, err := a.findPairedNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if n.Status != "" && n.Status != contracts.NodeStatusOnline {
		return nil, fmt.Errorf( //nolint:staticcheck // ST1005: sentence shown in the UI
			"%s is offline. Turn that computer on and open Toskar, or change the role to Automatic placement.",
			nodeDisplayName(n),
		)
	}
	client := a.peerClient(n)
	loadStarted := time.Now()
	if _, err := client.StartModel(ctx, modelID); err != nil && isConnectivityErr(err) {
		return nil, remoteUnreachableErr(n, err)
	}
	// A load on the paired computer is load time too (#498).
	if d := time.Since(loadStarted); d >= minLoad {
		runlog.From(ctx).Loaded(modelID, d)
	}
	a.Egress.Add(ctx, egress.PairedComputer, nodeDisplayName(n), fmt.Sprintf("prompt and context for %s", modelID))
	ch, err := client.Chat(ctx, nodes.RemoteChatRequest{
		ModelID:           modelID,
		Messages:          messages,
		Temperature:       opts.Temperature,
		MaxTokens:         opts.MaxTokens,
		Role:              role,
		RequesterNodeID:   cfg.NodeID,
		RequesterNodeName: cfg.NodeName,
		ResponseSchema:    structured.SchemaFrom(ctx),
		NoThinking:        opts.NoThinking,
		ReasoningEffort:   opts.ReasoningEffort,
		Sampling:          opts.Sampling,
	})
	if err != nil {
		return nil, remoteUnreachableErr(n, err)
	}
	return countWorkMeasured(ctx, wrapRemoteChat(ch, n), a.beginWorkOf(n.ID, promptTokens(messages)),
		func(m *pluginapi.GenerationMetrics) { a.observeSpeed(ctx, n.ID, modelID, m) }), nil
}

// beginWork counts a turn streaming on a computer until the returned
// function is called, so placement can prefer a computer that isn't busy
// (#111).
func (a *App) beginWork(nodeID string) func() { return a.beginWorkOf(nodeID, 0) }

// beginWorkOf counts a turn of tokens prompt tokens, which placement weighs
// as work in flight on that computer (#836).
func (a *App) beginWorkOf(nodeID string, tokens int) func() {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	if a.work == nil {
		a.work = map[string]int{}
		a.workTokens = map[string]int{}
	}
	a.work[nodeID]++
	a.workTokens[nodeID] += tokens
	var once sync.Once
	return func() {
		once.Do(func() {
			a.workMu.Lock()
			defer a.workMu.Unlock()
			if a.work[nodeID]--; a.work[nodeID] <= 0 {
				delete(a.work, nodeID)
			}
			if a.workTokens[nodeID] -= tokens; a.workTokens[nodeID] <= 0 {
				delete(a.workTokens, nodeID)
			}
		})
	}
}

// activeWork is the number of turns streaming on each computer.
func (a *App) activeWork() map[string]int {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	out := make(map[string]int, len(a.work))
	for k, v := range a.work {
		out[k] = v
	}
	return out
}

// inFlightTokens is the prompt tokens of the turns streaming on each
// computer.
func (a *App) inFlightTokens() map[string]int {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	out := make(map[string]int, len(a.workTokens))
	for k, v := range a.workTokens {
		out[k] = v
	}
	return out
}

// countWork passes a turn's chunks through and ends its count when the
// stream closes or the turn ends.
func countWork(ctx context.Context, in <-chan pluginapi.ChatChunk, done func()) <-chan pluginapi.ChatChunk {
	return countWorkMeasured(ctx, in, done, nil)
}

// countWorkMeasured is countWork that also hands measured what the runtime
// reported, once the stream ends.
func countWorkMeasured(ctx context.Context, in <-chan pluginapi.ChatChunk, done func(), measured func(*pluginapi.GenerationMetrics)) <-chan pluginapi.ChatChunk {
	out := make(chan pluginapi.ChatChunk, cap(in))
	go func() {
		defer close(out)
		defer done()
		var metrics *pluginapi.GenerationMetrics
		if measured != nil {
			defer func() { measured(metrics) }()
		}
		for c := range in {
			if c.Metrics != nil {
				metrics = c.Metrics
			}
			select {
			case out <- c:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func nodeDisplayName(n contracts.Node) string {
	if n.Name != "" {
		return n.Name
	}
	if n.ID != "" {
		return n.ID
	}
	return "That computer"
}

func remoteUnreachableErr(n contracts.Node, err error) error {
	if err == nil {
		return nil
	}
	if !isConnectivityErr(err) {
		return err
	}
	return fmt.Errorf( //nolint:staticcheck // ST1005: sentence shown in the UI
		"%s is offline or unreachable. Check that Toskar is running on that computer, or change placement to Automatic.",
		nodeDisplayName(n),
	)
}

func isConnectivityErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"connection refused",
		"no such host",
		"i/o timeout",
		"timeout",
		"network is unreachable",
		"connection reset",
		"broken pipe",
		"dial tcp",
		"connectex",
		"actively refused",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr)
}

// wrapRemoteChat remaps mid-stream transport failures into a clear offline message.
func wrapRemoteChat(in <-chan pluginapi.ChatChunk, n contracts.Node) <-chan pluginapi.ChatChunk {
	out := make(chan pluginapi.ChatChunk)
	go func() {
		defer close(out)
		for chunk := range in {
			if chunk.Error != "" && isConnectivityErr(fmt.Errorf("%s", chunk.Error)) {
				chunk.Error = fmt.Sprintf(
					"%s went offline during this step. Try again when it is back, or set the role to Automatic placement.",
					nodeDisplayName(n),
				)
			}
			out <- chunk
		}
	}()
	return out
}

// forTemplate shapes messages for the model's chat template: a model with
// no system role, such as Gemma, gets the instructions marked in the first
// user message.
// withNativeTools offers a model the tools its system prompt lists in the
// request itself too, when that's the only way its calls come back, as for
// gpt-oss (#1099); the call is turned into Toskar's own protocol, so the
// turn reads it as any other.
func (a *App) withNativeTools(ctx context.Context, modelID string, req pluginapi.ChatRequest) pluginapi.ChatRequest {
	if a.Models == nil || len(req.Messages) == 0 || req.Messages[0].Role != "system" || !a.Models.NativeTools(ctx, modelID) {
		return req
	}
	if native := tools.NativeFromPrompt(req.Messages[0].Content); native != nil {
		req.Tools, req.ToolCallText = native, tools.CallText
	}
	return req
}

func (a *App) forTemplate(modelID string, messages []pluginapi.ChatMessage) []pluginapi.ChatMessage {
	if a.Models != nil && a.Models.NoSystemRole(modelID) {
		return pluginapi.FoldSystem(messages)
	}
	return messages
}

func (a *App) ensureLocalModel(ctx context.Context, modelID string) (string, error) {
	return a.ensureLocalModelWith(ctx, modelID, a.localAdapters(ctx, modelID))
}

// ensureLocalModelWith starts modelID with the given LoRA adapters loaded.
func (a *App) ensureLocalModelWith(ctx context.Context, modelID string, adapters []pluginapi.Adapter) (string, error) {
	if a.stubInference {
		return "stub://" + a.Config.Get().NodeID, nil
	}
	if modelID == "" {
		return "", contracts.Errorf("NO_MODEL_ASSIGNED", nil, "no model assigned for role")
	}
	path, err := a.Models.Path(ctx, modelID)
	if err != nil {
		return "", err
	}
	if err := a.waitForMedia(ctx, modelID); err != nil {
		return "", err
	}
	if err := a.ensureRuntime(ctx, modelID, path); err != nil {
		return "", err
	}
	a.makeRoomFor(ctx, modelID)
	if err := a.waitForRoom(ctx, modelID); err != nil {
		return "", err
	}
	if !a.steppingAside() {
		a.freeGPUFor(ctx, modelID)
	}
	loaded := a.loadingModel(modelID)
	running, err := a.Runtimes.StartModel(ctx, runtimes.Local, pluginapi.ModelStartConfig{
		ModelID: modelID, ModelPath: path, Adapters: adapters, Projector: a.Models.ProjectorPath(modelID),
		Draft:         a.draftPath(ctx, modelID),
		NoSpeculation: a.speculationOff(ctx, modelID),
		Context:       a.startWindow(ctx, modelID),
		Slots:         a.modelSlots(ctx, modelID),
	})
	loaded()
	if err != nil {
		return "", err
	}
	a.trackRunning(running)
	a.markModelUsed(modelID)
	return running.Endpoint, nil
}

func (a *App) internalChat(ctx context.Context, req nodes.RemoteChatRequest) (<-chan pluginapi.ChatChunk, error) {
	// A paired computer's request counts as chat until its stream ends, so
	// training on this computer waits for it (§60).
	work, _ := a.enterWork(ctx, share.Interactive, "paired computer", nil)
	ch, err := a.internalChatStream(ctx, req)
	if err != nil {
		work.Done()
		return nil, err
	}
	if work == nil {
		return ch, nil
	}
	out := make(chan pluginapi.ChatChunk, 16)
	go func() {
		defer close(out)
		defer work.Done()
		for chunk := range ch {
			out <- chunk
		}
	}()
	return out, nil
}

func (a *App) internalChatStream(ctx context.Context, req nodes.RemoteChatRequest) (<-chan pluginapi.ChatChunk, error) {
	var ch <-chan pluginapi.ChatChunk
	var err error
	if a.stubInference {
		ch = a.stubGenerate(req.ModelID, req.Messages)
	} else {
		endpoint, err2 := a.ensureLocalModel(ctx, req.ModelID)
		if err2 != nil {
			return nil, err2
		}
		ch, err = a.Runtimes.Chat(ctx, a.withNativeTools(ctx, req.ModelID, pluginapi.ChatRequest{
			ModelEndpoint:   endpoint,
			Messages:        a.forTemplate(req.ModelID, req.Messages),
			Stream:          true,
			Temperature:     req.Temperature,
			MaxTokens:       req.MaxTokens,
			ResponseSchema:  req.ResponseSchema,
			NoThinking:      req.NoThinking,
			ReasoningEffort: req.ReasoningEffort,
			Sampling:        req.Sampling,
		}))
		if err != nil {
			return nil, err
		}
	}
	// Cluster requests (from a paired computer) should appear on this node's Performance tab.
	if req.RequesterNodeID != "" || req.RequesterNodeName != "" {
		return a.tapClusterServeMetrics(ch, req), nil
	}
	return ch, nil
}

func (a *App) tapClusterServeMetrics(in <-chan pluginapi.ChatChunk, req nodes.RemoteChatRequest) <-chan pluginapi.ChatChunk {
	out := make(chan pluginapi.ChatChunk, 16)
	go func() {
		defer close(out)
		var metrics *pluginapi.GenerationMetrics
		for chunk := range in {
			if chunk.Metrics != nil {
				metrics = chunk.Metrics
			}
			out <- chunk
		}
		if metrics != nil {
			a.recordClusterServe(req, metrics)
		}
	}()
	return out
}

func (a *App) recordClusterServe(req nodes.RemoteChatRequest, metrics *pluginapi.GenerationMetrics) {
	if a.Metrics == nil || metrics == nil {
		return
	}
	cfg := a.Config.Get()
	from := strings.TrimSpace(req.RequesterNodeName)
	if from == "" {
		from = "another computer"
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "worker"
	}
	run := contracts.GenerationRun{
		ConversationTitle: "Helped " + from,
		ProfileName:       "Cluster request",
		ModelID:           req.ModelID,
		RuntimeID:         a.runtimeOf(req.ModelID),
		PromptTokens:      metrics.PromptTokens,
		CompletionTokens:  metrics.CompletionTokens,
		TotalTokens:       metrics.TotalTokens,
		TTFTMs:            metrics.TTFTMs,
		PromptMs:          metrics.PromptMs,
		EvalMs:            metrics.EvalMs,
		TotalMs:           metrics.TotalMs,
		PromptTokPerSec:   metrics.PromptTokPerSec,
		EvalTokPerSec:     metrics.EvalTokPerSec,
		DraftTokens:       metrics.DraftTokens,
		DraftAccepted:     metrics.DraftAccepted,
		CrossMachine:      true,
		RoleSteps: []contracts.GenerationRoleStep{{
			Role:             role,
			NodeID:           cfg.NodeID,
			NodeName:         cfg.NodeName,
			ModelID:          req.ModelID,
			PromptTokens:     metrics.PromptTokens,
			CompletionTokens: metrics.CompletionTokens,
			TotalTokens:      metrics.TotalTokens,
			TTFTMs:           metrics.TTFTMs,
			PromptMs:         metrics.PromptMs,
			EvalMs:           metrics.EvalMs,
			TotalMs:          metrics.TotalMs,
			PromptTokPerSec:  metrics.PromptTokPerSec,
			EvalTokPerSec:    metrics.EvalTokPerSec,
		}},
		CreatedAt: time.Now().UTC(),
	}
	if _, err := a.Metrics.Insert(context.Background(), run); err != nil {
		a.Logger.Warn("record cluster serve metrics", "error", err)
	}
}

// stubGenerate returns a canned completion that names this node so e2e can verify placement.
func (a *App) stubGenerate(modelID string, messages []pluginapi.ChatMessage) <-chan pluginapi.ChatChunk {
	cfg := a.Config.Get()
	ch := make(chan pluginapi.ChatChunk, 2)
	go func() {
		defer close(ch)
		if a.StubError != nil {
			if msg := a.StubError(modelID); msg != "" {
				ch <- pluginapi.ChatChunk{Error: msg, Done: true}
				return
			}
		}
		content := fmt.Sprintf("stub reply from %s (%s) model=%s", cfg.NodeName, cfg.NodeID, modelID)
		if a.StubReply != nil {
			content = a.StubReply(modelID, messages)
		}
		ch <- pluginapi.ChatChunk{Content: content}
		ch <- pluginapi.ChatChunk{
			Done: true,
			Metrics: &pluginapi.GenerationMetrics{
				CompletionTokens: 8,
				TotalTokens:      8,
				TotalMs:          1,
			},
		}
	}()
	return ch
}

// alternateNode is another online computer that has modelID, for retrying a
// turn whose model failed on failedNode before trying another model (§20,
// Execution; O6). The profile's placement rules apply.
func (a *App) alternateNode(ctx context.Context, profile profiles.Profile, role, modelID string, exclude []string) (string, bool) {
	if a.Nodes == nil || a.Scheduler == nil || modelID == "" {
		return "", false
	}
	nodeID, err := a.placeRoleWith(ctx, profile, role, modelID, nil, exclude, true)
	if err != nil || nodeID == "" || slices.Contains(exclude, nodeID) {
		return "", false
	}
	return nodeID, true
}

// thinkingOff reports whether a call with opts runs modelID without
// thinking: the call says so (#840), or the model answers first by default
// and the call didn't ask it to think (#593).
func (a *App) thinkingOff(modelID string, opts pluginapi.GenerateOptions) bool {
	if a.Models == nil {
		return opts.NoThinking
	}
	return a.Models.ThinkingOff(modelID, opts.NoThinking, opts.Thinking)
}
