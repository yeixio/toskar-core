package api

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yeixio/toskar-core/internal/clienttools"
	"github.com/yeixio/toskar-core/internal/offline"
	"github.com/yeixio/toskar-core/internal/outbound"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/api/openai"
	"github.com/yeixio/toskar-core/internal/artifacts"
	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/crashes"
	"github.com/yeixio/toskar-core/internal/diagnostics"
	"github.com/yeixio/toskar-core/internal/events"
	"github.com/yeixio/toskar-core/internal/features"
	"github.com/yeixio/toskar-core/internal/gjallarhorn"
	"github.com/yeixio/toskar-core/internal/imagegen"
	"github.com/yeixio/toskar-core/internal/lists"
	"github.com/yeixio/toskar-core/internal/logs"
	"github.com/yeixio/toskar-core/internal/mcp"
	"github.com/yeixio/toskar-core/internal/models"
	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/portals"
	"github.com/yeixio/toskar-core/internal/private"
	"github.com/yeixio/toskar-core/internal/push"
	"github.com/yeixio/toskar-core/internal/remotetools"
	"github.com/yeixio/toskar-core/internal/reqid"
	"github.com/yeixio/toskar-core/internal/runtimes"
	"github.com/yeixio/toskar-core/internal/speech"
	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/internal/training"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/internal/version"
	"github.com/yeixio/toskar-core/internal/voice"
	"github.com/yeixio/toskar-core/internal/webtools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Dependencies wires handlers to application services.
