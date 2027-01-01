package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"github.com/yeixio/toskar-core/internal/outbound"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/yeixio/toskar-core/internal/access"
	"github.com/yeixio/toskar-core/internal/api"
	"github.com/yeixio/toskar-core/internal/api/openai"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/benchmark"
	"github.com/yeixio/toskar-core/internal/browser"
	"github.com/yeixio/toskar-core/internal/cache"
	"github.com/yeixio/toskar-core/internal/codeexec"
	"github.com/yeixio/toskar-core/internal/comfyui"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/crashes"
	"github.com/yeixio/toskar-core/internal/diagnostics"
	"github.com/yeixio/toskar-core/internal/discovery"
	"github.com/yeixio/toskar-core/internal/diskcrypt"
	"github.com/yeixio/toskar-core/internal/egress"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/hardware"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/instances"
	"github.com/yeixio/toskar-core/internal/inventory"
	"github.com/yeixio/toskar-core/internal/join"
	"github.com/yeixio/toskar-core/internal/license"
	"github.com/yeixio/toskar-core/internal/linkcheck"
	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/internal/logs"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/models"
	modelhealth "github.com/yeixio/toskar-core/internal/models/health"
	"github.com/yeixio/toskar-core/internal/models/hfclient"
	"github.com/yeixio/toskar-core/internal/models/lifecycle"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/news"
	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/internal/notes"
	"github.com/yeixio/toskar-core/internal/ocr"
	"github.com/yeixio/toskar-core/internal/orchestrator"
	"github.com/yeixio/toskar-core/internal/orchestrator/builtin/simple"
	"github.com/yeixio/toskar-core/internal/portals"
	"github.com/yeixio/toskar-core/internal/portmap"
	"github.com/yeixio/toskar-core/internal/private"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/projects"
	"github.com/yeixio/toskar-core/internal/push"
	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/ratings"
	"github.com/yeixio/toskar-core/internal/relayclient"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/internal/replylang"
	"github.com/yeixio/toskar-core/internal/reqid"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/runtimes/external"
	"github.com/yeixio/toskar-core/internal/runtimes/llamacpp"
	"github.com/yeixio/toskar-core/internal/runtimes/mlx"
	"github.com/yeixio/toskar-core/internal/scheduler"
	"github.com/yeixio/toskar-core/internal/share"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/internal/swarm"
	"github.com/yeixio/toskar-core/internal/tasks"
	"github.com/yeixio/toskar-core/internal/telemetry"
	"github.com/yeixio/toskar-core/internal/tools"
	gittool "github.com/yeixio/toskar-core/internal/tools/git"
	"github.com/yeixio/toskar-core/internal/topiclog"
	"github.com/yeixio/toskar-core/internal/training"
	"github.com/yeixio/toskar-core/internal/updates"
	"github.com/yeixio/toskar-core/internal/usage"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/internal/webfixtures"
	"github.com/yeixio/toskar-core/internal/webtools"
	"github.com/yeixio/toskar-core/pkg/contracts"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// App is the Yggdrasil control-plane application.
type App struct {
	// startDataDir is the data folder Toskar started with: a staged restore
	// waits there for the next start (#1581).
	startDataDir string
	// restart asks Start to stop and start Toskar again.
	restart chan struct{}
	// ollamaPortErr is why the Ollama port isn't listening (#1396).
	ollamaPortErr atomic.Value
	Config        *config.Manager
	DB            *store.DB
	Bus           *events.Bus
	API           *api.Server
	Logger        *slog.Logger

	Conversations *repositories.ConversationRepo
	toolFrames    pageFrames
	Settings      *repositories.SettingsRepo
	// Portals keeps chat portals (#205).
	Portals *portals.Store
	Metrics *repositories.MetricsRepo

	Models       *models.Manager
	Runtimes     *runtimes.Manager
	Profiles     *profiles.Manager
	OrchRegistry *orchestrator.Registry
	Tasks        *tasks.Manager
	Automations  *repositories.AutomationRepo
	// People are who use this Toskar, and their roles (#206).
	People           *auth.People
	AutomationRunner *automations.Runner
	// doorGreetings keeps the door's greeting as read, by voice (#667).
	doorGreetings sync.Map
	// doorHold keeps speech loaded for a door that talks with visitors, and
	// mediaEnded is when the last picture or clip was done, in Unix
	// nanoseconds (door_ready.go).
	doorHold   atomic.Bool
	mediaEnded atomic.Int64
	Scheduler  *scheduler.Scheduler
	Tools      *tools.Registry
	Nodes      *nodes.Manager
	APIKeys    *auth.APIKeyManager
	Pairing    *auth.PairingManager
	Identity   *auth.NodeIdentity
	Benchmarks *benchmark.Runner
	HF         *hfclient.Client
	Lifecycle  *lifecycle.Sweeper
	Health     *modelhealth.Monitor
	Mimir      *mimir.Store
	Muninn     *muninn.Store
	// Projects keep chats together with what they share (#1136).
	Projects *projects.Service
	// Lists are the lists everyone shares, such as the shopping list (#1364).
	Lists *lists.Store
	// Notes are each person's notes and recordings, summarized here.
	Notes *notes.Store
	// noteAdded wakes noteLoop.
	noteAdded chan struct{}
	// Private are each person's own encrypted notes and checklists (#453).
	Private *private.Store
	// Swarms are several agents working at once, each in a chat (#1135).
	Swarms *swarm.Store
	// portKeeper keeps the router port access from anywhere uses (#456).
	portKeeper portmap.Keeper
	// relay is the relay client while access from anywhere is on (#456).
	relayMu sync.Mutex
	// tlsSwitch replaces an API certificate that names the computer (#1263).
	tlsSwitch *tlsSwitch
	// reach is the outside check's last result (#546).
	reach reachChecker
	// anywhere is access from anywhere bought in Settings (#639).
	anywhere  anywhere
	relay     *relayclient.Client
	relayStop context.CancelFunc
	// TopicLog keeps off-topic attempts (#345).
	TopicLog *topiclog.Store
	// Notifications is Gjallarhorn's notification center and delivery.
	Notifications *gjallarhorn.Hub
	// Push is the paired devices' push registrations (#460).
	Push *push.Store
	// Share admits chat, automations, benchmarks, and training by priority (§60).
	Share *share.Gate
	// Connectors are the connected services, such as GitHub (§32).
	Connectors *connectors.Manager
	// Egress records what left this computer (§63).
	Egress *egress.Log
	// Access is who did what, while recording is on (#232).
	Access *access.Log
	// sessions are the browsers signed in.
	sessions  *auth.Sessions
	recording atomic.Bool
	// Updates says when a newer Toskar is out.
	Updates *updates.Checker
	// News is the AI news from toskar.ai (#750).
	News *news.Reader
	// License is Toskar Pro's trial or Unlock, as its desktop app says (#336).
	License *license.Keeper
	// RunLog keeps each request's run trace (§35).
	RunLog *runlog.Store
	// Usage counts requests each day, with nothing they said (#344).
	Usage *usage.Store
	// Caches lists every cache and its policy (§36).
	Caches *cache.Registry
	// External is the OpenAI-compatible server whose models can be chosen
	// for a chat (#111).
	External *external.Runtime
	// Comfy is a ComfyUI an Admin connected, and ComfyFlows the workflows
	// saved for it (#958).
	Comfy      *comfyui.Client
	ComfyFlows *comfyui.Store
	secrets    *auth.SecretStore
	extMu      sync.Mutex
	extList    []contracts.Model
	extAt      time.Time
	extErr     error
	// Ratings is community model ratings (#37).
	Ratings *ratings.Service
	// identity is this computer's Bifrost key; joinTokens and networkMu
	// serve the one-line join (#40).
	identity   *auth.NodeIdentity
	joinTokens *join.Tokens
	networkMu  sync.Mutex
	capCache   *cache.Cache[inventory.Snapshot]
	// knowledgeModels are knowledge's embedding and reranking models.
	knowledgeModels *knowledgeModels
	// tokenCounts keeps counts from models' tokenizers (§66).
	tokenCounts *cache.Cache[int]
	// tokenize counts with a running model; tests replace it.
	tokenize func(ctx context.Context, endpoint, text string) (int, error)
	// windows keeps each running llama-server's actual window (endpoint ->
	// tokens), and shapes each model file's GGUF shape (path -> gguf.Info),
	// for the context gauge (#230).
	windows sync.Map
	shapes  sync.Map
	// fills is whether each model file can fill in the middle (path -> bool).
	fills sync.Map
	// startWindows keeps the window each chat model starts with here
	// (autoKey -> tokens, #962), worked out once from the hardware.
	startWindows sync.Map
	// remoteSlots keeps how many requests each paired computer's models
	// answer at once (remoteSlotKey -> slots, #1135), as they last said.
	remoteSlots sync.Map
	// SwarmSlots, when set, stands in for the slots a swarm counts on for
	// a model on a computer (tests).
	SwarmSlots func(nodeID, modelID string) int
	// raisedWindows keeps a bigger window a request asked a model for
	// (model id -> raisedWindow, #962).
	raisedWindows sync.Map
	// steadyHW is this computer's hardware, detected once (steadyHardware).
	steadyHW struct {
		sync.Mutex
		inv   contracts.HardwareInventory
		known bool
	}
	// window reads a running model's window; tests replace it.
	window func(ctx context.Context, endpoint string) (int, error)
	// sampler keeps a day of the daemon's memory and goroutines (#231).
	sampler *diagnostics.Sampler
	// live keeps a day of this computer's CPU, memory, and GPU figures (#317).
	live *telemetry.Sampler
	// StubReply, when set with stub inference, scripts what the stub model
	// says, for the quality test set (§64). It sees every prompt.
	StubReply func(modelID string, messages []pluginapi.ChatMessage) string
	// StubError, when set with stub inference, is the error the stub model
	// fails with instead of answering, or "" to answer.
	StubError func(modelID string) string
	// MCP runs the MCP tool sources the person added.
	MCP *mcp.Manager
	// events run automations when a tool source says something happened.
	events *eventTriggers
	// WebTools are web APIs turned into tools (#1139).
	WebTools *webtools.Store
	// Artifacts holds chat attachments and files the assistant produced.
	Artifacts  *artifacts.Store
	summarizer *muninn.Summarizer
	// memTotal caches this computer's memory for Auto model choice.
	memTotal atomic.Uint64
	// failedModels maps a model id to when it last could not answer.
	failedModels sync.Map
	// deviceUse maps a model id to when another device last used or warmed
	// it up, so the idle sweeper keeps it loaded (#498); deviceClock is the
	// time for it, time.Now when nil.
	// runtimeSetup lets one llama.cpp setup run at a time (#610).
	runtimeSetup sync.Mutex
	deviceUse    sync.Map
	deviceClock  func() time.Time
	// modelLoads counts the loads in progress by model id: a model being
	// loaded for a request is in use, though it hasn't answered yet.
	modelLoads sync.Map // model id -> *atomic.Int32
	// pinStopped holds the models kept running that the person stopped,
	// and pinLoading those the keeper is loading now (#966).
	pinStopped sync.Map
	// linkChecker asks linked sites whether their pages open (#209).
	linkChecker linkcheck.Checker
	pinLoading  sync.Map
	// pinYielded holds the models kept running that were stopped to make
	// room for another, until it's unloaded (#966).
	pinYielded sync.Map // model id -> yield
	// instances is where Toskars on this machine announce themselves
	// (#602); nil announces nothing.
	instances *instances.Registry
	crashes   *crashes.Watch
	// started is when this Toskar first announced itself.
	started     time.Time
	startedOnce sync.Once
	// warming holds the model ids a warm-up is loading now (#498), and
	// warmWait its loads, so a shutdown or a test can wait for them.
	warming sync.Map
	// mainModel holds the main chat model's id for a minute (#1472).
	mainModel mainModelCache
	warmWait  sync.WaitGroup
	// work counts turns streaming on each computer, by node ID.
	workMu sync.Mutex
	work   map[string]int
	// workTokens are the prompt tokens of the turns in work, by computer,
	// and speeds what each computer measured: placement predicts time to
	// answer from them (#836). chatPlaces is where each chat's last turn
	// ran, whose prompt cache has it.
	workTokens map[string]int
	// learning holds the chats waiting for an idle learning pass (#1589).
	learning learnQueue
	// importSuggest is each person's look through imported chats for things to remember (#1578).
	importSuggest importSuggestions
	// chatMeaning indexes chat messages for search by meaning (#1585);
	// meaningEmbedder replaces the embedding model in tests.
	chatMeaning     chatMeaning
	meaningEmbedder func(ctx context.Context) (embedder, error)
	speeds          scheduler.Speeds
	// spread is the Spread requests on each computer and model (#1135);
	// spreadFind and spreadOpen stand in for finding and readying their
	// targets in tests.
	spread     spreadLanes
	spreadFind func(ctx context.Context, profile profiles.Profile, need int) ([]spreadTarget, error)
	spreadOpen func(ctx context.Context, t spreadTarget, need int) (openai.RawRoute, error)
	placesMu   sync.Mutex
	chatPlaces map[string]chatPlace
	// Speech transcribes audio and reads text aloud (Gungnir §18–19).
	Speech *speech.Engine
	// voiceWorker keeps live voice mode's speech models loaded (#795).
	voiceWorker *speech.Worker
	// frames keeps recent videos' sampled frames (#191).
	frames frameCache
	// animals are the visits animal alerts have told about, and
	// animalEyes stands in for the model in tests (#1508).
	animals    animalVisits
	animalEyes func(ctx context.Context, shot cameraShot) (seenAnimal, error)
	// toolNet places heavy tools on the computer that suits them, and
	// portable are the tools it can place (Gungnir §14–16).
	toolNet *remotetools.Network
	// peerMedia remembers paired computers' image and video setup (#153).
	peerMedia peerMediaCache
	portable  []remotetools.Portable
	// peerSources offers the tool sources paired computers share (#1593).
	peerSources *remotetools.PeerSources
	// Images makes and edits images on this computer (Gungnir §17).
	Images *imagegen.Setup
	// Video makes short clips on this computer (Gungnir §27).
	Video *imagegen.Setup
	// videoEngine makes them, and knows how long a clip takes here, for
	// estimating a longer video before it starts (#790).
	videoEngine *imagegen.Engine
	// imageEngine makes pictures; a newer stable-diffusion.cpp renders one with it before it is kept (#1574).
	imageEngine *imagegen.Engine
	// media is the picture or clip being made here, which holds memory
	// and model starts until it ends (#541).
	media mediaHold
	// browser runs each chat's isolated browser (Gungnir §26).
	browser *browser.Manager
	// health turns computer and model health changes into notifications.
	health *healthNotices
	// runs maps a conversation id to its running turn, so Stop can cancel it.
	runs     sync.Map
	Training *training.Service
	// python manages the private Python environments for training and OCR.
	python *pyenv.Manager

	hw *hardware.Detector
	// accel holds the facts the acceleration state needs (acceleration.go).
	accel accelFacts
	// discoveryMu guards advertiser, which settings changes, renames, and
	// shutdown replace or stop from different requests.
	discoveryMu sync.Mutex
	advertiser  *discovery.Advertiser
	internal    *nodes.InternalServer

	stubInference bool
	// aside is whether another program has the graphics card (#1363).
	// othersReader reads what other programs do with it in its place, in
	// tests.
	aside        asideState
	othersReader func(ctx context.Context) (telemetry.Others, bool)
	// wakes wakes paired computers, and awake keeps this one awake while it
	// works for one (#1362).
	wakes wakeState
	awake stayAwake
	// moving is this computer's part in moving Toskar to another (#1581).
	moving moving

	// bifrostBoundLoopback is true when the Bifrost listener started on loopback;
	// enabling discovery later requires a process restart to rebind to the LAN.
	bifrostBoundLoopback  bool
	discoveryNeedsRestart bool

	cancel context.CancelFunc
	wg     sync.WaitGroup
	// depState is when each dependency was last checked and updated (#1564).
	depState dependencyState
}