type Dependencies struct {
	Config *config.Manager
	Bus    *events.Bus
	Logger *slog.Logger
	// Portals keeps chat portals (#205).
	Portals  *portals.Store
	OpenAI   *openai.Handler
	Hardware func(ctx context.Context) (contracts.HardwareInventory, error)

	ListModels      func(ctx context.Context) ([]contracts.Model, error)
	RecommendModels func(ctx context.Context, purpose string) (contracts.Recommendation, error)
	ModelsFit       func(ctx context.Context) ([]contracts.ModelsFitResponse, error)
	BrowseModels    func(ctx context.Context, query string, limit int) ([]contracts.BrowseModel, error)
	ModelStore      func(ctx context.Context) (contracts.ModelStore, error)
	QualityResults  func(ctx context.Context) contracts.QualityResults
	InstallModel    func(ctx context.Context, id string, wait bool, nodeID string) error
	// AcceptModelLicense records that the person asking accepted a catalog
	// model's license terms; ModelLicenseAcceptances lists every record
	// (#593).
	AcceptModelLicense      func(ctx context.Context, id string) error
	ModelLicenseAcceptances func(ctx context.Context) ([]contracts.LicenseAcceptance, error)
	InstallModelFromURL     func(ctx context.Context, req contracts.InstallFromURLRequest, wait bool) (string, error)
	// ImportModel adds a GGUF file on this computer as a model;
	// ModelUploadPath and AdoptModelUpload add one sent as the body (#467).
	ImportModel      func(ctx context.Context, req models.ImportRequest) (models.Imported, error)
	ModelUploadPath  func() (string, error)
	AdoptModelUpload func(ctx context.Context, req models.ImportRequest, path string) (models.Imported, error)
	// FindModelsInOtherApps lists models LM Studio, Ollama, llama.cpp, and
	// GPT4All keep on this computer.
	FindModelsInOtherApps func(ctx context.Context) []models.FoundModel
	// PreviewModelURL says what a download from a link would bring, before
	// it starts (#611).
	PreviewModelURL func(ctx context.Context, sourceURL string) (models.URLPreview, error)
	// UpdateAddedModel renames or retags a model added from a file or a
	// link; SetModelProjector gives it a vision projector (#467).
	UpdateAddedModel  func(ctx context.Context, id string, displayName *string, tags []string) (models.CatalogEntry, error)
	SetModelProjector func(ctx context.Context, id, path string) error
	// SetModelSpeculation turns speculative decoding Auto or Off for a
	// model on this computer (#835).
	SetModelSpeculation func(ctx context.Context, id, choice string) error
	// SetModelAlwaysRunning keeps a chat model on this computer loaded, or
	// lets it unload again (#966).
	SetModelAlwaysRunning func(ctx context.Context, id string, on bool) (int64, error)
	// SetModelContext sets a model's context window on this computer, 0
	// for Auto (#962).
	SetModelContext func(ctx context.Context, id string, tokens int) error
	// SetModelSlots sets how many requests a model on this computer
	// answers at once, 1 to 4, for swarms (#1135).
	SetModelSlots     func(ctx context.Context, id string, slots int) error
	DeleteModel       func(ctx context.Context, id string, nodeID string) error
	ListRunningModels func(ctx context.Context) ([]contracts.RunningModelView, error)
	// Acceleration sums up where this computer's loaded models run, for
	// health (#317).
	Acceleration func(ctx context.Context) string
	StartModel   func(ctx context.Context, id string, nodeID string) (contracts.RunningModelView, error)
	StopModel    func(ctx context.Context, instanceID string, nodeID string) error
	// WarmModel starts loading the model a chat would use, before the
	// question arrives (#498).
	WarmModel      func(ctx context.Context, req contracts.ModelWarmRequest) (contracts.ModelWarmResponse, error)
	ListRuntimes   func(ctx context.Context) ([]runtimes.RuntimeInfo, error)
	InstallRuntime func(ctx context.Context, id string) error
	ListProfiles   func(ctx context.Context) ([]contracts.AIProfile, error)
	CreateProfile  func(ctx context.Context, p contracts.AIProfile) (contracts.AIProfile, error)
	GetProfile     func(ctx context.Context, id string) (contracts.AIProfile, error)
	UpdateProfile  func(ctx context.Context, p contracts.AIProfile) (contracts.AIProfile, error)
	// TryTopics runs one message past a profile's topic controls, or draft
	// ones, for the editor's Try it panel (#345).
	TryTopics func(ctx context.Context, profileID string, draft *contracts.TopicPolicy, message string) (any, error)
	// TopicAttempts and MarkOnTopic are a profile's off-topic attempts,
	// and adding one to its examples (#345).
	TopicAttempts         func(ctx context.Context, profileID string, days int) (any, error)
	MarkOnTopic           func(ctx context.Context, profileID, attemptID string) error
	DeleteProfile         func(ctx context.Context, id string) error
	ResetProfile          func(ctx context.Context, id string) (contracts.AIProfile, error)
	ListNodes             func(ctx context.Context) ([]contracts.Node, error)
	RefreshDiscovery      func(ctx context.Context) error
	StartPairing          func(nodeID string) (*auth.PairingSession, error)
	ClaimPairing          func(ctx context.Context, nodeID, code string) (*auth.PairingSession, error)
	ApprovePairing        func(ctx context.Context, sessionID, code string) (*auth.PairingSession, error)
	ListPairingOffers     func() []auth.PairingSession
	ReceivePairingOffer   func(offer auth.PairingOffer) (*auth.PairingSession, error)
	LookupOutboundPairing func(source, code string) (auth.PairingOffer, error)
	RevokeNode            func(ctx context.Context, nodeID string) error
	// UpdateNode and WakeNode change and wake a paired computer (#1362).
	UpdateNode        func(ctx context.Context, nodeID string, patch contracts.NodePatch) (contracts.Node, error)
	WakeNode          func(ctx context.Context, nodeID string) error
	ListConversations func(ctx context.Context) ([]contracts.Conversation, error)
	// SearchConversations finds the caller's chats by what was said in
	// them (#1365).
	SearchConversations func(ctx context.Context, query string, limit int) ([]contracts.ChatMatch, error)
	// ChatShares shares chats as read-only pages on the network (#1585).
	ChatShares         *ChatSharer
	CreateConversation func(ctx context.Context, title, profileID, modelID string) (contracts.Conversation, error)
	// SetConversationProject sets the folder a chat works in (#1017).
	SetConversationProject func(ctx context.Context, id, project string) error
	// SetConversationProjectID puts a chat in a project, or "" takes it out
	// (#1136). The project is checked to be the caller's first.
	SetConversationProjectID func(ctx context.Context, id, projectID string) error
	UpdateConversation       func(ctx context.Context, id string, title, profileID, modelID *string, memoryOff *bool) (contracts.Conversation, error)
	// Compact is auto-compact (#342).
	Compact            *Compacter
	DeleteConversation func(ctx context.Context, id string) error
	// RecognizeUpload starts text recognition on a scanned PDF being
	// attached, and reports whether it can (#510).
	RecognizeUpload func(name string, data []byte) bool
	// DeleteConversations deletes several of the caller's chats at once (#452).
	DeleteConversations func(ctx context.Context, ids []string) (contracts.ConversationsDeleted, error)
	// Chat imports (#1359): another assistant's export read on this
	// computer, previewed, saved for the caller, counted, and removed.
	PreviewChatImport func(ctx context.Context, r io.ReaderAt, size int64) (contracts.ChatImportPreview, error)
	ImportChats       func(ctx context.Context, r io.ReaderAt, size int64, indices []int, projectID string, makeProjects bool) (contracts.ChatImportResult, error)
	ChatImports       func(ctx context.Context) (contracts.ChatImports, error)
	// ImportSuggestions and StartImportSuggestions look through imported chats for things to remember (#1578).
	ImportSuggestions      func(ctx context.Context) contracts.MemorySuggestions
	StartImportSuggestions func(ctx context.Context) (contracts.MemorySuggestions, error)
	RemoveImportedChats    func(ctx context.Context, source string) (contracts.ChatImports, error)
	ListMessages           func(ctx context.Context, conversationID string) ([]contracts.Message, error)
	// ShowVersion shows a version of its point in a chat and returns the
	// chat as shown (#447).
	// RemoteReach is how the internet reaches access from anywhere (#456).
	// RouteSecret is this computer's route secret for paired devices, and
	// the route ID it makes (#456).
	RouteSecret func() (secret, route string, err error)
	// RelayName is the relay this computer uses away from home: Toskar's or
	// an organization's, given to devices with the route secret.
	RelayName func() string
	// DeviceRelayToken is a device token for Toskar's relay, or "". Its
	// paired devices get it at home, so each one, not only the one that
	// subscribed, can find the computer away from home (#456). It's never
	// the computer's own token, which could open its tunnel (#1258).
	DeviceRelayToken func() string
	RemoteReach      func() RemoteReach
	// Voice is live voice mode's stages for the caller (#795): speech to
	// text, their chat, and text to speech.
	Voice func(ctx context.Context) (voice.Parts, error)
	// SpeechVoices are the Voice settings (#1304): Kitten TTS 2 mini's
	// install and each language's voice. SetSpeechVoice chooses a
	// language's voice, "" for automatic; InstallKitten starts installing
	// Kitten in the background, and RemoveKitten deletes it. Admins only.
	// Features are one-step setup's check (#1355): each feature and what it
	// still needs here; SetUpFeature starts installing all of it.
	Features     func(ctx context.Context) []features.Feature
	SetUpFeature func(ctx context.Context, id string) (features.Feature, error)
	// Dependencies are the programs Toskar installs and keeps up to date
	// (#1564); UpdateDependency starts Update now for one. Admins only.
	Dependencies     func(ctx context.Context) contracts.Dependencies
	UpdateDependency func(ctx context.Context, id string) (contracts.Dependency, error)
	// SetDependencyUpdates turns automatic updates on or off for one
	// (#1574): updates is automatic or off.
	SetDependencyUpdates func(ctx context.Context, id, updates string) (contracts.Dependency, error)
	SpeechVoices         func(ctx context.Context) (speech.VoiceSettings, error)
	SetSpeechVoice       func(ctx context.Context, language, voice string) error
	InstallKitten        func(ctx context.Context) error
	RemoveKitten         func(ctx context.Context) error
	// InstallCloning starts installing voice cloning (#1319) in the
	// background, and RemoveCloning deletes it. AddClonedVoice keeps a
	// mono 16-bit WAV recording as a voice; RemoveClonedVoice deletes one.
	// Admins only.
	InstallCloning    func(ctx context.Context) error
	RemoveCloning     func(ctx context.Context) error
	AddClonedVoice    func(ctx context.Context, name string, wav []byte, seconds float64) (speech.ClonedVoice, error)
	RemoveClonedVoice func(ctx context.Context, id string) error
	// VoicePersonas are the voices Admins make for people to pick (#1319).
	VoicePersonas speech.Personas
	// Transcribe turns an attached recording into text with speech.transcribe,
	// wherever it runs (yeixio/toskar-apps#155).
	Transcribe func(ctx context.Context, artifactID, language string) (Transcription, error)
	// CheckReach runs the outside check now (#546).
	CheckReach func(ctx context.Context) error
	// SetRelayToken keeps a route token the app got for this computer from
	// a store subscription, and with enable turns access from anywhere on.
	SetRelayToken func(ctx context.Context, token string, enable bool) (state string, err error)
	// Subscription is access from anywhere on Toskar's relay as this
	// computer has it; StartCheckout opens a Stripe checkout for it (plan
	// monthly or yearly), and ManageSubscription the billing page of one
	// bought here (#639).
	Subscription       func() *Subscription
	StartCheckout      func(ctx context.Context, plan string) (url string, err error)
	ManageSubscription func(ctx context.Context) (url string, err error)
	// CancelCheckout forgets a checkout opened here and not paid (#1257).
	CancelCheckout func(ctx context.Context) error
	// MoveSubscription moves the subscription bought here onto this
	// computer when the relay says it's tied to another (#1257).
	MoveSubscription func(ctx context.Context) error
	ShowVersion      func(ctx context.Context, conversationID, messageID string) ([]contracts.Message, error)
	Chat             func(w http.ResponseWriter, r *http.Request, conversationID, profileID, modelID, message string, stream bool, execution string) error
	// StopChat stops the caller's conversation's running turn and reports
	// whether one was running. Another person's reads as not running.
	StopChat func(ctx context.Context, conversationID string) bool
	// ChatTurn is what a chat's running turn has done so far (#1017).
	ChatTurn func(ctx context.Context, conversationID string) (contracts.ChatTurn, error)
	// ToolPages are the pages that tools answer with (#587).
	ToolPages ToolPages
	// The chat's browser: watched, taken over, used, handed back, and closed
	// by its person (#1370).
	BrowserView        func(ctx context.Context, conversationID string, after int64, wait time.Duration) (contracts.BrowserView, error)
	TakeOverBrowser    func(ctx context.Context, conversationID string) (contracts.BrowserView, error)
	HandBackBrowser    func(ctx context.Context, conversationID string, done bool) (contracts.BrowserView, error)
	BrowserInput       func(ctx context.Context, conversationID string, events []contracts.BrowserInput) error
	CloseBrowser       func(ctx context.Context, conversationID string) error
	ListTasks          func(ctx context.Context) ([]contracts.Task, error)
	CreateTask         func(ctx context.Context, profileID, conversationID, prompt string) (contracts.Task, error)
	GetTask            func(ctx context.Context, id string) (contracts.Task, error)
	RunTask            func(ctx context.Context, id string) error
	ListAutomations    func(ctx context.Context) ([]automations.Automation, error)
	CreateAutomation   func(ctx context.Context, in automations.CreateInput) (automations.Automation, error)
	GetAutomation      func(ctx context.Context, id string) (automations.Detail, error)
	ListAutomationRuns func(ctx context.Context, id, before string, limit int) (automations.RunsPage, error)
	// ClearAutomationRuns removes an automation's finished runs, and with
	// files its runs' camera pictures (#1335).
	ClearAutomationRuns func(ctx context.Context, id string, files bool) (ClearedRuns, error)
	DeleteAutomationRun func(ctx context.Context, id, runID string) error
	UpdateAutomation    func(ctx context.Context, id string, patch automations.Patch) (automations.Automation, error)
	DeleteAutomation    func(ctx context.Context, id string) error
	RunAutomation       func(ctx context.Context, id string) (automations.Run, error)
	// ContinueAutomationRun opens a run's result in a chat and returns the
	// chat (#204).
	ContinueAutomationRun func(ctx context.Context, id, runID string) (string, error)
	// MakeHookLink makes a webhook trigger's new token, and RunHook starts
	// the automation a token belongs to (#204).
	MakeHookLink      func(ctx context.Context, id string) (string, error)
	RunHook           func(ctx context.Context, token string, body []byte) (automations.Run, error)
	PreviewAutomation func(ctx context.Context, in automations.CreateInput) (automations.Preview, error)
	// ParseAutomation reads a request such as "every morning at 8, tell me
	// if the price is below $500" into an automation (#204).
	// Dashboard is what Toskar did over a range of days (#344).
	Dashboard func(ctx context.Context, days string) (contracts.Dashboard, error)
	// AnimalAlerts are the cameras that can tell about animals, and
	// SetAnimalAlert turns one's on or off (#1508).
	AnimalAlerts         func(ctx context.Context) (contracts.AnimalAlerts, error)
	SetAnimalAlert       func(ctx context.Context, set contracts.AnimalAlertSet) (contracts.AnimalAlerts, error)
	ParseAutomation      func(ctx context.Context, text, timeZone, language string) (automations.ParsedRequest, error)
	PauseAutomation      func(ctx context.Context, id string) (automations.Automation, error)
	ResumeAutomation     func(ctx context.Context, id string) (automations.Automation, error)
	DecideTool           func(requestID string, allow, allowSession bool) error
	ListTools            func(ctx context.Context) (any, error)
	DescribeTool         func(ctx context.Context, id string) (any, error)
	ListToolRuns         func(ctx context.Context, toolID, conversationID string, limit int) (any, error)
	SetToolEnabled       func(ctx context.Context, id string, enabled bool) error
	TestTool             func(ctx context.Context, id string, args map[string]any) (map[string]any, error)
	ToolActivity         func() []tools.Activity
	ToolProviders        func(ctx context.Context) []remotetools.NodeProviders
	ListAPIKeys          func(ctx context.Context) ([]auth.APIKeyRecord, error)
	CreateAPIKey         func(ctx context.Context, name string) (auth.APIKeyRecord, string, error)
	RevokeAPIKey         func(ctx context.Context, id string) error
	RotateAPIKey         func(ctx context.Context, id string) (auth.APIKeyRecord, string, error)
	SetAPIKeyPermissions func(ctx context.Context, id string, p auth.APIKeyPermissions) (auth.APIKeyRecord, error)
	VerifyAPIKey         func(ctx context.Context, secret string) (auth.APIKeyRecord, error)
	// People are who use this Toskar and their roles; Sessions are signed-in
	// browsers, and Invites the links people set up their sign-in with
	// (#206).
	People   *auth.People
	Sessions *auth.Sessions
	Invites  *auth.Invites
	// PeopleActivity logs who changed whom (#592), and RemovePerson
	// removes someone, deleting their data or giving it to transferTo.
	PeopleActivity *auth.Activity
	RemovePerson   func(ctx context.Context, id, transferTo string) error
	// Devices makes the codes a phone connects with (#216).
	Devices *auth.DevicePairer
	// PhoneAddress is where a phone reaches this computer, and whether it
	// can yet: false while the API answers only on this computer.
	PhoneAddress func() (address string, reachable bool)
	// EnableLANForPhone turns on local network access so a phone can connect.
	EnableLANForPhone func(ctx context.Context) error
	GetSettings       func(ctx context.Context) (contracts.SettingsView, error)
	UpdateSettings    func(ctx context.Context, patch map[string]any) (contracts.SettingsView, error)
	// A person's own thinking sound (#1484), as WAV.
	OwnThinkingSound       func(ctx context.Context) ([]byte, bool)
	SetOwnThinkingSound    func(ctx context.Context, wav []byte) error
	ForgetOwnThinkingSound func(ctx context.Context) error
	OwnAvatar              func(ctx context.Context) ([]byte, bool)
	// CarAvatar is the own avatar as the car's frames (apps #547).
	CarAvatar              func(ctx context.Context) (map[string][]string, error)
	SetOwnAvatar           func(ctx context.Context, svg []byte) (int, error)
	ForgetOwnAvatar        func(ctx context.Context) error
	ResetApp               func(ctx context.Context, deleteModels bool) (contracts.SettingsView, error)
	ListPerformance        func(ctx context.Context, sort, order string, limit int) ([]contracts.GenerationRun, error)
	ListBenchmarkWorkloads func() []contracts.BenchmarkWorkload
	StartBenchmark         func(ctx context.Context, req contracts.BenchmarkRequest) (*contracts.BenchmarkJob, error)
	GetBenchmark           func(ctx context.Context, id string) (*contracts.BenchmarkJob, error)
	ListBenchmarks         func(ctx context.Context) ([]contracts.BenchmarkJob, error)
	CancelBenchmark        func(ctx context.Context, id string) error
	// ExportDiagnostics writes a zip bundle and returns its absolute path.
	ExportDiagnostics func(ctx context.Context, includeConversations bool) (string, error)
	// RuntimeHistory is the daemon's memory and goroutines over the last day.
	RuntimeHistory func() diagnostics.RuntimeHistory
	// LiveFigures are this computer's and each paired computer's live CPU,
	// memory, and GPU figures (#317).
	LiveFigures func(ctx context.Context) ([]contracts.LiveFigures, error)
	// GPUSetup is what stands between this computer's GPU and Toskar using
	// it, with fixes (#317).
	GPUSetup func(ctx context.Context) (contracts.GPUSetup, error)
	ListLogs func(ctx context.Context) ([]logs.Entry, error)
	GetLog   func(ctx context.Context, name string, tailBytes int64) (logs.Content, error)
	// TookPicture lists a Reolink camera's picture someone looked at by hand
	// in What left this computer (#1710).
	TookPicture func(ctx context.Context, device string)
	// SendReport sends a problem report on to Toskar's report service (#588).
	SendReport SendReportFunc
	// Crashes has the last unexpected stop (#1661); nil has none.
	Crashes *crashes.Watch
	Version func() contracts.VersionResponse
	WebRoot fs.FS
}