// Options configures application startup.
type Options struct {
	DataDir string
	WebRoot fs.FS
	Logger  *slog.Logger
	// Instances is the folder Toskars on this machine announce themselves
	// in (#602); nil, as in tests, neither announces nor looks.
	Instances *instances.Registry
	// Crashes knows whether the last run stopped unexpectedly (#1661); nil,
	// as in tests, never does.
	Crashes *crashes.Watch
}

// New constructs and wires the application.
func New(opts Options) (*App, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	// Lines logged with a request's context carry its ID (#71).
	logger = slog.New(reqid.Handler(logger.Handler()))
	// A quality run answers the web from fixed pages (tests/quality/web.json)
	// so every model reads the same thing; never on for real use. Read
	// before anything is opened, so a bad file leaves nothing behind.
	var web *webfixtures.Fixtures
	if path := config.Env("WEB_FIXTURES"); path != "" {
		var err error
		if web, err = webfixtures.Load(path); err != nil {
			return nil, fmt.Errorf("web fixtures: %w", err)
		}
	}

	// A Toskar that moved to another computer sets its data aside (#1581).
	if moved, err := backup.SetAsideMoved(opts.DataDir); err != nil {
		return nil, fmt.Errorf("set aside what moved to another computer: %w", err)
	} else if moved && opts.Logger != nil {
		opts.Logger.Info("this computer's Toskar moved to another; its data is set aside")
	}
	// A backup restored from Settings or the first run waits, unpacked and
	// checked, until nothing has the data folder open: now (#1581).
	if applied, aside, err := backup.ApplyStaged(opts.DataDir, time.Now()); err != nil {
		return nil, fmt.Errorf("restore the backup: %w", err)
	} else if applied && opts.Logger != nil {
		opts.Logger.Info("restored a backup", "set_aside", aside)
	}
	cfgMgr, err := config.NewManager(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := cfgMgr.Update(func(c *config.Config) {
		config.ApplyEnvOverrides(c)
	}); err != nil {
		return nil, fmt.Errorf("apply env config: %w", err)
	}
	cfg := cfgMgr.Get()

	if cfg.NodeID == "" {
		nodeID := uuid.NewString()
		if err := cfgMgr.Update(func(c *config.Config) { c.NodeID = nodeID }); err != nil {
			return nil, fmt.Errorf("assign node id: %w", err)
		}
		cfg = cfgMgr.Get()
	}

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	bus := events.NewBus(128)
	convRepo := repositories.NewConversationRepo(db.SQL)
	people := auth.NewPeople(db.SQL)
	settingsRepo := repositories.NewSettingsRepo(db.SQL)
	metricsRepo := repositories.NewMetricsRepo(db.SQL)
	// Before anything connects (#232).
	if err := restoreNothingLeaves(context.Background(), settingsRepo); err != nil {
		return nil, fmt.Errorf("read whether anything may leave this computer: %w", err)
	}

	secrets := auth.NewSecretStore(cfg.DataDir)
	identity, err := auth.LoadOrCreateIdentity(secrets, cfg.NodeID)
	if err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}

	catalog, err := models.NewCatalog(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	modelStorage := models.NewStorage(db.SQL, cfg.ModelsDir)
	downloader := models.NewDownloader(modelStorage, bus, db.SQL)
	downloader.QuotaLimitBytes = func(ctx context.Context) (uint64, error) {
		gb, err := settingsRepo.GetInt(ctx, "model_storage_limit_gb", 0)
		if err != nil || gb <= 0 {
			return 0, nil
		}
		return uint64(gb) * 1024 * 1024 * 1024, nil
	}
	modelMgr := models.NewManager(catalog, modelStorage, downloader, bus)
	if presets, err := models.LoadPresets(cfg.DataDir); err == nil {
		modelMgr.SetPresets(presets)
	}
	modelMgr.SyncDynamic(context.Background())
	modelMgr.ReadHeaders(context.Background())

	llamaClient := llamacpp.NewClient()
	rtRegistry := runtimes.NewRegistry()
	llamaRT := llamacpp.New(cfg.RuntimesDir, cfg.LogsDir)
	healthMonitor := modelhealth.NewMonitor(modelhealth.DefaultSettings())
	healthMonitor.Log = logger
	healthMonitor.Probe = llamacpp.Probe
	var ratingsRef atomic.Pointer[ratings.Service]
	healthMonitor.Publish = func(evt modelhealth.Event) {
		bus.Publish(events.New(evt.Type, evt.Payload))
		// A model that stopped working on this computer counts against it
		// in the runtime observations a shared rating may include.
		if r := ratingsRef.Load(); r != nil && evt.Type == modelhealth.EventFailed {
			if node, _ := evt.Payload["node_id"].(string); node == "" || node == cfgMgr.Get().NodeID {
				model, _ := evt.Payload["model_id"].(string)
				reason, _ := evt.Payload["reason"].(string)
				r.RecordCrash(context.Background(), model, reason == modelhealth.ReasonOOM)
			}
		}
	}
	rtRegistry.Register(llamaRT)
	// Models in Apple's MLX format, on Apple silicon (#72).
	var mlxRT *mlx.Runtime
	if mlx.Supported() {
		mlxRT = mlx.New(cfg.LogsDir)
		rtRegistry.Register(mlxRT)
	}
	extRuntime := external.New(external.Config{BaseURL: mustNormalizeExternal(cfg.ExternalOpenAIURL)})
	rtRegistry.Register(extRuntime)
	rtMgr := runtimes.NewManager(rtRegistry, db.SQL, bus, llamaClient)
	rtMgr.OnStart = func(ctx context.Context, modelID string, err error) {
		if r := ratingsRef.Load(); r != nil {
			r.RecordStart(ctx, modelID, err)
		}
	}

	profileMgr := profiles.NewManager(db.SQL)
	if err := profileMgr.EnsurePresets(context.Background()); err != nil {
		return nil, fmt.Errorf("profiles: %w", err)
	}

	orchReg := orchestrator.NewRegistry()
	orchReg.Register(simple.New())

	sched := scheduler.New(bus)
	wd, _ := os.Getwd()
	toolReg := tools.NewRegistry(wd, bus)
	// Every tool call is audited (Gungnir §13); records expire with run records.
	toolReg.SetAudit(tools.NewAuditLog(db.SQL))

	pairing := auth.NewPairingManager(db.SQL, identity)
	if err := pairing.RecomputeFingerprints(context.Background()); err != nil {
		logger.Warn("recompute paired computer fingerprints", "error", err)
	}
	apiKeyMgr := auth.NewAPIKeyManager(db.SQL, secrets)

	if key, err := secrets.Read(externalKeySecret); err == nil {
		c := extRuntime.Config()
		c.APIKey = strings.TrimSpace(key)
		extRuntime.SetConfig(c)
	}
	a := &App{
		startDataDir:  opts.DataDir,
		restart:       make(chan struct{}, 1),
		instances:     opts.Instances,
		crashes:       opts.Crashes,
		People:        people,
		External:      extRuntime,
		Comfy:         newComfyUI(cfg, secrets),
		ComfyFlows:    &comfyui.Store{Path: filepath.Join(cfg.DataDir, "comfyui", "workflows.json")},
		secrets:       secrets,
		Share:         share.New(0),
		Config:        cfgMgr,
		DB:            db,
		Bus:           bus,
		Logger:        logger,
		Conversations: convRepo,
		Settings:      settingsRepo,
		Portals:       portals.NewStore(db.SQL),
		Metrics:       metricsRepo,
		Models:        modelMgr,
		Runtimes:      rtMgr,
		Profiles:      profileMgr,
		OrchRegistry:  orchReg,
		Scheduler:     sched,
		Tools:         toolReg,
		APIKeys:       apiKeyMgr,
		Pairing:       pairing,
		Identity:      identity,
		hw:            &hardware.Detector{DataPath: cfg.DataDir, MaxAge: hardwareMaxAge, StaleAge: hardwareStaleAge},
		stubInference: config.EnvTruthy("STUB_INFERENCE"),
		Health:        healthMonitor,
	}
	healthMonitor.Stopper = llamaStopper{rt: rtMgr}
	healthMonitor.Memory = a.memoryPressure
	// llama.cpp updated by itself is recorded in What left this computer.
	llamaRT.Updated = func(ctx context.Context, from, to string) {
		a.recordDownload(ctx, "github.com", "llama.cpp "+to+", replacing "+from+", so newer models load")
		a.Logger.InfoContext(ctx, "llama.cpp updated", "from", from, "to", to)
	}
	// The CUDA build, for models bigger than an NVIDIA card (#1200), is
	// about 700 MB, so it follows llama.cpp's own updates switch.
	llamaRT.CUDAAllowed = func(ctx context.Context) bool {
		return !a.stubInference && a.dependencyUpdatesOn(ctx, "llamacpp")
	}
	llamaRT.CUDAInstalled = func(ctx context.Context, tag string) {
		a.recordDownload(ctx, "github.com", "llama.cpp "+tag+"'s CUDA build, which runs models bigger than the graphics card faster")
	}
	// A model that started before didn't load on the new release, so the one
	// before came back (#1574): Settings › About › Dependencies says so.
	llamaRT.RolledBack = func(ctx context.Context, from, to string) {
		a.noteDependency(ctx, "llamacpp", true, true, fmt.Errorf("llama.cpp %s didn't load a model that worked on %s, so Toskar went back to %s and skips %s", from, to, to, from))
		a.Logger.WarnContext(ctx, "llama.cpp rolled back", "from", from, "to", to)
	}
	exited := func(instanceID, modelID string, exitCode int, stderrTail string) {
		a.Health.ReportProcessExit(instanceID, exitCode, stderrTail)
		a.Logger.Info("model runtime exited", "model_id", modelID, "running_model_id", instanceID, "exit_code", exitCode)
	}
	llamaRT.OnProcessExit(exited)
	if mlxRT != nil {
		mlxRT.OnProcessExit(exited)
	}

	if a.stubInference {
		if err := modelMgr.EnsureStubModel(context.Background()); err != nil {
			return nil, fmt.Errorf("stub model: %w", err)
		}
		logger.Info("stub inference enabled", "model_id", models.StubModelID)
	}
	// Record what leaves this computer: web tools and connected services
	// as they run, and chats sent to servers elsewhere (§63).
	a.Egress = egress.New(db.SQL)
	a.Access = access.New(db.SQL)
	a.sessions = auth.NewSessions(db.SQL)
	a.restoreSignOut(context.Background())
	if err := a.restoreAccessRecord(context.Background()); err != nil {
		return nil, err
	}
	a.RunLog = runlog.NewStore(db.SQL)
	a.Usage = usage.New(db.SQL)
	toolReg.SetObserver(a.recordToolEgress)
	toolReg.SetBlocked(a.toolGoesOnline)
	a.watchReached()
	// Model files, as they're asked for (#1415).
	downloader.Nearby = a.nearbyFiles
	downloader.Fetched = func(ctx context.Context, modelID, url string) { a.recordFetch(ctx, url, "model "+modelID) }
	rtMgr.OnRemote = func(ctx context.Context, host string) {
		a.Egress.Add(ctx, egress.ExternalServer, host, "prompt and conversation")
	}
	// Connected services add tools; their credentials stay in the secrets
	// directory and are added only when a tool runs (§32).
	a.Connectors = connectors.NewManager(db.SQL, secrets, toolReg, connectors.GitHub{}, connectors.HomeAssistant{}, connectors.Email{}, connectors.Calendar{}, connectors.Flights{}, connectors.Reolink{}, connectors.Frigate{}, connectors.Sonarr, connectors.Radarr, connectors.Lidarr, connectors.Jellyfin{}, connectors.Plex{}, connectors.Seerr{})
	// A Reolink camera's reolink-cli is Toskar's own copy, which it keeps
	// at the version it was built with (#1559). A sandboxed app can't run
	// what it downloads.
	connectors.SetReolinkTools(cfg.RuntimesDir, !pyenv.Sandboxed() && !pyenv.InContainer(cfg.RuntimesDir))
	if err := a.Connectors.Load(context.Background()); err != nil {
		logger.Warn("load connected services", "error", err)
	}
	// MCP tool sources add tools the same way. Their tool lists are kept,
	// so none is started until a tool is needed.
	a.MCP = mcp.NewManager(db.SQL, secrets, toolReg, version.Version, logger)
	a.events = &eventTriggers{app: a}
	a.MCP.Sample = a.mcpSample
	a.MCP.PluginsDir = filepath.Join(cfg.DataDir, "plugins")
	// TOSKAR_PLUGIN_LIST_URL reads another plugin directory, such as a test
	// copy.
	a.MCP.DirectoryURL = config.Env("PLUGIN_LIST_URL")
	a.MCP.DirectoryCopy = filepath.Join(cfg.DataDir, "cache", "plugins.json")
	a.MCP.OwnPorts = func() []int { return []int{cfg.APIPort, cfg.InternalPort} }
	if pyenv.Sandboxed() || pyenv.InContainer(cfg.DataDir) {
		a.MCP.BundlesOff = "the Mac App Store's Toskar can't run programs from a file; the one from toskar.ai can"
	}
	a.usePluginRules(context.Background())
	// Each git.push, to where it goes (#1415).
	gittool.Pushed = a.recordPush
	// Connecting, signing in, and npx or uvx fetching a source (#1415).
	a.MCP.Reached = func(ctx context.Context, download bool, to, detail string) {
		kind := egress.Connector
		if download {
			kind = egress.Download
		}
		a.Egress.Add(context.WithoutCancel(ctx), kind, to, detail)
	}
	if err := a.MCP.Load(context.Background()); err != nil {
		logger.Warn("load tool sources", "error", err)
	}
	// Web APIs an Admin turned into tools (#1139); each call is listed in
	// What left this computer.
	a.WebTools = webtools.NewStore(db.SQL, secrets, toolReg)
	a.WebTools.Reached = func(ctx context.Context, to, detail string) {
		a.Egress.Add(context.WithoutCancel(ctx), egress.Connector, to, detail)
	}
	if err := a.WebTools.Load(context.Background()); err != nil {
		logger.Warn("load web API tools", "error", err)
	}
	// After connected tools are in the catalog, so turning one off sticks.
	a.loadDisabledTools(context.Background())

	bench := benchmark.NewRunner()
	bench.ModelPath = modelMgr.Path
	bench.StartModel = func(ctx context.Context, modelID, modelPath string) (pluginapi.RunningModel, error) {
		return rtMgr.StartModel(ctx, runtimes.Local, pluginapi.ModelStartConfig{
			ModelID: modelID, ModelPath: modelPath, Adapters: a.localAdapters(ctx, modelID),
			Projector: modelMgr.ProjectorPath(modelID), NoSpeculation: a.speculationOff(ctx, modelID),
			Draft: a.draftPath(ctx, modelID), Context: a.startWindow(ctx, modelID),
			Slots: a.modelSlots(ctx, modelID),
		})
	}
	bench.StartSized = func(ctx context.Context, modelID, modelPath string, window, slots int) (pluginapi.RunningModel, error) {
		return rtMgr.StartModel(ctx, runtimes.Local, pluginapi.ModelStartConfig{
			ModelID: modelID, ModelPath: modelPath, Adapters: a.localAdapters(ctx, modelID),
			Projector: modelMgr.ProjectorPath(modelID), NoSpeculation: a.speculationOff(ctx, modelID),
			Draft: a.draftPath(ctx, modelID), Context: window, Slots: slots,
		})
	}
	// Both ways of the guessing test ignore the model's own choice (#1337).
	bench.StartGuessing = func(ctx context.Context, modelID, modelPath string, window int, guess bool) (pluginapi.RunningModel, error) {
		return rtMgr.StartModel(ctx, runtimes.Local, pluginapi.ModelStartConfig{
			ModelID: modelID, ModelPath: modelPath, Adapters: a.localAdapters(ctx, modelID),
			Projector: modelMgr.ProjectorPath(modelID), NoSpeculation: !guess,
			Draft: a.draftPath(ctx, modelID), Context: window, Slots: 1,
		})
	}
	// Without guessing ahead, whose draft stays on the card (#1337).
	bench.StartSplit = func(ctx context.Context, modelID, modelPath string, window, layers int) (pluginapi.RunningModel, error) {
		return rtMgr.StartModel(ctx, runtimes.Local, pluginapi.ModelStartConfig{
			ModelID: modelID, ModelPath: modelPath, Adapters: a.localAdapters(ctx, modelID),
			Projector: modelMgr.ProjectorPath(modelID), NoSpeculation: true,
			GPULayers: layers, Context: window, Slots: 1,
		})
	}
	meter := telemetry.NewReader()
	bench.CardWatts = func(ctx context.Context) (float64, bool) { return cardWatts(meter.Read(ctx)) }
	bench.Computers = a.benchmarkComputers
	bench.ToolsPrompt = a.benchmarkTools
	bench.Shape = func(ctx context.Context, modelID string, req pluginapi.ChatRequest) pluginapi.ChatRequest {
		req = a.withNativeTools(ctx, modelID, req)
		req.Messages = a.forTemplate(modelID, req.Messages)
		return req
	}
	bench.MaxSlots = llamacpp.MaxSlots
	bench.ModelWindow = func(_ context.Context, modelID string) int {
		if entry, ok := modelMgr.Catalog().Get(modelID); ok {
			return entry.Context
		}
		return 0
	}
	bench.Fingerprint = a.benchmarkFingerprint
	bench.Admit = func(ctx context.Context, waiting func(string)) (benchmark.Turn, error) {
		work, err := a.enterWork(ctx, share.Benchmark, "benchmark", waiting)
		return benchmark.Turn{Release: work.Done, Overtaken: work.Overtaken()}, err
	}
	bench.StopModel = func(ctx context.Context, instanceID string) error {
		return rtMgr.StopModel(ctx, runtimes.Local, instanceID)
	}
	bench.ListRunning = func(ctx context.Context) ([]pluginapi.RunningModel, error) {
		return rtMgr.ListRunning(ctx, runtimes.Local)
	}
	bench.Chat = rtMgr.Chat
	bench.Measured = func(m contracts.BenchmarkSample) {
		a.speeds.Observe(cfg.NodeID, m.ModelID, scheduler.Sample{
			PromptTokens: m.PromptTokens, CompletionTokens: m.CompletionTokens,
			PrefillPerSec: m.PromptTokPerSec, DecodePerSec: m.EvalTokPerSec,
			Benchmark: true,
		})
	}
	bench.Done = func(job contracts.BenchmarkJob) {
		a.saveSpeeds()
		a.benchmarkDone(job)
	}
	a.loadSpeeds()
	a.Benchmarks = bench

	a.Nodes = nodes.NewManager(db.SQL, bus, pairing, cfg.NodeID, cfg.NodeName, a.detectHardware)
	a.Nodes.SetLocalTraining(a.isTraining)
	a.Nodes.SetLocalAside(a.steppingAside)
	a.Nodes.SetAdvertiseAddr(a.bifrostAdvertiseAddr)
	a.Nodes.SetStaticPeers(cfg.StaticPeers)
	_ = a.syncInternalBind()

	a.Tasks = tasks.NewManager(db.SQL, bus, profileMgr, orchReg, rtMgr, sched, toolReg, a.listNodes, modelMgr.Path)
	a.Tasks.SetClusterHooks(a.placeRole, func(ctx context.Context, nodeID, modelID string, messages []pluginapi.ChatMessage) (<-chan pluginapi.ChatChunk, error) {
		return a.generateOnNode(ctx, nodeID, modelID, "", "", messages)
	})

	// Spread's lines count each model's slots as swarms do.
	a.spread.slots = a.swarmSlots
	openaiHandler := &openai.Handler{
		Profiles: profileMgr,
		Runtimes: rtMgr,
		Chat:     a,
		Bus:      bus,
		Auth:     a.openAIAuth,
		// Chat completions also learn what the key may ask of the assistant (§62).
		Permissions: a.openAIPermissions,
		// A request that can't fit its model's window is refused before it
		// runs, and a chat that overflows answers 400 with its code (#840).
		Window: a.knownWindow,
		Grow:   a.growWindow,
		// raw:<model> drives a model on this computer directly (#843).
		Raw:       a.rawModel,
		RawModels: a.rawModels,
		FillsIn:   a.fillsIn,
		// A request with its own tools runs on the model the turn would use (#1450).
		ToolModel: a.toolModel,
		// swarm:<profile> (#1135): Spread for an editor agent's requests
		// with their own tools, and a full swarm for the rest.
		Spread: a.spreadRoute,
		Swarm:  a.swarmTurn,
		// Ollama's /api/embed uses the knowledge embedding model (#1356).
		Embed: a.ollamaEmbed,
		// OpenAI's audio endpoints use Whisper and live voice's voices (#1357).
		Transcribe: a.openaiTranscribe,
		Speak:      a.openaiSpeak,
		// A picture sent by its address is fetched from there (#1415).
		PictureFetched: func(ctx context.Context, raw string) {
			host := raw
			if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
				host = u.Hostname()
				u.RawQuery, u.Fragment = "", ""
				raw = u.String()
			}
			a.Egress.Add(context.WithoutCancel(ctx), egress.WebPage, host, "a picture an API request sent by its address: "+raw)
		},
		ErrorCode: func(text string) string {
			code, _ := chatErrorCode(text)
			return code
		},
	}

	webRoot := opts.WebRoot
	if webRoot == nil {
		if root, err := api.ResolveWebRoot(cfg.WebUIDir); err == nil {
			webRoot = root
		}
	}

	a.API = api.NewServer(api.Dependencies{
		Config:   cfgMgr,
		Bus:      bus,
		Logger:   logger,
		WebRoot:  webRoot,
		OpenAI:   openaiHandler,
		Hardware: a.detectHardware,
		ListConversations: func(ctx context.Context) ([]contracts.Conversation, error) {
			return convRepo.List(ctx)
		},
		SearchConversations: a.SearchConversations,
		ChatShares:          &api.ChatSharer{Share: a.ShareChat, Get: a.ChatShareOf, List: a.SharedChats, Stop: a.StopSharingChat, Shared: a.SharedChat},
		CreateConversation: func(ctx context.Context, title, profileID, modelID string) (contracts.Conversation, error) {
			return convRepo.Create(ctx, title, profileID, modelID)
		},
		Compact: &api.Compacter{Summary: a.ConversationSummary, Edit: a.EditConversationSummary, Now: a.CompactConversation,
			NewChat: a.ConversationFromSummary, SetOff: a.Conversations.SetCompactOff},
		SetConversationProject: func(ctx context.Context, id, project string) error {
			return a.Conversations.SetProject(ctx, id, project)
		},
		SetConversationProjectID: func(ctx context.Context, id, projectID string) error {
			return a.Conversations.SetProjectID(ctx, id, projectID)
		},
		UpdateConversation: func(ctx context.Context, id string, title, profileID, modelID *string, memoryOff *bool) (contracts.Conversation, error) {
			return convRepo.Update(ctx, id, repositories.ConversationPatch{
				Title:     title,
				ProfileID: profileID,
				ModelID:   modelID,
				MemoryOff: memoryOff,
			})
		},
		RecognizeUpload:        a.recognizeUpload,
		DeleteConversation:     a.deleteConversation,
		DeleteConversations:    a.deleteConversations,
		PreviewChatImport:      a.previewChatImport,
		ImportChats:            a.importChats,
		ChatImports:            a.chatImports,
		ImportSuggestions:      a.ImportSuggestions,
		StartImportSuggestions: a.StartImportSuggestions,
		RemoveImportedChats:    a.removeImportedChats,
		ListMessages: func(ctx context.Context, id string) ([]contracts.Message, error) {
			return convRepo.ListMessages(ctx, id)
		},
		ShowVersion:          convRepo.ShowVersion,
		RemoteReach:          a.remoteReach,
		CheckReach:           a.checkReach,
		Transcribe:           a.transcribeRecording,
		Voice:                a.voiceParts,
		SpeechVoices:         a.speechVoices,
		Features:             a.Features,
		SetUpFeature:         a.SetUpFeature,
		Dependencies:         a.Dependencies,
		UpdateDependency:     a.UpdateDependency,
		SetDependencyUpdates: a.SetDependencyUpdates,
		SetSpeechVoice:       a.setSpeechVoice,
		VoicePersonas:        personaStore{a},
		InstallKitten:        a.installKitten,
		RemoveKitten:         a.removeKitten,
		InstallCloning:       a.installCloning,
		RemoveCloning:        a.removeCloning,
		AddClonedVoice:       a.addClonedVoice,
		RemoveClonedVoice:    a.removeClonedVoice,
		RouteSecret:          a.routeSecret,
		RelayName:            func() string { return relayName(a.Config.Get()) },
		DeviceRelayToken:     a.deviceRelayToken,
		SetRelayToken:        a.setRelayTokenFromDevice,
		Subscription:         a.subscription,
		StartCheckout:        a.startCheckout,
		ManageSubscription:   a.manageSubscription,
		CancelCheckout:       a.cancelCheckout,
		MoveSubscription:     a.moveSubscription,
		GetSettings: func(ctx context.Context) (contracts.SettingsView, error) {
			return a.settingsView(ctx)
		},
		OwnThinkingSound:       a.OwnThinkingSound,
		OwnAvatar:              a.OwnAvatar,
		CarAvatar:              a.CarAvatar,
		SetOwnAvatar:           a.SetOwnAvatar,
		ForgetOwnAvatar:        a.ForgetOwnAvatar,
		SetOwnThinkingSound:    a.SetOwnThinkingSound,
		ForgetOwnThinkingSound: a.ForgetOwnThinkingSound,
		UpdateSettings: func(ctx context.Context, patch map[string]any) (contracts.SettingsView, error) {
			if err := a.applySettingsPatch(ctx, patch); err != nil {
				return contracts.SettingsView{}, err
			}
			return a.settingsView(ctx)
		},
		ResetApp: a.ResetApp,
		ListPerformance: func(ctx context.Context, sort, order string, limit int) ([]contracts.GenerationRun, error) {
			if a.Metrics == nil {
				return []contracts.GenerationRun{}, nil
			}
			return a.Metrics.List(ctx, repositories.ListFilter{Sort: sort, Order: order, Limit: limit})
		},
		ListBenchmarkWorkloads: func() []contracts.BenchmarkWorkload {
			return a.Benchmarks.ListWorkloads()
		},
		StartBenchmark: func(ctx context.Context, req contracts.BenchmarkRequest) (*contracts.BenchmarkJob, error) {
			// Detach from the HTTP request context so the job survives after 202.
			return a.Benchmarks.Start(context.Background(), req)
		},
		GetBenchmark: func(ctx context.Context, id string) (*contracts.BenchmarkJob, error) {
			return a.Benchmarks.Get(id)
		},
		ListBenchmarks: func(ctx context.Context) ([]contracts.BenchmarkJob, error) {
			return a.Benchmarks.List(), nil
		},
		CancelBenchmark: func(ctx context.Context, id string) error {
			return a.Benchmarks.Cancel(id)
		},
		ExportDiagnostics: func(ctx context.Context, includeConversations bool) (string, error) {
			return a.exportDiagnostics(ctx, includeConversations)
		},
		LiveFigures: a.liveAll,
		GPUSetup:    a.gpuSetup,
		RuntimeHistory: func() diagnostics.RuntimeHistory {
			if a.sampler == nil {
				return diagnostics.RuntimeHistory{Now: diagnostics.Sample()}
			}
			return a.sampler.History()
		},
		ListLogs: func(ctx context.Context) ([]logs.Entry, error) {
			return (&logs.Store{Dir: a.Config.Get().LogsDir}).List()
		},
		TookPicture: func(ctx context.Context, device string) {
			a.tookPicture(ctx, "reolink", device)
		},
		SendReport: a.sendReport,
		Crashes:    opts.Crashes,
		GetLog: func(ctx context.Context, name string, tailBytes int64) (logs.Content, error) {
			return (&logs.Store{Dir: a.Config.Get().LogsDir}).ReadTail(name, tailBytes)
		},
		Version: func() contracts.VersionResponse {
			offer := version.CurrentOffer()
			return contracts.VersionResponse{
				Version: offer.Version, Commit: offer.Commit,
				BuildDate: version.BuildDate, Product: "Yggdrasil",
				License: offer.License, Source: offer.Source,
			}
		},
		ListModels: a.listModelsCluster,
		RecommendModels: func(ctx context.Context, purpose string) (contracts.Recommendation, error) {
			hw, _ := a.detectHardware(ctx)
			return modelMgr.Recommend(ctx, purpose, hw, a.communitySignals(ctx))
		},
		ModelsFit: a.modelsFitAll,
		BrowseModels: func(ctx context.Context, query string, limit int) ([]contracts.BrowseModel, error) {
			if a.HF == nil {
				a.HF = hfclient.New()
			}
			a.recordModelSearch(ctx, "search: "+query)
			// On a Mac that runs Apple's MLX format, those models too (#1709).
			if a.Models.RunsMLX() {
				return a.HF.SearchWithMLX(ctx, query, limit)
			}
			return a.HF.Search(ctx, query, limit)
		},
		ModelStore:     a.modelStore,
		QualityResults: a.qualityResults,
		InstallModel: func(ctx context.Context, id string, wait bool, nodeID string) error {
			return a.installModelOn(ctx, id, nodeID, wait)
		},
		AcceptModelLicense:      a.AcceptModelLicense,
		ModelLicenseAcceptances: a.ModelLicenseAcceptances,
		InstallModelFromURL: func(ctx context.Context, req contracts.InstallFromURLRequest, wait bool) (string, error) {
			return a.installFromURLOn(ctx, req, wait)
		},
		DeleteModel: func(ctx context.Context, id, nodeID string) error {
			return a.deleteModelOn(ctx, id, nodeID)
		},
		ImportModel:           a.Models.ImportFile,
		ModelUploadPath:       a.Models.UploadPath,
		AdoptModelUpload:      a.Models.AdoptUpload,
		FindModelsInOtherApps: a.Models.FindOtherApps,
		PreviewModelURL:       a.Models.PreviewURL,
		UpdateAddedModel:      a.Models.UpdateAdded,
		SetModelProjector:     a.Models.SetProjector,
		SetModelSpeculation:   a.setModelSpeculation,
		SetModelAlwaysRunning: a.setAlwaysRunning,
		SetModelContext:       a.setModelContext,
		SetModelSlots:         a.setModelSlots,
		ListRunningModels:     a.listRunningAll,
		Acceleration:          a.healthAcceleration,
		StartModel: func(ctx context.Context, id, nodeID string) (contracts.RunningModelView, error) {
			a.pinStopped.Delete(id)
			return a.startModel(ctx, id, nodeID)
		},
		StopModel: func(ctx context.Context, instanceID, nodeID string) error {
			if nodeID == "" || nodeID == a.Config.Get().NodeID || nodeID == "local" {
				a.stoppedByPerson(ctx, instanceID)
			}
			return a.stopModel(ctx, instanceID, nodeID)
		},
		WarmModel:    a.warmChat,
		ListProfiles: profileMgr.List,
		CreateProfile: func(ctx context.Context, p contracts.AIProfile) (contracts.AIProfile, error) {
			return profileMgr.Create(ctx, p)
		},
		GetProfile: profileMgr.Get,
		TryTopics: func(ctx context.Context, profileID string, draft *contracts.TopicPolicy, message string) (any, error) {
			return a.TryTopics(ctx, profileID, draft, message)
		},
		TopicAttempts: func(ctx context.Context, profileID string, days int) (any, error) {
			return a.TopicAttempts(ctx, profileID, days)
		},
		MarkOnTopic: a.MarkOnTopic,
		UpdateProfile: func(ctx context.Context, p contracts.AIProfile) (contracts.AIProfile, error) {
			if err := profileMgr.Update(ctx, p); err != nil {
				return contracts.AIProfile{}, err
			}
			return profileMgr.Get(ctx, p.ID)
		},
		DeleteProfile: a.deleteProfile,
		ResetProfile:  profileMgr.ResetPreset,
		ListRuntimes:  rtMgr.List,
		InstallRuntime: func(ctx context.Context, id string) error {
			// The person asked for it, so it's recorded, not told (#1415).
			a.recordDownload(ctx, "api.github.com, github.com", runtimeName(id)+": installed from Settings")
			return rtMgr.Install(ctx, id, runtimes.InstallOptions{})
		},
		ListNodes: func(ctx context.Context) ([]contracts.Node, error) {
			return a.listNodesWithHardware(ctx)
		},
		RefreshDiscovery:      a.Nodes.RefreshDiscovery,
		StartPairing:          a.Nodes.StartPairing,
		ClaimPairing:          a.Nodes.ClaimPairing,
		ApprovePairing:        a.Nodes.ApprovePairing,
		ListPairingOffers:     a.Nodes.ListIncomingOffers,
		ReceivePairingOffer:   a.Nodes.ReceiveOffer,
		LookupOutboundPairing: a.Nodes.LookupOutbound,
		RevokeNode:            a.Nodes.Revoke,
		UpdateNode:            a.updateNode,
		WakeNode:              a.wakeNode,
		ListTasks:             a.Tasks.List,
		CreateTask:            a.Tasks.Create,
		GetTask:               a.Tasks.Get,
		RunTask:               a.Tasks.Run,
		DecideTool:            toolReg.Decide,
		DescribeTool:          func(ctx context.Context, id string) (any, error) { return a.describeTool(ctx, id) },
		ListToolRuns: func(ctx context.Context, toolID, conversationID string, limit int) (any, error) {
			return tools.NewAuditLog(db.SQL).List(ctx, tools.AuditFilter{ToolID: toolID, ConversationID: conversationID, Limit: limit})
		},
		ListTools: func(ctx context.Context) (any, error) {
			return a.listToolViews(ctx)
		},
		SetToolEnabled:       a.setToolEnabled,
		TestTool:             a.testTool,
		ToolActivity:         toolReg.Recent,
		ToolProviders:        a.toolProviders,
		ListAPIKeys:          apiKeyMgr.List,
		CreateAPIKey:         apiKeyMgr.Create,
		RevokeAPIKey:         apiKeyMgr.Revoke,
		RotateAPIKey:         apiKeyMgr.Rotate,
		SetAPIKeyPermissions: a.setAPIKeyPermissions,
		VerifyAPIKey:         apiKeyMgr.Verify,
		People:               a.People,
		Portals:              a.Portals,
		Sessions:             a.sessions,
		Invites:              auth.NewInvites(db.SQL),
		PeopleActivity:       auth.NewActivity(db.SQL),
		RemovePerson:         a.RemovePerson,
		Devices:              &auth.DevicePairer{CreateKey: apiKeyMgr.CreateDevice, CreateCompanion: apiKeyMgr.CreateCompanion, Companions: apiKeyMgr.Companions, SetPermissions: apiKeyMgr.SetPermissions},
		PhoneAddress:         a.phoneAddress,
		EnableLANForPhone:    a.enableLANForPhone,
		StopChat:             a.StopChatFor,
		ChatTurn:             a.ChatTurn,
		BrowserView:          a.BrowserView,
		ToolPages:            a,
		TakeOverBrowser:      a.TakeOverBrowser,
		HandBackBrowser:      a.HandBackBrowser,
		BrowserInput:         a.BrowserInput,
		CloseBrowser:         a.CloseBrowser,
		Chat: func(w http.ResponseWriter, r *http.Request, conversationID, profileID, modelID, message string, stream bool, execution string) error {
			return a.HandleHTTPChat(w, r, conversationID, profileID, modelID, message, stream, execution)
		},
	})

	a.HF = hfclient.New()
	// A model installed from Hugging Face gets its checksum and, for a
	// vision model, its projector from the repository (#191).
	// A download's preview says how much space is left (#611).
	modelMgr.FreeDisk = hardware.FreeDisk
	modelMgr.Resolve = func(ctx context.Context, sourceURL string) (models.ModelFile, *models.ModelFile, error) {
		repo, err := a.HF.Resolve(ctx, sourceURL)
		if err != nil {
			return models.ModelFile{}, nil, err
		}
		model := models.ModelFile{URL: repo.Model.URL, SHA256: repo.Model.SHA256, SizeBytes: repo.Model.Size}
		if repo.Projector == nil {
			return model, nil, nil
		}
		return model, &models.ModelFile{URL: repo.Projector.URL, SHA256: repo.Projector.SHA256, SizeBytes: repo.Projector.Size}, nil
	}
	modelMgr.ResolveMLX = func(ctx context.Context, repoURL string) (hfclient.MLXRepo, error) {
		return a.HF.MLX(ctx, repoURL)
	}
	a.setupCaches()
	a.Lifecycle = &lifecycle.Sweeper{
		Logger: logger,
		OnUnload: func(inst lifecycle.Instance) {
			a.Bus.Publish(events.New(events.ModelUnloaded, map[string]any{
				"model_id":    inst.ModelID,
				"instance_id": inst.InstanceID,
				"reason":      "idle",
			}))
		},
		List: func(ctx context.Context) ([]lifecycle.Instance, error) {
			views, err := a.localRunningViews(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]lifecycle.Instance, 0, len(views))
			for _, v := range views {
				inst := lifecycle.Instance{InstanceID: v.InstanceID, ModelID: v.ModelID}
				if v.LastUsedAt != nil {
					inst.LastUsed = *v.LastUsedAt
				} else if t, ok := runtimeLastUsed.Load(v.ModelID); ok {
					inst.LastUsed = t.(time.Time)
				}
				out = append(out, inst)
			}
			return out, nil
		},
		Stop: func(ctx context.Context, instanceID string) error {
			return a.stopModelLocal(ctx, instanceID)
		},
		Keep: func(ctx context.Context, inst lifecycle.Instance) bool {
			return a.keepLoaded(inst.ModelID) || a.keptAsMain(ctx, inst.ModelID)
		},
		Settings: func(ctx context.Context) (string, int, error) {
			mode, _ := a.Settings.GetString(ctx, "model_lifecycle", "automatic")
			mins, _ := a.Settings.GetInt(ctx, "idle_unload_minutes", 15)
			return mode, mins, nil
		},
	}

	// Gjallarhorn: every notice is kept in the notification center; the
	// desktop is one delivery channel.
	a.Notifications = gjallarhorn.NewHub(db.SQL, bus, desktopChannel{
		settings: settingsRepo,
		send:     automations.OSSender{},
		toShell:  shellNotices(bus, config.Env("DESKTOP_NOTIFICATIONS")),
	})
	a.health = newHealthNotices()
	// Email and webhook destinations keep their passwords and signing
	// secrets in the secrets directory, and what they send is recorded in
	// What left this computer.
	a.Notifications.SetSecrets(secrets)
	a.Notifications.SetSettings(settingsRepo)
	a.Notifications.SetEgress(a.Egress)
	a.Notifications.SetTranslator(a.translateNotice)
	// The Toskar apps, through the push relay (#460).
	a.Push = push.NewStore(db.SQL)
	a.API.BindNotifications(a.Notifications)
	a.API.BindConnectors(a.Connectors)
	a.API.BindWebTools(a.WebTools)
	a.API.BindToolAccess(a)
	a.API.BindClientTools(clienttools.NewHub(a.Tools))
	a.API.BindMCP(a.MCP, mcp.NewServer(a.mcpBackend()), ctlPath)
	a.API.BindPersonal(a)
	a.API.BindPrivacy(a)
	a.API.BindAccessRecord(a)
	a.Updates = &updates.Checker{
		Current:   version.Version,
		Supported: updateCheckSupported,
		On: func(ctx context.Context) bool {
			on, err := settingsRepo.GetBool(ctx, updates.Setting, true)
			return err == nil && on
		},
		Sent: func(ctx context.Context, host, detail string) {
			a.Egress.Add(ctx, egress.UpdateCheck, host, detail)
		},
	}
	a.API.BindUpdates(a.Updates)
	a.News = &news.Reader{
		// TOSKAR_NEWS_URL reads another feed, such as a test copy.
		URL: config.Env("NEWS_URL"),
		Dir: filepath.Join(cfg.DataDir, "news"),
		On: func(ctx context.Context) bool {
			on, err := settingsRepo.GetBool(ctx, news.Setting, false)
			return err == nil && on
		},
		Sent: func(ctx context.Context, host, detail string) {
			a.Egress.Add(ctx, egress.News, host, detail)
		},
	}
	a.API.BindNews(a.News, &news.Translator{Dir: a.News.Dir, Translate: a.translateNotice, Busy: a.busy})
	// The Toskar Pro desktop app starts Core with a secret
	// (TOSKAR_SHELL_SECRET) and sets its trial or Unlock with it.
	a.License = license.Open(cfg.DataDir)
	a.API.BindLicense(a.License, config.Env("SHELL_SECRET"))
	a.Ratings = a.newRatings(cfg)
	ratingsRef.Store(a.Ratings)
	a.API.BindRatings(a.Ratings)
	a.identity = identity
	if client := newPushClient(a); client != nil {
		a.Notifications.SetPush(&pushSender{store: a.Push, client: client, logger: a.Logger})
		a.API.BindPush(a.Push, client)
	}
	a.joinTokens = &join.Tokens{DB: db.SQL}
	a.API.BindNetwork(a)
	a.API.BindExternal(a)
	a.API.BindComfyUI(a)
	a.API.BindBackups(a)
	a.API.BindMoves(a)
	a.API.BindRuns(a.RunLog)
	a.API.BindCapabilities(a)
	a.API.BindCaches(a)

	autoRepo := repositories.NewAutomationRepo(db.SQL)
	a.Automations = autoRepo
	a.AutomationRunner = &automations.Runner{
		Store:  systemAutomations{autoRepo},
		Exec:   automationExecutor{app: a},
		Notify: automationNotifier{settings: settingsRepo, send: automations.OSSender{}, hub: a.Notifications},
		Bus:    bus,
		Logger: logger,
		Post:   a.postAutomationResult,
		Watch:  triggerWatcher{},
		Hold:   a.handingOver,
		Pause: func(ctx context.Context, id string) error {
			enabled := false
			_, err := a.Automations.Update(auth.WithSystem(ctx), id, automations.Patch{Enabled: &enabled}, time.Now())
			return err
		},
	}
	a.API.BindAutomations(api.Dependencies{
		ListAutomations:       a.listAutomations,
		CreateAutomation:      a.createAutomation,
		AnimalAlerts:          a.animalAlerts,
		Dashboard:             a.dashboard,
		SetAnimalAlert:        a.setAnimalAlert,
		GetAutomation:         a.automationDetail,
		ListAutomationRuns:    a.Automations.RunsPage,
		ClearAutomationRuns:   a.clearAutomationRuns,
		DeleteAutomationRun:   a.Automations.DeleteRun,
		ContinueAutomationRun: a.continueAutomationRun,
		MakeHookLink:          a.makeHookLink,
		RunHook:               a.runHook,
		UpdateAutomation: func(ctx context.Context, id string, patch automations.Patch) (automations.Automation, error) {
			return a.Automations.Update(ctx, id, patch, time.Now())
		},
		DeleteAutomation:  a.Automations.Delete,
		RunAutomation:     a.AutomationRunner.RunNow,
		PreviewAutomation: a.AutomationRunner.Preview,
		ParseAutomation:   a.parseAutomation,
		PauseAutomation: func(ctx context.Context, id string) (automations.Automation, error) {
			enabled := false
			return a.Automations.Update(ctx, id, automations.Patch{Enabled: &enabled}, time.Now())
		},
		ResumeAutomation: func(ctx context.Context, id string) (automations.Automation, error) {
			enabled := true
			return a.Automations.Update(ctx, id, automations.Patch{Enabled: &enabled}, time.Now())
		},
	})

	a.Mimir = mimir.NewStore(db.SQL, filepath.Join(cfg.DataDir, "knowledge"))
	// Database and API knowledge, each time it's fetched (#1415).
	a.Mimir.Reached = func(ctx context.Context, to, detail string) {
		a.Egress.Add(context.WithoutCancel(ctx), egress.Connector, to, detail)
	}
	a.Mimir.MayUse = a.mayUseKnowledge
	a.Mimir.SetSecrets(secrets)
	// The file store comes first: the tools below read and attach chat files.
	a.Artifacts = artifacts.NewStore(db.SQL, filepath.Join(cfg.DataDir, "artifacts"))
	a.Artifacts.KeepFor = a.keepAutomationFiles
	// Pictures in a chat completion are kept as files while its turn runs (#830).
	openaiHandler.Pictures = a.Artifacts
	a.python = pyenv.New(filepath.Join(cfg.RuntimesDir, "python"))
	if mlxRT != nil {
		mlxRT.Python = a.python
		modelMgr.MLXUnavailable = func() string {
			if a.python.Unavailable(mlx.Spec()) != "" {
				return models.MLXSandboxed
			}
			return ""
		}
	}
	a.python.Installed = func(spec pyenv.Spec) { a.pythonInstalled(context.Background(), spec) }
	// Newer packages an update put in place stay in use (#1574).
	a.loadPythonUpgrades(context.Background())
	a.Mimir.SetRecognizer(&ocr.Recognizer{Python: a.python, WorkDir: filepath.Join(cfg.DataDir, "knowledge", "ocr-jobs")})
	// Code runs only inside the operating system's sandbox (Gungnir §20).
	a.Tools.Register(&codeexec.Tool{Python: a.python, Sandbox: codeexec.Detect(), Store: a.Artifacts,
		WorkDir: filepath.Join(cfg.DataDir, "code-runs"), PythonRoot: a.python.Root})
	// Speech runs on this computer; models are kept with the runtimes.
	a.Speech = &speech.Engine{Python: a.python, Dir: filepath.Join(cfg.RuntimesDir, "speech")}
	a.Speech.Fetching = a.recordDownload
	a.voiceWorker = &speech.Worker{Engine: a.Speech, Choice: a.chosenVoice, Persona: a.pickedPersona, Hold: a.doorHold.Load}
	// A model started after cloning is installed leaves it room on the card.
	llamacpp.GPUReserveMiB = a.Speech.CloneGPUReserveMiB
	// One started while a game has the card stays off it (#1363).
	llamacpp.StepAside = a.steppingAside
	// A Kitten an update moved past the pinned one keeps speaking (#1574).
	a.loadKittenVersion(context.Background())
	a.toolNet = a.newToolNetwork(cfg)
	a.peerSources = a.newPeerSources()
	a.registerPortable(&speech.TranscribeTool{Engine: a.Speech, Store: a.Artifacts})
	a.registerPortable(&speech.SynthesizeTool{Engine: a.Speech, Store: a.Artifacts})
	a.API.BindSpeech(a.Speech, a.Artifacts)
	knowledgeModels := newKnowledgeModels(a)
	a.knowledgeModels = knowledgeModels
	a.Mimir.SetModels(knowledgeModels)
	a.Muninn = muninn.NewStore(db.SQL)
	a.TopicLog = topiclog.New(db.SQL)
	// Memories are found by meaning too, in any language, with the same
	// embedding model as knowledge (multilingual spec §18).
	a.Muninn.SetEmbedder(func(ctx context.Context) (muninn.Embedder, error) {
		emb, err := knowledgeModels.Embedder(ctx)
		if err != nil || emb == nil {
			return nil, err
		}
		return emb, nil
	})
	a.summarizer = &muninn.Summarizer{Store: a.Muninn}
	a.API.BindMemory(a.Muninn)
	a.API.BindLearning(a)
	a.Tools.Register(&artifacts.CreateTool{Store: a.Artifacts, Fonts: &artifacts.Fonts{Dir: filepath.Join(cfg.DataDir, "fonts"),
		Fetched: func(ctx context.Context, url string) {
			a.recordFetch(ctx, url, "a font for a PDF in Chinese, Japanese or Korean")
		}}})
	a.Tools.Register(&artifacts.AnalyzeTool{Store: a.Artifacts})
	a.Tools.Register(&scheduleTool{app: a})
	// The AI news and the person's own automation results, to read out in
	// any chat, such as in the car (toskar-apps#142).
	a.Tools.Register(&newsTool{news: a.News})
	a.Tools.Register(&resultsTool{store: a.Automations})
	// Questions over the person's databases and spreadsheets (#1372).
	a.Tools.Register(&dataSchemaTool{app: a})
	a.Tools.Register(&dataQueryTool{app: a})
	a.Tools.Register(&dataRememberTool{app: a})
	a.API.BindArtifacts(a.Artifacts)
	a.API.BindKnowledge(a.Mimir)
	a.Projects = &projects.Service{Store: projects.NewStore(db.SQL), Files: a.Mimir, Memories: a.Muninn,
		DeleteChats: func(ctx context.Context, ids []string) error {
			_, err := a.deleteConversations(ctx, ids)
			return err
		},
		ReadChat: a.readChat}
	if a.People != nil {
		a.Projects.People = a.People
	}
	a.API.BindProjects(a.Projects)
	a.Lists = lists.NewStore(db.SQL)
	a.API.BindLists(a.Lists)
	a.Notes = notes.NewStore(db.SQL)
	a.Notes.Label = a.speakerLabel
	a.noteAdded = make(chan struct{}, 1)
	a.API.BindNotes(&noteService{app: a})
	a.Private = private.NewStore(db.SQL, secrets)
	a.API.BindPrivate(a.Private)
	a.Swarms = swarm.NewStore(db.SQL)
	// A swarm's agents end with Core: one left running is stopped.
	if err := a.Swarms.FailRunning(context.Background()); err != nil {
		a.Logger.Warn("stop swarms left running", "error", err)
	}
	a.API.BindSwarms(&swarmService{app: a})
	// A media.json in the data folder replaces the built-in picture and
	// clip models (#551); one that isn't fully pinned is refused.
	if path := filepath.Join(cfg.DataDir, "manifests", "models", "media.json"); fileExists(path) {
		if err := imagegen.UseManifest(path); err != nil {
			logger.Warn("media.json refused; using the built-in models", "path", path, "error", err)
		}
	}
	a.Images = a.newImageSetup(cfg)
	if a.Images != nil {
		a.Images.Updated = func(archive string) { a.imagesUpdated(context.Background(), archive) }
	}
	images := &imagegen.Engine{Setup: a.Images, WorkDir: filepath.Join(cfg.DataDir, "image-jobs"), Room: a.mediaRoom, Logger: logger}
	a.imageEngine = images
	a.loadImagesRelease(context.Background())
	a.registerMaker(&imagegen.GenerateTool{Engine: images, Store: a.Artifacts}, comfyui.ForPictures)
	a.registerPortable(&imagegen.EditTool{Engine: images, Store: a.Artifacts})
	a.registerPlaces(cfg)
	a.registerBrowser(cfg)
	a.API.BindImages(a.Images)
	a.Video = a.newVideoSetup(cfg)
	videos := &imagegen.Engine{Setup: a.Video, WorkDir: filepath.Join(cfg.DataDir, "video-jobs"), What: "video generation", Room: a.mediaRoom, Logger: logger}
	a.registerMaker(&imagegen.VideoTool{Engine: videos, Store: a.Artifacts}, comfyui.ForClips)
	a.registerPortable(&imagegen.ExtendTool{Engine: videos, Store: a.Artifacts})
	a.registerPortable(&imagegen.ShotsTool{Engine: videos, Store: a.Artifacts})
	a.Tools.Register(&imagegen.ClipEditTool{Store: a.Artifacts})
	a.videoEngine = videos
	a.Tools.Register(&comfyTool{app: a})
	a.API.BindVideo(a.Video)
	a.API.BindRemoteMediaSetup(a.RemoteMediaSetup)
	a.API.BindMediaElsewhere(a.mediaElsewhere)
	a.Training = a.newTrainingService()
	if err := a.Training.Recover(context.Background()); err != nil {
		return nil, fmt.Errorf("training: %w", err)
	}
	a.API.BindTraining(a.Training, modelMgr.Catalog().List)
	openaiHandler.Specialized = a.Training.DeployedModels

	acceptor := a.newJoinAcceptor()
	a.internal = nodes.NewInternalServer(nodes.InternalDeps{
		Config:          a.Config.Get(),
		Logger:          logger,
		Identity:        identity,
		Pairing:         pairing,
		Hardware:        a.detectHardware,
		Live:            a.localLive,
		ListModels:      a.listModelsForPeers,
		InstallModel:    modelMgr.Install,
		InstallFromURL:  modelMgr.InstallFromURL,
		DeleteModel:     modelMgr.Delete,
		ListRunning:     a.localRunningViews,
		StartModel:      a.startModelLocal,
		StopModel:       a.stopModelLocal,
		Chat:            a.internalChat,
		Raw:             a.internalRaw,
		ReceiveOffer:    a.Nodes.ReceiveOffer,
		CompletePairing: a.Nodes.CompletePairing,
		LookupOutbound:  a.Nodes.LookupOutbound,
		Training:        a.Training.RemoteHandler(),
		Tools:           remotetools.Handler(a.portable, a.enterToolWork, sharedSources{a.MCP}),
		Media:           a.mediaSetupHandler(),
		Move:            a.moveHandler(),
		Files:           a.nearbyHandler(),
		TrainingActive:  a.isTraining,
		SteppingAside:   a.steppingAside,
		WakeCards:       a.wakeCards,
		Working:         a.awake.begin,
		JoinHello:       acceptor.Hello,
		Join:            acceptor.Join,
		Leave:           a.peerLeft,
	})

	if web != nil {
		webfixtures.Register(a.Tools, web)
		logger.Warn("web tools answer from test pages, not the internet", "file", config.Env("WEB_FIXTURES"))
	}

	return a, nil
}

// hardwareMaxAge is how long a look at this computer's hardware holds: long
// enough for one turn's several questions, short enough that free memory
// and disk stay current (#795).
const hardwareMaxAge = 10 * time.Second

// hardwareStaleAge is how old a look may be and still answer while a fresh
// one runs behind it: a spoken conversation pauses longer than
// hardwareMaxAge between turns, and the turn shouldn't wait on the look.
const hardwareStaleAge = 5 * time.Minute

func (a *App) detectHardware(ctx context.Context) (contracts.HardwareInventory, error) {
	return a.hw.Detect(ctx)
}

func (a *App) openAIAuth(r *http.Request) error {
	return a.authorizeControlRequest(r)
}

// openAIPermissions authorizes a chat completion and returns what its key
// may ask of the assistant, and the request's context carrying whose it is
// (#206): the key's person, or the Owner for a request from this computer
// without one. A key's limits apply even on this computer; a request here
// without a key gets the defaults.
func (a *App) openAIPermissions(r *http.Request) (auth.APIKeyPermissions, context.Context, error) {
	if err := a.authorizeControlRequest(r); err != nil {
		return auth.APIKeyPermissions{}, nil, err
	}
	owner := auth.PrincipalFrom(r.Context())
	if a.People != nil {
		if p, err := a.People.Get(r.Context(), auth.OwnerID); err == nil {
			owner.Person = p
		}
	}
	ownerCtx := auth.WithPrincipal(r.Context(), owner)
	// A request on this computer without a key is the Owner's, so it may
	// drive a model directly too (#843).
	local := auth.DefaultAPIKeyPermissions()
	local.Raw = true
	token, err := auth.BearerToken(r)
	if err != nil || token == "" {
		return local, ownerCtx, nil
	}
	rec, err := a.APIKeys.Verify(r.Context(), token)
	if err != nil {
		if config.ListensBeyondLoopback(a.Config.Get().APIHost) && !auth.FromThisComputer(r) {
			return auth.APIKeyPermissions{}, nil, err
		}
		// On this computer a key is optional; a wrong one gets the defaults.
		return local, ownerCtx, nil
	}
	principal := auth.Principal{Person: auth.Person{ID: rec.PersonID, Role: auth.RoleOwner}, Via: auth.ViaAPIKey, KeyID: rec.ID, KeyProfile: rec.Permissions.Profile, Device: rec.Kind == auth.KindDevice}
	if a.People != nil {
		person, err := a.People.Active(r.Context(), rec.PersonID)
		if err != nil {
			return auth.APIKeyPermissions{}, nil, fmt.Errorf("this key's person can no longer use Toskar")
		}
		principal.Person = person
	}
	return rec.Permissions, auth.WithPrincipal(r.Context(), principal), nil
}