// Server is the control-plane HTTP server.
type Server struct {
	deps   Dependencies
	router *mux.Router
	http   *http.Server

	// listen is the API's socket, replaced by Rebind; conns are the open
	// connections, so turning network access off can close other devices'.
	listenMu sync.Mutex
	listen   net.Listener
	// tlsConfig and tlsInfo are the API's HTTPS (#213).
	tlsConfig *tls.Config
	tlsInfo   APITLS
	// tlsCert is the certificate tlsConfig answers with, and tlsNext the
	// fingerprint of the one that will replace it (#1263).
	tlsCert      tls.Certificate
	tlsNext      string
	tlsNextAsked func(keyID string)
	replaced     map[net.Listener]bool
	conns        map[net.Conn]bool
	closed       chan struct{}
	// remote is the listener for access from anywhere (#456).
	remote remoteListener
	// ollamaPort serves Ollama's API on Ollama's own port, for apps that
	// can't be given another (#1396).
	ollamaPort ollamaPortListener

	knowledge   KnowledgeService
	projects    ProjectService
	lists       *lists.Store
	notes       NoteService
	private     *private.Store
	swarms      SwarmService
	memory      *muninn.Store
	learning    Learning
	webTools    *webtools.Store
	clientTools *clienttools.Hub
	artifacts   *artifacts.Store
	speech      *speech.Engine
	speechStore *artifacts.Store
	images      *imagegen.Setup
	video       *imagegen.Setup
	remoteMedia RemoteMediaSetup
	// mediaElsewhere lists paired computers a model works well on (#550).
	mediaElsewhere MediaElsewhere
	notifications  *gjallarhorn.Hub
	push           *push.Store
	pushClient     *push.Client
	connectors     *connectors.Manager
	mcp            *mcp.Manager
	mcpServer      *mcp.Server
	// oidcState is the OpenID Connect provider's client (#206).
	oidcState oidcHolder
	// portalLimits keeps chat portals' limits (#205).
	portalLimits    portalLimiter
	ctl             func() string
	personal        PersonalStore
	privacy         Privacy
	access          AccessRecord
	updates         Updates
	news            News
	newsTranslator  NewsTranslator
	license         License
	shellSecret     string
	ratings         Ratings
	network         Network
	external        ExternalServers
	comfyui         ComfyUIs
	backups         Backups
	moves           Moves
	toolAccess      ToolAccessService
	runs            RunStore
	capabilities    CapabilitySource
	caches          CacheSource
	training        *training.Service
	trainingCatalog func() []models.CatalogEntry
}