func (a *App) authorizeControlRequest(r *http.Request) error {
	if auth.FromThisComputer(r) {
		return nil
	}
	if !config.ListensBeyondLoopback(a.Config.Get().APIHost) {
		// Bound to loopback, so nothing needs a key, but a device's
		// connection from before network access was turned off does.
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); err != nil || ip == nil || ip.IsLoopback() {
			return nil
		}
	}
	token, err := auth.BearerToken(r)
	if err != nil {
		return err
	}
	if _, err := a.APIKeys.Verify(r.Context(), token); err != nil {
		return err
	}
	return nil
}

// staleDeviceKey reports a device key that's likely left over (#1266): never
// used a day after it was made, as after an unfinished pairing, or not used
// for 90 days. The web's Devices list marks the same keys.
func staleDeviceKey(k auth.APIKeyRecord, now time.Time) bool {
	const day = 24 * time.Hour
	if k.LastUsed == nil {
		return now.Sub(k.CreatedAt) > day
	}
	return now.Sub(*k.LastUsed) > 90*day
}

// whoCanConnect counts what could use the API from the network: API keys,
// connected devices, a trusted proxy or OpenID Connect provider that signs
// people in, and people other than the Owner, who sign in with a password
// or still have a link to choose one, or an Owner who chose one (#206,
// #711).
func (a *App) whoCanConnect(ctx context.Context) (contracts.NetworkAccess, error) {
	var n contracts.NetworkAccess
	keys, err := a.APIKeys.List(ctx)
	if err != nil {
		return n, err
	}
	for _, k := range keys {
		if k.Kind == auth.KindDevice {
			n.Devices++
			if staleDeviceKey(k, time.Now()) {
				n.StaleDevices++
			}
		} else {
			n.Keys++
		}
	}
	cfg := a.Config.Get()
	if proxy, err := cfg.Proxy(); err == nil && proxy != nil {
		n.SignInService = true
	}
	if cfg.OIDC.Issuer != "" {
		n.SignInService = true
	}
	if a.People == nil {
		return n, nil
	}
	people, err := a.People.List(ctx)
	if err != nil {
		return n, err
	}
	for _, p := range people {
		if p.Disabled == nil && (p.SignIn || p.Role != auth.RoleOwner) {
			n.People++
		}
	}
	return n, nil
}

// someoneCanConnect reports whether anything could use the API from the
// network (see whoCanConnect).
func (a *App) someoneCanConnect(ctx context.Context) (bool, error) {
	n, err := a.whoCanConnect(ctx)
	return n.Anyone(), err
}

// requireKeyForRemoteBind refuses a non-loopback control API with no key.
// TOSKAR_API_KEY (or YGGDRASIL_API_KEY), when set, is hashed and stored if it is not already valid.
func (a *App) requireKeyForRemoteBind(ctx context.Context) error {
	cfg := a.Config.Get()
	if !config.ListensBeyondLoopback(cfg.APIHost) {
		return nil
	}
	if supplied := strings.TrimSpace(config.Env("API_KEY")); supplied != "" {
		if _, err := a.APIKeys.Adopt(ctx, "bootstrap", supplied); err != nil {
			return fmt.Errorf("configure API key: %w", err)
		}
		return nil
	}
	can, err := a.someoneCanConnect(ctx)
	if err != nil {
		return err
	}
	if !can {
		// Turned on in the app, such as by Connect a device, with no device
		// ever connecting: nothing could connect without a key, so go back
		// to this computer only rather than refuse to start (#216). A host
		// set in the environment, as in Docker, still needs a key.
		if cfg.LANAPIEnabled && config.Env("API_HOST") == "" {
			a.Logger.WarnContext(ctx, "local network access turned off: no API key or phone can use it")
			return a.Config.Update(func(c *config.Config) {
				c.LANAPIEnabled, c.APIHost = false, config.DefaultBindLoopback
			})
		}
		return fmt.Errorf("%w (api host %s)", auth.ErrAPIKeyRequired, cfg.APIHost)
	}
	return nil
}