// NewServer builds the API server.
func NewServer(deps Dependencies) *Server {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	s := &Server{deps: deps, router: mux.NewRouter()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.router.Use(ollamaErrors)
	s.router.Use(requestIDMiddleware)
	s.router.Use(s.recoverMiddleware)
	s.router.Use(s.corsMiddleware)
	s.router.Use(s.contractMiddleware)
	s.router.Use(s.logMiddleware)
	s.router.Use(s.moveMiddleware)

	s.router.HandleFunc("/about", s.handleSourceOffer).Methods(http.MethodGet, http.MethodOptions)
	s.router.HandleFunc("/source", s.handleSourceOffer).Methods(http.MethodGet, http.MethodOptions)
	// A webhook's token is its proof, so it's outside the API's keys (#204).
	s.router.HandleFunc("/hooks/{token}", s.handleHook).Methods(http.MethodPost)

	api := s.router.PathPrefix("/api/v1").Subrouter()
	api.Use(s.controlAuthMiddleware)
	api.Use(s.accessMiddleware)
	api.HandleFunc("/health", s.handleHealth).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/version", s.handleVersion).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/hardware", s.handleHardware).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models", s.handleModels).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/recommend", s.handleRecommendModels).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/fit", s.handleModelsFit).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/browse", s.handleBrowseModels).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/store", s.handleModelStore).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/results", s.handleQualityResults).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/running", s.handleListRunningModels).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/warm", s.handleWarmModel).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/models/install-from-url", s.handleInstallFromURL).Methods(http.MethodPost)
	api.HandleFunc("/models/install-from-url/preview", s.handlePreviewFromURL).Methods(http.MethodPost)
	api.HandleFunc("/models/import", s.handleImportModel).Methods(http.MethodPost)
	api.HandleFunc("/models/import/found", s.handleFoundModels).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/license-acceptances", s.handleLicenseAcceptances).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/models/{id}/install", s.handleInstallModel).Methods(http.MethodPost)
	api.HandleFunc("/models/{id}/start", s.handleStartModel).Methods(http.MethodPost)
	api.HandleFunc("/models/{id}/stop", s.handleStopModel).Methods(http.MethodPost)
	api.HandleFunc("/models/{id}", s.handleDeleteModel).Methods(http.MethodDelete)
	api.HandleFunc("/models/{id}", s.handleUpdateAddedModel).Methods(http.MethodPatch)
	api.HandleFunc("/models/{id}/projector", s.handleSetModelProjector).Methods(http.MethodPut)
	api.HandleFunc("/models/{id}/speculation", s.handleSetModelSpeculation).Methods(http.MethodPut)
	api.HandleFunc("/models/{id}/always-running", s.handleSetModelAlwaysRunning).Methods(http.MethodPut)
	api.HandleFunc("/models/{id}/context", s.handleSetModelContext).Methods(http.MethodPut)
	api.HandleFunc("/models/{id}/slots", s.handleSetModelSlots).Methods(http.MethodPut)
	api.HandleFunc("/runtimes", s.handleListRuntimes).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/runtimes/{id}/install", s.handleInstallRuntime).Methods(http.MethodPost)
	api.HandleFunc("/profiles", s.handleProfiles).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/profiles", s.handleCreateProfile).Methods(http.MethodPost)
	api.HandleFunc("/profiles/{id}", s.handleGetProfile).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/profiles/{id}", s.handlePatchProfile).Methods(http.MethodPatch)
	api.HandleFunc("/profiles/{id}", s.handleDeleteProfile).Methods(http.MethodDelete)
	api.HandleFunc("/profiles/{id}/reset", s.handleResetProfile).Methods(http.MethodPost)
	api.HandleFunc("/profiles/{id}/try-topics", s.handleTryTopics).Methods(http.MethodPost)
	api.HandleFunc("/profiles/{id}/topic-attempts", s.handleTopicAttempts).Methods(http.MethodGet)
	api.HandleFunc("/profiles/{id}/topic-attempts/{aid}/on-topic", s.handleMarkOnTopic).Methods(http.MethodPost)
	api.HandleFunc("/chat", s.handleChat).Methods(http.MethodPost)
	api.HandleFunc("/chat/stop", s.handleStopChat).Methods(http.MethodPost)
	api.HandleFunc("/chat/tool-results", s.handleClientToolResult).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}/messages", s.handleConversationMessages).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/turn", s.handleChatTurn).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/automation-drafts/{draft_id}", s.handleCreateDraftedAutomation).Methods(http.MethodPost)
	s.registerPageRoutes(api)
	api.HandleFunc("/conversations/{id}/browser", s.handleBrowserView).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/{id}/browser", s.handleCloseBrowser).Methods(http.MethodDelete)
	api.HandleFunc("/conversations/{id}/browser/take-over", s.handleTakeOverBrowser).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}/browser/hand-back", s.handleHandBackBrowser).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}/browser/input", s.handleBrowserInput).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}/messages/{mid}/shown", s.handleShowVersion).Methods(http.MethodPut)
	api.HandleFunc("/tasks", s.handleListTasks).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/tasks", s.handleCreateTask).Methods(http.MethodPost)
	api.HandleFunc("/tasks/{id}", s.handleGetTask).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/automations", s.handleListAutomations).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/automations", s.handleCreateAutomation).Methods(http.MethodPost)
	api.HandleFunc("/dashboard", s.atLeast(auth.RoleAdmin, s.handleDashboard)).Methods(http.MethodGet)
	api.HandleFunc("/animal-alerts", s.handleAnimalAlerts).Methods(http.MethodGet)
	api.HandleFunc("/animal-alerts", s.handleSetAnimalAlert).Methods(http.MethodPut)
	api.HandleFunc("/automations/preview", s.handlePreviewAutomation).Methods(http.MethodPost)
	api.HandleFunc("/automations/parse", s.handleParseAutomation).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}/run", s.handleRunAutomation).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}/pause", s.handlePauseAutomation).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}/resume", s.handleResumeAutomation).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}", s.handleGetAutomation).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/automations/{id}/runs", s.handleListAutomationRuns).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/automations/{id}/runs", s.handleClearAutomationRuns).Methods(http.MethodDelete)
	api.HandleFunc("/automations/{id}/runs/{run_id}", s.handleDeleteAutomationRun).Methods(http.MethodDelete)
	api.HandleFunc("/automations/{id}/runs/{run_id}/chat", s.handleContinueAutomationRun).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}/hook", s.handleMakeHookLink).Methods(http.MethodPost)
	api.HandleFunc("/automations/{id}", s.handleUpdateAutomation).Methods(http.MethodPatch)
	api.HandleFunc("/automations/{id}", s.handleDeleteAutomation).Methods(http.MethodDelete)
	api.HandleFunc("/tools", s.handleListTools).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/tools/runs", s.handleToolRuns).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/tools/activity", s.handleToolActivity).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/tools/providers", s.handleToolProviders).Methods(http.MethodGet, http.MethodOptions)
	s.toolAccessRoutes(api)
	api.HandleFunc("/tools/decide", s.handleToolDecide).Methods(http.MethodPost)
	api.HandleFunc("/tools/{id}/enabled", s.handleSetToolEnabled).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/tools/{id}/test", s.handleTestTool).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/tools/{id}", s.handleDescribeTool).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/nodes", s.handleNodes).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/nodes/refresh", s.handleRefreshNodes).Methods(http.MethodPost)
	api.HandleFunc("/nodes/pair", s.handlePairNode).Methods(http.MethodPost)
	api.HandleFunc("/nodes/pair/claim", s.handleClaimPairing).Methods(http.MethodPost)
	api.HandleFunc("/nodes/pairing/pending", s.handlePendingPairing).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/nodes/pairing/offer", s.handleReceivePairingOffer).Methods(http.MethodPost)
	api.HandleFunc("/nodes/pairing/outbound/{code}", s.handleOutboundPairing).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/nodes/{id}", s.handleUpdateNode).Methods(http.MethodPatch, http.MethodOptions)
	api.HandleFunc("/nodes/{id}/wake", s.handleWakeNode).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/nodes/{id}/revoke", s.handleRevokeNode).Methods(http.MethodPost)
	api.HandleFunc("/nodes/{id}/pair/approve", s.handleApprovePairing).Methods(http.MethodPost)
	api.HandleFunc("/api-keys", s.handleListAPIKeys).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/api-keys", s.handleCreateAPIKey).Methods(http.MethodPost)
	api.HandleFunc("/api-keys/{id}", s.handleDeleteAPIKey).Methods(http.MethodDelete)
	api.HandleFunc("/api-keys/{id}/rotate", s.handleRotateAPIKey).Methods(http.MethodPost)
	api.HandleFunc("/api-keys/{id}/permissions", s.handleSetAPIKeyPermissions).Methods(http.MethodPut)
	api.HandleFunc("/settings", s.handleGetSettings).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/settings", s.handlePatchSettings).Methods(http.MethodPatch, http.MethodPut)
	api.HandleFunc("/settings/reset", s.handleResetApp).Methods(http.MethodPost, http.MethodOptions)
	api.HandleFunc("/performance", s.handleListPerformance).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/performance/live", s.handleLiveFigures).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/benchmarks/workloads", s.handleListBenchmarkWorkloads).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/benchmarks", s.handleListBenchmarks).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/benchmarks", s.handleStartBenchmark).Methods(http.MethodPost)
	s.sharedBenchmarkRoutes(api)
	api.HandleFunc("/benchmarks/{id}", s.handleGetBenchmark).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/benchmarks/{id}/cancel", s.handleCancelBenchmark).Methods(http.MethodPost)
	api.HandleFunc("/diagnostics", s.handleDiagnostics).Methods(http.MethodGet, http.MethodPost, http.MethodOptions)
	api.HandleFunc("/diagnostics/runtime", s.handleRuntimeHistory).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/diagnostics/gpu", s.handleGPUSetup).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/logs", s.handleListLogs).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/logs/{name}", s.handleGetLog).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations", s.handleListConversations).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations/search", s.handleSearchConversations).Methods(http.MethodGet, http.MethodOptions)
	api.HandleFunc("/conversations", s.handleCreateConversation).Methods(http.MethodPost)
	api.HandleFunc("/conversations/delete", s.handleDeleteConversations).Methods(http.MethodPost)
	api.HandleFunc("/conversations/{id}", s.handleUpdateConversation).Methods(http.MethodPatch)
	api.HandleFunc("/conversations/{id}", s.handleDeleteConversation).Methods(http.MethodDelete)
	s.compactRoutes(api)
	s.chatShareRoutes(api)
	s.folderRoutes(api)
	api.HandleFunc("/events", s.handleSSE).Methods(http.MethodGet, http.MethodOptions)
	s.knowledgeRoutes(api)
	s.meaningsRoutes(api)
	s.projectRoutes(api)
	s.listRoutes(api)
	s.noteRoutes(api)
	s.privateRoutes(api)
	s.swarmRoutes(api)
	s.memoryRoutes(api)
	s.artifactRoutes(api)
	s.deviceRoutes(api)
	s.pushRoutes(api)
	s.peopleRoutes(api)
	s.oidcRoutes(api)
	s.portalRoutes(api)
	api.HandleFunc("/tls", s.handleTLS).Methods(http.MethodGet)
	api.HandleFunc("/tls/next", s.handleNextTLS).Methods(http.MethodGet)
	api.HandleFunc("/remote-access", s.handleRemoteAccess).Methods(http.MethodGet)
	api.HandleFunc("/remote-access/check", s.handleRemoteCheck).Methods(http.MethodPost)
	api.HandleFunc("/remote-access/route", s.handleRouteSecret).Methods(http.MethodGet)
	api.HandleFunc("/remote-access/device-token", s.handleDeviceToken).Methods(http.MethodGet)
	api.HandleFunc("/remote-access/relay-token", s.handleRelayToken).Methods(http.MethodPut)
	api.HandleFunc("/remote-access/subscription/checkout", s.handleSubscriptionCheckout).Methods(http.MethodPost)
	api.HandleFunc("/remote-access/subscription/manage", s.handleSubscriptionManage).Methods(http.MethodPost)
	api.HandleFunc("/remote-access/subscription/checkout", s.handleSubscriptionCancel).Methods(http.MethodDelete)
	api.HandleFunc("/remote-access/subscription/move", s.handleSubscriptionMove).Methods(http.MethodPost)
	s.notificationRoutes(api)
	s.connectorRoutes(api)
	s.webToolRoutes(api)
	s.mcpRoutes(api)
	s.personalRoutes(api)
	s.privacyRoutes(api)
	s.accessRoutes(api)
	s.updatesRoutes(api)
	s.newsRoutes(api)
	s.licenseRoutes(api)
	s.ratingsRoutes(api)
	s.networkRoutes(api)
	s.externalRoutes(api)
	s.comfyuiRoutes(api)
	s.backupRoutes(api)
	s.restoreRoutes(api)
	s.moveRoutes(api)
	s.runRoutes(api)
	s.capabilityRoutes(api)
	s.cacheRoutes(api)
	s.trainingRoutes(api)
	s.speechRoutes(api)
	s.voicePersonaRoutes(api)
	s.featureRoutes(api)
	s.dependencyRoutes(api)
	s.chatImportRoutes(api)
	s.imageRoutes(api)

	s.mcpRootRoutes(s.router)

	if s.deps.OpenAI != nil {
		s.router.HandleFunc("/v1/models", s.deps.OpenAI.HandleModels).Methods(http.MethodGet, http.MethodOptions)
		s.router.HandleFunc("/v1/chat/completions", s.deps.OpenAI.HandleChatCompletions).Methods(http.MethodPost, http.MethodOptions)
		// Text completions, for editors' autocomplete (#1119).
		s.router.HandleFunc("/v1/completions", s.deps.OpenAI.HandleCompletions).Methods(http.MethodPost, http.MethodOptions)
		// Anthropic's Messages format, for coding agents (#843).
		s.router.HandleFunc("/v1/messages", s.deps.OpenAI.HandleMessages).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/messages/count_tokens", s.deps.OpenAI.HandleCountTokens).Methods(http.MethodPost, http.MethodOptions)
		// OpenAI's Responses format, for coding agents (#843).
		s.router.HandleFunc("/v1/responses", s.deps.OpenAI.HandleResponses).Methods(http.MethodPost, http.MethodOptions)
		// Embeddings and audio, from what Toskar already runs (#1357).
		s.router.HandleFunc("/v1/embeddings", s.deps.OpenAI.HandleEmbeddings).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/audio/transcriptions", s.deps.OpenAI.HandleTranscriptions).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/audio/speech", s.deps.OpenAI.HandleSpeech).Methods(http.MethodPost, http.MethodOptions)
	} else {
		s.router.HandleFunc("/v1/models", s.handleOpenAIModels).Methods(http.MethodGet, http.MethodOptions)
		s.router.HandleFunc("/v1/chat/completions", s.handleOpenAIChat).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/messages", s.handleOpenAIChat).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/messages/count_tokens", s.handleOpenAIChat).Methods(http.MethodPost, http.MethodOptions)
		s.router.HandleFunc("/v1/responses", s.handleOpenAIChat).Methods(http.MethodPost, http.MethodOptions)
		for _, path := range []string{"/v1/completions", "/v1/embeddings", "/v1/audio/transcriptions", "/v1/audio/speech"} {
			s.router.HandleFunc(path, s.handleOpenAIChat).Methods(http.MethodPost, http.MethodOptions)
		}
	}

	s.ollamaRoutes()

	if s.deps.WebRoot != nil {
		fileServer := http.FileServer(http.FS(s.deps.WebRoot))
		s.router.HandleFunc("/embed.js", s.handleEmbedScript).Methods(http.MethodGet)
		s.router.PathPrefix("/").Handler(s.framing(spaFallback(s.deps.WebRoot, fileServer, s.apiRouteMissing))).Name(webRoute)
	}
	missing := ollamaErrors(http.HandlerFunc(s.apiRouteMissing))
	s.router.NotFoundHandler, s.router.MethodNotAllowedHandler = missing, missing
}