// Start runs the API server until context cancellation.
func (a *App) Start(ctx context.Context) error {
	// Live profiles for diagnosing a running daemon, only when asked for
	// and only on this computer (#231).
	if addr := config.Env("PPROF"); addr != "" {
		if got, err := diagnostics.ServeProfiles(ctx, addr); err != nil {
			a.Logger.WarnContext(ctx, "profiles not served", "error", err)
		} else {
			a.Logger.InfoContext(ctx, "profiles served", "addr", "http://"+got.String()+"/debug/pprof/")
		}
	}
	ctx, a.cancel = context.WithCancel(ctx)
	// The sampler runs on the context Shutdown cancels: on the caller's, a
	// Start that failed early (such as without an API key) left Shutdown
	// waiting for it forever.
	a.sampler = diagnostics.NewSampler()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.sampler.Run(ctx)
	}()
	if a.Updates != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.Updates.Run(ctx)
		}()
	}
	if a.Notes != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.noteLoop(ctx)
		}()
	}
	// The outside check of access from anywhere (#546).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.reachLoop(ctx)
	}()
	// Access from anywhere bought in Settings: its token, and renewals (#639).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.anywhereLoop(ctx)
	}()
	if a.peerSources != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.peerSources.Run(ctx, peerSourcesEvery)
		}()
	}
	a.startLive(ctx)
	// Tasks an earlier run left pending or running can't finish now, and
	// chats from before chat tasks were settled never left pending.
	if n, err := a.Tasks.SettleInterrupted(ctx); err == nil && n > 0 {
		a.Logger.InfoContext(ctx, "settled tasks left unfinished", "count", n)
	}
	a.notifyFromEvents(ctx)
	a.Notifications.Start(ctx)
	a.watchCapabilities(ctx)
	a.keepRunRecordsTidy(ctx)
	a.upgradeRuntimeBuilds(ctx)
	a.keepBackingUp(ctx)
	_ = a.syncInternalBind()
	// A mistake in the trusted proxies stops the start rather than letting
	// people in another way (#206).
	if _, err := a.Config.Get().Proxy(); err != nil {
		return err
	}
	if settings, err := a.Config.Get().OIDCSettings(); err != nil {
		return err
	} else if _, err := auth.NewOIDC(settings); err != nil {
		return err
	}
	// An Admin from the environment first, who counts as someone who can
	// connect (#592).
	if err := a.seedAdmin(ctx); err != nil {
		return err
	}
	if err := a.requireKeyForRemoteBind(ctx); err != nil {
		return err
	}
	cfg := a.Config.Get()
	if err := a.enableBackgroundWhenScheduled(ctx); err != nil && a.Logger != nil {
		a.Logger.WarnContext(ctx, "could not keep the daemon running for schedules", "error", err)
	}
	if cfg.DiscoveryEnabled && (cfg.InternalHost == "" || cfg.InternalHost == "127.0.0.1" || cfg.InternalHost == "localhost") {
		_ = a.Config.Update(func(c *config.Config) { c.InternalHost = "0.0.0.0" })
		cfg = a.Config.Get()
	}

	a.Logger.InfoContext(ctx, "toskar starting",
		"version", version.Version,
		"node_id", cfg.NodeID,
		"data_dir", cfg.DataDir,
		"api", cfg.APIAddr(),
		"bifrost", cfg.InternalAddr(),
		"advertise", a.bifrostAdvertiseAddr(),
		"discovery", cfg.DiscoveryEnabled,
	)

	host := cfg.InternalHost
	a.bifrostBoundLoopback = host == "" || host == "127.0.0.1" || host == "localhost"

	if cfg.DiscoveryEnabled || len(cfg.StaticPeers) > 0 {
		if cfg.DiscoveryEnabled {
			adv, err := startAdvertise(cfg, true)
			if err != nil {
				a.Logger.WarnContext(ctx, "mdns advertise failed", "error", err)
			} else {
				a.discoveryMu.Lock()
				a.advertiser = adv
				a.discoveryMu.Unlock()
			}
		}
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			// Immediate + short retries so Docker static peers come up across container boot order.
			for i := 0; i < 15; i++ {
				_ = a.Nodes.RefreshDiscovery(ctx)
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = a.Nodes.RefreshDiscovery(ctx)
				}
			}
		}()
	}

	// Keep paired-computer liveness fresh so chat placement can reuse it,
	// whether or not discovery is on.
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ticker := time.NewTicker(nodes.LivenessInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.Nodes.RefreshPairedLiveness(ctx)
			}
		}
	}()

	if a.Lifecycle != nil {
		a.Lifecycle.Start(ctx)
	}
	// Models kept running load now, and again if one stops (#966).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.runPinnedKeeper(ctx)
	}()
	// Speech stays loaded for a door that talks with visitors.
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.keepDoorsReady(ctx)
	}()
	// How to wake paired computers is learned while they're awake (#1362).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer a.awake.close()
		a.learnWakes(ctx)
	}()
	// A game or another program on the graphics card has it to itself (#1363).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.watchOthers(ctx)
	}()
	// The main chat model loads now when Toskar keeps it ready (#1472).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.readyMainModel(ctx)
	}()
	if a.MCP != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.MCP.Run(ctx)
		}()
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.newerPluginsLoop(ctx)
		}()
	}
	a.indexKnowledge(ctx)
	// Admins hear once of a newer generation of an installed model (#593).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.noticeNewerModels(ctx)
	}()
	if a.AutomationRunner != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.AutomationRunner.Start(ctx)
		}()
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.digestLoop(ctx)
		}()
		// Device triggers run automations as their devices change (#586).
		if a.Connectors != nil && a.Automations != nil {
			d := &deviceTriggers{app: a, last: map[string]time.Time{}, now: time.Now}
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				d.loop(ctx)
			}()
		}
		// Events of plugins and other tool sources run them too (#587).
		if a.MCP != nil && a.Automations != nil {
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				a.events.loop(ctx)
			}()
		}
	}
	if a.Portals != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.portalRetentionLoop(ctx)
		}()
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.speedsLoop(ctx)
	}()
	// Old chats go when an Admin chose so (#232).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.chatRetentionLoop(ctx)
	}()
	// A task swarm's branches are kept for a week (#1135).
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.swarmBranchesLoop(ctx)
	}()
	if a.Health != nil {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.Health.Run(ctx)
		}()
	}

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		addr := cfg.InternalAddr()
		a.Logger.InfoContext(ctx, "starting bifrost listener", "addr", addr)
		if err := a.internal.ListenAndServe(addr); err != nil && ctx.Err() == nil {
			a.Logger.ErrorContext(ctx, "internal server failed", "error", err, "addr", addr)
		}
	}()

	// Say this Toskar runs, and notice another on the same machine (#602).
	a.announce()
	if others := a.otherInstances(); len(others) > 0 && a.Logger != nil {
		for _, o := range others {
			a.Logger.WarnContext(ctx, "another Toskar is running on this computer", "pid", o.PID, "name", o.Name, "data_dir", o.DataDir, "api_port", o.API, "version", o.Version)
		}
	}

	errCh := make(chan error, 1)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.setAPITLS(ctx)
		// Access from anywhere listens beside the API when it's on (#456);
		// a port in use is reported in Settings, not fatal.
		// A permanent router mapping a crash left is noted here (#1262).
		a.portKeeper.Record = filepath.Join(cfg.DataDir, "port-mapping.json")
		if err := a.applyRemoteAccess(); err != nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "access from anywhere could not listen", "port", cfg.RemotePort(), "error", err)
		}
		// Ollama's port, when it's on, unless another program has it (#1396).
		if err := a.applyOllamaPort(); err != nil && a.Logger != nil {
			a.Logger.WarnContext(ctx, "the ollama port could not listen", "port", api.OllamaPort, "error", err)
		}
		// Mapping a port sweeps on its own; otherwise remove what's left.
		if !mapsPort(cfg) {
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				a.portKeeper.Sweep(ctx)
			}()
		}
		if err := a.API.ListenAndServe(cfg.APIAddr()); err != nil && ctx.Err() == nil {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		return a.Shutdown(context.Background())
	case <-a.restart:
		if err := a.Shutdown(context.Background()); err != nil {
			return err
		}
		return ErrRestart
	case err := <-errCh:
		return err
	}
}

// ErrRestart is Start's answer when Toskar asked to start again, such as
// to finish restoring a backup: the program runs itself again.
var ErrRestart = errors.New("toskar asked to start again")

// Shutdown stops services and closes resources.
func (a *App) Shutdown(ctx context.Context) error {
	a.crashes.End()
	a.moving.end()
	if a.cancel != nil {
		a.cancel()
	}
	if a.instances != nil {
		a.instances.Withdraw(os.Getpid())
	}
	a.discoveryMu.Lock()
	if a.advertiser != nil {
		a.advertiser.Stop()
		a.advertiser = nil
	}
	a.discoveryMu.Unlock()
	if a.Lifecycle != nil {
		a.Lifecycle.Halt()
	}
	if a.browser != nil {
		a.browser.CloseAll()
	}
	if a.voiceWorker != nil {
		a.voiceWorker.Close()
	}

	// Unload models first so llama-server children exit before HTTP shutdown.
	if a.Runtimes != nil {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
		a.Runtimes.StopAll(stopCtx)
		stopCancel()
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	// The router port goes when Toskar does.
	a.stopRelay()
	a.portKeeper.Stop()
	a.API.StopRemote()
	a.API.StopOllamaPort()
	_ = a.API.Shutdown(shutdownCtx)
	_ = a.internal.Shutdown(shutdownCtx)
	a.wg.Wait()
	if a.DB != nil {
		if a.Private != nil {
			a.Private.Close()
		}
		_ = a.DB.Close()
	}
	a.Logger.InfoContext(ctx, "toskar stopped")
	return nil
}

func (a *App) settingsView(ctx context.Context) (contracts.SettingsView, error) {
	cfg := a.Config.Get()
	advanced, _ := a.Settings.GetBool(ctx, "advanced_mode", false)
	lifecycle, _ := a.Settings.GetString(ctx, "model_lifecycle", "automatic")
	idleMins, _ := a.Settings.GetInt(ctx, "idle_unload_minutes", 15)
	keepBackground, _ := a.Settings.GetBool(ctx, "keep_running_in_background", false)
	defaultProfile, _ := a.Settings.GetString(ctx, "default_profile_id", "")
	defaultExec, _ := a.Settings.GetString(ctx, "default_execution", "automatic")
	downloadBehavior, _ := a.Settings.GetString(ctx, "download_behavior", "ask")
	voiceHearing := a.voiceHearing(ctx)
	storageLimit, _ := a.Settings.GetInt(ctx, "model_storage_limit_gb", 0)
	saveChat, _ := a.Settings.GetBool(ctx, "save_chat_history", true)
	compactAt, _ := a.Settings.GetString(ctx, "compact_at", "normal")
	memoryEnabled, _ := a.Settings.GetBool(ctx, "memory_enabled", true)
	learnDefault, _ := a.Settings.GetBool(ctx, settingMemoryLearnDefault, true)
	saveTask, _ := a.Settings.GetBool(ctx, "save_task_history", true)
	notifyTask := a.personalString(ctx, "notify_task_finish", "true") != "false"
	notifyPeer, _ := a.Settings.GetBool(ctx, "notify_peer_offline", true)
	notifyNewer, _ := a.Settings.GetBool(ctx, settingNotifyNewer, true)
	communityRatings, _ := a.Settings.GetBool(ctx, ratings.SettingShow, false)
	qualityResults, _ := a.Settings.GetBool(ctx, ratings.SettingQuality, true)
	ratingsPrompts, _ := a.Settings.GetBool(ctx, ratings.SettingAsk, true)
	shareBenchmarks, _ := a.Settings.GetBool(ctx, ratings.SettingShareBenchmarks, false)
	updateCheck, _ := a.Settings.GetBool(ctx, updates.Setting, true)
	dependencyUpdates, _ := a.Settings.GetBool(ctx, settingDependencyUpdates, true)
	aiNews, _ := a.Settings.GetBool(ctx, news.Setting, false)
	checkLinks, _ := a.Settings.GetBool(ctx, settingCheckLinks, false)
	problemReports, _ := a.Settings.GetBool(ctx, settingProblemReports, false)
	toolTerminal, _ := a.Settings.GetString(ctx, "tool_terminal", "ask")
	toolFiles, _ := a.Settings.GetString(ctx, "tool_file_writes", "ask")
	toolGit, _ := a.Settings.GetString(ctx, "tool_git", "ask")
	launchAtLogin, _ := a.Settings.GetBool(ctx, "launch_at_login", false)
	// The person's own languages (#206).
	uiLocale := a.personalString(ctx, "ui_locale", "")
	suggestModels := a.personalString(ctx, "suggest_models", "true") != "false"
	thinkingSound := a.personalString(ctx, "thinking_sound", "true") != "false"
	voiceAvatar := a.shownAvatar(ctx)
	_, ownAvatar := a.OwnAvatar(ctx)
	if voiceAvatar == OwnAvatarID && !ownAvatar {
		voiceAvatar = DefaultVoiceAvatar
	}
	avatarUploads, _ := a.Settings.GetBool(ctx, settingAvatarUploads, true)
	voiceFillers := a.ownFillers(ctx)
	_, ownThinking := a.OwnThinkingSound(ctx)
	if voiceFillers.Phrases == nil {
		voiceFillers.Phrases = map[string][]string{}
	}
	assistantMode := a.personalString(ctx, "assistant_language_mode", replylang.ModeAuto)
	assistantLanguage := a.personalString(ctx, "assistant_language", "")
	digest, _ := a.Settings.GetString(ctx, settingDigest, "")
	digestZone, _ := a.Settings.GetString(ctx, settingDigestZone, "")
	if assistantMode == "" {
		assistantMode = replylang.ModeAuto
	}
	if defaultExec == "" {
		defaultExec = "automatic"
	}
	if downloadBehavior == "" {
		downloadBehavior = "ask"
	}
	// Who could connect from another computer, for the Admins who turn it
	// on (#711); Members and Visitors read settings too, so not for them.
	var network *contracts.NetworkAccess
	if auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin) {
		if n, err := a.whoCanConnect(ctx); err == nil {
			network = &n
		}
	}
	chatKeepDays, chatKeepFrom := a.chatRetention(ctx)
	return contracts.SettingsView{
		ChatKeepDays: chatKeepDays, ChatKeepFrom: chatKeepFrom,
		NetworkAccess: network,
		DataDir:       cfg.DataDir, ModelsDir: cfg.ModelsDir, RuntimesDir: cfg.RuntimesDir,
		NothingLeaves: outbound.On(), SignOutMinutes: a.signOutMinutes(ctx),
		LogsDir: cfg.LogsDir, APIHost: cfg.APIHost, APIPort: cfg.APIPort,
		LANAPIEnabled: cfg.LANAPIEnabled, WebUIEnabled: cfg.WebUIEnabled,
		RemoteAccessEnabled: cfg.RemoteAccess.Enabled, RemoteAccessPort: cfg.RemotePort(), RemoteAccessAddress: cfg.RemoteAccess.Address,
		RemoteAccessPortMapping: !cfg.RemoteAccess.NoPortMapping,
		RemoteAccessRelay:       cfg.RemoteAccess.Relay, RemoteAccessRelayEnrolled: a.relayEnrolled(cfg),
		OllamaPortEnabled: cfg.OllamaPort, OllamaPortListening: a.API != nil && a.API.OllamaPortAddr() != "", OllamaPortError: a.ollamaPortError(),
		HuggingFaceTokenSet: a.huggingFaceToken() != "",
		DiscoveryEnabled:    cfg.DiscoveryEnabled, NodeName: cfg.NodeName, NodeID: cfg.NodeID,
		AdvancedMode: advanced, ModelLifecycle: lifecycle, IdleUnloadMinutes: idleMins,
		KeepRunningInBackground: keepBackground,
		DefaultProfileID:        defaultProfile,
		DefaultExecution:        defaultExec,
		DownloadBehavior:        downloadBehavior,
		VoiceHearing:            voiceHearing,
		VoiceLanguage:           a.voiceLanguage(ctx),
		VoiceLanguages:          strings.Join(a.voiceLanguages(ctx), ","),
		VoiceSmartTurn:          a.smartTurnOn(ctx),
		MainModelReady:          a.mainReadyChoice(ctx),
		MainModel:               a.mainModelView(ctx),
		ModelStorageLimitGB:     storageLimit,
		SaveChatHistory:         saveChat,
		MemoryEnabled:           memoryEnabled,
		MemoryLearnDefault:      learnDefault,
		CompactAt:               compactAt,
		SaveTaskHistory:         saveTask,
		NotifyTaskFinish:        notifyTask,
		NotifyPeerOffline:       notifyPeer,
		NotifyNewerModels:       notifyNewer,
		CommunityRatings:        communityRatings,
		QualityResults:          qualityResults,
		RatingsPrompts:          ratingsPrompts,
		ShareBenchmarks:         shareBenchmarks,
		UpdateCheck:             updateCheck,
		DependencyUpdates:       dependencyUpdates,
		StepAside:               a.stepsAside(ctx),
		StepAsideAvailable:      a.canStepAside(ctx),
		NearbyDownloads:         a.nearbyOn(ctx),
		AINews:                  aiNews,
		CheckLinks:              checkLinks,
		ProblemReports:          problemReports,
		ToolTerminal:            toolTerminal,
		ToolFileWrites:          toolFiles,
		ToolGit:                 toolGit,
		LaunchAtLogin:           launchAtLogin,
		DiscoveryNeedsRestart:   a.discoveryNeedsRestart,
		UILocale:                uiLocale,
		SuggestModels:           suggestModels,
		ThinkingSound:           thinkingSound,
		VoiceAvatar:             voiceAvatar,
		VoiceFillers:            voiceFillers,
		OwnThinkingSound:        ownThinking,
		OwnAvatar:               ownAvatar,
		AvatarUploads:           avatarUploads,
		AssistantLanguageMode:   assistantMode,
		AssistantLanguage:       assistantLanguage,
		AutomationDigest:        digest,
		AutomationDigestZone:    digestZone,
	}, nil
}