// ollamaRoutes serve Ollama's API, for apps that offer only Ollama (#1356).
func (s *Server) ollamaRoutes() {
	routes := []struct {
		path, method string
		handle       func(*openai.Handler) http.HandlerFunc
	}{
		{"/api/tags", http.MethodGet, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaTags }},
		{"/api/ps", http.MethodGet, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaPS }},
		{"/api/version", http.MethodGet, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaVersion }},
		{"/api/chat", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaChat }},
		{"/api/generate", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaGenerate }},
		{"/api/show", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaShow }},
		{"/api/embed", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaEmbed }},
		{"/api/embeddings", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaEmbed }},
		{"/api/pull", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaPull }},
		{"/api/push", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaManage }},
		{"/api/create", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaManage }},
		{"/api/copy", http.MethodPost, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaManage }},
		{"/api/delete", http.MethodDelete, func(o *openai.Handler) http.HandlerFunc { return o.HandleOllamaManage }},
	}
	for _, r := range routes {
		h := http.HandlerFunc(s.handleOpenAIChat)
		if s.deps.OpenAI != nil {
			h = r.handle(s.deps.OpenAI)
		}
		s.router.HandleFunc(r.path, h).Methods(r.method, http.MethodOptions)
	}
}

// webRoute names the catch-all that serves the web UI.
const webRoute = "web"

// isAPIPath reports a path the API answers, as opposed to the web UI's.
func isAPIPath(p string) bool {
	return strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/v1/") || p == "/mcp"
}

// apiRouteMissing answers a request no route takes with a coded error
// (#588), so a client on another version says so instead of reading the
// web UI's page as an answer: METHOD_NOT_ALLOWED when the path has a route
// for another method, else ROUTE_NOT_FOUND.
func (s *Server) apiRouteMissing(w http.ResponseWriter, r *http.Request) {
	what := r.Method + " " + r.URL.Path
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if method == r.Method {
			continue
		}
		other := r.Clone(r.Context())
		other.Method = method
		var match mux.RouteMatch
		if s.router.Match(other, &match) && match.MatchErr == nil && match.Route != nil && match.Route.GetName() != webRoute {
			writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", what+" is not supported", map[string]any{"route": what})
			return
		}
	}
	writeErr(w, http.StatusNotFound, "ROUTE_NOT_FOUND", what+" is not a route of this version", map[string]any{"route": what})
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	if wrapHandler != nil {
		return wrapHandler(s.router)
	}
	return s.router
}

// wrapHandler is set only by this package's tests, which check every
// response they see against api/openapi.yaml (openapi_responses_test.go).
var wrapHandler func(*mux.Router) http.Handler

// ListenAndServe starts the server on addr, and serves until Shutdown. A
// Rebind swaps the socket without returning.
func (s *Server) ListenAndServe(addr string) error {
	s.listenMu.Lock()
	s.http = &http.Server{
		Addr:              addr,
		Handler:           s.router,
		ReadHeaderTimeout: 10 * time.Second,
		ConnState:         s.trackConn,
	}
	s.replaced, s.conns, s.closed = map[net.Listener]bool{}, map[net.Conn]bool{}, make(chan struct{})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.listenMu.Unlock()
		return err
	}
	ln = s.withTLS(ln)
	s.listen = ln
	s.listenMu.Unlock()
	s.deps.Logger.Info("api listening", "addr", ln.Addr().String(), "https", s.tlsConfig != nil)
	return s.serve(ln)
}

// serve serves ln. When Rebind replaced it, it waits for Shutdown instead
// of returning, since the server goes on, on the new socket.
func (s *Server) serve(ln net.Listener) error {
	err := s.http.Serve(ln)
	s.listenMu.Lock()
	replaced := s.replaced[ln]
	delete(s.replaced, ln)
	closed := s.closed
	s.listenMu.Unlock()
	if replaced && !errors.Is(err, http.ErrServerClosed) {
		<-closed
		return http.ErrServerClosed
	}
	return err
}

// Rebind moves the API to addr without a restart (#216), such as when
// local network access is turned on or off. The old socket is closed first,
// since a wildcard and a loopback socket on one port can't both be open on
// every system; if addr can't be bound, the old address is bound again.
// Moving to a loopback address closes connections from other devices.
func (s *Server) Rebind(addr string) error {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.http == nil || s.listen == nil {
		return fmt.Errorf("the API isn't listening yet")
	}
	old := s.listen
	if old.Addr().String() == addr {
		return nil
	}
	oldAddr := old.Addr().String()
	s.replaced[old] = true
	_ = old.Close()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		back, backErr := net.Listen("tcp", oldAddr)
		if backErr != nil {
			return fmt.Errorf("listen on %s: %w; and %s again: %v", addr, err, oldAddr, backErr)
		}
		back = s.withTLS(back)
		s.listen = back
		go func() { _ = s.serve(back) }()
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	ln = s.withTLS(ln)
	s.listen = ln
	go func() { _ = s.serve(ln) }()
	if loopbackAddr(addr) {
		for c := range s.conns {
			if !loopbackAddr(c.RemoteAddr().String()) {
				_ = c.Close()
			}
		}
	}
	s.deps.Logger.Info("api listening", "addr", ln.Addr().String())
	return nil
}

// Addr is where the API listens now, or "" before it starts.
func (s *Server) Addr() string {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.listen == nil {
		return ""
	}
	return s.listen.Addr().String()
}

func (s *Server) trackConn(c net.Conn, state http.ConnState) {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	switch state {
	case http.StateNew:
		s.conns[c] = true
	case http.StateClosed, http.StateHijacked:
		delete(s.conns, c)
	}
}

// loopbackAddr reports a host:port on loopback.
func loopbackAddr(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

// BindAutomations attaches the scheduler routes after the runner is constructed.
func (s *Server) BindAutomations(d Dependencies) {
	s.deps.ListAutomations = d.ListAutomations
	s.deps.CreateAutomation = d.CreateAutomation
	s.deps.GetAutomation = d.GetAutomation
	s.deps.ListAutomationRuns = d.ListAutomationRuns
	s.deps.ClearAutomationRuns = d.ClearAutomationRuns
	s.deps.DeleteAutomationRun = d.DeleteAutomationRun
	s.deps.UpdateAutomation = d.UpdateAutomation
	s.deps.DeleteAutomation = d.DeleteAutomation
	s.deps.RunAutomation = d.RunAutomation
	s.deps.ContinueAutomationRun = d.ContinueAutomationRun
	s.deps.MakeHookLink = d.MakeHookLink
	s.deps.RunHook = d.RunHook
	s.deps.PreviewAutomation = d.PreviewAutomation
	s.deps.ParseAutomation = d.ParseAutomation
	s.deps.AnimalAlerts = d.AnimalAlerts
	s.deps.Dashboard = d.Dashboard
	s.deps.SetAnimalAlert = d.SetAnimalAlert
	s.deps.PauseAutomation = d.PauseAutomation
	s.deps.ResumeAutomation = d.ResumeAutomation
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.listenMu.Lock()
	srv, closed := s.http, s.closed
	if closed != nil {
		select {
		case <-closed:
		default:
			close(closed)
		}
	}
	s.listenMu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

// thisComputer is a request from this computer, or one Toskar answers
// without a key: it is the Owner's (#206).
func (s *Server) thisComputer(r *http.Request) *http.Request {
	owner := auth.PrincipalFrom(r.Context())
	if s.deps.People != nil {
		if p, err := s.deps.People.Get(r.Context(), auth.OwnerID); err == nil {
			owner.Person = p
		}
	}
	return r.WithContext(auth.WithPrincipal(r.Context(), owner))
}

// publicRoutes answer without a key or a session, each with its own proof:
// a phone's pairing code (#216), a username and password, or an invite's
// one-time link (#206).
var publicRoutes = map[string]bool{
	http.MethodPost + " /api/v1" + pairDeviceRoute:    true,
	http.MethodPost + " /api/v1/session":              true,
	http.MethodGet + " /api/v1/invites/{token}":       true,
	http.MethodPost + " /api/v1/invites/{token}":      true,
	http.MethodGet + " /api/v1/oidc":                  true,
	http.MethodGet + " /api/v1/oidc/start":            true,
	http.MethodGet + " /api/v1/oidc/callback":         true,
	http.MethodGet + " /api/v1/portals/{slug}/page":   true,
	http.MethodPost + " /api/v1/portals/{slug}/enter": true,
	// A shared chat's link is its proof (#1585).
	http.MethodGet + " /api/v1/shared/{token}": true,
	// A page's frame can't send a key, so its address is the proof (#587).
	http.MethodGet + " /api/v1/page-frames/{token}": true,
}

// unsafeMethod changes something, so a session's request must come from
// Toskar's own pages.
func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

func (s *Server) controlAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// From outside the home network (#456): a phone's key, and nothing
		// else; never this computer's or a signed-in browser's.
		if remoteRequest(r) {
			route := routeTemplate(r)
			if principal, ok := s.keyPrincipal(w, r, remoteToken(r), route); ok {
				s.serveAs(w, r, principal, route, next)
			}
			return
		}
		if s.deps.Config == nil {
			next.ServeHTTP(w, s.thisComputer(r))
			return
		}
		cfg := s.deps.Config.Get()
		// A trusted reverse proxy signs people in and names them (#206);
		// a request through it is never this computer's, though the proxy
		// may run here.
		proxy, _ := cfg.Proxy()
		fromProxy := proxy.FromProxy(r)
		local := auth.FromThisComputer(r) && !fromProxy
		// People on the network still use it, and nobody on the internet does
		// while nothing may leave this computer (#232).
		if outbound.On() && fromInternet(r.RemoteAddr) {
			writeErrFrom(w, http.StatusForbidden, outbound.Code, outbound.Program())
			return
		}
		beyond := config.ListensBeyondLoopback(cfg.APIHost)
		if !local && !beyond && !loopbackAddr(r.RemoteAddr) {
			// Bound to loopback, so nothing needs a key, but a device's
			// connection from before network access was turned off is
			// refused; Rebind closes those too.
			writeErr(w, http.StatusForbidden, "LAN_ACCESS_OFF", "local network access is off on this computer", nil)
			return
		}
		route := routeTemplate(r)
		// Who the request is from (#206): a key's person, then the person a
		// trusted proxy names, then a signed-in browser's, then this
		// computer's Owner.
		if token, err := auth.BearerToken(r); err == nil {
			if principal, ok := s.keyPrincipal(w, r, token, route); ok {
				s.serveAs(w, r, principal, route, next)
				return
			} else if !local {
				return
			}
		} else if errors.Is(err, auth.ErrAPIKeyInURL) && !local {
			writeErrFrom(w, http.StatusBadRequest, "API_KEY_IN_URL", err)
			return
		}
		// A portal page's guest (#205), by the portal's own cookie.
		if principal, ok, off := s.guestPrincipal(r); off {
			writeErr(w, http.StatusForbidden, "PORTAL_OFF", "This portal is turned off.", nil)
			return
		} else if ok {
			if unsafeMethod(r.Method) && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
				writeErr(w, http.StatusForbidden, "CROSS_SITE", "a signed-in change must come from Toskar's own pages", nil)
				return
			}
			s.serveAs(w, r, principal, route, next)
			return
		}
		if fromProxy && s.deps.People != nil {
			if id, ok := proxy.Identity(r); ok {
				person, err := s.deps.People.Proxied(r.Context(), proxy, id)
				switch {
				case errors.Is(err, auth.ErrProxyRefused):
					writeErrFrom(w, http.StatusForbidden, "PROXY_REFUSED", err)
					return
				case errors.Is(err, auth.ErrNoPerson):
					writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "this person can no longer use Toskar", nil)
					return
				case err != nil:
					writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
					return
				}
				if unsafeMethod(r.Method) && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
					writeErr(w, http.StatusForbidden, "CROSS_SITE", "a signed-in change must come from Toskar's own pages", nil)
					return
				}
				s.serveAs(w, r, auth.Principal{Person: person, Via: auth.ViaProxy}, route, next)
				return
			}
		}
		if principal, ok := s.sessionPrincipal(r); ok {
			// A signed-in browser's change must come from Toskar's own
			// pages: browsers say so in Origin or Sec-Fetch-Site, and
			// checkBrowser already refused a foreign origin.
			if unsafeMethod(r.Method) && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
				writeErr(w, http.StatusForbidden, "CROSS_SITE", "a signed-in change must come from Toskar's own pages", nil)
				return
			}
			s.serveAs(w, r, principal, route, next)
			return
		}
		// Listening only here makes anyone here the Owner, but not someone
		// a proxy here let through without naming them.
		if (local || !beyond) && !fromProxy {
			next.ServeHTTP(w, s.thisComputer(r))
			return
		}
		if publicRoutes[r.Method+" "+route] {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Anonymous())))
			return
		}
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "authorization required", nil)
	})
}