// localeTag is a BCP 47 language tag: a 2–3 letter language, then optional
// script, region, or variant subtags, such as "en", "es-MX", "zh-Hant-TW",
// or the pseudo-locale "en-XA".
var localeTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// validLocale accepts a language tag, or "" for the system language.
func validLocale(tag string) bool {
	return tag == "" || (len(tag) <= 35 && localeTag.MatchString(tag))
}

func setSettingString(ctx context.Context, repo *repositories.SettingsRepo, key, value string, allowed map[string]bool) error {
	if allowed != nil && !allowed[value] {
		return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": key, "value": value}, "invalid %s value %q", key, value)
	}
	return repo.Set(ctx, key, value)
}

func (a *App) applySettingsPatch(ctx context.Context, patch map[string]any) error {
	if err := unknownSetting(patch); err != nil {
		return err
	}
	if v, ok := patch["huggingface_token"].(string); ok {
		if err := a.setHuggingFaceToken(v); err != nil {
			return err
		}
	}
	if v, ok := patch["memory_learn_default"].(bool); ok {
		if err := a.Settings.SetBool(ctx, settingMemoryLearnDefault, v); err != nil {
			return err
		}
	}
	if v, ok := patch["memory_enabled"].(bool); ok {
		if err := a.Settings.SetBool(ctx, "memory_enabled", v); err != nil {
			return err
		}
	}
	if v, ok := patch["advanced_mode"].(bool); ok {
		if err := a.Settings.SetBool(ctx, "advanced_mode", v); err != nil {
			return err
		}
	}
	if v, ok := patch["keep_running_in_background"].(bool); ok {
		if err := a.Settings.SetBool(ctx, "keep_running_in_background", v); err != nil {
			return err
		}
		// The person chose, so schedules no longer turn it back on (#1209).
		if err := a.Settings.SetBool(ctx, backgroundChosenKey, true); err != nil {
			return err
		}
	}
	// The model first, so "always" in the same patch keeps the new one running.
	if v, ok := patch["main_chat_model"].(string); ok {
		if err := a.setMainChatModel(ctx, v); err != nil {
			return err
		}
	}
	if v, ok := patch[settingMainReady].(string); ok {
		if err := a.setMainReady(ctx, v); err != nil {
			return err
		}
	}
	if v, ok := patch["model_lifecycle"].(string); ok && v != "" {
		if v != "automatic" && v != "manual" {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": "model_lifecycle", "value": v}, "model_lifecycle must be automatic or manual")
		}
		if err := a.Settings.Set(ctx, "model_lifecycle", v); err != nil {
			return err
		}
	}
	if v, ok := patch["idle_unload_minutes"].(float64); ok {
		if err := a.Settings.SetInt(ctx, "idle_unload_minutes", int(v)); err != nil {
			return err
		}
	}
	if v, ok := patch["idle_unload_minutes"].(int); ok {
		if err := a.Settings.SetInt(ctx, "idle_unload_minutes", v); err != nil {
			return err
		}
	}
	if v, ok := patch["default_profile_id"].(string); ok {
		if v != "" {
			if _, err := a.Profiles.Get(ctx, v); err != nil {
				return contracts.Errorf("PROFILE_NOT_FOUND", map[string]any{"profile_id": v}, "there's no profile %q to start new chats with", v)
			}
		}
		if err := a.Settings.Set(ctx, "default_profile_id", v); err != nil {
			return err
		}
	}
	if v, ok := patch["default_execution"].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, "default_execution", v, map[string]bool{
			"automatic": true, "local": true, "ask": true,
		}); err != nil {
			return err
		}
	}
	if v, ok := patch[settingVoiceHearing].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, settingVoiceHearing, v, map[string]bool{"fast": true, "accurate": true}); err != nil {
			return err
		}
		a.warmHearing(v)
	}
	if v, ok := patch[settingVoiceLanguage].(string); ok {
		// "" detects each turn's language again.
		if v != "" && !speech.Hears(v) {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceLanguage, "value": v}, "voice can't hear %q", v)
		}
		if err := a.Settings.Set(ctx, settingVoiceLanguage, v); err != nil {
			return err
		}
	}
	if v, ok := patch[settingVoiceLanguages].(string); ok {
		// "" detects any language again.
		among := hearableLanguages(v)
		if strings.TrimSpace(v) != "" && among == nil {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceLanguages, "value": v}, "voice can't choose among %q: name two or more languages it hears", v)
		}
		if err := a.Settings.Set(ctx, settingVoiceLanguages, strings.Join(among, ",")); err != nil {
			return err
		}
	}
	if v, ok := patch["download_behavior"].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, "download_behavior", v, map[string]bool{
			"ask": true, "automatic": true,
		}); err != nil {
			return err
		}
	}
	if v, ok := patch["model_storage_limit_gb"].(float64); ok {
		if err := a.Settings.SetInt(ctx, "model_storage_limit_gb", int(v)); err != nil {
			return err
		}
	}
	if v, ok := patch["model_storage_limit_gb"].(int); ok {
		if err := a.Settings.SetInt(ctx, "model_storage_limit_gb", v); err != nil {
			return err
		}
	}
	for _, key := range []string{"save_chat_history", "save_task_history", "notify_peer_offline", settingNotifyNewer, "launch_at_login", ratings.SettingShow, ratings.SettingAsk, ratings.SettingQuality, ratings.SettingShareBenchmarks, updates.Setting, settingDependencyUpdates, news.Setting, settingProblemReports, settingCheckLinks, settingSmartTurn, settingStepAside, settingNearby} {
		if v, ok := patch[key].(bool); ok {
			if err := a.Settings.SetBool(ctx, key, v); err != nil {
				return err
			}
		}
	}
	if v, ok := patch[settingChatKeep]; ok {
		if err := a.setChatKeepDays(ctx, v); err != nil {
			return err
		}
	}
	if v, ok := patch[settingSignOut]; ok {
		if err := a.setSignOutMinutes(ctx, v); err != nil {
			return err
		}
	}
	if v, ok := patch["compact_at"].(string); ok {
		if v != "early" && v != "normal" && v != "late" {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": "compact_at", "value": v}, "compact_at is early, normal, or late")
		}
		if err := a.Settings.Set(ctx, "compact_at", v); err != nil {
			return err
		}
	}
	// Each person's own (#707): answers may offer a better-fitting model.
	if v, ok := patch["suggest_models"].(bool); ok {
		if err := a.setPersonal(ctx, "suggest_models", strconv.FormatBool(v)); err != nil {
			return err
		}
	}
	// Each person's own (#1391): their finished automations on the desktop.
	if v, ok := patch["notify_task_finish"].(bool); ok {
		if err := a.setPersonal(ctx, "notify_task_finish", strconv.FormatBool(v)); err != nil {
			return err
		}
	}
	// Each person's own (#1334): the chime while a spoken answer is on its way.
	if v, ok := patch["thinking_sound"].(bool); ok {
		if err := a.setPersonal(ctx, "thinking_sound", strconv.FormatBool(v)); err != nil {
			return err
		}
	}
	// Whether Members may add their own voice chat avatar (#1477).
	if v, ok := patch[settingAvatarUploads].(bool); ok {
		if err := a.Settings.SetBool(ctx, settingAvatarUploads, v); err != nil {
			return err
		}
	}
	// Each person's own (#1369): the character they see in voice chat.
	if v, ok := patch[settingVoiceAvatar].(string); ok {
		if !validAvatar(v) {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceAvatar, "value": v}, "voice_avatar is \"none\" or one of %s", strings.Join(VoiceAvatars, ", "))
		}
		// "" turned it off before Ratatoskr was the default; saved as is,
		// it would read as not chosen and bring him back.
		if v == "" {
			v = NoVoiceAvatar
		}
		if err := a.setPersonal(ctx, settingVoiceAvatar, v); err != nil {
			return err
		}
	}
	// Each person's own (#1493): their phrases while an answer waits on a tool.
	if v, ok := patch[settingVoiceFillers]; ok {
		raw, _ := json.Marshal(v)
		var in contracts.VoiceFillers
		if err := json.Unmarshal(raw, &in); err != nil {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingVoiceFillers}, "voice_fillers is {replace, language, phrases: {kind: [phrase]}}")
		}
		clean, err := cleanFillers(in)
		if err != nil {
			return err
		}
		saved, _ := json.Marshal(clean)
		if err := a.setPersonal(ctx, settingVoiceFillers, string(saved)); err != nil {
			return err
		}
	}
	if v, ok := patch["ui_locale"].(string); ok {
		if !validLocale(v) {
			return contracts.Errorf("INVALID_LOCALE", nil, "ui_locale must be a language tag such as en or es-MX, or empty for the system language")
		}
		if err := a.setPersonal(ctx, "ui_locale", v); err != nil {
			return err
		}
	}
	if v, ok := patch[settingDigest].(string); ok {
		if !validDigestTime(v) {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingDigest, "value": v}, "automation_digest must be a time such as 08:00, or empty for none")
		}
		if err := a.Settings.Set(ctx, settingDigest, v); err != nil {
			return err
		}
	}
	if v, ok := patch[settingDigestZone].(string); ok {
		if _, err := time.LoadLocation(v); err != nil || v == "" {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": settingDigestZone, "value": v}, "automation_digest_zone must be an IANA time zone such as America/Juneau")
		}
		if err := a.Settings.Set(ctx, settingDigestZone, v); err != nil {
			return err
		}
	}
	if v, ok := patch["assistant_language_mode"].(string); ok {
		if !replylang.ValidMode(v) {
			return contracts.Errorf("INVALID_SETTING", map[string]any{"setting": "assistant_language_mode", "value": v},
				"assistant_language_mode must be auto, app, or language")
		}
		if err := a.setPersonal(ctx, "assistant_language_mode", v); err != nil {
			return err
		}
	}
	if v, ok := patch["assistant_language"].(string); ok {
		if !validLocale(v) {
			return contracts.Errorf("INVALID_LOCALE", nil, "assistant_language must be a language tag such as de or pt-BR")
		}
		if err := a.setPersonal(ctx, "assistant_language", v); err != nil {
			return err
		}
	}
	toolAllowed := map[string]bool{"deny": true, "ask": true, "allow": true, "allow-for-session": true}
	if v, ok := patch["tool_terminal"].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, "tool_terminal", v, toolAllowed); err != nil {
			return err
		}
	}
	if v, ok := patch["tool_file_writes"].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, "tool_file_writes", v, toolAllowed); err != nil {
			return err
		}
	}
	if v, ok := patch["tool_git"].(string); ok && v != "" {
		if err := setSettingString(ctx, a.Settings, "tool_git", v, toolAllowed); err != nil {
			return err
		}
	}

	var discoveryTouched bool
	var discoveryEnabled bool
	lanBefore := a.Config.Get()
	lanTouched := false
	if v, ok := patch["lan_api_enabled"].(bool); ok && v {
		can, err := a.someoneCanConnect(ctx)
		if err != nil {
			return err
		}
		if !can {
			return auth.ErrAPIKeyRequired
		}
	}
	// Access from anywhere (#456): checked before anything is saved.
	remoteBefore := lanBefore.RemoteAccess
	remote := remoteBefore
	remoteTouched := false
	if v, ok := patch["remote_access_enabled"].(bool); ok {
		remote.Enabled, remoteTouched = v, true
	}
	if v, ok := patch["remote_access_port"].(float64); ok {
		port := int(v)
		if float64(port) != v || (port != 0 && !validRemotePort(lanBefore, port)) {
			return errRemotePort
		}
		remote.Port, remoteTouched = port, true
	}
	if v, ok := patch["remote_access_port_mapping"].(bool); ok {
		remote.NoPortMapping, remoteTouched = !v, true
	}
	if v, ok := patch["remote_access_address"].(string); ok {
		addr, err := cleanRemoteAddress(v)
		if err != nil {
			return err
		}
		remote.Address, remoteTouched = addr, true
	}
	if v, ok := patch["remote_access_relay"].(string); ok {
		name, err := cleanRelayName(v)
		if err != nil {
			return err
		}
		remote.Relay, remoteTouched = name, true
	}
	ollamaBefore := lanBefore.OllamaPort
	ollamaOn, ollamaTouched := patch["ollama_port_enabled"].(bool)
	relaySecret, relaySecretTouched := patch["remote_access_relay_secret"].(string)
	if relaySecretTouched && strings.TrimSpace(relaySecret) != "" {
		clean, err := cleanRelaySecret(relaySecret)
		if err != nil {
			return err
		}
		relaySecret = clean
	}
	err := a.Config.Update(func(c *config.Config) {
		if remoteTouched {
			c.RemoteAccess = remote
		}
		if ollamaTouched {
			c.OllamaPort = ollamaOn
		}
		if v, ok := patch["node_name"].(string); ok && v != "" {
			c.NodeName = v
		}
		if v, ok := patch["lan_api_enabled"].(bool); ok {
			lanTouched = true
			c.LANAPIEnabled = v
			if v {
				c.APIHost = "0.0.0.0"
			} else {
				c.APIHost = config.DefaultBindLoopback
			}
		}
		if v, ok := patch["discovery_enabled"].(bool); ok {
			discoveryTouched = true
			discoveryEnabled = v
			c.DiscoveryEnabled = v
			if v {
				c.InternalHost = "0.0.0.0"
			} else {
				c.InternalHost = config.DefaultBindLoopback
			}
		}
		if v, ok := patch["web_ui_enabled"].(bool); ok {
			c.WebUIEnabled = v
		}
	})
	if err != nil {
		return err
	}
	// A new relay or enrollment secret needs a new token (#456).
	relayChanged := remote.Relay != remoteBefore.Relay || relaySecretTouched
	if relayChanged {
		secrets := auth.NewSecretStore(a.Config.Get().DataDir)
		if relaySecretTouched {
			if relaySecret == "" {
				if err := secrets.Delete(relaySecretName); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			} else if err := secrets.Write(relaySecretName, relaySecret); err != nil {
				return err
			}
		}
		if err := secrets.Delete(relayclient.TokenName); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// Network access applies now: the API moves to its new address, without
	// a restart (#216). If it can't, the setting goes back.
	if lanTouched && a.API != nil && a.API.Addr() != "" {
		if err := a.API.Rebind(a.Config.Get().APIAddr()); err != nil {
			_ = a.Config.Update(func(c *config.Config) {
				c.LANAPIEnabled, c.APIHost = lanBefore.LANAPIEnabled, lanBefore.APIHost
			})
			return fmt.Errorf("change local network access: %w", err)
		}
		a.ollamaPortFollows()
		if !discoveryTouched {
			// The discovery record says whether the API answers on the network.
			a.restartAdvertiser()
		}
	}
	// The remote listener follows its setting now; one that can't listen
	// puts the setting back and says why.
	if remoteTouched && remote != remoteBefore && a.API != nil && a.API.Addr() != "" {
		if err := a.applyRemoteAccess(); err != nil {
			port := a.Config.Get().RemotePort()
			_ = a.Config.Update(func(c *config.Config) { c.RemoteAccess = remoteBefore })
			_ = a.applyRemoteAccess()
			return contracts.NewError("REMOTE_LISTEN_FAILED", map[string]any{"port": port}, fmt.Errorf("access from anywhere can't listen on port %d: %w", port, err))
		}
	} else if relayChanged {
		a.applyRelay()
	}
	// The Ollama port follows its setting now; one that can't listen, such
	// as when Ollama itself is running, puts the setting back (#1396).
	if ollamaTouched && ollamaOn != ollamaBefore && a.API != nil && a.API.Addr() != "" {
		if err := a.applyOllamaPort(); err != nil {
			_ = a.Config.Update(func(c *config.Config) { c.OllamaPort = ollamaBefore })
			_ = a.applyOllamaPort()
			details := map[string]any{"port": api.OllamaPort}
			if errors.Is(err, api.ErrOllamaPortInUse) {
				return contracts.NewError("OLLAMA_PORT_IN_USE", details, fmt.Errorf("port %d is in use: %w", api.OllamaPort, err))
			}
			return contracts.NewError("OLLAMA_PORT_FAILED", details, fmt.Errorf("toskar can't listen on port %d: %w", api.OllamaPort, err))
		}
	}
	if v, ok := patch["node_name"].(string); ok && v != "" {
		if discoveryTouched && a.Nodes != nil {
			a.Nodes.SetLocalName(v) // discovery reloads below
		} else {
			a.renamed(v)
		}
	}
	if discoveryTouched {
		a.reloadDiscovery()
		if discoveryEnabled && a.bifrostBoundLoopback {
			a.discoveryNeedsRestart = true
		} else if !discoveryEnabled {
			a.discoveryNeedsRestart = false
		}
	}
	return nil
}