// serveAs serves a request as principal, when their role reaches its route
// (#203): Visitors chat, Members use Toskar for themselves, and Admins and
// the Owner run it.
func (s *Server) serveAs(w http.ResponseWriter, r *http.Request, principal auth.Principal, route string, next http.Handler) {
	// A portal's guest reaches only its chat (#205).
	if principal.Person.PortalID != "" && r.Method != http.MethodOptions && !guestRoutes[r.Method+" "+route] {
		writeErr(w, http.StatusForbidden, "PORTAL_ONLY", "a portal's visitor can only chat in the portal", nil)
		return
	}
	// A password an Admin set is changed before anything else (#592).
	if principal.Via == auth.ViaSession && principal.Person.MustChange && r.Method != http.MethodOptions && !mustChangeRoutes[r.Method+" "+route] {
		writeErr(w, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "change the password you were given first", nil)
		return
	}
	if need := auth.RoleNeeded(r.Method, route); r.Method != http.MethodOptions && !principal.Person.Role.AtLeast(need) {
		writeErr(w, http.StatusForbidden, "ROLE_REQUIRED", "this needs the "+string(need)+" role", map[string]any{"role": string(need)})
		return
	}
	// And the capability it needs, when it needs one (#589).
	if c, ok := routeCapability[r.Method+" "+route]; ok && s.refuseCapability(w, r.Context(), principal.Person, c) {
		return
	}
	next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
}

// keyPrincipal is a valid key's person. ok is false when the key isn't
// good; from another computer, the refusal has been written.
func (s *Server) keyPrincipal(w http.ResponseWriter, r *http.Request, token, route string) (auth.Principal, bool) {
	proxy, _ := s.deps.Config.Get().Proxy()
	local := auth.FromThisComputer(r) && !proxy.FromProxy(r)
	if s.deps.VerifyAPIKey == nil {
		if !local {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "authorization required", nil)
		}
		return auth.Principal{}, false
	}
	rec, err := s.deps.VerifyAPIKey(r.Context(), token)
	if err != nil {
		// On this computer a key is optional; a wrong one is ignored.
		if !local {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid api key", nil)
		}
		return auth.Principal{}, false
	}
	// A phone's key reaches only what the phone uses.
	if rec.Kind == auth.KindDevice && !auth.DeviceMayReach(r.Method, route) {
		writeErr(w, http.StatusForbidden, "DEVICE_NOT_ALLOWED", "a phone's key can't do this; use a key from API Access", nil)
		return auth.Principal{}, false
	}
	// An app's key, however much it may do, never reads what is private to
	// a person (#453).
	if rec.Kind != auth.KindDevice && strings.HasPrefix(route, "/api/v1/private") {
		writeErr(w, http.StatusForbidden, "KEY_NOT_PRIVATE", "an API key can't reach private items; open them in Toskar", nil)
		return auth.Principal{}, false
	}
	// A key for chat only, such as a CI job's (#455), only asks.
	if rec.Permissions.Routes == auth.RoutesChat && !auth.ChatKeyMayReach(r.Method, route) {
		writeErr(w, http.StatusForbidden, "KEY_CHAT_ONLY", "this key is for chat only: it can ask through /v1/chat/completions, and nothing else", nil)
		return auth.Principal{}, false
	}
	principal := auth.Principal{Person: auth.Person{ID: rec.PersonID, Role: auth.RoleOwner}, Via: auth.ViaAPIKey, KeyID: rec.ID, KeyProfile: rec.Permissions.Profile, Device: rec.Kind == auth.KindDevice}
	if s.deps.People != nil {
		person, err := s.deps.People.Active(r.Context(), rec.PersonID)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "this key's person can no longer use Toskar", nil)
			return auth.Principal{}, false
		}
		principal.Person = person
	}
	return principal, true
}

// sessionPrincipal is a signed-in browser's person, while the session and
// the person are good.
func (s *Server) sessionPrincipal(r *http.Request) (auth.Principal, bool) {
	if s.deps.Sessions == nil || s.deps.People == nil {
		return auth.Principal{}, false
	}
	cookie, err := r.Cookie(auth.SessionCookie)
	if err != nil {
		return auth.Principal{}, false
	}
	id, err := s.deps.Sessions.PersonInUse(r.Context(), cookie.Value)
	if err != nil {
		return auth.Principal{}, false
	}
	person, err := s.deps.People.Active(r.Context(), id)
	if err != nil {
		return auth.Principal{}, false
	}
	return auth.Principal{Person: person, Via: auth.ViaSession}, true
}