// enableLANForPhone turns on local network access for Connect a device
// (#216), without the key the setting otherwise needs first: the phone's
// key comes from pairing.
func (a *App) enableLANForPhone(ctx context.Context) error {
	before := a.Config.Get()
	if config.ListensBeyondLoopback(before.APIHost) {
		return nil
	}
	if err := a.Config.Update(func(c *config.Config) { c.LANAPIEnabled, c.APIHost = true, "0.0.0.0" }); err != nil {
		return err
	}
	if a.API != nil && a.API.Addr() != "" {
		if err := a.API.Rebind(a.Config.Get().APIAddr()); err != nil {
			_ = a.Config.Update(func(c *config.Config) { c.LANAPIEnabled, c.APIHost = before.LANAPIEnabled, before.APIHost })
			return fmt.Errorf("turn on local network access: %w", err)
		}
		a.ollamaPortFollows()
	}
	a.restartAdvertiser()
	return nil
}

func (a *App) reloadDiscovery() {
	_ = a.syncInternalBind()
	a.restartAdvertiser()
	if a.Nodes != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			_ = a.Nodes.RefreshDiscovery(ctx)
		}()
	}
}

// startAdvertise announces this computer on mDNS; tests replace it.
var startAdvertise = discovery.StartAdvertise

// restartAdvertiser announces this computer on mDNS again from the current
// config, such as after a rename, or stops when discovery is off.
func (a *App) restartAdvertiser() {
	a.discoveryMu.Lock()
	defer a.discoveryMu.Unlock()
	if a.advertiser != nil {
		a.advertiser.Stop()
		a.advertiser = nil
	}
	cfg := a.Config.Get()
	if !cfg.DiscoveryEnabled {
		return
	}
	adv, err := startAdvertise(cfg, true)
	if err != nil {
		a.Logger.Warn("mdns advertise failed after settings change", "error", err)
		return
	}
	a.advertiser = adv
}

// backgroundChosenKey records that the person set keep_running_in_background
// themselves, so Toskar leaves it as they set it (#1209).
const backgroundChosenKey = "keep_running_in_background_chosen"

// enableBackgroundWhenScheduled turns on keep_running_in_background when a schedule
// exists and the person hasn't set it themselves. The desktop shell quits the
// daemon on window close unless that flag is set.
func (a *App) enableBackgroundWhenScheduled(ctx context.Context) error {
	if a.Automations == nil || a.Settings == nil {
		return nil
	}
	if chosen, err := a.Settings.GetBool(ctx, backgroundChosenKey, false); err != nil || chosen {
		return err
	}
	items, err := a.Automations.List(ctx)
	if err != nil || len(items) == 0 {
		return err
	}
	on, err := a.Settings.GetBool(ctx, "keep_running_in_background", false)
	if err != nil || on {
		return err
	}
	return a.Settings.SetBool(ctx, "keep_running_in_background", true)
}

// ResetApp restores first-run defaults: settings, profiles, chats, tasks, and API keys.
// Downloaded models and runtimes are kept unless deleteModels is true.
func (a *App) ResetApp(ctx context.Context, deleteModels bool) (contracts.SettingsView, error) {
	defaults := config.DefaultConfig()
	if err := a.Settings.SetBool(ctx, "advanced_mode", false); err != nil {
		return contracts.SettingsView{}, err
	}
	_ = a.Settings.SetBool(ctx, "keep_running_in_background", false)
	_ = a.Settings.SetBool(ctx, backgroundChosenKey, false)
	_ = a.Settings.Set(ctx, "model_lifecycle", "automatic")
	_ = a.Settings.SetInt(ctx, "idle_unload_minutes", 15)
	_ = a.Settings.Set(ctx, "default_profile_id", "")
	_ = a.Settings.Set(ctx, "default_execution", "automatic")
	_ = a.Settings.Set(ctx, "download_behavior", "ask")
	_ = a.Settings.Set(ctx, settingVoiceHearing, "fast")
	_ = a.Settings.Set(ctx, settingVoiceLanguage, "")
	_ = a.Settings.Set(ctx, settingVoiceLanguages, "")
	_ = a.Settings.SetBool(ctx, settingSmartTurn, false)
	_ = a.Settings.Set(ctx, settingMainReady, "")
	_ = a.Settings.Set(ctx, settingMainReadyPinned, "")
	_ = a.Settings.SetInt(ctx, "model_storage_limit_gb", 0)
	_ = a.Settings.SetBool(ctx, "save_chat_history", true)
	_ = a.Settings.SetBool(ctx, "save_task_history", true)
	_ = a.Settings.SetBool(ctx, "notify_task_finish", true)
	_ = a.Settings.SetBool(ctx, "notify_peer_offline", true)
	_ = a.Settings.SetBool(ctx, settingNotifyNewer, true)
	_ = a.Settings.SetBool(ctx, "launch_at_login", false)
	_ = a.Settings.Set(ctx, "tool_terminal", "ask")
	_ = a.Settings.Set(ctx, "tool_file_writes", "ask")
	_ = a.Settings.Set(ctx, "tool_git", "ask")
	a.discoveryNeedsRestart = false
	if err := a.Config.Update(func(c *config.Config) {
		c.LANAPIEnabled = defaults.LANAPIEnabled
		c.WebUIEnabled = defaults.WebUIEnabled
		c.DiscoveryEnabled = defaults.DiscoveryEnabled
		c.APIHost = defaults.APIHost
		c.InternalHost = defaults.InternalHost
		if c.DiscoveryEnabled {
			c.InternalHost = "0.0.0.0"
		}
		c.NodeName = defaults.NodeName
	}); err != nil {
		return contracts.SettingsView{}, err
	}
	a.reloadDiscovery()
	if err := a.Conversations.DeleteAll(ctx); err != nil {
		return contracts.SettingsView{}, fmt.Errorf("clear conversations: %w", err)
	}
	if a.Artifacts != nil {
		if err := a.Artifacts.DeleteAll(ctx); err != nil {
			return contracts.SettingsView{}, fmt.Errorf("clear files: %w", err)
		}
	}
	if a.Metrics != nil {
		if err := a.Metrics.DeleteAll(ctx); err != nil {
			return contracts.SettingsView{}, fmt.Errorf("clear metrics: %w", err)
		}
	}
	a.speeds.Forget()
	a.saveSpeeds()
	if a.DB != nil {
		if _, err := a.DB.SQL.ExecContext(ctx, `DELETE FROM task_steps`); err != nil {
			return contracts.SettingsView{}, fmt.Errorf("clear task steps: %w", err)
		}
		if _, err := a.DB.SQL.ExecContext(ctx, `DELETE FROM tasks`); err != nil {
			return contracts.SettingsView{}, fmt.Errorf("clear tasks: %w", err)
		}
	}
	if err := a.Profiles.ResetToDefaults(ctx); err != nil {
		return contracts.SettingsView{}, fmt.Errorf("reset profiles: %w", err)
	}
	if keys, err := a.APIKeys.List(ctx); err == nil {
		for _, key := range keys {
			_ = a.APIKeys.Revoke(ctx, key.ID)
		}
	}
	if deleteModels && a.Models != nil {
		installed, err := a.Models.List(ctx)
		if err == nil {
			for _, m := range installed {
				if m.Installed {
					_ = a.Models.Delete(ctx, m.ID)
				}
			}
		}
	}
	a.Logger.InfoContext(ctx, "application reset to defaults", "delete_models", deleteModels)
	return a.settingsView(ctx)
}

func (a *App) exportDiagnostics(ctx context.Context, includeConversations bool) (string, error) {
	cfg := a.Config.Get()
	path := diagnostics.DefaultBundlePath(cfg)
	var hwJSON []byte
	if inv, err := a.hw.Detect(ctx); err == nil {
		// With whether the data's disk is encrypted (#213).
		hwJSON, _ = json.MarshalIndent(struct {
			contracts.HardwareInventory
			DiskEncryption diskcrypt.Status `json:"disk_encryption"`
		}{inv, diskcrypt.Detect(ctx, cfg.DataDir)}, "", "  ")
	}
	if err := diagnostics.WriteBundle(path, diagnostics.Options{
		IncludeConversations: includeConversations,
		Config:               cfg,
		HardwareJSON:         hwJSON,
	}); err != nil {
		return "", err
	}
	return path, nil
}

// DataDirHint returns a short path for logs.
func DataDirHint() string {
	return filepath.Clean(config.DefaultDataDir())
}

// updateCheckSupported reports whether this build looks for a newer
// version. Only release builds installed from a download do: the App Store
// edition and the copy the desktop app runs update with their app
// (TOSKAR_UPDATE_CHECK=off), and development builds have nothing to compare.
func updateCheckSupported() bool {
	if !updates.Checks(version.Version) || pyenv.Sandboxed() {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(config.Env("UPDATE_CHECK"))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// publish sends an event as the person ctx is acting for (#206).
func (a *App) publish(ctx context.Context, evt events.Event) {
	if a.Bus != nil {
		a.Bus.PublishFor(ctx, evt)
	}
}

// portalRetentionLoop deletes chat portal visitors' conversations older
// than their portal keeps, once an hour (#205).
func (a *App) portalRetentionLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if n, err := a.Portals.Prune(ctx); err != nil {
			a.Logger.WarnContext(ctx, "portal retention", "error", err)
		} else if n > 0 {
			a.Logger.InfoContext(ctx, "portal retention", "conversations_deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// setAPIKeyPermissions changes what a key may do; a key is pinned only to
// a profile that exists (#345).
func (a *App) setAPIKeyPermissions(ctx context.Context, id string, p auth.APIKeyPermissions) (auth.APIKeyRecord, error) {
	if p.Profile != "" {
		if _, err := a.Profiles.Get(ctx, p.Profile); err != nil {
			return auth.APIKeyRecord{}, fmt.Errorf("no profile %q to pin the key to", p.Profile)
		}
	}
	return a.APIKeys.SetPermissions(ctx, id, p)
}