// routeTemplate is the matched route's path template, such as
// /api/v1/conversations/{id}, or the request path when none matched.
func routeTemplate(r *http.Request) string {
	if route := mux.CurrentRoute(r); route != nil {
		if tpl, err := route.GetPathTemplate(); err == nil {
			return tpl
		}
	}
	return r.URL.Path
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ver := "0.1.0-dev"
	if s.deps.Version != nil {
		ver = s.deps.Version().Version
	}
	resp := contracts.HealthResponse{
		Status:  "ok",
		Product: "Yggdrasil",
		Version: ver,
	}
	if s.deps.Acceleration != nil {
		resp.Acceleration = s.deps.Acceleration(r.Context())
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	offer := version.CurrentOffer()
	resp := contracts.VersionResponse{
		Version:  offer.Version,
		Commit:   offer.Commit,
		Product:  "Yggdrasil",
		License:  offer.License,
		Source:   offer.Source,
		Contract: contracts.CurrentContract(),
	}
	if s.deps.Version != nil {
		got := s.deps.Version()
		if got.Version != "" {
			resp.Version = got.Version
		}
		if got.Commit != "" {
			resp.Commit = got.Commit
		}
		if got.BuildDate != "" {
			resp.BuildDate = got.BuildDate
		}
		if got.Product != "" {
			resp.Product = got.Product
		}
		if got.License != "" {
			resp.License = got.License
		}
		if got.Source != "" {
			resp.Source = got.Source
		}
	} else {
		resp.BuildDate = version.BuildDate
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSourceOffer(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, version.CurrentOffer())
}

func (s *Server) handleHardware(w http.ResponseWriter, r *http.Request) {
	if s.deps.Hardware == nil {
		writeErr(w, http.StatusServiceUnavailable, "HARDWARE_UNAVAILABLE", "Hardware detection is not available.", nil)
		return
	}
	inv, err := s.deps.Hardware(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "HARDWARE_DETECT_FAILED",
			"Could not fully detect hardware. Some details may be missing.",
			map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListModels == nil {
		writeJSON(w, http.StatusOK, []contracts.Model{})
		return
	}
	models, err := s.deps.ListModels(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "MODELS_LIST_FAILED", "Could not list models.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, models)
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListProfiles == nil {
		writeJSON(w, http.StatusOK, []contracts.AIProfile{})
		return
	}
	items, err := s.deps.ListProfiles(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "PROFILES_LIST_FAILED", "Could not list profiles.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListNodes == nil {
		writeJSON(w, http.StatusOK, []contracts.Node{})
		return
	}
	items, err := s.deps.ListNodes(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "NODES_LIST_FAILED", "Could not list computers.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleRefreshNodes(w http.ResponseWriter, r *http.Request) {
	if s.deps.RefreshDiscovery == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Discovery refresh not available.", nil)
		return
	}
	if err := s.deps.RefreshDiscovery(r.Context()); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "REFRESH_FAILED", err)
		return
	}
	if s.deps.ListNodes == nil {
		writeJSON(w, http.StatusOK, okView{OK: true})
		return
	}
	items, err := s.deps.ListNodes(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "NODES_LIST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// settingsFor is the settings as a caller may read them. Someone below Admin
// using a key, such as a Member's phone, doesn't get where this computer
// keeps its files, the address it listens on, its node ID, or its address
// from outside (#1264): their apps read the language, the default profile,
// and the chat settings.
func settingsFor(p auth.Principal, view contracts.SettingsView) contracts.SettingsView {
	if p.Via != auth.ViaAPIKey || p.Person.Role.AtLeast(auth.RoleAdmin) {
		return view
	}
	view.DataDir, view.ModelsDir, view.RuntimesDir, view.LogsDir = "", "", "", ""
	view.APIHost, view.NodeID = "", ""
	view.RemoteAccessAddress, view.RemoteAccessRelay = "", ""
	return view
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if s.deps.GetSettings != nil {
		view, err := s.deps.GetSettings(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "SETTINGS_READ_FAILED", "Could not read settings.", map[string]any{"cause": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, settingsFor(auth.PrincipalFrom(r.Context()), view))
		return
	}
	cfg := s.deps.Config.Get()
	writeJSON(w, http.StatusOK, contracts.SettingsView{
		DataDir:          cfg.DataDir,
		ModelsDir:        cfg.ModelsDir,
		RuntimesDir:      cfg.RuntimesDir,
		LogsDir:          cfg.LogsDir,
		APIHost:          cfg.APIHost,
		APIPort:          cfg.APIPort,
		LANAPIEnabled:    cfg.LANAPIEnabled,
		WebUIEnabled:     cfg.WebUIEnabled,
		DiscoveryEnabled: cfg.DiscoveryEnabled,
		NodeName:         cfg.NodeName,
		NodeID:           cfg.NodeID,
	})
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	noteDetail(r.Context(), strings.Join(slices.Sorted(maps.Keys(patch)), ", "))
	if s.deps.UpdateSettings != nil {
		view, err := s.deps.UpdateSettings(r.Context(), patch)
		if err != nil {
			if errors.Is(err, auth.ErrAPIKeyRequired) {
				writeErr(w, http.StatusBadRequest, "API_KEY_REQUIRED", "Create an API key or add a person before allowing access from other devices.", nil)
				return
			}
			// A setting with an invalid value says which, with its own code.
			if code, _ := contracts.ErrorCode(err); code != "" {
				writeErrFrom(w, http.StatusBadRequest, code, err)
				return
			}
			writeErr(w, http.StatusInternalServerError, "SETTINGS_UPDATE_FAILED", "Could not update settings.", map[string]any{"cause": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, view)
		return
	}
	err := s.deps.Config.Update(func(c *config.Config) {
		if v, ok := patch["node_name"].(string); ok && v != "" {
			c.NodeName = v
		}
		if v, ok := patch["lan_api_enabled"].(bool); ok {
			c.LANAPIEnabled = v
			if v {
				c.APIHost = "0.0.0.0"
			} else {
				c.APIHost = config.DefaultBindLoopback
			}
		}
		if v, ok := patch["discovery_enabled"].(bool); ok {
			c.DiscoveryEnabled = v
		}
		if v, ok := patch["web_ui_enabled"].(bool); ok {
			c.WebUIEnabled = v
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "SETTINGS_UPDATE_FAILED", "Could not update settings.", map[string]any{"cause": err.Error()})
		return
	}
	s.handleGetSettings(w, r)
}

func (s *Server) handleResetApp(w http.ResponseWriter, r *http.Request) {
	if s.deps.ResetApp == nil {
		writeErr(w, http.StatusNotImplemented, "RESET_UNSUPPORTED", "Application reset is not available.", nil)
		return
	}
	deleteModels := r.URL.Query().Get("delete_models") == "true"
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			DeleteModels bool `json:"delete_models"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			deleteModels = body.DeleteModels
		}
	}
	view, err := s.deps.ResetApp(r.Context(), deleteModels)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "RESET_FAILED", "Could not reset the application.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListPerformance(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListPerformance == nil {
		writeJSON(w, http.StatusOK, []contracts.GenerationRun{})
		return
	}
	q := r.URL.Query()
	limit := 200
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := s.deps.ListPerformance(r.Context(), q.Get("sort"), q.Get("order"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "PERFORMANCE_LIST_FAILED", "Could not list performance metrics.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListBenchmarkWorkloads(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListBenchmarkWorkloads == nil {
		writeJSON(w, http.StatusOK, []contracts.BenchmarkWorkload{})
		return
	}
	writeJSON(w, http.StatusOK, s.deps.ListBenchmarkWorkloads())
}

func (s *Server) handleListBenchmarks(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListBenchmarks == nil {
		writeJSON(w, http.StatusOK, []contracts.BenchmarkJob{})
		return
	}
	items, err := s.deps.ListBenchmarks(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "BENCHMARK_LIST_FAILED", "Could not list benchmarks.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleStartBenchmark(w http.ResponseWriter, r *http.Request) {
	if s.deps.StartBenchmark == nil {
		writeErr(w, http.StatusNotImplemented, "BENCHMARK_UNSUPPORTED", "Benchmarks are not available.", nil)
		return
	}
	var req contracts.BenchmarkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	job, err := s.deps.StartBenchmark(r.Context(), req)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "BENCHMARK_START_FAILED", err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleGetBenchmark(w http.ResponseWriter, r *http.Request) {
	if s.deps.GetBenchmark == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Benchmark not found.", nil)
		return
	}
	id := mux.Vars(r)["id"]
	job, err := s.deps.GetBenchmark(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Benchmark not found.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCancelBenchmark(w http.ResponseWriter, r *http.Request) {
	if s.deps.CancelBenchmark == nil {
		writeErr(w, http.StatusNotImplemented, "BENCHMARK_UNSUPPORTED", "Benchmarks are not available.", nil)
		return
	}
	id := mux.Vars(r)["id"]
	if err := s.deps.CancelBenchmark(r.Context(), id); err != nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Benchmark not found.", map[string]any{"cause": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, okView{OK: true})
}

// handleSearchConversations finds the caller's chats by the words in their
// messages: q, at least 2 characters (#1365).
func (s *Server) handleSearchConversations(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if s.deps.SearchConversations == nil || len([]rune(q)) < 2 {
		writeJSON(w, http.StatusOK, []contracts.ChatMatch{})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.deps.SearchConversations(r.Context(), q, limit)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	if s.deps.ListConversations == nil {
		writeJSON(w, http.StatusOK, []contracts.Conversation{})
		return
	}
	items, err := s.deps.ListConversations(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CONVERSATIONS_LIST_FAILED", "Could not list conversations.", map[string]any{"cause": err.Error()})
		return
	}
	// A swarm's agents' chats are listed with swarm_id (#1135); otherwise
	// only its coordinator's is, as history shows.
	if q := r.URL.Query(); q.Has("swarm_id") {
		in := []contracts.Conversation{}
		for _, c := range items {
			if c.SwarmID == q.Get("swarm_id") && q.Get("swarm_id") != "" {
				in = append(in, c)
			}
		}
		items = in
	} else {
		in := []contracts.Conversation{}
		for _, c := range items {
			if c.SwarmRole == "" {
				in = append(in, c)
			}
		}
		items = in
	}
	// One project's chats (#1136).
	if q := r.URL.Query(); q.Has("project_id") {
		in := []contracts.Conversation{}
		for _, c := range items {
			if c.ProjectID == q.Get("project_id") {
				in = append(in, c)
			}
		}
		items = in
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title     string `json:"title"`
		ProfileID string `json:"profile_id"`
		ModelID   string `json:"model_id"`
		// ProjectID starts the chat in one of the caller's projects (#1136).
		ProjectID string `json:"project_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	if s.deps.CreateConversation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
		return
	}
	if !s.checkProjectID(w, r, body.ProjectID) {
		return
	}
	conv, err := s.deps.CreateConversation(r.Context(), body.Title, body.ProfileID, body.ModelID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CONVERSATION_CREATE_FAILED", "Could not create conversation.", map[string]any{"cause": err.Error()})
		return
	}
	if body.ProjectID != "" && s.deps.SetConversationProjectID != nil {
		if err := s.deps.SetConversationProjectID(r.Context(), conv.ID, body.ProjectID); err != nil {
			writeErr(w, http.StatusInternalServerError, "CONVERSATION_CREATE_FAILED", "Could not create conversation.", map[string]any{"cause": err.Error()})
			return
		}
		conv.ProjectID = body.ProjectID
	}
	writeJSON(w, http.StatusCreated, conv)
}

func (s *Server) handleUpdateConversation(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var body struct {
		Title     *string `json:"title"`
		ProfileID *string `json:"profile_id"`
		ModelID   *string `json:"model_id"`
		MemoryOff *bool   `json:"memory_off"`
		// CompactOff keeps the chat verbatim (#342).
		CompactOff *bool `json:"compact_off"`
		// Project is the folder the chat works in, "" for none (#1017).
		Project *string `json:"project"`
		// ProjectID moves the chat into one of the caller's projects, or ""
		// out of its project (#1136).
		ProjectID *string `json:"project_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be JSON.", nil)
		return
	}
	if body.Project != nil {
		// A folder lets a chat run things on this computer.
		if !auth.PrincipalFrom(r.Context()).Person.Role.AtLeast(auth.RoleAdmin) {
			writeErr(w, http.StatusForbidden, "ROLE_REQUIRED", "choosing a folder for a chat needs the admin role", map[string]any{"role": "admin"})
			return
		}
		dir := ""
		if *body.Project != "" {
			if dir = turnopts.Project(*body.Project); dir == "" {
				writeErr(w, http.StatusBadRequest, "NOT_A_FOLDER", "There's no folder at that path on this computer. Use its full path.", nil)
				return
			}
		}
		if s.deps.SetConversationProject == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
			return
		}
		if err := s.deps.SetConversationProject(r.Context(), id, dir); err != nil {
			writeErrFrom(w, http.StatusBadRequest, "CONVERSATION_UPDATE_FAILED", err)
			return
		}
	}
	if body.ProjectID != nil {
		if !s.checkProjectID(w, r, *body.ProjectID) {
			return
		}
		if s.deps.SetConversationProjectID == nil {
			writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
			return
		}
		if err := s.deps.SetConversationProjectID(r.Context(), id, *body.ProjectID); err != nil {
			writeErrFrom(w, http.StatusBadRequest, "CONVERSATION_UPDATE_FAILED", err)
			return
		}
	}
	if body.CompactOff != nil && s.deps.Compact != nil && s.deps.Compact.SetOff != nil {
		if err := s.deps.Compact.SetOff(r.Context(), id, *body.CompactOff); err != nil {
			writeErrFrom(w, http.StatusBadRequest, "CONVERSATION_UPDATE_FAILED", err)
			return
		}
	}
	if s.deps.UpdateConversation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
		return
	}
	conv, err := s.deps.UpdateConversation(r.Context(), id, body.Title, body.ProfileID, body.ModelID, body.MemoryOff)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "CONVERSATION_UPDATE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if s.deps.DeleteConversation == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
		return
	}
	if err := s.deps.DeleteConversation(r.Context(), id); err != nil {
		writeErrFrom(w, http.StatusBadRequest, "CONVERSATION_DELETE_FAILED", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// maxBulkDelete is the most chats one bulk delete takes.
const maxBulkDelete = 1000

// handleDeleteConversations deletes several of the caller's chats in one
// request (#452), with the ownership checks a single delete has: another
// person's chat is skipped as not found.
func (s *Server) handleDeleteConversations(w http.ResponseWriter, r *http.Request) {
	if s.deps.DeleteConversations == nil {
		writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Conversations are not available yet.", nil)
		return
	}
	var req contracts.ConversationsDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", "Request body must be valid JSON.", nil)
		return
	}
	ids := make([]string, 0, len(req.IDs))
	seen := map[string]bool{}
	for _, id := range req.IDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxBulkDelete {
		writeErr(w, http.StatusBadRequest, "INVALID_CONVERSATION_IDS", fmt.Sprintf("Name 1 to %d chats to delete.", maxBulkDelete), map[string]any{"max": maxBulkDelete})
		return
	}
	noteDetail(r.Context(), strings.Join(ids, " "))
	out, err := s.deps.DeleteConversations(r.Context(), ids)
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "CONVERSATION_DELETE_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "Streaming is not supported.", nil)
		return
	}
	// Subscribed before the answer starts, so nothing after it is missed.
	id, ch := s.deps.Bus.Subscribe()
	defer s.deps.Bus.Unsubscribe(id)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	// Each person hears about their own chats, tasks, and the rest (#206);
	// a portal's guest hears about nothing else (#205).
	person := auth.PersonID(r.Context())
	guest := auth.PrincipalFrom(r.Context()).Person.PortalID != ""

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			if !evt.VisibleTo(person, auth.OwnerID) || (guest && evt.Person != person) {
				continue
			}
			data, _ := json.Marshal(evt)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, data)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleOpenAIModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   []any{},
	})
}

func (s *Server) handleOpenAIChat(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Chat completions will be available after local models are installed.", nil)
}

// okView is the answer of a route that has nothing else to say.
type okView struct {
	OK bool `json:"ok"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	if wantsOllamaErrors(w) {
		writeJSON(w, status, map[string]string{"error": message})
		return
	}
	writeJSON(w, status, contracts.APIError{
		Error: contracts.ErrorBody{Code: code, Message: message, Details: details},
	})
}

// writeErrFrom writes err with its own stable code and params when it has
// them (contracts.CodedError), and with code otherwise. The message is the
// error's English text, for logs and for clients that do not know the code.
func writeErrFrom(w http.ResponseWriter, status int, code string, err error) {
	// Not reaching the internet is said plainly, whatever was asked (#965).
	if outbound.Is(err) {
		var b *outbound.BlockedError
		msg := err.Error()
		if errors.As(err, &b) {
			msg = b.Error()
		}
		writeErr(w, http.StatusForbidden, outbound.Code, msg, nil)
		return
	}
	if offline.Is(err) {
		writeErr(w, status, offline.Code, offline.Message(err), nil)
		return
	}
	if own, params := contracts.ErrorCode(err); own != "" {
		writeErr(w, status, own, err.Error(), params)
		return
	}
	writeErr(w, status, code, err.Error(), nil)
}

// corsMiddleware lets the web UI, the desktop webview and keyed clients call
// the API from a browser, and turns websites away (see checkBrowser).
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		check := s.checkBrowser(r)
		if check.writeRefusal(w) {
			return
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Access-Control-Request-Private-Network, "+contracts.ClientContractHeader+", "+contracts.LegacyClientContractHeader+", "+reqid.Header)
		w.Header().Set("Access-Control-Expose-Headers", contracts.ContractHeader+", "+contracts.LegacyContractHeader+", "+reqid.Header)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if check.originAllowed {
			// Echo the one allowed origin, never "*".
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			// Chrome / WebKit Private Network Access: Wails webview → 127.0.0.1 API.
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// contractMiddleware says which client contract every response is in, and
// turns away a client built for another major version with a clear
// message, instead of letting it misread data (§68).
func (s *Server) contractMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(contracts.ContractHeader, contracts.ContractVersion)
		w.Header().Set(contracts.LegacyContractHeader, contracts.ContractVersion)
		version, header := contracts.ClientContract(r.Header)
		if err := contracts.CheckClientContractHeader(version, header); err != nil && r.Method != http.MethodOptions {
			writeErr(w, http.StatusUpgradeRequired, "CONTRACT_MISMATCH", err.Error(), map[string]any{"contract": contracts.ContractVersion})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.deps.Logger.ErrorContext(r.Context(), "api panic", "path", r.URL.Path, "recover", fmt.Sprint(rec))
				writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error.", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// requestIDMiddleware gives every request an ID, or keeps the one it came
// with, and says it in the answer (#71).
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, id := reqid.Start(r.Context(), r.Header.Get(reqid.Header))
		w.Header().Set(reqid.Header, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// logMiddleware logs each request. The log keeps only the ones worth
// finding: those that failed here, and those that logged something or sent
// an event, whose lines carry the same request_id.
func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		lw := &loggedWriter{statusWriter{ResponseWriter: w, status: http.StatusOK}}
		next.ServeHTTP(lw, r)
		urlPath := r.URL.Path
		// A webhook's token is its password, so it stays out of the log.
		if strings.HasPrefix(urlPath, "/hooks/") {
			urlPath = "/hooks/…"
		}
		level := slog.LevelDebug
		switch {
		case lw.status >= 500:
			level = slog.LevelWarn
		case reqid.Seen(r.Context()):
			level = slog.LevelInfo
		}
		s.deps.Logger.Log(r.Context(), level, "http", "method", r.Method, "path", urlPath, "status", lw.status, "dur_ms", time.Since(start).Milliseconds())
	})
}

// loggedWriter notes an answer's status, and leaves streams, WebSockets, and
// large files working as they do without it.
type loggedWriter struct{ statusWriter }

func (w *loggedWriter) Flush() {
	w.wrote = true
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *loggedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.status = http.StatusSwitchingProtocols
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *loggedWriter) ReadFrom(r io.Reader) (int64, error) {
	w.wrote = true
	return io.Copy(w.ResponseWriter, r)
}

func spaFallback(root fs.FS, files http.Handler, apiMissing http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urlPath := r.URL.Path
		if isAPIPath(urlPath) {
			apiMissing(w, r)
			return
		}
		if urlPath == "/" {
			files.ServeHTTP(w, r)
			return
		}
		cleaned := path.Clean(stringsTrimPrefix(urlPath))
		if cleaned == "." {
			cleaned = "index.html"
		}
		if _, err := fs.Stat(root, cleaned); err == nil {
			files.ServeHTTP(w, r)
			return
		}
		// SPA fallback
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		files.ServeHTTP(w, r2)
	})
}

func stringsTrimPrefix(p string) string {
	if len(p) > 0 && p[0] == '/' {
		return p[1:]
	}
	return p
}

// ResolveWebRoot returns an fs.FS for the built web UI if present.
func ResolveWebRoot(explicit string) (fs.FS, error) {
	candidates := []string{explicit}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "web"),
			filepath.Join(dir, "web", "dist"),
			filepath.Join(dir, "..", "Resources", "web"),
			filepath.Join(dir, "..", "share", "yggdrasil", "web"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "web"),
			filepath.Join(wd, "web", "dist"),
			filepath.Join(wd, "..", "web", "dist"),
		)
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			// Prefer a directory that looks like a Vite build (has index.html).
			if _, err := os.Stat(filepath.Join(c, "index.html")); err == nil {
				return os.DirFS(c), nil
			}
		}
	}
	// Fall back to any existing candidate directory (tests / partial layouts).
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return os.DirFS(c), nil
		}
	}
	return nil, nil
}
