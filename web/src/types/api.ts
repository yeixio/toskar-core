export interface ErrorBody {
  code: string
  message: string
  details?: Record<string, unknown>
}

export interface APIError {
  error: ErrorBody
}

export interface HealthResponse {
  status: string
  product: string
  version: string
  /** Where the loaded models run; never changes status (#317). */
  acceleration?: 'gpu' | 'partial' | 'cpu' | 'cpu_expected' | 'idle'
}

export interface VersionResponse {
  version: string
  commit: string
  build_date: string
  product: string
  license?: string
  source?: string
}

export interface CPUInfo {
  model: string
  cores: number
  threads?: number
}

export interface MemoryInfo {
  total_bytes: number
  available_bytes?: number
  swap_total_bytes?: number
  swap_used_bytes?: number
}

export interface DiskInfo {
  path: string
  total_bytes: number
  available_bytes: number
}

export interface Accelerator {
  id: string
  vendor: string
  model: string
  kind: string
  dedicated_vram_bytes?: number
  unified_memory_bytes?: number
  backends?: string[]
}

export interface HardwareInventory {
  os: string
  arch: string
  hostname?: string
  cpu: CPUInfo
  memory: MemoryInfo
  disk: DiskInfo
  accelerators: Accelerator[]
  detected_at: string
}

/** How well a model writes a language. A language without one is unknown. */
export interface LanguageCapability {
  language: string
  level: 'limited' | 'fair' | 'good' | 'excellent'
  confidence: 'low' | 'medium' | 'high'
  sources: string[]
}

export interface ModelCapabilities {
  tool_calling: boolean
  vision: boolean
  coding: boolean
  /** Thinks before it answers, such as Qwen 3, DeepSeek R1's distills, or gpt-oss (#840, contract 1.63). */
  thinks?: boolean
  /** Thinks only when a chat asks it to, such as Qwen 3.5 (#593, contract 1.68). */
  answers_first?: boolean
}

export interface ModelSource {
  url: string
  sha256?: string
  format?: string
}

export interface Model {
  id: string
  display_name: string
  summary?: string
  family?: string
  variant?: string
  parameters?: string
  size_bytes?: number
  memory_needed_bytes?: number
  /** Everything an install downloads: the model file and its vision projector (#1343, contract 1.117). */
  download_bytes?: number
  context?: number
  capabilities: ModelCapabilities
  source?: ModelSource
  /** How well the model writes each language it has a level for, best first (multilingual spec §13–14). */
  languages?: LanguageCapability[]
  /** What its license allows, for a catalog model (#593). */
  license?: ModelLicense
  /** What the model does, for browsing the store (#593, contract 1.104); uncategorized when nobody has checked. */
  primary_category?: string
  categories?: string[]
  tasks?: string[]
  input_modalities?: string[]
  output_modalities?: string[]
  purpose?: string[]
  tags?: string[]
  runtime?: string[]
  recommended_roles?: string[]
  installed: boolean
  installed_on?: { node_id: string; node_name: string }[]
  status?: string
  last_used_at?: string
  fit?: ModelFit
  dynamic?: boolean
  /** Set for a model that helps Yggdrasil instead of chatting. */
  support_role?: 'embedding' | 'reranker' | 'classifier'
  /** auto or off for a chat model installed on this computer: whether it guesses ahead (#835, contract 1.67). */
  speculation?: 'auto' | 'off'
  /** A chat model installed here that is kept loaded (#966, contract 1.94). */
  always_running?: boolean
  /** The context window, in tokens, a chat model installed here starts with (#962, contract 1.69). */
  context_window?: number
  /** The size the person chose for it; 0 or absent is Auto. */
  context_choice?: number
  /** The sizes it can take, up to its own window, with how well it fits at each. */
  context_options?: { tokens: number; fit: FitLabel }[]
  /** How many requests a chat model installed here answers at once, 1 to 4, so a swarm can run that many agents on it (#1135, contract 1.88). */
  slots?: number
  /** The catalog model that replaces this installed one, size for size, when it isn't installed too (#593, contract 1.107). */
  newer?: string
}

export type FitLabel = 'excellent' | 'good' | 'tight' | 'heavy' | 'unsupported' | 'too_large'

export interface ModelFit {
  model_id: string
  node_id?: string
  node_name?: string
  label: FitLabel
  expected_memory_bytes: number
  reason?: string
  est_tok_per_sec?: number
  tok_per_sec_measured?: boolean
  /** People with similar hardware the speed is the median of (#964). */
  tok_per_sec_people?: number
  runtime_memory_low_bytes?: number
  runtime_memory_high_bytes?: number
  weight_bytes?: number
  quantization?: string
  approximate?: boolean
  context_tokens?: number
  total_memory_bytes?: number
  available_memory_bytes?: number
  memory_kind?: 'unified' | 'system' | ''
  headroom?: number
  install_allowed?: boolean
  runtime_warning?: string
  recommendations?: string[]
  gpu_note?: string
  known_to_run?: boolean
  /** What holds it back, with what it needs and what there is: `shared`, the part of memory a Mac's graphics may use (contract 1.46), or `graphics`, a graphics card's own memory (#932). */
  short?: 'shared' | 'graphics'
  need_bytes?: number
  have_bytes?: number
}

export interface CategoryWinner {
  category: string
  label: string
  model_id: string
  /** Community ratings from hardware like this computer's moved this model ahead of the curated first choice. */
  community_chosen?: boolean
}

export interface ModelsFitResponse {
  node_id?: string
  node_name?: string
  memory_bytes: number
  fits: ModelFit[]
  winners: CategoryWinner[]
}

export interface RunningModelView {
  model_id: string
  display_name: string
  /** A model kept loaded on its computer (#966, contract 1.96). */
  always_running?: boolean
  instance_id: string
  node_id: string
  node_name: string
  status: string
  /** The catalog's estimate of the memory it needs. */
  memory_bytes?: number
  /** The system memory its process holds, measured (contract 1.90). */
  resident_bytes?: number
  endpoint?: string
  speed_tok_per_sec?: number
  used_by_profiles?: string[]
  accelerator?: string
  last_used_at?: string
  mode?: 'embedding' | 'reranking'
  acceleration?: Acceleration
}

/** What this computer still needs for Toskar to use its GPU (#317). */
export interface GPUSetup {
  gpu?: string
  problems: GPUProblem[]
}

export interface GPUProblem {
  code:
    | 'vulkan_loader_missing'
    | 'vulkan_driver_missing'
    | 'render_access_denied'
    | 'nvidia_driver_missing'
    | 'windows_driver_missing'
    | 'cpu_build'
  /** A terminal command that fixes it on this computer. */
  command?: string
  url?: string
}

/** A computer's live CPU, memory, and GPU figures (#317). */
export interface LiveFigures {
  node_id: string
  node_name: string
  current: LiveSample
  /** Every few seconds over the last hour (every minute when no model is loaded). */
  recent: LiveSample[]
  /** Per-minute averages over the last day. */
  day: LiveSample[]
}

/** One reading; a figure the computer can't give is absent, never 0. */
export interface LiveSample {
  at: string
  cpu_percent?: number
  memory_used_bytes?: number
  memory_total_bytes?: number
  gpus?: GPUSample[]
}

export interface GPUSample {
  name: string
  busy_percent?: number
  memory_used_bytes?: number
  memory_total_bytes?: number
  temperature_c?: number
  power_watts?: number
}

/** Where a running model runs, from the runtime's own report (#317). */
export interface Acceleration {
  state: 'gpu' | 'partial' | 'cpu' | 'cpu_expected'
  reason?: 'cpu_build' | 'gpu_memory' | 'gpu_unavailable' | 'no_gpu'
  backend: 'metal' | 'vulkan' | 'cuda' | 'rocm' | 'sycl' | 'cpu'
  devices?: string[]
  layers_offloaded: number
  layers_total: number
  gpu_memory_bytes?: number
}

export interface BrowseModel {
  id: string
  display_name: string
  summary?: string
  repo_id: string
  filename: string
  source_url: string
  /** mlx for a model in Apple's MLX format; missing for a GGUF file (#1709, contract 1.201). */
  format?: 'mlx' | string
  size_bytes?: number
  parameters?: string
  variant?: string
  downloads?: number
  tags?: string[]
}

/** A model on a shelf of the store (#593). */
/** Whether a business may use a model under its license (#593). */
export type Commercial = 'yes' | 'limited' | 'no'

/** A catalog model's license, checked by hand (#593, contract 1.102). */
export interface ModelLicense {
  id: string
  name: string
  url: string
  commercial: Commercial
  /** Apps or published work built with it credit it. */
  attribution?: boolean
  /** The person agrees to its terms before using it. */
  accept?: boolean
  notes?: string
  /** free: any use, nothing to accept or credit. conditions: free, with terms. */
  kind?: 'free' | 'conditions'
  /** When the person accepted its terms in Toskar (contract 1.103). */
  accepted_at?: string
}

export interface StoreModel extends BrowseModel {
  likes?: number
  created_at?: string
  license?: string
  /** Whether a business may use it; absent when the license doesn't say (#593). */
  commercial?: Commercial
  /** Free, or free with conditions; absent when the license is unknown. */
  license_kind?: 'free' | 'conditions'
  details_url?: string
  fit?: ModelFit
  /** Tested with Toskar, and installs by this ID. Empty for everything else. */
  catalog_id?: string
  installed?: boolean
}

export interface StoreShelf {
  id: string
  models: StoreModel[]
}

export interface ModelStore {
  shelves: StoreShelf[]
  /** Hugging Face answered. Without it, only tested models are there. */
  live: boolean
}

/** One model, on one computer, on one date, as measured. */
export interface QualityResult {
  model: string
  name: string
  date: string
  hardware: string
  /** 0 is before versions existed. */
  method_version: number
  submitted?: boolean
  submitted_by?: string
  source?: string
  scores: Record<string, QualityScore>
  /** The Quality and Reasoning sets' cases by what they ask for, such as lookup or math (contract 1.220). */
  areas?: Record<string, QualityScore>
  seconds_per_question?: number
  /** How it ran on that computer; a row that says no has no scores (contract 1.82). */
  runs?: 'full' | 'partial' | 'cpu' | 'no'
  why?: string
  /** How it ran on that computer, for rows measured that way (contract 1.81). */
  performance?: QualityPerformance
}

/** How many of a set's cases, or of an area's, a model passed. */
export interface QualityScore {
  passed: number
  of: number
}

export interface QualityPerformance {
  prompt_tokens: number
  prompt_tokens_per_second: number
  tokens_per_second: number
  first_token_ms: number
  effective_tokens_per_second: number
  backend?: string
  gpu_layers: number
  gpu_layers_total: number
  gpu_memory_bytes?: number
  context_window?: number
  quantization?: string
  /** The llama.cpp release it ran on, such as b12361 (contract 1.89). */
  llama_cpp?: string
  /** Whether a draft guessed ahead during the runs (contract 1.89). */
  speculation?: 'on' | 'off'
  /** The share of the draft's guesses the model kept, 0 to 1 (contract 1.89). */
  draft_accepted?: number
  /** The GPUs it ran on, every one when there are several (contract 1.89). */
  devices?: string[]
  /** The system memory the model's process held after the runs, measured (contract 1.90). */
  system_memory_bytes?: number
  /** The same model at longer windows, when the run measured them (contract 1.91). */
  contexts?: QualityContextPerformance[]
}

/** A model with its window set to `context` tokens, and a prompt filling about three quarters of it (#1066). */
export interface QualityContextPerformance {
  context: number
  runs: 'full' | 'partial' | 'cpu' | 'no'
  /** `window` for a size past the model's own, or `out_of_memory`. */
  why?: string
  prompt_tokens?: number
  prompt_tokens_per_second?: number
  tokens_per_second?: number
  first_token_ms?: number
  effective_tokens_per_second?: number
  gpu_layers?: number
  gpu_layers_total?: number
  gpu_memory_bytes?: number
  system_memory_bytes?: number
}

export interface QualityResults {
  live: boolean
  /** The person turned quality results off in Settings, so nothing was read (#1415). */
  off?: boolean
  note?: string
  method?: string
  suites?: Record<string, string>
  results: QualityResult[]
}

export interface InstallFromURLRequest {
  source_url: string
  display_name?: string
  id?: string
  filename?: string
  size_bytes?: number
  parameters?: string
  variant?: string
  tags?: string[]
  node_id?: string
}

export interface ModelRole {
  role: string
  model_id: string
  node_id?: string
  required: boolean
}

export interface ToolPolicy {
  tool_id: string
  policy: 'deny' | 'ask' | 'allow-for-session' | 'allow'
}

export interface ToolRecord {
  id: string
  name: string
  description: string
  /** A short description for people; description is written for the model (#1254). */
  summary?: string
  capability: string
  source: string
  schema: string
  default_policy: string
  risk: string
  enabled: boolean
  profiles: string[]
  /** The common descriptor (Gungnir §7). */
  version?: number
  input_schema?: Record<string, unknown>
  outputs?: ('text' | 'file' | 'image' | 'audio' | 'video')[]
  /** 1 low risk on this computer, 2 reads outside data, 3 changes things, 4 runs commands or code. */
  level?: 1 | 2 | 3 | 4
  level_name?: string
  execution?: 'local' | 'remote' | 'either'
  requirements?: { network: boolean; filesystem: boolean; credentials: boolean; runtime?: string; gpu?: boolean }
  supports?: { progress: boolean; cancel: boolean }
  timeout_seconds?: number
  provider?: string
  health?: 'ok' | 'off' | 'unavailable'
}

/** An audited tool call (Gungnir §13). */
export interface ToolRun {
  id: string
  at: string
  tool_id: string
  status: 'completed' | 'cached' | 'failed' | 'denied' | 'refused' | 'disabled'
  approval?: 'profile' | 'you' | 'session'
  duration_ms: number
  summary?: string
  error?: string
  source?: string
  conversation_id?: string
  task_id?: string
}

export interface ToolActivityRecord {
  tool_id: string
  status: string
  summary?: string
  duration_ms?: number
  error?: string
  at: string
}

export interface NodePolicy {
  mode: 'automatic' | 'prefer_local' | 'manual'
  preferred_nodes?: string[]
  denied_nodes?: string[]
  remote?: '' | 'off'
}

export interface AIProfile {
  id: string
  name: string
  purpose: string
  orchestrator_id: string
  roles: ModelRole[]
  tools?: ToolPolicy[]
  node_policy: NodePolicy
  knowledge_sources?: string[]
  /** How this profile works through a request (spec §40). Empty keeps defaults. */
  orchestration?: OrchestrationPolicy
  /** Topic controls that keep the assistant on its subject (#345). */
  topics?: TopicPolicy
  /**
   * public: it talks with strangers, such as visitors at a front door, and
   * gets nothing about the owner (#667, contract 1.108).
   */
  audience?: '' | 'public'
  /** Answers for medical or legal work show their sources and carry a standing note (#232). */
  practice?: '' | 'medical' | 'legal'
}

/** What a profile's topic controls do with one message: the Try it panel (#345). */
export interface TopicTrial {
  /** on_topic, small_talk, off_topic, or "" when the check gave nothing usable. */
  label: '' | 'on_topic' | 'small_talk' | 'off_topic'
  /** Enforce answered with the set reply, without the full answer. */
  held: boolean
  /** The answer went off topic and was replaced with the set reply. */
  replaced: boolean
  reply: string
}

/** Where off-topic attempts came from (#345). */
export interface TopicWhere {
  kind: 'portal' | 'key' | 'person' | 'automation'
  id?: string
  name?: string
}

/** A profile's off-topic attempts over some days (#345). */
export interface TopicActivity {
  days: number
  total: number
  by_day: { day: string; count: number }[]
  by_where: (TopicWhere & { count: number })[]
  /** The latest, newest first. */
  attempts: {
    id: string
    at: string
    label: 'off_topic' | 'answer_off_topic'
    message: string
    where: TopicWhere
  }[]
}

/** A profile's topic controls (#345). */
export interface TopicPolicy {
  stays_on: string
  examples?: string[]
  never_discuss?: string[]
  /** The reply to anything else; empty is Toskar's, in the person's language. */
  off_topic_reply?: string
  strictness?: '' | 'guide' | 'enforce'
  /** The only sites web search and pages reach, with their subdomains. */
  web_sites?: string[]
  /** Words added to every web search. */
  web_keywords?: string[]
}

export interface OrchestrationPolicy {
  strategy?: '' | 'single' | 'planned' | 'team' | 'swarm'
  effort?: '' | 'fast' | 'balanced' | 'thorough'
  planning?: '' | 'on' | 'off' | 'always'
  max_workers?: number
  parallel?: '' | 'on' | 'off'
  verification?: '' | 'off' | 'check' | 'correct' | 'thorough'
  max_tool_calls?: number
  memory?: '' | 'off'
  context_share?: number
  /** off shows the failure; wait waits for the model and tries it again (contract 1.180). */
  fallback?: '' | 'off' | 'wait'
  fallback_models?: string[]
  /** Whether answers are drafted independently and compared (#459). */
  deliberate?: '' | 'never' | 'always' | 'auto'
  /** The quality pictures and clips are made at when a request doesn't ask: fast, balanced, or best (#549). */
  media_quality?: '' | 'fast' | 'balanced' | 'best'
  /** built_in, or comfyui: and a saved workflow's name; unset is the Admin's choice (#1308). */
  picture_maker?: string
  clip_maker?: string
  retries?: number
  timeout_seconds?: number
  /** How the swarm strategy works: its mode, its models, and its budgets (#1135, contract 1.88). */
  swarm?: SwarmPolicy
}

export type SwarmMode = 'split' | 'race'

/** A profile's swarm controls (#1135). Every field is optional; empty keeps the default. */
export interface SwarmPolicy {
  /** split (the default) or race. */
  mode?: '' | SwarmMode
  /** A race's models, one agent each, in order; a split's agents take them in turn. */
  models?: string[]
  /** The most agents (2–8). Empty is the profile's max_workers, or 4. */
  agents?: number
  /** The most the whole swarm may use (10,000–4,000,000). Empty is 400,000. */
  tokens?: number
  /** The most it may run (1–240). Empty is 5 for a question and 30 for a task. */
  minutes?: number
}

/** An agent's status in a swarm. */
export type SwarmAgentStatus = 'queued' | 'running' | 'done' | 'failed' | 'stopped' | 'out_of_budget'

/** One agent in a swarm (#1135). */
export interface SwarmAgent {
  agent: number
  /** The agent's own chat, which can be opened and continued. */
  conversation_id: string
  /** agent:N */
  role: string
  /** What it was asked to do: its part, or in a race the whole request. */
  part: string
  model_id?: string
  node_id?: string
  status: SwarmAgentStatus | string
  /** The start of its answer. */
  summary?: string
  tokens: number
  seconds: number
  paths?: string[]
  branch?: string
  checks?: 'passed' | 'failed' | string
}

/** An agent's change that couldn't be merged with the others' (#1135). */
export interface SwarmConflict {
  agent: number
  branch: string
  files: string[]
}

/** Several agents working at once on one request (#1135, contract 1.88). */
export interface Swarm {
  id: string
  project_id: string
  /** The coordinator's chat, where the merged answer goes. */
  conversation_id: string
  mode: SwarmMode | string
  /** running, merging, done, stopped, or failed. */
  status: string
  request: string
  budget: { agents: number; tokens: number; minutes: number }
  agents: SwarmAgent[] | null
  winner?: number
  note?: string
  tokens: number
  seconds: number
  folder?: string
  branch?: string
  checks?: 'passed' | 'failed' | string
  conflicts?: SwarmConflict[]
  applied?: boolean
  /** Each tool.requested its agents are still waiting on. */
  waiting?: ToolRequestedPayload[]
  created_at: string
  finished_at?: string
}

export type NodeStatus = 'online' | 'offline' | 'unknown'

/** ready is whether its network card is set to wake it; empty when its system doesn't say. */
export interface NodeWake {
  enabled: boolean
  known: boolean
  ready?: 'on' | 'off'
  wired: boolean
}

export interface Node {
  /** Training an AI now, so work goes to another computer when it can. */
  training?: boolean
  /** How this computer last reached it: tls, or plain when its Toskar predates TLS (contract 1.15, #175). */
  encryption?: 'tls' | 'plain'
  /** A game or another program is using its graphics card, so Toskar leaves it alone (#1363). */
  stepping_aside?: boolean
  /** Waking this paired computer when it sleeps and is needed (contract 1.164, #1362). */
  wake?: NodeWake
  id: string
  name: string
  os: string
  arch: string
  status: NodeStatus
  is_local: boolean
  paired: boolean
  hardware?: HardwareInventory
  last_seen_at?: string
  address?: string
}

/** A model added from a file (#467), with what its header says. */
export interface ModelImportResult {
  model_id: string
  /** copying while the file is copied in, with model.download progress. */
  status: 'copying' | 'installed'
  /** A vision projector found beside the file, to offer as its image support. */
  projector?: string
  details: {
    name?: string
    architecture?: string
    parameters?: number
    size_label?: string
    context_length?: number
    quantization?: string
    chat_template?: boolean
    license?: string
  }
}

/** A model another local AI app keeps on this computer (#467). */
/** What a download from a link would bring, before it starts (#611). */
export interface ModelURLPreview {
  model_id: string
  filename: string
  /** mlx is a model in Apple's MLX format, from its repository's page (#1709, contract 1.201). */
  format?: 'gguf' | 'mlx' | string
  /** From the repository; missing when it didn't say. */
  size_bytes?: number
  projector_bytes?: number
  /** Space left where models are kept; missing when unknown. */
  free_bytes?: number
  /** Already a model here, as installed_as. */
  installed?: boolean
  installed_as?: string
  /** The same file in other apps, to use where it is. */
  elsewhere?: FoundModel[]
}

export interface FoundModel {
  app: 'toskar' | 'lmstudio' | 'ollama' | 'llamacpp' | 'gpt4all' | 'huggingface' | string
  /** mlx is a model in Apple's format (#72, contract 1.169). */
  format?: 'gguf' | 'mlx'
  /** The error code of why it can't run on this computer. */
  unsupported?: string
  path: string
  name: string
  size_bytes: number
  architecture?: string
  parameters?: string
  quantization?: string
  /** Set when it's already a model here. */
  model_id?: string
  /** Its vision projector, when the app keeps one with it. */
  projector?: string
}

/** What a bulk delete removed and skipped (#452, contract 1.25). */
export interface ConversationsDeleted {
  deleted: string[]
  /** A chat that doesn't exist or isn't the caller's is not_found. */
  skipped: { id: string; reason: 'not_found' | string }[]
}

export interface Conversation {
  id: string
  title: string
  profile_id?: string
  model_id?: string
  /** Persistent memory is kept out of this conversation. */
  memory_off?: boolean
  /** Kept verbatim: auto-compact never sends its older messages as a summary (#342). */
  compact_off?: boolean
  /** The folder this chat works in (#1017). Not its project: that's project_id. */
  project?: string
  /** The project the chat is in, if any (#1136). */
  project_id?: string
  /** The swarm the chat belongs to: as its coordinator's chat, or one of its agents' (#1135). */
  swarm_id?: string
  /** agent:N for an agent's chat; empty for the coordinator's or a chat in no swarm. */
  swarm_role?: string
  /** chatgpt, claude, or openwebui for a chat imported from that assistant's export (#1359, contract 1.145). */
  imported_from?: string
  created_at: string
  updated_at: string
}

/** A file in a project's knowledge (#1136). */
export interface ProjectFile {
  name: string
  size: number
}

/**
 * A project (#1136): related chats with what they share. It belongs to the
 * person who made it, as their chats do.
 */
export interface Project {
  id: string
  name: string
  /** The person's own instructions for every chat in the project. */
  instructions: string
  /** Where the project's chats work on the Toskar computer, unless a chat names its own. Set by Admins. */
  folder?: string
  profile_id?: string
  model_id?: string
  /** The project's chats neither save nor read the project's own memory. */
  memory_off: boolean
  /** Knowledge sources linked to the project, by id. */
  knowledge: string[]
  files: ProjectFile[]
  chat_count: number
  created_at: string
  /** The last change to the project or one of its chats. */
  updated_at: string
  /** What someone else's project is shared with the person for; absent for their own (#1364). */
  access?: ProjectAccess
  /** Who made a project shared with the person. */
  owner_name?: string
  /** Who the project is shared with. */
  members?: ProjectMember[]
}

/** View a shared project and read its chats, or chat in it too. */
export type ProjectAccess = 'view' | 'chat'

export interface SharedListItem {
  id: string
  text: string
  done: boolean
  /** People's names, empty for someone no longer on this Toskar. */
  added_by: string
  done_by: string
  created_at: string
  updated_at: string
}

/** What a person recorded or typed, and what a model made of it (contract 1.223). */
export interface Note {
  id: string
  title: string
  /** What the person typed; a list of notes has only its start. */
  text: string
  summary: string
  key_points: string[]
  action_items: NoteActionItem[]
  /** A list of notes leaves it out. */
  transcript?: { start: number; text: string; speaker?: number }[]
  /** Names for the people heard, '' until given, in the order a paragraph's speaker counts from 1 (1.224). */
  speakers?: string[]
  /** The recording's file. */
  recording_id?: string
  seconds?: number
  language?: string
  status: '' | 'waiting' | 'transcribing' | 'summarizing' | 'failed'
  /** How much of the recording is written out, 0 to 1. */
  progress?: number
  error?: { code: string; message: string; details?: Record<string, unknown> }
  created_at: string
  updated_at: string
}

export interface NoteActionItem {
  text: string
  done: boolean
}

export interface NotePatch {
  title?: string
  text?: string
  action_items?: NoteActionItem[]
  speakers?: string[]
}

/** A list every Member can read and change (#1364). */
export interface SharedList {
  id: string
  name: string
  /** The built-in shopping list, named in the App language. */
  shopping: boolean
  can_delete: boolean
  /** Items still to do first, then what was checked off. */
  items: SharedListItem[]
  created_at: string
}

export interface ProjectMember {
  person_id: string
  name: string
  /** '' for someone it could be shared with and isn't. */
  access: ProjectAccess | ''
}

/** One chat in a project, whoever's it is; only the person's own can go on. */
export interface ProjectChat {
  id: string
  title: string
  person_name: string
  mine: boolean
  updated_at: string
}

/** A project's fields to set; one left out stays as it is. */
export interface ProjectInput {
  name?: string
  instructions?: string
  /** A full path on the Toskar computer, "" for none. Needs the admin role. */
  folder?: string
  profile_id?: string
  model_id?: string
  memory_off?: boolean
  knowledge?: string[]
}

/** What a chat's running turn has done so far, for opening it midway (#1017). */
export interface ChatTurn {
  running: boolean
  started_at?: string
  steps?: { tool_id: string; summary?: string; status: 'running' | 'completed' | 'failed' }[]
  output?: string
  text?: string
  waiting?: ToolRequestedPayload[]
}

/** What a chat's browser shows, for watching Toskar in it (#1370). */
export interface BrowserView {
  open: boolean
  /** Grows with each change; ask with it to wait for the next. */
  version: number
  url?: string
  title?: string
  doing?: 'opening' | 'clicking' | 'typing' | 'reading'
  target?: string
  /** What Toskar asks the person to take over for. */
  asked?: string
  taken_over: boolean
  /** A JPEG in base64, when there's a newer one. */
  frame?: string
  width?: number
  height?: number
}

/** One thing a person did on a page they took over. */
export interface BrowserInput {
  type: 'move' | 'down' | 'up' | 'wheel' | 'keydown' | 'keyup' | 'text' | 'back' | 'reload'
  x?: number
  y?: number
  button?: string
  clicks?: number
  dx?: number
  dy?: number
  key?: string
  code?: string
  key_code?: number
  text?: string
  modifiers?: number
}

/** What the model sees in place of a long chat's older messages (#342); every message stays saved. */
export interface ConversationSummary {
  conversation_id: string
  through_message_id: string
  through_created_at: string
  message_count: number
  summary: string
  model_id?: string
  updated_at: string
  /** The person corrected it; later summaries keep the corrections. */
  edited: boolean
}

/** When auto-compact starts: 40%, 50%, or 70% of the model's window (#342). */
export type CompactAt = 'early' | 'normal' | 'late'


export interface Citation {
  kind: 'web' | 'knowledge' | 'file' | string
  title: string
  url?: string
  source?: string
  snippet?: string
  /** The chat file a file citation names, for download (contract 1.9). */
  artifact_id?: string
}

export interface ActivityStep {
  kind: string
  text: string
}

export interface MessageMeta {
  sources?: Citation[]
  steps?: ActivityStep[]
  /** Something changed that may affect the answer, such as a smaller model answering. */
  notice?: string
  /** A request about private notes (#453): which items to show, never what they say. */
  private?: { ids?: string[]; delete?: boolean }
  /** The links that didn't open, or couldn't be judged, when Check links in answers is on (#209, contract 1.97). */
  link_check?: { dead?: string[]; unknown?: string[] }
  /** Files attached to a question or produced with an answer. */
  files?: FileRef[]
  /** The run trace behind the answer (spec §35), at /api/v1/runs/{id}. */
  run_id?: string
  /** The client contract the metadata was written in (spec §68); missing means 1.0. */
  contract?: string
  /** An offer to install what the request needed (contract 1.2). */
  setup?: SetupOffer
  /** How full the model's window was for this answer, for the context gauge (contract 1.6). */
  context?: Record<string, unknown>
  /** The backend and device that ran the answer (#317, contract 1.8). */
  backend?: string
  device?: string
  /** The model that wrote the answer and the computer it ran on (toskar-apps#447, contract 1.109). */
  model?: string
  computer?: string
  /** An automation the answer drafted, for the person to confirm (#204, contract 1.10). */
  automation?: AutomationDraft
  /** A result an automation posted to the chat it was made from (#204, contract 1.11). */
  automation_run?: AutomationRunRef
  /** The drafts Deliberate compared and its outcome (#459, contract 1.23). */
  deliberation?: Deliberation
  /** How long a reasoning model thought first, and what it thought (#701, contract 1.43). */
  reasoning?: { ms: number; text?: string }
  /** What plugins and tool sources show for their tools' answers (#587, contract 1.216). */
  pages?: AnswerPage[]
}

export interface AnswerPage {
  id: string
  title: string
  source: string
}

/** An AnswerPage to show, with what its tool was asked and answered. */
export interface ToolPage {
  id: string
  source: string
  tool: string
  title: string
  args: unknown
  result: unknown
  /** The page's address, good for ten minutes. */
  frame: string
  border?: boolean
}

export interface Deliberation {
  outcome: 'agreed' | 'majority' | 'disagreed' | 'long'
  final?: string
  drafts: DeliberationDraft[]
  /** Each draft checked by another drafter, when they disagreed (contract 1.24). */
  critiques?: DeliberationCritique[]
  /** The model that wrote the answer from the drafts, when one did (contract 1.24). */
  judge?: { role: string; model_id?: string; node_id?: string; node_name?: string }
}

export interface DeliberationCritique {
  draft: number
  critic: string
  claims?: string[]
  disagreements?: string[]
  likely_errors?: string[]
  failed?: boolean
}

export interface DeliberationDraft {
  role: string
  model_id?: string
  node_id?: string
  node_name?: string
  final?: string
  text?: string
  chosen?: boolean
  failed?: boolean
}

export interface AutomationRunRef {
  automation_id: string
  run_id: string
  /** The automation's name when it ran. */
  name: string
}

/** An automation a chat drafted; create it with draft_id and conversation_id (#204). */
export interface AutomationDraft {
  id: string
  name: string
  prompt: string
  schedule: AutomationSchedule
  notification: AutomationNotification
  /** The chat's profile, which runs it. */
  profile_id?: string
  /** What was assumed, such as a time the request didn't give. */
  notes?: string[]
}

/** An offer to install a missing ability, then finish the request (Gungnir §29). */
/** What a picture or video model is short of on a computer (#550): memory, a graphics card's own memory, or the share of memory Apple silicon's graphics may use. */
export type MediaShort = 'memory' | 'graphics' | 'shared'

export interface SetupOffer {
  /** The inventory ability, such as image_generation. */
  ability: string
  label: string
  /** What to install: for image_generation, an image model id. */
  option: string
  name: string
  size_bytes: number
  node_id?: string
  node_name?: string
  /** The message to send again once it is set up; empty for a question. */
  request?: string
  /** No GPU acceleration for it here, so each picture takes minutes (contract 1.12). */
  slow?: boolean
  /** Less memory here than it's comfortable with, so it may be slow or fail (contract 1.12). */
  tight_memory?: boolean
  /** The model's verdict there; for tight, what it's short of (memory, graphics for a card's own memory, or shared for the share of memory Apple silicon's graphics may use), what it needs of it, and what the computer has (contract 1.34, #550). */
  verdict?: 'works' | 'tight' | 'unsupported'
  short?: MediaShort
  need_bytes?: number
  have_bytes?: number
  /** node_id is a paired computer, set up there with ?node_id=, and free_bytes its free disk space (contract 1.14, #153). */
  remote?: boolean
  free_bytes?: number
  /** Files to send again with request, such as the pictures a vision model is set up for; ability "vision" installs option as a model (contract 1.28, #529). */
  attachments?: string[]
  /** For a model offer (#707, contract 1.45; ability model): why it would answer this better, and how well it fits this computer. */
  reason?: 'coding' | 'data' | 'language' | 'reasoning' | 'context'
  fit?: 'excellent' | 'good'
}

/** A stored file: an attachment or a file the assistant produced. */
export interface FileRef {
  id: string
  name: string
  mime_type: string
  /** document, spreadsheet, pdf, image, code, audio, or other */
  kind: string
  size_bytes: number
  producer: 'user' | 'assistant'
  /** How a made file was made: a picture's or clip's model, quality, seed, size, and prompt (contract 1.29, #553). */
  details?: {
    model?: string
    quality?: string
    seed?: number
    prompt?: string
    width?: number
    height?: number
    frames?: number
    length_seconds?: number
    /** The paired computer that made it, when another one did (#553). */
    computer?: string
  }
}

export interface Artifact extends FileRef {
  conversation_id?: string
  created_at: string
}

/** Text read aloud: the audio file and its length. */
export interface SpeechResult {
  artifact: Artifact
  seconds: number
}

/** One computer's ability to run one tool (Gungnir §16). */
export interface ToolProvider {
  tool: string
  /** What runs it, such as FLUX.2 [klein] 4B. */
  name?: string
  state: 'healthy' | 'installing' | 'failed' | 'unavailable'
  reason?: string
  /** A GPU does the work. */
  accelerated: boolean
  /** Languages it works in, such as de, when they matter (speech); none means any. */
  languages?: string[]
  /** It tells the language by itself, as Whisper does. */
  auto_detect?: boolean
}

/** A computer's providers for tools that can run on any paired computer. */
export interface NodeToolProviders {
  node_id: string
  name: string
  local: boolean
  online: boolean
  /** Why its providers are unknown, such as offline. */
  note?: string
  providers: ToolProvider[]
}

/** An image model setup can install. */
export interface ImageModel {
  id: string
  name: string
  description: string
  license: string
  /** Whether a business may use it under its license (#593). */
  commercial?: Commercial
  /** What the model does, for browsing the store (#593, contract 1.104). */
  primary_category?: string
  categories?: string[]
  tasks?: string[]
  input_modalities?: string[]
  output_modalities?: string[]
  memory_bytes: number
  size_bytes: number
  /** It can change an image from an instruction, or, for a video model, animate one. */
  edits: boolean
  kind: 'image' | 'video'
  installed: boolean
  recommended: boolean
  /** This computer can't hold it, so it isn't set up or run here. */
  too_little_memory?: boolean
  /** This computer has less memory than it's comfortable with, so it may be slow or fail. */
  tight_memory?: boolean
  /** Not yet tested on real hardware: it can be chosen, but it's never recommended (#548). */
  untested?: boolean
  /** The graphics memory it's comfortable with on a computer with its own graphics card (#550). */
  graphics_bytes?: number
  /** This computer's graphics card has less memory than that: parts run from system memory, more slowly. */
  graphics_short?: boolean
  /** works, tight (set up only when the person agrees), or unsupported (#550). */
  verdict?: 'works' | 'tight' | 'unsupported'
  /** For a verdict other than works: what it's short of, what it needs of it, and what this computer has (#550). */
  short?: MediaShort
  need_bytes?: number
  have_bytes?: number
  /** It changes pictures but doesn't make new ones: edits prefer it, and it's never the active model (#548). */
  edit_only?: boolean
  /** Toskar can't give it out: it's set up with the person's own Hugging Face token and their confirmation that their license covers their use (#551). */
  needs_license?: boolean
  license_url?: string
  license_allows?: string
  license_accepted?: boolean
}

/** What image generation has installed, and any setup in progress. */
export interface ImageSetup {
  /** False where stable-diffusion.cpp has no build or cannot run; unsupported says why. */
  supported: boolean
  unsupported?: string
  /** Images can be made now. */
  ready: boolean
  /** stable-diffusion.cpp is installed. */
  program: boolean
  release: string
  /** The model images are made with. */
  active?: string
  /** This computer's memory, and whether its build uses the GPU; without it each picture or clip takes minutes. */
  memory_bytes?: number
  accelerated?: boolean
  /** The installed build, and the GPU build this computer can use, if any (#154). */
  build?: 'metal' | 'vulkan' | 'cpu'
  gpu_build?: 'metal' | 'vulkan'
  models: ImageModel[]
  /** The person's Hugging Face token is set, for models behind a license (#551). */
  huggingface_token_set?: boolean
  /** Paired computers each model works well on, for one that's tight or too large here (#550). */
  elsewhere?: { node_id: string; node_name: string; model_id: string; installed?: boolean }[]
  job?: {
    model_id: string
    stage: 'program' | 'model'
    done_bytes: number
    total_bytes: number
    running: boolean
    error?: string
  }
}

export interface Message {
  id: string
  conversation_id: string
  role: string
  content: string
  created_at: string
  /** What an assistant answer drew on and did. */
  meta?: MessageMeta
  /** The message this one follows (#447). */
  parent_id?: string
  /** The versions of this point, when a retry or an edit made more than one. */
  versions?: { index: number; count: number; ids: string[] }
}

/** Who could use Toskar from another computer (#711). */
export interface NetworkAccess {
  /** People who sign in with a username and password, or still have a link to choose them. */
  people: number
  /** Phones, tablets, watches, and TVs connected with a code. */
  devices: number
  /** API keys made in API Access, for apps and scripts. */
  keys: number
  /** A trusted proxy or OpenID Connect provider signs people in. */
  /** Of devices, how many are likely left over: never used a day after pairing, or unused for 90 days (#1266). */
  stale_devices?: number
  sign_in_service: boolean
}

export interface SettingsView {
  data_dir: string
  models_dir: string
  runtimes_dir: string
  logs_dir: string
  api_host: string
  api_port: number
  lan_api_enabled: boolean
  /** Who could use Toskar from another computer (#711, contract 1.42); only for Admins and the Owner. */
  network_access?: NetworkAccess
  /** Access from anywhere (#456): the listener for paired devices away from home. */
  /** Toskar connects to no other computer but the ones an Admin allowed (#232). */
  nothing_leaves?: boolean
  remote_access_enabled?: boolean
  remote_access_port?: number
  remote_access_address?: string
  remote_access_port_mapping?: boolean
  /** An organization's own relay, or "" for Toskar's; whether its enrollment secret is set. */
  remote_access_relay?: string
  remote_access_relay_enrolled?: boolean
  /** Ollama's API on Ollama's port, 11434, on this computer only (#1396, contract 1.127). */
  ollama_port_enabled?: boolean
  ollama_port_listening?: boolean
  /** Why it isn't listening: in_use when another program has the port. */
  ollama_port_error?: string
  web_ui_enabled: boolean
  discovery_enabled: boolean
  node_name: string
  node_id: string
  advanced_mode: boolean
  model_lifecycle: 'automatic' | 'manual'
  idle_unload_minutes: number
  keep_running_in_background: boolean
  default_profile_id?: string
  default_execution?: 'automatic' | 'local' | 'ask'
  download_behavior?: 'ask' | 'automatic'
  /** How voice mode and the door hear: fast (Whisper base) or accurate (Whisper small; #1330, contract 1.122). */
  voice_hearing?: 'fast' | 'accurate'
  /** The one language voice mode and the door hear, such as de; "" detects each turn's (#1405, contract 1.123). */
  voice_language?: string
  /** The languages a household speaks, such as "en,es": voice hears each turn as one of them; "" hears any (#1494, contract 1.142). */
  voice_languages?: string
  /** Smart Turn hears whether a paused turn sounds finished; off by default (#1460, contract 1.131). */
  voice_smart_turn?: boolean
  /** How the main chat model stays ready: "" until an Admin chooses (Toskar keeps it ready while it fits), "always" (kept running), or "managed" (#1472, contract 1.132). */
  main_model_ready?: '' | 'always' | 'managed'
  /** The main chat model and what keeping it ready costs, for Admins (#1472, contract 1.132). */
  main_model?: MainModelView
  model_storage_limit_gb?: number
  save_chat_history?: boolean
  save_task_history?: boolean
  /** Minutes without use before a browser is signed out; 0 never (#232). */
  sign_out_minutes?: number
  /** Days after its last use a chat is deleted; 0 keeps chats (#232). */
  chat_keep_days?: number
  /** When deleting begins, or began. */
  chat_keep_from?: string
  notify_task_finish?: boolean
  notify_peer_offline?: boolean
  /** Tells Admins once per new generation that an installed model has a newer one (#593). */
  notify_newer_models?: boolean
  /** The time of day one digest of every automation's results goes out, such as 08:00, or "" for none (#204). */
  automation_digest?: string
  /** The IANA time zone automation_digest is in. */
  automation_digest_zone?: string
  /** Show community model ratings; downloads the public summary once a day while models are browsed. */
  community_ratings?: boolean
  /** Read the public quality results from GitHub when Models › Results is opened (#1415). On by default. */
  quality_results?: boolean
  /** Ask for a rating after a model has been used a while. */
  ratings_prompts?: boolean
  /** Share every benchmark's speeds with the community once it's done (#964). Off by default. */
  share_benchmarks?: boolean
  /** Look at toskar.ai once a day for a newer version. */
  update_check?: boolean
  /** Keep llama.cpp and reolink-cli up to date by themselves (#1564, contract 1.144). Admins only. */
  dependency_updates?: boolean
  /** Leaves the graphics card to a game or another program while it uses it (#1363, contract 1.163). */
  step_aside?: boolean
  /** This computer has a graphics card it can watch, so step_aside does something. */
  step_aside_available?: boolean
  /** Copies models from joined computers on the local network, and shares this one's with them (#1084, contract 1.170). */
  nearby_downloads?: boolean
  /** Reads the AI news from toskar.ai when News is opened (#750). */
  ai_news?: boolean
  /** Asks each linked site whether an answer's links open (#209). */
  check_links?: boolean
  /** Report this may send reports to Toskar (#588); off, it only copies or emails them. */
  problem_reports?: boolean
  tool_terminal?: string
  tool_file_writes?: string
  tool_git?: string
  launch_at_login?: boolean
  discovery_needs_restart?: boolean
  /** App language as a BCP 47 tag, or '' to follow each device's system language. */
  ui_locale?: string
  /** This person's choice that answers may offer a better-fitting model to install (#707, contract 1.45). */
  suggest_models?: boolean
  /** This person's choice that voice chat plays a soft chime while a spoken answer takes a while (#1334, contract 1.121); on by default. */
  thinking_sound?: boolean
  /** Whether this person uploaded their own thinking sound, played in place of the bubbles (#1484, contract 1.137). */
  own_thinking_sound?: boolean
  /** Whether this person added their own voice chat avatar, shown with voice_avatar 'own' (#1477, contract 1.138). */
  own_avatar?: boolean
  /** Whether Members may add their own avatar (#1477, contract 1.138); on by default. Admins always may. */
  avatar_uploads?: boolean
  /** The character this person sees in voice chat (#1369, contract 1.130): '' for none, the default. */
  voice_avatar?: string
  /** This person's own phrases while a voice answer waits on a tool (#1493, contract 1.136). */
  voice_fillers?: VoiceFillers
  /** auto (the language the person writes in), app (the App language), or language (assistant_language). */
  assistant_language_mode?: AssistantLanguageMode
  /** The language answers are written in with assistant_language_mode language, such as de. */
  assistant_language?: string
  memory_enabled?: boolean
  /** Whether Learn from conversations starts on for someone who hasn't chosen (#1589, contract 1.148). */
  memory_learn_default?: boolean
  compact_at?: CompactAt
}

export type AssistantLanguageMode = 'auto' | 'app' | 'language'

export interface Recommendation {
  purpose: string
  roles: ModelRole[]
  models: Model[]
  reason: string
  estimated_storage_bytes: number
  estimated_vram_bytes: number
  /** Community ratings moved the main model ahead of the curated first choice. */
  community_chosen?: boolean
}

export type Purpose = 'general' | 'coding' | 'research' | 'custom'

export interface ChatRequest {
  conversation_id: string
  profile_id?: string
  model_id?: string
  message: string
  stream?: boolean
  execution?: 'automatic' | 'local'
  /** Artifact ids from uploadArtifact. */
  attachments?: string[]
  /** How much work the message gets: auto (default), fast, balanced, or thorough. */
  effort?: 'auto' | 'fast' | 'balanced' | 'thorough' | 'research'
  /** Where research effort looks: the web or the connected knowledge only; left out, both (#1583, contract 1.156). */
  research_sources?: 'web' | 'knowledge'
  /** With research effort, answer with the planned questions only, to edit before the research starts (#1583, contract 1.157). */
  research_plan_first?: boolean
  /** With research effort, the questions to research as the person edited them (#1583, contract 1.157). */
  research_plan?: string[]
  /** off asks a reasoning model to answer without thinking first (#840); on asks one that answers first to think (#593); left out, it does as the model does. */
  thinking?: 'on' | 'off'
  /** The person's IANA time zone, for the date and time the answer uses; set by the api client. */
  time_zone?: string
  /** Where this device is, when Use this device's location is on (#1310); set by the api client. */
  device_location?: { latitude: number; longitude: number; accuracy_m?: number }
  /** Answer from this message, as a new version of the point after it (#447). */
  parent_id?: string
  /** Ask this answer's question again, as a new version of the answer. */
  retry_of?: string
  /** Send message in place of this one, as a new version of it. */
  edit_of?: string
  /** The app asking; set by the api client (#498). */
  client?: 'phone' | 'tablet' | 'watch' | 'car' | 'tv' | 'desktop' | 'web' | 'terminal' | 'editor'
  /** Run this turn as a swarm (#1135); Members and up. */
  swarm?: SwarmMode
  /** Stop the models kept running here if this answer's model doesn't fit beside them (#966, contract 1.98); Admins. */
  make_room?: boolean
  /** Wait for model_id and try it again rather than answer with another model (contract 1.180). */
  wait_for_model?: boolean
}

export interface StopChatResponse {
  /** Whether a turn was running and has been stopped. */
  stopped: boolean
}

export interface ChatResponse {
  content: string
}

export interface CreateConversationRequest {
  title?: string
  profile_id?: string
  model_id?: string
  /** Starts the chat in one of the person's projects (#1136). */
  project_id?: string
}

export interface UpdateConversationRequest {
  title?: string
  profile_id?: string
  model_id?: string
  memory_off?: boolean
  compact_off?: boolean
  /** The folder this chat works in, "" for none. Needs the admin role. */
  project?: string
  /** Moves the chat into one of the person's projects, "" to take it out (#1136). */
  project_id?: string
}

export type MemoryCategory = 'identity' | 'preferences' | 'projects' | 'technical' | 'interests' | 'people' | 'other'

/** A web API turned into tools (#1139). */
export interface WebAPIParam {
  name: string
  in: 'path' | 'query' | 'body'
  type?: string
  description?: string
  required?: boolean
}

export interface WebAPIOperation {
  id: string
  method: string
  path: string
  summary: string
  description?: string
  params?: WebAPIParam[]
  /** Overrides what the method says (#1593). */
  risk?: 'read' | 'write'
}

export interface WebAPI {
  id: string
  name: string
  base_url: string
  auth_header?: string
  /** The query parameter the key goes in, instead of a header. */
  auth_query?: string
  has_key: boolean
  local_network?: boolean
  operations: WebAPIOperation[]
  source: 'openapi' | 'request'
  created_at: string
  created_by?: string
  /** Changes since it was added, from 1 (#1593). */
  version?: number
  updated_by?: string
  updated_at?: string
  /** OAuth 2.0 instead of a key (#1593). */
  oauth?: WebAPIOAuth
}

export type WebAPIGrant = 'client_credentials' | 'authorization_code'

/** How a web API's calls get their token. The client secret and tokens are never sent back. */
export interface WebAPIOAuth {
  grant: WebAPIGrant
  auth_url?: string
  token_url: string
  client_id: string
  scopes?: string[]
  connected: boolean
  connected_by?: string
  connected_at?: string
}

export interface WebAPIOAuthInput {
  grant: WebAPIGrant
  auth_url?: string
  token_url: string
  client_id: string
  client_secret?: string
  /** Separated by spaces or commas. */
  scopes?: string
}

/** Who gets a connected source's tools (#1593); a source with no rule is everyone's. */
export interface ToolAccess {
  who: 'everyone' | 'admins' | 'chosen'
  people?: string[]
  profiles?: string[]
  changed_by?: string
  changed_at?: string
}

export interface WebAPISpec {
  title: string
  base_url: string
  auth_header?: string
  auth_query?: string
  operations: WebAPIOperation[]
}

export interface WebAPIInput {
  name?: string
  openapi?: string
  operations?: string[]
  base_url?: string
  request?: Partial<WebAPIOperation>
  auth_header?: string
  auth_query?: string
  key?: string
  local_network?: boolean
  /** Where to read the description, when openapi is empty (#1593). */
  openapi_url?: string
  /** Operations marked read or write, by id. */
  risks?: Record<string, 'read' | 'write'>
  oauth?: WebAPIOAuthInput
}

/** A change to an added web API; key "-" removes the key (#1593). */
export interface WebAPIPatch {
  name?: string
  base_url?: string
  auth_header?: string
  auth_query?: string
  key?: string
  local_network?: boolean
  risks?: Record<string, 'read' | 'write'>
  oauth?: WebAPIOAuthInput
  no_oauth?: boolean
}

/** A change Toskar made to memory on its own (#1371). */
export interface MemoryChange {
  id: string
  memory_id?: string
  action: 'add' | 'edit' | 'retire'
  before?: string
  after?: string
  category?: string
  project_id?: string
  conversation_id?: string
  evidence?: string
  /** suggested: a change to a memory the person saved, made only if they accept it (#1589). */
  status: 'kept' | 'rejected' | 'undone' | 'suggested' | 'dismissed'
  reason?: string
  created_at: string
}

export interface MemoryLearning {
  enabled: boolean
  changes: MemoryChange[]
}

/** A connected service and the person's words that go with it (#192, contract 1.195). */
export interface LearnedService {
  service: string
  name: string
  /** in_use: it has gone with the service often enough to offer it. */
  words: { word: string; in_use: boolean }[]
  used_at: string
}

export interface MemoryItem {
  id: string
  content: string
  category: MemoryCategory
  source_type: 'explicit' | 'manual' | string
  source_ref?: string
  enabled: boolean
  /** Never sent to a paired computer (spec §63). */
  local_only?: boolean
  /** The language the memory is written in, detected on the computer; found in any language (spec §18). */
  language?: string
  /** The project the memory belongs to, learned in one of its chats; absent for personal memory (#1136). */
  project_id?: string
  /** For everyone: Admins change it, and every Member's chats use it (#1364). */
  everyone?: boolean
  created_at: string
  updated_at: string
}

export interface RuntimeDetection {
  installed: boolean
  version?: string
  path?: string
  message?: string
  /** What the installed build can run on, such as ["cpu", "vulkan"]. */
  backends?: string[]
}

export interface RuntimeInfo {
  id: string
  display_name: string
  detection: RuntimeDetection
  status: string
}

/** A device connected as you, and whether it takes pushes from the Toskar app (#460). */
export type MyDevice = APIKeyRecord & { push?: boolean }

export interface APIKeyRecord {
  id: string
  name: string
  prefix: string
  created_at: string
  last_used_at?: string
  revoked: boolean
  /** What the key may ask of the assistant (spec §62). */
  permissions?: APIKeyPermissions
  /** "device" for a device's key from Connect a device (#216). */
  kind?: string
}

/** A code a phone connects with (#216). */
/** A role, from the most to the least (#206). */
export type Role = 'owner' | 'admin' | 'member' | 'visitor'

/** Someone who uses this Toskar. */
export interface Person {
  id: string
  name: string
  username?: string
  role: Role
  created_at: string
  disabled_at?: string
  /** True once they've chosen a username and password. */
  sign_in: boolean
  /** The name a trusted proxy signs them in as (#206). */
  external?: string
  /** The profiles they're pinned to in place of their role's (#345); [] is any profile. */
  profiles?: string[]
  /** Where to reach them (#592). */
  email?: string
  /** The password an Admin set must be changed before anything else (#592). */
  must_change?: boolean
}

/** The profiles each pinnable role is kept to (#345); empty is any profile. */
export interface ProfilePins {
  roles: { member: string[]; visitor: string[] }
}

/** Who a request is from: GET /api/v1/me. */
/** What someone may use (#589). */
export type Capability =
  | 'files'
  | 'pictures_in'
  | 'make_pictures'
  | 'make_video'
  | 'voice'
  | 'web'
  | 'knowledge'
  | 'knowledge_add'
  | 'automations'
  | 'changing_tools'
  | 'choose_model'
  | 'remote_access'
  | 'share_chats'
  | 'crude_tone'

/** Capability to allowed; a missing one is allowed. */
export type Capabilities = Partial<Record<Capability, boolean>>

/** Every capability, each role's, and what each role ships with (#589). */
export interface RoleCapabilities {
  capabilities: Capability[]
  roles: Record<Role, Capabilities>
  defaults: Record<Role, Capabilities>
}

/** One person's own Allows (true) and Blocks (false), and what they may use now (#589). */
export interface PersonCapabilities {
  set: Capabilities
  effective: Capabilities
}

export interface Principal {
  person: Person
  /** this_computer, api_key, or session. */
  via: 'this_computer' | 'api_key' | 'session' | 'proxy' | 'system' | 'none' | string
  key_id?: string
  /** The profiles they may chat with, when they're pinned to some (#345). */
  profiles?: string[]
  /** What they may use (#589); missing from an older service, where everything is allowed. */
  capabilities?: Capabilities
}

/** A one-time link to give a person: its page's path on this Toskar. */
export interface PersonLink {
  path: string
  /** invite (choose a username and password) or reset (a new password). */
  kind: 'invite' | 'reset'
  expires_at: string
}

/** What an invite link is for, before it's used. */
export interface InviteView {
  name: string
  kind: 'invite' | 'reset'
  username?: string
}

/** How the API speaks HTTPS (#213): GET /api/v1/tls. */
export interface APITLS {
  enabled: boolean
  /** The certificate's SHA-256, and its start for a person to compare, such as "4F2A-9C1B". */
  fingerprint?: string
  short?: string
  not_after?: string
  /** The person's own certificate (api_tls_cert, api_tls_key). */
  custom?: boolean
  /** Why their certificate couldn't be used, so Toskar's own is. */
  error?: string
  /** How this connection agreed its keys, such as X25519MLKEM768 (#1569). */
  key_exchange?: string
  /** The key exchange resists a future quantum computer. */
  post_quantum?: boolean
}

export interface DevicePairing {
  /** The 6 digits; only when the code is made. */
  code?: string
  expires_at: string
  state: '' | 'waiting' | 'connected' | 'expired' | 'cancelled'
  /** The phone that connected with the code. */
  device?: APIKeyRecord
  /** Where a phone reaches this computer, such as 192.168.1.20:7331. */
  address?: string
  /** False while the API answers only on this computer. */
  reachable: boolean
  /** The start of the API certificate's fingerprint, which the phone shows once it connects (#213). */
  tls_short?: string
}

export interface APIKeyPermissions {
  memory: 'never' | 'on_request' | 'always'
  knowledge: 'never' | 'on_request' | 'always'
  tools: 'profile' | 'read_only' | 'none'
  placement: boolean
  /** The profile every request answers with (#345); empty lets each request choose. */
  profile?: string
  /** chat for a key that only asks, such as a CI job's (#455); empty reaches whatever its person may. */
  routes?: 'chat'
  /** Drives a model directly as raw:<model>, with the request's own tools, for coding agents (#843). */
  raw?: boolean
}

export interface CreateAPIKeyResponse {
  key: APIKeyRecord
  secret: string
}

export interface PairNodeRequest {
  node_id: string
}

export interface PairingSession {
  id: string
  local_node_id: string
  remote_node_id: string
  remote_name: string
  remote_address?: string
  code: string
  state: string
  created_at: string
  expires_at: string
  incoming?: boolean
}

export interface YggdrasilEvent {
  id: string
  type: string
  timestamp: string
  task_id?: string
  node_id?: string
  payload?: Record<string, unknown>
  /** The HTTP request the event came from, as daemon.log has it (#71). */
  request_id?: string
  /** The client contract the event is written in (spec §68). */
  contract?: string
}

export interface ModelDownloadProgressPayload {
  model_id: string
  bytes_downloaded: number
  bytes_total: number
  percent: number
  /** The joined computer it's copied from; missing from the internet (#1084, contract 1.170). */
  from?: string
}

export interface ChatTokenPayload {
  conversation_id: string
  content: string
  /** content takes the place of everything so far, empty to take it back (#1006). */
  replace?: boolean
}

export interface OrchestrationRolePayload {
  conversation_id?: string
  role: string
  node_id?: string
  node_name?: string
  task_id?: string
}

export interface ToolRequestedPayload {
  /** A page under an answer asked, not the answer, and who the page is from (#587). */
  page?: string
  page_source?: string
  tool_name?: string
  request_id: string
  tool_id: string
  args?: Record<string, unknown>
  reason?: string
  conversation_id?: string
  task_id?: string
  /** This command asks every time: "allow for session" won't cover it. */
  always_asks?: boolean
  cant_undo?: boolean
  /** It asks because the chat just read something from outside. */
  after_outside?: boolean
  /** Where in Toskar's browser it would click or type, and on what (#1370). */
  page_site?: string
  page_target?: string
  /** The site allow_session would allow, for what doesn't buy, send, post, or delete. */
  allow_site?: string
  /** A swarm agent's question: its swarm, and which agent asks, such as "Agent 2: tests" (#1135). */
  swarm_id?: string
  agent?: string
  agent_number?: number
  /** A longer video's length, and about how long it takes to make here, when known (#790). */
  video_seconds?: number
  estimate_minutes?: number
}

export interface SettingsPatch {
  ui_locale?: string
  /** This person's own: answers may offer a better-fitting model (#707). */
  suggest_models?: boolean
  /** This person's own: voice chat's thinking sound (#1334). */
  thinking_sound?: boolean
  /** This person's own: the character they see in voice chat (#1369), or 'own' for their own picture (#1477). */
  voice_avatar?: string
  /** Whether Members may add their own voice chat avatar (#1477). */
  avatar_uploads?: boolean
  /** This person's own: phrases while a voice answer waits on a tool (#1493). */
  voice_fillers?: VoiceFillers
  /** The person's Hugging Face token, for models behind a license; '' forgets it. Never read back (#551). */
  huggingface_token?: string
  community_ratings?: boolean
  quality_results?: boolean
  update_check?: boolean
  dependency_updates?: boolean
  step_aside?: boolean
  nearby_downloads?: boolean
  /** Reads the AI news from toskar.ai when News is opened (#750). */
  ai_news?: boolean
  check_links?: boolean
  problem_reports?: boolean
  ratings_prompts?: boolean
  /** Share every benchmark's speeds with the community once it's done (#964). Off by default. */
  share_benchmarks?: boolean
  assistant_language_mode?: AssistantLanguageMode
  assistant_language?: string
  memory_enabled?: boolean
  memory_learn_default?: boolean
  compact_at?: CompactAt
  node_name?: string
  lan_api_enabled?: boolean
  remote_access_enabled?: boolean
  remote_access_port?: number
  remote_access_address?: string
  remote_access_port_mapping?: boolean
  remote_access_relay?: string
  /** Write-only: the relay's enrollment secret; "" clears it. */
  remote_access_relay_secret?: string
  ollama_port_enabled?: boolean
  discovery_enabled?: boolean
  web_ui_enabled?: boolean
  advanced_mode?: boolean
  model_lifecycle?: 'automatic' | 'manual'
  idle_unload_minutes?: number
  keep_running_in_background?: boolean
  default_profile_id?: string
  default_execution?: 'automatic' | 'local' | 'ask'
  download_behavior?: 'ask' | 'automatic'
  voice_hearing?: 'fast' | 'accurate'
  voice_language?: string
  voice_languages?: string
  voice_smart_turn?: boolean
  main_model_ready?: 'always' | 'managed'
  /** Makes a model the main chat model, the Fast model of the profile new chats use; "" gives the choice back to Auto (#1481, contract 1.134). */
  main_chat_model?: string
  model_storage_limit_gb?: number
  save_chat_history?: boolean
  save_task_history?: boolean
  /** Minutes without use before a browser is signed out; 0 never (#232). */
  sign_out_minutes?: number
  /** Days after its last use a chat is deleted; 0 keeps chats (#232). */
  chat_keep_days?: number
  notify_task_finish?: boolean
  notify_peer_offline?: boolean
  notify_newer_models?: boolean
  automation_digest?: string
  automation_digest_zone?: string
  tool_terminal?: string
  tool_file_writes?: string
  tool_git?: string
  launch_at_login?: boolean
}

export interface LogEntry {
  name: string
  kind: string
  size_bytes: number
  modified_at: string
  label: string
}

export interface LogContent {
  name: string
  kind: string
  label: string
  content: string
  truncated: boolean
  size_bytes: number
}

export interface DiagnosticsExportResult {
  path: string
  message?: string
}

export interface GenerationRoleStep {
  role: string
  node_id?: string
  node_name?: string
  model_id?: string
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  ttft_ms: number
  prompt_ms: number
  eval_ms: number
  total_ms: number
  prompt_tok_per_sec: number
  eval_tok_per_sec: number
}

export interface GenerationRun {
  id: string
  conversation_id?: string
  conversation_title?: string
  message_id?: string
  profile_id?: string
  profile_name?: string
  model_id: string
  runtime_id: string
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  ttft_ms: number
  prompt_ms: number
  eval_ms: number
  total_ms: number
  prompt_tok_per_sec: number
  eval_tok_per_sec: number
  role_steps?: GenerationRoleStep[]
  cross_machine?: boolean
  node_count?: number
  created_at: string
  /** The backend and device that produced the reply (#317). */
  backend?: string
  device?: string
  /** Tokens speculative decoding guessed ahead, and the ones the model kept (#835, contract 1.66). */
  draft_tokens?: number
  draft_accepted?: number
}

export interface BenchmarkPrompt {
  id: string
  label: string
  text: string
}

export interface BenchmarkWorkload {
  id: string
  name: string
  description: string
  prompts: BenchmarkPrompt[]
}

export interface BenchmarkRequest {
  model_ids: string[]
  workload_ids: string[]
  runs?: number
  sweep?: BenchmarkSweep
  session?: BenchmarkSession
  /** Also measure each model with guessing ahead on and off (#1337). */
  guessing?: boolean
  /** Also measure each model partly on the graphics card (#1337). */
  offload?: boolean
  /** Also measure what tools, and a picture, add to a question (#1337). */
  extras?: boolean
  /** Also count how many questions each model gets right (#1819). */
  answers?: boolean
  /** This computer and the paired ones with the model, alone and together (#1337). */
  together?: boolean
}

/** A model's answer to a question alone, with tools, or with a picture (#1337). */
/** How fast computers with the same model answer a pile of questions (#1337). */
export interface BenchmarkTogether {
  model_id: string
  fingerprint?: string
  /** One on its own, or all that answered together; empty when nothing was measured. */
  computers?: { node_id: string; node_name: string; answers: number }[]
  answers: number
  seconds: number
  tok_per_sec: number
  /** Why there are no speeds: no_others, load, or failed. */
  reason?: string
  error?: string
}

export interface BenchmarkExtra {
  model_id: string
  fingerprint?: string
  /** plain, tools, or picture; empty when nothing was measured. */
  with?: string
  prompt_tokens?: number
  wait_ms: number
  /** The wait after the chat's next message. */
  next_wait_ms: number
  tok_per_sec: number
  /** Why there are no speeds: no_tools, no_pictures, or as for BenchmarkPoint. */
  reason?: string
  error?: string
}

/** How many questions with one right answer a model got right (#1819). */
export interface BenchmarkAnswers {
  model_id: string
  fingerprint?: string
  right: number
  of: number
  kinds?: { kind: string; right: number; of: number }[]
  /** The ones it got wrong; answer is empty when it never got to one. */
  wrong?: { question: string; answer: string; solution: string }[]
  seconds: number
  /** Why there is no count: load or failed. */
  reason?: string
  error?: string
}

/** A model's speed with part of it on the graphics card (#1337). */
export interface BenchmarkOffload {
  model_id: string
  fingerprint?: string
  /** Layers on the card, of layers_total. */
  layers: number
  layers_total?: number
  gpu_memory_bytes?: number
  tok_per_sec: number
  prompt_tok_per_sec: number
  wait_ms: number
  /** Why there are no speeds: no_card, or as for BenchmarkPoint. */
  reason?: string
  error?: string
}

/** A model's speed at one kind of writing, guessing ahead or not (#1337). */
export interface BenchmarkGuess {
  model_id: string
  fingerprint?: string
  /** new_text, edit_text, or edit_code; empty when nothing was measured. */
  task?: string
  guessing: boolean
  /** What it guessed with: draft, mtp, or chat. */
  with?: string
  tok_per_sec: number
  draft_tokens?: number
  draft_accepted?: number
  /** Why there is no speed: no_guessing, or as for BenchmarkPoint. */
  reason?: string
  error?: string
}

/** One conversation that grows message by message (#1337). */
export interface BenchmarkSession {
  turns?: number
}

export interface BenchmarkTurn {
  model_id: string
  fingerprint?: string
  turn: number
  /** The whole chat so far, and how much of it the model remembered. */
  prompt_tokens: number
  cached_tokens?: number
  tok_per_sec: number
  wait_ms: number
  /** Why there are no speeds, as for BenchmarkPoint. */
  reason?: string
  error?: string
}

/** Several requests at once, with each prompt length (#837). */
export interface BenchmarkSweep {
  concurrency?: number[]
  prompt_tokens?: number[]
}

export interface BenchmarkPoint {
  model_id: string
  fingerprint?: string
  prompt_tokens: number
  measured_prompt_tokens?: number
  concurrency: number
  slots?: number
  requests?: number
  tok_per_sec: number
  user_tok_per_sec: number
  prompt_tok_per_sec: number
  wait_ms: number
  /** What the graphics cards drew, and for each token written, when they say. */
  card_watts?: number
  card_joules_per_token?: number
  /** All the memory the model took, when its runtime says (#964, contract 1.197). */
  memory_bytes?: number
  /** Why there are no speeds: window, load, failed, or short. */
  reason?: string
  error?: string
}

/** The setup a speed was measured with; the same id is the same setup. */
export interface BenchmarkFingerprint {
  id: string
  model_id: string
  model_sha256?: string
  model_bytes?: number
  quantization?: string
  toskar_version?: string
  runtime?: string
  runtime_version?: string
  backend?: string
  devices?: string[]
  layers_offloaded?: number
  layers_total?: number
  window?: number
  slots?: number
  speculation?: string
  adapters?: string[]
  os?: string
  arch?: string
  processor?: string
  memory_bytes?: number
}

export interface BenchmarkProgress {
  percent: number
  phase: string
  current_model?: string
  current_workload?: string
  current_prompt?: string
  completed_steps: number
  total_steps: number
  message?: string
}

export interface BenchmarkSample {
  model_id: string
  workload_id: string
  prompt_id: string
  run_index: number
  warmup: boolean
  load_ms?: number
  ttft_ms: number
  prompt_ms: number
  eval_ms: number
  total_ms: number
  prompt_tok_per_sec: number
  eval_tok_per_sec: number
  prompt_tokens: number
  completion_tokens: number
  error?: string
  backend?: string
  device?: string
  fingerprint?: string
}

export interface BenchmarkModelSummary {
  model_id: string
  workload_id: string
  samples: number
  avg_ttft_ms: number
  avg_prompt_ms: number
  avg_eval_ms: number
  avg_total_ms: number
  avg_prompt_tok_per_sec: number
  avg_eval_tok_per_sec: number
  load_ms?: number
  /** All the memory the model took, when its runtime says (#964, contract 1.197). */
  memory_bytes?: number
  winner_score: number
}

export interface BenchmarkJob {
  id: string
  status: 'pending' | 'running' | 'completed' | 'failed' | 'cancelled'
  request: BenchmarkRequest
  progress: BenchmarkProgress
  samples: BenchmarkSample[]
  summaries: BenchmarkModelSummary[]
  winners: Record<string, string>
  points?: BenchmarkPoint[]
  turns?: BenchmarkTurn[]
  guesses?: BenchmarkGuess[]
  offloads?: BenchmarkOffload[]
  extras?: BenchmarkExtra[]
  answers?: BenchmarkAnswers[]
  together?: BenchmarkTogether[]
  fingerprints?: Record<string, BenchmarkFingerprint>
  error?: string
  created_at: string
  started_at?: string
  completed_at?: string
}

export type TaskStatus = 'pending' | 'running' | 'completed' | 'failed' | 'cancelled'

export interface Task {
  id: string
  profile_id: string
  conversation_id?: string
  prompt: string
  status: TaskStatus
  result?: string
  error?: string
  /** The error's stable code and values (#588). */
  error_code?: string
  error_details?: Record<string, unknown>
  created_at: string
}

export type AutomationScheduleKind = 'once' | 'daily' | 'weekly' | 'monthly' | 'interval' | 'cron' | 'manual'
export type AutomationNotifyMode = 'always' | 'condition' | 'change' | 'failure' | 'none'
export type AutomationConditionKind = 'threshold' | 'available' | 'significant'
export type AutomationThresholdOp = 'below' | 'above'
export type AutomationRunStatus = 'claimed' | 'running' | 'retrying' | 'succeeded' | 'failed'

export interface AutomationSchedule {
  kind: AutomationScheduleKind
  time_zone: string
  at?: string
  hour?: number
  minute?: number
  /** The first of weekdays, for older clients. */
  weekday?: number
  every_seconds?: number
  /** A weekly schedule's days, Sunday is 0 (#204). */
  weekdays?: number[]
  /** The times of day a daily, weekly, or monthly schedule runs at; hour and minute are the first. */
  times?: AutomationClockTime[]
  /** A monthly schedule's day, 1-31; a shorter month runs on its last day. */
  month_day?: number
  /** A cron schedule's five-field expression, in time_zone. */
  cron?: string
}

export interface AutomationClockTime {
  hour: number
  minute: number
}

export interface AutomationCondition {
  kind: AutomationConditionKind
  op?: AutomationThresholdOp
  value?: number
  /** ISO 4217 code of a threshold's value, such as EUR. Omitted means USD. */
  currency?: string
}

export interface AutomationNotification {
  mode: AutomationNotifyMode
  condition?: AutomationCondition
}

export interface Automation {
  id: string
  name: string
  enabled: boolean
  schedule: AutomationSchedule
  prompt: string
  profile_id?: string
  model_id?: string
  tools: string[]
  notification: AutomationNotification
  /** The language results are written in: see AutomationInput. */
  response_language?: string
  /** The chat it was made from, and that chat's draft (#204). */
  conversation_id?: string
  draft_id?: string
  /** A folder each result is also saved to as a Markdown file (#204). */
  save_folder?: string
  /** Runs only when a page or feed changed, checked on the schedule (#204). */
  trigger?: AutomationTrigger
  /** Cameras looked at as each run starts; their pictures are shown to a model that can see (#667, contract 1.49). */
  cameras?: AutomationCamera[]
  /** Calls it may make on its own, even from a trigger (#586, contract 1.106). */
  actions?: AutomationAction[]
  /** Speaks each run's answer through a camera's speaker (#667, contract 1.110). */
  say?: AutomationSay
  /** The animals it tells about when its camera sees them (#1508). */
  alert?: AutomationAlert
  /** When the trigger last checked and found nothing new. */
  last_checked_at?: string
  /** A webhook trigger has a link; making a new one shows it once. */
  hook_set?: boolean
  created_at: string
  updated_at: string
  next_run_at?: string
  last_run_at?: string
  consecutive_failures: number
  last_error?: string
  /** The last error's stable code and values (#588). */
  last_error_code?: string
  last_error_details?: Record<string, unknown>
  /** Why nothing can start it now, such as its plugin being turned off, with its code and values (#587, contract 1.212). */
  trigger_error?: string
  trigger_error_code?: string
  trigger_error_details?: Record<string, unknown>
  last_status?: AutomationRunStatus
  last_result?: string
}

export interface AutomationRun {
  id: string
  automation_id: string
  occurrence_at: string
  status: AutomationRunStatus
  started_at?: string
  finished_at?: string
  result?: string
  error?: string
  /** The error's stable code and values (#588). */
  error_code?: string
  error_details?: Record<string, unknown>
  notification_sent: boolean
  model_id?: string
  node_id?: string
  attempt: number
  retry_at?: string
  /** Why it did or didn't notify, as automations:notice.<notify_detail>, with notify_values for its placeholders (#204). */
  notify_detail?: string
  notify_values?: Record<string, unknown>
  /** The chat its result was posted to (#204). */
  conversation_id?: string
  /** Where its result was saved, for an automation with a save folder. */
  saved_file?: string
  /** The file with the picture its result is about, such as the bear a camera saw (#1508). */
  picture_id?: string
}

/** An automation read from a request on the computer, to review and save (#204). */
export interface ParsedAutomation {
  name: string
  prompt: string
  schedule: AutomationSchedule
  notification: AutomationNotification
  /** What was assumed, such as a time of day when none was given. */
  notes: string[]
  /** The device that starts it, for a request that says it runs when something happens (#1341). */
  trigger?: AutomationTrigger
  /** The cameras it looks at, read from the request. */
  cameras?: AutomationCamera[]
  /** Speaking at the door, for a request to greet or answer the visitor. */
  say?: AutomationSay
  /** Animals to tell about, for a request about what a camera sees (#1508). */
  alert?: AutomationAlert
}

/** One page of an automation's runs, newest first (#204). */
export interface AutomationRunsPage {
  runs: AutomationRun[]
  /** Older runs exist; ask again with before set to the last run's id. */
  more: boolean
}

export interface AutomationDetail extends Automation {
  /** The newest runs; history_more says older ones exist. */
  history_more?: boolean
  history: AutomationRun[]
}

export interface AutomationPreview {
  result?: string
  error?: string
  /** The error's stable code and values (#588). */
  error_code?: string
  error_details?: Record<string, unknown>
  model_id?: string
  node_id?: string
  would_notify: boolean
  reason: string
}

export interface AutomationInput {
  name: string
  prompt: string
  profile_id?: string
  model_id?: string
  schedule: AutomationSchedule
  notification: AutomationNotification
  tools?: string[]
  enabled?: boolean
  /** account (the assistant language setting), app, auto (the request's language), or a language tag. */
  response_language?: string
  /** From a chat's draft: creating the same draft again returns the automation it made (#204). */
  conversation_id?: string
  draft_id?: string
  /** A folder in the home folder to also save each result to, such as ~/Documents/Toskar; "" stops saving. */
  save_folder?: string
  /** A page or feed to watch; one with no kind runs on the schedule again. */
  trigger?: AutomationTrigger
  /** Cameras to look at as each run starts, up to 4; an empty list stops looking. */
  cameras?: AutomationCamera[]
  /** Calls it may make on its own, up to 20; an empty list removes them. */
  actions?: AutomationAction[]
  /** Where to speak each run's answer; one with no connector stops speaking. Admin only. */
  say?: AutomationSay | { connector: '' }
  /** The animals to tell about when its camera sees them (#1508). Admin only. */
  alert?: AutomationAlert
}

/** Animals an alert is for, such as bear, or any alone for all of them (#1508, contract 1.165). */
export interface AutomationAlert {
  animals: string[]
}

/** A camera that can tell about animals, and its alert (#1508). */
export interface AnimalCamera {
  connector: DeviceConnector
  device: string
  name: string
  enabled: boolean
  animals: string[]
  automation_id?: string
}

/** One of a person's own encrypted notes or checklists (#453, contract 1.188). */
export interface PrivateItem {
  id: string
  kind: 'note' | 'checklist' | 'table'
  title: string
  /** A note's Markdown, or a line about a checklist. */
  text?: string
  entries: PrivateEntry[]
  pinned: boolean
  /** The words its person sorts it by. */
  tags: string[]
  /** A table's rows, all as long as the first, which names the columns. */
  rows?: string[][]
  created_at: string
  updated_at: string
}

export interface PrivateEntry {
  text: string
  done: boolean
}

export type PrivateItemInput = Pick<PrivateItem, 'kind' | 'title' | 'text' | 'entries' | 'pinned' | 'tags' | 'rows'>

/** Whether a passphrase locks a person's private items, and whether they are locked now. */
export interface PrivateStatus {
  passphrase: boolean
  locked: boolean
}

/** What Toskar did over a range of days (#344, contract 1.187): counts, never what was asked. */
export type DashboardRange = 'today' | '7d' | '30d' | '90d'

export interface Dashboard {
  range: DashboardRange
  /** The range's first and last day, as YYYY-MM-DD on the computer. */
  from: string
  to: string
  totals: DashboardTotals
  /** As many days before; absent when Toskar hadn't counted all of them. */
  before?: DashboardTotals
  /** Every day of the range in order; the last 7 for today. */
  days: DashboardDay[]
  models: DashboardModel[]
  apps: DashboardApp[]
  automations: {
    runs: number
    failed: number
    next: DashboardAutomation[]
    failing: DashboardAutomation[]
  }
}

export interface DashboardTotals {
  requests: number
  failed: number
  /** Those that sent something off the person's own computers. */
  online: number
  /** Those among them that a server outside Toskar answered. */
  external: number
  completion_tokens: number
  tok_per_sec?: number
  first_token_ms?: number
}

export interface DashboardDay {
  day: string
  chat: number
  automations: number
  apps: number
  portals: number
  completion_tokens: number
  tok_per_sec?: number
  first_token_ms?: number
}

export interface DashboardModel {
  id: string
  name: string
  requests: number
  completion_tokens: number
  tok_per_sec?: number
}

export interface DashboardApp {
  id: string
  /** Absent for a key that is gone. */
  name?: string
  requests: number
}

export interface DashboardAutomation {
  id: string
  name: string
  next_run_at?: string
  last_run_at?: string
  error?: string
  error_code?: string
  error_details?: Record<string, unknown>
}

/** The cameras that can tell about animals, and the model that looks at their pictures (#1508). */
export interface AnimalAlerts {
  cameras: AnimalCamera[]
  /** The animals an alert can be for, besides any. */
  animals: string[]
  default: string[]
  /** Turning an alert on downloads a missing model; none fits this computer when it's none. */
  model?: { id?: string; name?: string; size_bytes?: number; state: 'ready' | 'missing' | 'downloading' | 'none' }
}

/** A service with devices: Home Assistant, or a Reolink camera reached directly (#667), whose devices are camera, person, vehicle, animal, motion, and doorbell, or Frigate (#1309, contract 1.186), whose devices are cameras such as driveway and what it sees there, such as driveway/person, or Sonarr and Radarr (contract 1.206), whose devices are what they did, such as sonarr/ready, or Jellyfin, whose devices are what plays, jellyfin/playing and that with an app's ID, or Seerr, whose device is seerr/request (contract 1.207), or Plex, whose devices are as Jellyfin's (contract 1.208), or Lidarr, whose devices are as Sonarr's (contract 1.209). */
export type DeviceConnector = 'homeassistant' | 'reolink' | 'frigate' | 'sonarr' | 'radarr' | 'lidarr' | 'jellyfin' | 'plex' | 'seerr' | 'plugin'

/** A connected service's camera (#667): device is the camera as that service names it, such as Home Assistant's camera.driveway. */
export interface AutomationCamera {
  /** reolink is a Reolink camera reached directly, whose device is always camera (#667, contract 1.109). */
  connector: DeviceConnector
  device: string
  /** The saved position a Reolink camera that turns points to before its picture is taken (#1476). */
  position?: number
}

/**
 * A camera's speaker each run's answer is said through (#667, contract 1.110): a
 * Reolink camera's, through reolink-cli. The run answers NOTHING when nobody is
 * there, and nothing is said; nor in the quiet hours, such as 22:00 to 07:00 in
 * the automation's time zone.
 */
export interface AutomationSay {
  connector: 'reolink'
  /** camera, or camera@4 for the camera on its hub's channel 4 (#1333, contract 1.133). */
  device: string
  quiet_from?: string
  quiet_to?: string
  /** The voice it speaks in, such as kitten:en:eleanor; empty is the language's voice from the Voice settings (#1304, contract 1.112). */
  voice?: string
  /** Talks with the visitor after the first words, through the doorbell's microphone, and the run's result is the visit summed up (#667, contract 1.113). */
  listen?: boolean
  /** Leaves out the soft chime played while a visitor waits for an answer (#1334, contract 1.121). */
  no_thinking_sound?: boolean
}

/** Kitten TTS 2 mini's install, for the Voice settings (#1304). */
export interface KittenStatus {
  state: 'not_installed' | 'installing' | 'installed' | 'failed'
  /** While installing: program, voices, or warming. */
  stage?: string
  error?: string
  /** Why it can't be installed on this computer. */
  unavailable?: string
  /** Shown wherever a Kitten voice is used. */
  credit: string
  url: string
  license: string
  languages: string[]
}

export interface VoiceOption {
  id: string
  name: string
  description?: string
  engine: 'clone' | 'kitten' | 'kokoro' | 'piper'
  /** Named only for its recordings, such as Piper's mls: shown as Standard (#1342). */
  standard?: boolean
}

/** A language read aloud and its voices; voice is the chosen one, empty for automatic. */
export interface VoiceChoice {
  language: string
  voice: string
  automatic: string
  voices: VoiceOption[]
}

/** A voice persona as it's made or changed (#1319). */
export interface VoicePersonaInput {
  name: string
  language: string
  voice: string
  /** 0.5 to 2; 1 is normal. */
  speed: number
  /** The character voice mode shows while it reads, for people who chose none (#1369, contract 1.139): a built-in one or "none"; empty for the default. */
  avatar?: string
}

/** A voice persona an Admin made (#1319, contract 1.129). reads is false when its voice can't read here now; reads_with then reads instead. */
export interface VoicePersona extends VoicePersonaInput {
  id: string
  reads: boolean
  reads_with?: string
}

/** The voice personas and the one the caller picked, empty for none. */
export interface VoicePersonas {
  personas: VoicePersona[]
  picked: string
}

/** A voice made from a recording (#1319). */
export interface ClonedVoice {
  id: string
  name: string
  created: string
  /** How long the recording it was made from is. */
  seconds: number
}

/** Voice cloning's install and the voices made from recordings (#1319). */
export interface CloneStatus {
  state: 'not_installed' | 'installing' | 'installed' | 'failed'
  /** While installing: program, model, or warming. */
  stage?: string
  error?: string
  unavailable?: string
  model: string
  url: string
  license: string
  languages: string[]
  voices: ClonedVoice[]
  /** Why a cloned voice last couldn't read, when the language's own voice read instead (contract 1.161). */
  speak_error?: string
  /** Seconds taken to make each second of cloned speech, averaged. Above 1 voice mode pauses. */
  pace?: number
  /** Where cloned voices run: gpu, cpu, or mlx (Apple). */
  device?: 'gpu' | 'cpu' | 'mlx'
}

/** The Voice settings (#1304, contract 1.112). Admins only. */
export interface VoiceSettings {
  kitten: KittenStatus
  /** Making voices from recordings (#1319); missing on an older computer. */
  cloning?: CloneStatus
  languages: VoiceChoice[]
  /** Models voice mode and the doorbell still need here, each with one to install (#667, contract 1.113). */
  needs?: ModelNeed[]
}

/** A kind of model nothing installed does: chat, to answer in voice mode, vision, to look at a camera, or both in one model (#1343). model is empty when none fits. */
/** What one feature needs, and what would set it up (#1355, contract 1.119). */
export interface FeatureNeed {
  need: 'chat' | 'tools' | 'vision' | 'embedding' | 'voice' | 'images' | 'video' | 'trainer' | 'camera'
  ready: boolean
  /** How setup installs it; absent when nothing here can. */
  install?: 'model' | 'voice' | 'images' | 'video'
  option?: string
  name?: string
  size_bytes?: number
  /** A paired computer it is set up on. */
  node_id?: string
  node_name?: string
  installing?: boolean
  percent?: number
  /** Why it can't be set up here, in this computer's words. */
  detail?: string
}

export type FeatureId = 'voice' | 'door' | 'pictures' | 'clips' | 'see' | 'meaning' | 'automationTools' | 'train'

/** A feature and whether it works here now (#1355). */
export interface Feature {
  id: FeatureId
  ready: boolean
  needs: FeatureNeed[]
  setup_bytes: number
  installing: boolean
}

export interface ModelNeed {
  ability: 'chat' | 'vision' | 'both'
  model?: string
  name?: string
  size_bytes?: number
}

export interface AutomationTrigger {
  kind: 'page' | 'feed' | 'folder' | 'webhook' | 'after' | 'device' | ''
  url?: string
  /** A folder or file in the home folder, for a folder trigger; ~ is the home folder. */
  path?: string
  /** The automation an after trigger follows, and whether each time it succeeds or only when it notifies. */
  automation_id?: string
  when?: 'succeeded' | 'notified'
  /** A device trigger's connected service and device, such as Home Assistant's binary_sensor.front_door_visitor; to is the state it must change to (empty: any change), and cooldown_seconds the wait after a run (0: 60) (#586, contract 1.50). */
  connector?: DeviceConnector
  device?: string
  to?: string
  cooldown_seconds?: number
  /** What a plugin's event asks for, such as a city (#587, contract 1.212). */
  arguments?: Record<string, unknown>
}


// Mimir: connected knowledge.
// How a database or API knowledge source is reached. Credentials are never
// returned.
export interface KnowledgeRemote {
  driver?: 'sqlite' | 'postgres' | 'mysql'
  database?: string
  query?: string
  url?: string
  items?: string
  header_names?: string[]
  refresh_minutes: number
}

export interface KnowledgeRemoteInput {
  driver?: 'sqlite' | 'postgres' | 'mysql'
  database?: string
  connection_string?: string
  query?: string
  url?: string
  items?: string
  headers?: Record<string, string>
  refresh_minutes?: number
}

export type KnowledgeKind = 'path' | 'text' | 'database' | 'api'

/** What a word, column or code means in a data source (#1587). */
export interface DataMeaning {
  id: string
  source_id: string
  term: string
  meaning: string
  created_at: string
}

/** What a word in a data source meant before it was changed or forgotten (#1587). */
export interface DataMeaningVersion {
  id: string
  term: string
  meaning: string
  forgotten?: boolean
  changed_at: string
}

export interface KnowledgeSource {
  id: string
  name: string
  kind: KnowledgeKind
  path?: string
  filename?: string
  status: 'ready' | 'failed' | 'indexing'
  error?: string
  /** The error's stable code and values (#588). */
  error_code?: string
  error_details?: Record<string, unknown>
  chunk_count: number
  // Passages with a vector for semantic search, and the embedding model that
  // made them. Zero until an embedding model is installed.
  embedded_count?: number
  embedding_model?: string
  /** The language most passages are in, detected on the computer (spec §19). */
  language?: string
  /** Every language found, with how many passages are in it, most first. */
  languages?: { language: string; passages: number }[]
  /** Never sent to a paired computer (spec §63). */
  local_only?: boolean
  remote?: KnowledgeRemote
  created_at: string
  updated_at: string
  refreshed_at?: string
}

export interface KnowledgeHit {
  source_id: string
  source_name: string
  title: string
  body: string
  score: number
  match?: 'keyword' | 'semantic' | 'both'
}

// Train Your Own AI.
export type MaterialUse = 'training' | 'knowledge' | 'both'
export type TrainingPreset = 'quick' | 'balanced' | 'quality'
export type TrainingState =
  | 'queued'
  | 'preparing_dataset'
  | 'loading_model'
  | 'training'
  | 'exporting'
  | 'evaluating'
  | 'complete'
  | 'failed'
  | 'cancelled'

export interface TrainingHyper {
  method?: 'lora' | 'qlora'
  epochs?: number
  rank?: number
  scale?: number
  layers?: number
  learning_rate?: number
  batch_size?: number
  max_seq_length?: number
  iters?: number
  grad_checkpoint?: boolean
}

export interface MaterialSignal {
  kind: string
  detail: string
}

export interface MaterialRecommendation {
  use: MaterialUse
  reasons: string[]
  signals?: MaterialSignal[]
  example_count: number
  can_train: boolean
}

export interface ClassifyResult {
  recommendation: MaterialRecommendation
  use: MaterialUse
  warning?: string
  error?: string
}

export interface TrainingMaterial {
  id: string
  ai_id: string
  name: string
  filename?: string
  use: MaterialUse
  recommended: MaterialRecommendation
  warning?: string
  knowledge_source_id?: string
  example_count: number
  created_at: string
}

export interface TrainingMessage {
  role: 'system' | 'user' | 'assistant' | string
  content: string
}

export type ExampleFlag = 'empty' | 'no_answer' | 'duplicate' | 'too_long' | 'short_answer' | 'volatile_facts'

export interface TrainingExample {
  id: string
  ai_id: string
  material_id?: string
  messages: TrainingMessage[]
  flags?: ExampleFlag[]
  excluded: boolean
  created_at: string
}

export interface DatasetStats {
  total: number
  usable: number
  excluded: number
  flagged: Partial<Record<ExampleFlag, number>>
  tokens: number
  p95_tokens: number
  warnings?: string[]
}

export interface NodeTrainingFit {
  node_id: string
  node_name: string
  local: boolean
  backend?: string
  label: 'comfortable' | 'tight' | 'too_large' | 'unsupported'
  eligible: boolean
  reason: string
  hyper: TrainingHyper
  memory_needed_bytes: number
  memory_available_bytes: number
  download_bytes: number
  storage_needed_bytes: number
  storage_available_bytes: number
  duration_sec: number
  notes?: string[]
}

export interface TrainingPlan {
  ready: boolean
  blockers: string[]
  warnings: string[]
  examples: number
  preset: TrainingPreset
  hyper: TrainingHyper
  knowledge_sources: string[]
  fits?: NodeTrainingFit[]
  chosen?: NodeTrainingFit
  next_revision: number
}

export interface TrainingProgress {
  iter?: number
  iters?: number
  epoch?: number
  epochs?: number
  train_loss?: number
  val_loss?: number
  tokens_per_sec?: number
  peak_memory_gb?: number
  download_bytes?: number
  download_total?: number
  remaining_sec?: number
  /** The run waits for another program to be done with the graphics card. */
  paused?: boolean
  detail?: string
}

export interface TrainingJob {
  id: string
  ai_id: string
  revision: number
  node_id: string
  node_name?: string
  backend: string
  state: TrainingState
  progress: TrainingProgress
  hyper: TrainingHyper
  error?: string
  created_at: string
  started_at?: string
  finished_at?: string
}

// A revision merged into one standalone GGUF file.
export interface ExportStatus {
  ai_id: string
  revision: number
  state: 'none' | 'exporting' | 'ready' | 'failed'
  filename?: string
  // The file's size when ready, and the estimate while exporting.
  size_bytes?: number
  error?: string
  created_at?: string
  // Not part of the file; another tool needs them as its system prompt.
  instructions?: string
}

export interface TrainingRevision {
  ai_id: string
  revision: number
  job_id: string
  base_model_id: string
  backend: string
  hyper: TrainingHyper
  example_count: number
  final_train_loss?: number
  final_val_loss?: number
  evaluated: boolean
  created_at: string
}

export interface EvalResult {
  prompt: string
  base: string
  specialized: string
  error?: string
}

export interface EvalRun {
  id: string
  ai_id: string
  revision: number
  status: 'running' | 'complete' | 'failed' | 'cancelled'
  results: EvalResult[] | null
  error?: string
  created_at: string
  finished_at?: string
}

export interface EvalPrompt {
  id: string
  prompt: string
}

export interface BaseModelRef {
  id: string
  display_name: string
  parameters: string
  license: string
  license_note?: string
  installed: boolean
}

export interface SpecializedAI {
  id: string
  slug: string
  name: string
  goal: string
  instructions: string
  base_model_id: string
  preset: TrainingPreset
  advanced?: TrainingHyper
  knowledge_sources: string[]
  deployed_revision: number
  example?: boolean
  created_at: string
  updated_at: string
}

export interface SampleFile {
  filename: string
  name: string
  description: string
  content: string
}

export interface SpecializedAIView extends SpecializedAI {
  model_id: string
  materials: TrainingMaterial[]
  dataset: DatasetStats
  revisions: TrainingRevision[]
  jobs: TrainingJob[]
  eval_runs: EvalRun[]
  test_prompts: EvalPrompt[]
  base_model?: BaseModelRef
  deployable_revisions: number[]
}

export interface BaseModelChoice {
  model_id: string
  display_name: string
  parameters: string
  license: string
  license_note?: string
  installed: boolean
  recommended: boolean
  reasons: string[]
  fit: NodeTrainingFit
}

export interface TrainingBackend {
  id: string
  name: string
  supported: boolean
  reason: string
  installed: boolean
}

export interface SpecializedAIPatch {
  name?: string
  goal?: string
  instructions?: string
  base_model_id?: string
  preset?: TrainingPreset
  advanced?: TrainingHyper
  clear_advanced?: boolean
  knowledge_sources?: string[]
}

export type NotificationSeverity = 'info' | 'success' | 'warning' | 'error'

export interface NotificationDelivery {
  /** desktop, or email:<id> / webhook:<id> for a destination. */
  channel: string
  destination_id?: string
  status: 'delivered' | 'failed' | 'suppressed' | 'pending' | 'held' | 'cancelled'
  attempts: number
  delivered_at?: string
  next_attempt_at?: string
  error?: string
}

export type NotificationCategory = 'automation' | 'approval' | 'model' | 'training' | 'health' | 'system'

/** An email or webhook destination (Gjallarhorn §12–13). Passwords and signing secrets are never returned. */
export interface NotificationDestination {
  id: string
  kind: 'email' | 'webhook' | 'ntfy' | 'app'
  name: string
  enabled: boolean
  email?: { host: string; port: number; username?: string; from: string; to: string[]; tls?: 'starttls' | 'tls' | 'none' }
  webhook?: { url: string }
  /** Push through ntfy, on ntfy.sh or your own server. */
  ntfy?: NtfyConfig
  /** The Toskar app on the person's paired devices (#460): what a push carries. */
  app?: { content?: 'title' | 'full' | 'private' }
  categories?: NotificationCategory[]
  min_severity?: '' | NotificationSeverity
  /** A daily digest instead of each notice; errors still go out at once. An empty at turns it off. */
  digest?: { at: string; time_zone?: string }
  has_secret: boolean
}

export interface NtfyConfig {
  server: string
  topic: string
  /** full sends the title and text; private sends only "You have a new Yggdrasil notification". */
  content?: 'full' | 'private'
  /** This Yggdrasil's address; tapping a notification opens it there. */
  open_url?: string
}

export interface NotificationDestinationInput {
  kind?: 'email' | 'webhook' | 'ntfy' | 'app'
  name?: string
  enabled?: boolean
  email?: NotificationDestination['email']
  webhook?: { url: string }
  ntfy?: NtfyConfig
  app?: { content?: 'title' | 'full' | 'private' }
  categories?: NotificationCategory[]
  min_severity?: '' | NotificationSeverity
  /** A daily digest instead of each notice; errors still go out at once. An empty at turns it off. */
  digest?: { at: string; time_zone?: string }
  password?: string
}

export interface QuietHours {
  enabled: boolean
  start: string
  end: string
  time_zone: string
  allow: 'errors' | 'nothing'
}

/** A Gjallarhorn notification kept in the notification center. */
/** A catalog key with the values it needs, or literal text shown as it is. */
export interface LocalizedText {
  key?: string
  params?: Record<string, unknown>
  text?: string
}

/** Text core keeps to show later in the reader's language (multilingual spec §22). */
export interface LocalizedMessage {
  title: LocalizedText
  body?: LocalizedText[]
}

export interface AppNotification {
  id: string
  created_at: string
  source_type: string
  source_id?: string
  category: NotificationCategory
  severity: NotificationSeverity
  /** In English; message, when there is one, is shown in the App language. */
  title: string
  body: string
  message?: LocalizedMessage
  /** App path back to the source, such as /automations?id=…. */
  link?: string
  /** The web page it's about, such as the page an automation watched; a tap on the phone opens it (#460, contract 1.47). */
  url?: string
  read_at?: string
  /** How many times the same notice came within ten minutes. */
  repeat_count?: number
  deliveries?: NotificationDelivery[]
}

export interface NotificationList {
  notifications: AppNotification[]
  unread: number
}

export interface ConnectorField {
  key: string
  label: string
  help?: string
  secret: boolean
  optional?: boolean
  placeholder?: string
  /** Folded under Advanced: settings most people leave as they are. */
  advanced?: boolean
}

/** A connected service (spec §32). Secret values are never returned; a stored token shows only its last four characters. */
/**
 * A call an automation may make on its own (#586), such as Home Assistant's
 * light.turn_on on light.porch. Each argument listed must equal the call's.
 */
export interface AutomationAction {
  tool: string
  args?: Record<string, string>
}

/** A connected service's device, by a kind that doesn't depend on the service (#586, contract 1.51). */
export interface Device {
  connector: string
  /** How the service names it, such as camera.driveway: what automations' cameras and device triggers take. */
  device: string
  name: string
  kind: 'camera' | 'sensor' | 'speaker' | 'light' | 'switch' | 'lock' | 'cover' | 'climate' | 'event' | 'other'
  state: string
  /** What a tool source's event is, and the JSON Schema of what it asks for (#587, contract 1.212). */
  description?: string
  input_schema?: unknown
}

export interface Connector {
  id: string
  name: string
  description: string
  scopes: string
  fields: ConnectorField[]
  connected: boolean
  status?: 'connected' | 'error'
  account?: string
  connected_at?: string
  checked_at?: string
  error?: string
  values?: Record<string, string>
  tools: { id: string; name: string; description: string; risk: string; default_policy: string }[]
  /** A program the connection runs on this computer, and its health: reolink-cli for a Reolink camera (#1559, contract 1.143). */
  helper?: ConnectorHelper
  /** Reolink cameras with an address of their own beside this connection's (#1476). */
  cameras?: { id: string; account: string; error?: string; values: Record<string, string> }[]
}

/** A camera that turns, and how it can (#1476). follows is missing for one that can't. */
export interface CameraMotion {
  device: string
  name: string
  pan: boolean
  tilt: boolean
  zoom: boolean
  /** The positions saved in the camera. */
  positions: { id: number; name: string }[]
  can_save: boolean
  follows?: boolean
}

export type CameraStep = 'left' | 'right' | 'up' | 'down' | 'closer' | 'wider'

/** One thing for a camera to do: send one of these with its device. */
export interface CameraMoveInput {
  device: string
  step?: CameraStep
  position?: number
  /** The name to save where it points now as. */
  save?: string
  /** The position to remove. */
  forget?: number
  follow?: boolean
}

/** reolink-cli under a Reolink connection: Toskar's own copy, which it installs and updates, or one installed by hand (#1559). */
export interface ConnectorHelper {
  name: string
  state: 'ok' | 'installing' | 'missing' | 'outdated' | 'unavailable'
  managed: boolean
  version?: string
  path?: string
  gateway?: 'running' | 'stopped' | 'remote' | 'unreachable'
  problem?: string
  can_install: boolean
  /** The version Install puts in. */
  latest: string
  license: string
}

/** How the person likes answers (spec §38). Style only: it never changes what tools may do. */
export interface PersonalStyle {
  length?: '' | 'brief' | 'balanced' | 'detailed'
  tone?: '' | 'friendly' | 'neutral' | 'direct' | 'unhinged'
  format?: '' | 'prose' | 'lists'
  units?: '' | 'metric' | 'imperial'
  about_me?: string
  instructions?: string
  /** Where the person is, such as a town, for nearby, weather, and directions questions (#210). */
  location?: string
}

export type EgressKind = 'web_search' | 'web_page' | 'places' | 'paired_computer' | 'external_server' | 'connector' | 'notification' | 'community_ratings' | 'update_check' | 'news' | 'problem_report' | 'link_check' | 'comfyui' | 'download' | 'models' | 'quality_results' | 'relay' | 'terminal' | 'shared_chat' | 'allowed_address'

/** The OpenAI-compatible server whose models can be chosen for a chat (#111). */
/** A node field a ComfyUI workflow takes from the chat (#958). */
export interface ComfyWorkflowInput {
  node: string
  field: string
}

export interface ComfyWorkflowInputs {
  prompt?: ComfyWorkflowInput
  negative?: ComfyWorkflowInput
  seed?: ComfyWorkflowInput
  image?: ComfyWorkflowInput
  width?: ComfyWorkflowInput
  height?: ComfyWorkflowInput
}

/** A saved ComfyUI workflow, without its graph. */
export type ComfyUse = '' | 'pictures' | 'clips'

export interface ComfyWorkflow {
  name: string
  description?: string
  inputs: ComfyWorkflowInputs
  nodes: number
  /** What new pictures or clips are made with; unset runs only by name (#1308). */
  use_for?: ComfyUse
}

/** What a check of the connected ComfyUI found. */
export interface ComfyUIInfo {
  version?: string
  devices: { name: string; type: string; vram_total: number; vram_free: number }[]
  /** Model files by kind: checkpoints, diffusion, loras, vae, upscalers. */
  models: Record<string, string[]>
  node_types: number
}

/** The connected ComfyUI (Admin). */
export interface ComfyUIStatus {
  base_url: string
  /** A stored token, never its value. */
  has_token: boolean
  info?: ComfyUIInfo
  /** Why the check failed. */
  error?: string
}

export interface ExternalServerInfo {
  base_url: string
  /** A stored API key, never its value. */
  has_key: boolean
  models: string[]
  /** Why the model list couldn't be read. */
  error?: string
}

/** A one-line join token's record (#40); the token itself is shown once. */
export interface JoinToken {
  id: string
  created_at: string
  expires_at: string
  used_at?: string
  /** The computer that joined with it. */
  used_by?: string
  revoked_at?: string
  status: 'active' | 'used' | 'revoked' | 'expired'
}

/** A new join token and the commands that use it. */
export interface JoinTokenCreated extends JoinToken {
  token: string
  server: string
  fingerprint: string
  /** yggctl join … for a computer with Yggdrasil installed. */
  command: string
  /** Installs Yggdrasil on Linux or macOS, then joins. */
  install_command: string
  /** The same in PowerShell. */
  windows_command: string
}

/** A structured reason a rating may give (#37). */
export type RatingTag =
  | 'great_responses'
  | 'fast'
  | 'slow'
  | 'stable'
  | 'crashed'
  | 'too_much_memory'
  | 'great_for_coding'
  | 'great_for_chat'
  | 'good_tool_use'
  | 'poor_tool_use'

/** This person's rating of a model, and exactly what sharing it would send. */
export interface ModelRating {
  model_id: string
  /** False when the model cannot be compared with others' ratings; it can still be rated here. */
  rateable: boolean
  reason?: string
  /** Absent when not rated. */
  stars?: number
  tags: RatingTag[]
  /** The language the model was used in, such as es (multilingual spec §23); absent when not said. */
  language?: string
  shared: boolean
  shared_at?: string
  updated_at?: string
  /** The shared rating includes how the model runs here. */
  share_observations: boolean
  /** How the model ran here in the last 30 days, exactly as sharing them would send. */
  observations?: RatingObservations
  /** A good time to ask for a rating. */
  ask: boolean
  shares?: {
    destination: string
    model: { id: string; format: string; quantization: string; runtime: string; backend: string }
    hardware: { platform: string; architecture: string; vendor: string; family: string; memory_type: string; memory_bucket_gb: string }
  }
}

/** Exactly what sharing one model's benchmark sends, besides a random rating ID (#964). */
export interface BenchmarkSends {
  destination: string
  model: { id: string; format: string; quantization: string; runtime: string; backend: string }
  runtime_version?: string
  hardware: { platform: string; architecture: string; vendor: string; family: string; memory_type: string; memory_bucket_gb: string }
  file_sha256?: string
  app_version?: string
  results: BenchmarkSpeed[]
}

/** The speed at one kind of question. */
export interface BenchmarkSpeed {
  workload: 'coding' | 'writing' | 'chat' | 'reasoning' | 'summarization' | 'quick' | 'long_prompt' | 'long_chat'
  prompt_band: string
  window_band?: string
  speculation: string
  offload: string
  tokens_per_second: number
  prompt_tokens_per_second?: number
  ttft_ms?: number
  memory_mb?: number
  runs: number
  failures?: number
}

/** What sharing a benchmark would send for one of its models, and whether that was done. */
export interface BenchmarkShare {
  model_id: string
  model_name: string
  shareable: boolean
  reason?: string
  sends?: BenchmarkSends
  shared_at?: string
}

/** A benchmark the community has from this computer. */
export interface SharedBenchmark {
  model_id: string
  model_name: string
  sent: BenchmarkSends
  shared_at: string
}

/** How a model ran on this computer in the last 30 days. */
export interface RatingObservations {
  tokens_per_second?: number
  ttft_ms?: number
  starts?: number
  start_failures?: number
  crashed?: boolean
  out_of_memory?: boolean
  context_band?: '0-8k' | '8-32k' | '32-128k' | '128k+'
}

/** One group of hardware's ratings of a model. */
export interface RatingStats {
  tier: 'family' | 'class' | 'backend' | 'global'
  cohort?: string
  ratings: number
  average: number
  weighted_score: number
  confidence: 'limited' | 'early' | 'community'
  tags?: Partial<Record<RatingTag, number>>
  /** Ratings that shared how the model runs. */
  observed?: number
  median_tokens_per_second?: number
  median_ttft_ms?: number
  successful_start_rate?: number
  crash_rate?: number
  out_of_memory_rate?: number
}

/** Everyone's ratings of the models here, by local model ID. */
export interface CommunityRatings {
  enabled: boolean
  fetched_at?: string
  generated_at?: string
  source?: string
  error?: string
  models: Record<string, { similar?: RatingStats; overall?: RatingStats; languages?: LanguageRatingStats[] }>
}

/** A model's ratings given for one language, from everyone who runs it the same way: never split by hardware. */
export interface LanguageRatingStats {
  /** A base tag such as es, or zh-Hans or zh-Hant. */
  language: string
  ratings: number
  average: number
  weighted_score: number
  confidence: 'limited' | 'early' | 'community'
}

/** One time data left this computer (spec §63). */
export interface EgressRecord {
  id: string
  at: string
  kind: EgressKind
  destination: string
  detail?: string
  source?: 'chat' | 'api' | 'automation' | 'training' | string
  conversation_id?: string
  task_id?: string
}

/** Full-disk encryption of the data's disk (#213). */
export interface DiskEncryption {
  state: 'on' | 'off' | 'encrypting' | 'unknown'
  method?: 'FileVault' | 'BitLocker' | 'LUKS'
}

export interface PrivacyOverview {
  /** Days run records are kept; 0 keeps them. */
  retention_days: number
  last_30_days: Partial<Record<EgressKind, number>>
  /** Whether the disk holding Toskar's data is encrypted, and with what (#213). */
  disk_encryption?: DiskEncryption
  /** Whether anything may leave at all (#232, contract 1.189). */
  nothing_leaves?: NothingLeaves
}

export type AccessAction = 'signed_in' | 'sign_in_failed' | 'signed_out' | 'password_changed' | 'chat_opened' | 'chat_deleted' | 'chat_shared' | 'file_opened' | 'file_deleted' | 'knowledge_opened' | 'knowledge_changed' | 'knowledge_deleted' | 'memory_changed' | 'memory_deleted' | 'exported' | 'backup' | 'settings_changed' | 'nothing_leaves' | 'people_changed' | 'keys_changed' | 'services_changed' | 'records_deleted' | 'record_opened' | 'record_changed'

/** One thing a person did (#232, contract 1.190). */
export interface AccessEntry {
  id: number
  at: string
  person_id?: string
  person?: string
  via?: string
  address?: string
  action: AccessAction
  target?: string
}

export interface AccessSettings {
  on: boolean
  /** How long an entry is kept; 0 keeps them all. */
  keep_days: number
  by?: string
  at?: string
}

export interface AccessRecordPage extends AccessSettings {
  entries: AccessEntry[]
  next?: number
}

/** The switch that keeps everything on this computer, and the addresses still allowed. */
export interface NothingLeaves {
  on: boolean
  allowed: string[]
  /** Who last changed it, and when. */
  by?: string
  at?: string
  /** Set where Toskar is deployed, so it can't be changed here. */
  fixed?: boolean
}

export interface RunRecordCounts {
  tasks: number
  automation_runs: number
  egress: number
}

/** A traced request (spec §35). */
export interface RunTrace {
  id: string
  /** The client contract the trace is written in (spec §68). */
  contract?: string
  conversation_id?: string
  profile_id?: string
  source?: string
  strategy: string[]
  effort?: string
  status: 'completed' | 'failed' | 'stopped'
  /** The English text; error_code and error_details show it in the App language. */
  error?: string
  error_code?: string
  error_details?: Record<string, unknown>
  started_at: string
  completed_at?: string
  latency_ms?: number
  pipeline_ms?: number
  models: {
    model_id: string
    role?: string
    node?: string
    calls: number
    load_ms?: number
    first_token_ms?: number
    ttft_ms?: number
    prompt_tokens: number
    completion_tokens: number
    cached_tokens: number
    /** Tokens speculative decoding guessed ahead, and the ones the model kept (contract 1.64, #835). */
    draft_tokens?: number
    draft_accepted?: number
    tok_per_sec?: number
    backend?: string
    device?: string
  }[]
  tools: { tool_id: string; calls: number; failures?: number; total_ms: number }[]
  nodes: string[]
  workers?: number
  parallel?: boolean
  verification_passes: number
  verification_issues?: number
  verification_fixed?: number
  retries: number
  context_tokens?: number
  context_limit?: number
  /** Tool calls answered from a cache, by tool (spec §36). */
  cache_hits?: Record<string, number>
  /** What an Enforce profile's topic check found (#345). */
  topic?: 'on_topic' | 'small_talk' | 'off_topic' | 'answer_off_topic'
}

/** An environment variable or header of a tool source. Secret values show only their last four characters. */
export interface MCPVariable {
  key: string
  value: string
  secret: boolean
}

/** One tool a tool source provides. */
export interface MCPTool {
  id: string
  name: string
  remote_name: string
  description: string
  risk: string
  /** allow or ask; changed is true when the person set it. */
  policy: string
  changed: boolean
  enabled: boolean
  /** Only the source's own page uses it, never the model (#587). */
  page_only?: boolean
}

/** An MCP tool source. Secret values are never returned. */
export interface MCPServer {
  id: string
  name: string
  description?: string
  preset?: string
  /** Set for one installed from an MCP bundle (#587). */
  plugin?: {
    version: string
    author?: string
    /** Who signed it, when an authority vouches for the name. */
    publisher?: string
    /** The rules here don't let it run: they turn plugins off, or it isn't on their list. */
    blocked?: 'off' | 'listed'
    /** It runs in a sandbox, where network is all it may reach. */
    sandboxed: boolean
    network: string[]
    /** Its name in the directory, and the version there when it's newer. */
    listed?: string
    newer?: string
  }
  where: 'local' | 'remote'
  command?: string
  args?: string[]
  url?: string
  env: MCPVariable[]
  headers: MCPVariable[]
  enabled: boolean
  allow_sampling: boolean
  always_offer: boolean
  /** The paired computers offer its tools; their calls run here (#1593). */
  share_paired: boolean
  keywords: string[]
  status: 'ready' | 'sign_in' | 'error' | 'off'
  running: boolean
  error?: string
  signed_in?: boolean
  /** A program it needs that is not installed, such as Node.js. */
  missing?: string
  server_name?: string
  server_version?: string
  protocol?: string
  instructions?: string
  has_resources: boolean
  has_prompts: boolean
  /** What it can say happened, for an automation to wait for (#587, contract 1.212). */
  events?: { name: string; description?: string }[]
  tools: MCPTool[]
  added_at: string
  checked_at?: string
  last_used?: string
}

export interface MCPField {
  key: string
  label: string
  help?: string
  secret?: boolean
  optional?: boolean
  placeholder?: string
  default?: string
  kind?: '' | 'text' | 'folder' | 'file' | 'folders' | 'number' | 'switch'
  /** A secret that is already stored, and stays when left blank. */
  kept?: boolean
}

/** A gallery entry: a well-known server set up with a few plain questions. */
export interface MCPGalleryEntry {
  id: string
  name: string
  description: string
  category: string
  homepage?: string
  fields: MCPField[]
  setup?: string
  /** The pages setup is about. */
  links?: { label: string; url: string }[]
  sign_in?: boolean
  remote: boolean
  missing?: string
  /** The id of a source already added from this entry. */
  added?: string
  /** The address to register with the service, when its sign-in needs an app of the person's own. */
  redirect_uri?: string
  /** The source whose app this entry can use, so its fields may stay blank. */
  shares_app?: string
}

/** How to reach a server: a command on this computer, or a web address. */
export interface MCPSpec {
  name: string
  preset?: string
  command?: string
  args?: string[]
  env?: Record<string, string>
  dir?: string
  url?: string
  headers?: Record<string, string>
  client_id?: string
  client_secret?: string
  keywords?: string[]
}

/** A value a pasted server still needs, such as a token left as a placeholder. */
export interface MCPNeed {
  key: string
  label: string
  secret: boolean
}

export interface MCPParsed {
  spec: MCPSpec
  needs: MCPNeed[]
  missing?: string
}

/** A server set up in another app on this computer. Secret values are hidden. */
export interface MCPImportCandidate {
  app: string
  app_name: string
  spec: MCPSpec
  needs?: MCPNeed[]
  missing?: string
  added: boolean
}

/** What an MCP bundle's file says about itself. Nothing of it has run (#587). */
export interface MCPBundle {
  id: string
  name: string
  version: string
  description?: string
  author?: string
  homepage?: string
  fields: MCPField[]
  tools: { name: string; description?: string }[]
  missing?: string
  /** The version of it that is already here. */
  installed?: string
  /** unknown: signed, and nobody this computer trusts vouches for by whom. expired: the certificate has ended since. */
  signature: 'none' | 'unknown' | 'signed' | 'expired'
  /** The rules here don't let it be added: it isn't on their list. */
  blocked?: 'off' | 'listed'
  /** Who signed it, and the authority that vouches for the name. */
  publisher?: string
  issuer?: string
  /** Who signed the installed version, when this file isn't signed by them. */
  installed_publisher?: string
  /** Who made the installed version, when it is someone else. */
  installed_author?: string
  /** What of network the installed one didn't ask for. */
  new_network?: string[]
  /** What the installed one may reach, when you choose that. */
  reaches?: string[]
  /** missing: this computer could have a sandbox, and lacks a program for it. */
  sandbox: 'on' | 'missing' | 'off'
  /** What it asks to reach: hosts, * for any site, or {Label} for a setting's address. Unset when it doesn't say. */
  network?: string[]
  /** The settings whose folders and files it may use. */
  folders: { label: string; write: boolean; new?: boolean }[]
}

/** A plugin of the Official MCP Registry (#587). */
export interface DirectoryPlugin {
  /** Its name in the registry, such as io.github.ana/weather. */
  name: string
  title: string
  description: string
  version: string
  published?: string
  website?: string
  repository?: string
  downloads?: number
  reviewed?: boolean
  /** This version is installed here. */
  installed?: boolean
}

export interface PluginDirectory {
  plugins: DirectoryPlugin[]
  /** How many match and run on this kind of computer. */
  total: number
  updated?: string
  /** toskar.ai couldn't be reached; this is the copy kept from before. */
  stale?: boolean
}

/** Which plugins may run on this computer (#587). They bind Admins too. */
export interface PluginRules {
  mode: 'any' | 'listed' | 'off'
  /** While listed: publishers of signed plugins by name, and files by their SHA-256. */
  allowed: string[]
  /** Set where Toskar is deployed, so it can't be changed. */
  fixed?: boolean
  by?: string
  at?: string
}

export interface MCPAddRequest {
  preset?: string
  spec?: MCPSpec
  import?: { app: string; name: string }
  /** MCPBundle's id. */
  bundle?: string
  /** Lets the file replace the version of it that is installed. */
  update?: boolean
  /** What a bundle that doesn't say what it needs may reach. */
  network?: string[]
  values?: Record<string, string>
  redirect_base?: string
}

export interface MCPAdded {
  server: MCPServer
  /** Set when the service needs you to sign in: open it in the browser. */
  sign_in_url?: string
  /** MCPSignIn's. */
  paste_back?: boolean
}

/** A sign-in under way. */
export interface MCPSignIn {
  /** The address to open in the browser. */
  url: string
  /** The service returns to an address only Toskar's own computer can open: from another one, paste it back. */
  paste_back?: boolean
}

export interface MCPUpdate {
  name?: string
  enabled?: boolean
  allow_sampling?: boolean
  always_offer?: boolean
  share_paired?: boolean
  keywords?: string[]
  /** Tool name to allow, ask, or default. */
  policies?: Record<string, string>
  /** Replaces what a plugin in a sandbox may reach. */
  network?: string[]
}

export interface MCPLogLine {
  at: string
  level: string
  text: string
}

export interface MCPPrompt {
  name: string
  title?: string
  description?: string
  arguments?: { name: string; description?: string; required?: boolean }[]
}

/** How other apps reach Yggdrasil's own MCP server. */
export interface MCPShare {
  url: string
  command: string
  args: string[]
  needs_key: boolean
}

/** Something Yggdrasil can or cannot do right now (spec §37). */
export interface CapabilityAbility {
  id: string
  label: string
  available: boolean
  via?: string[]
  note?: string
}

/** The capability inventory (spec §37). */
export interface CapabilitySnapshot {
  at: string
  models: { id: string; name: string; running: boolean; on: string[]; support_role?: string }[]
  nodes: { id: string; name: string; local: boolean; online: boolean; trainer?: string }[]
  tools: { id: string; name: string; source: string; enabled: boolean }[]
  connectors: { id: string; name: string; connected: boolean }[]
  providers: { id: string; name: string; kind: string; status: string; healthy: boolean }[]
  artifacts: { count: number; bytes: number }
  abilities: CapabilityAbility[]
}

/** A cache and its policy (spec §36). */
export interface CacheInfo {
  name: string
  label: string
  key: string
  ttl: string
  invalidation?: string
  scope: string
  privacy: 'public' | 'personal'
  persistent?: boolean
  entries: number
  hits: number
  misses: number
  evictions: number
  last_cleared?: string
}

/** The daemon's own memory and background tasks at a moment (#231). */
export interface RuntimeSample {
  at: string
  goroutines: number
  heap_bytes: number
  sys_bytes: number
}

export interface RuntimeHistory {
  started_at: string
  interval_seconds: number
  now: RuntimeSample
  samples: RuntimeSample[]
}

/** The latest release toskar.ai names, from the daily update check. */
export interface LatestRelease {
  version: string
  published_at?: string
  prerelease?: boolean
  notes_url?: string
  download_url?: string
}

/** GET /api/v1/updates: whether a newer Toskar is out. */
/** Toskar Pro's trial or Unlock (yeixio/toskar-apps#336); kind is empty for Core on its own. */
export interface ProLicense {
  /** available: the Mac App Store's free trial isn't started yet. */
  kind: '' | 'available' | 'trial' | 'unlocked' | 'ended'
  trial_ends?: string
  /** Where Pro was bought: the Mac App Store or the Microsoft Store. */
  store?: 'mac' | 'windows'
  /** New setup (models, automations, people) waits for the Unlock. */
  limited: boolean
  days_left?: number
}

export interface UpdatesStatus {
  /** This build checks (not the App Store edition, the desktop app's copy, or a development build). */
  supported: boolean
  /** It checks and the update_check setting is on. */
  enabled: boolean
  current: string
  available: boolean
  checked_at?: string
  latest?: LatestRelease
}

/** How a chat portal looks (#205). Every field is optional; the page checks each. */
export interface PortalBranding {
  /** The heading; the portal's name when empty. */
  title?: string
  /** An http(s) or data:image address. */
  logo_url?: string
  /** Hex colours, such as #0a7d6f. */
  accent?: string
  background?: string
  theme?: 'dark' | 'light' | 'system'
  welcome?: string
  /** Up to six suggested first messages. */
  prompts?: string[]
  footer?: string
}

/** What a chat portal's page shows before anyone enters (#205). */
export interface PortalPageView {
  slug: string
  name: string
  access: 'open' | 'passcode' | string
  language: string
  branding: PortalBranding
  /** The longest message the portal takes. */
  max_message: number
  /** True when this browser is already the portal's guest. */
  entered: boolean
}

/** A chat portal, as Admins see it (#205). */
export interface Portal {
  id: string
  slug: string
  name: string
  profile_id: string
  tools: 'none' | 'read_only' | 'profile'
  memory: boolean
  language: string
  access: 'open' | 'passcode' | 'members' | 'invited'
  has_passcode: boolean
  branding: PortalBranding
  enabled: boolean
  /** Messages each visitor may send an hour; 0 is no limit. */
  hourly_limit: number
  /** The longest message, in characters. */
  max_message: number
  /** How many of its chats may run at once. */
  concurrency: number
  /** The websites that may show it in a frame, such as https://shop.example.com. */
  embed_origins: string[]
  /** How long visitors' conversations are kept, in days; 0 keeps them. */
  retention_days: number
  created_at: string
  updated_at: string
}

/** A new chat portal, or a change to one; passcode is write-only. */
export type PortalInput = Partial<Omit<Portal, 'id' | 'has_passcode' | 'created_at' | 'updated_at'>> & { passcode?: string }

/** An invited visitor's one-time link to a chat portal (#205). */
export interface PortalVisitorLink {
  /** /p/<portal>?invite=<token> */
  path: string
  expires_at: string
}

/** One of a chat portal's visitors' conversations, as Admins see it (#205). */
export interface PortalConversation {
  id: string
  title: string
  visitor: string
  messages: number
  created_at: string
  updated_at: string
}

/** A message of a portal visitor's conversation. */
export interface PortalMessage {
  role: 'user' | 'assistant'
  content: string
  created_at: string
}

/** How much a chat portal is used, over the last 7 and 30 days. */
export interface PortalUsage {
  visitors_7: number
  conversations_7: number
  messages_7: number
  visitors_30: number
  conversations_30: number
  messages_30: number
}

/** What a "Report this" sends with a problem, scrubbed by Core (#588). */
export interface DiagnosticsReport {
  version: string
  commit?: string
  contract: string
  os: string
  arch: string
  cpu?: string
  memory_gb?: number
  gpus?: string[]
  /** Core's last warnings and errors, for an Admin only. */
  log?: string[]
}

/** The last time Toskar stopped without being asked to (#1661). */
export interface UnexpectedStop {
  at: string
  /** crashed is an error in Toskar itself; killed is a stop from outside. */
  kind: 'crashed' | 'killed'
  version?: string
  /** A crash's first line. */
  reason?: string
  log?: string[]
  trace?: string[]
}

/** How long answers took to start, by app, cold or warm (#498). */
export interface FirstAnswers {
  since: string
  groups: FirstAnswersGroup[]
}

export interface FirstAnswersGroup {
  /** phone, tablet, watch, car, tv, desktop, web, terminal, editor, or other; '' when the request didn't say. */
  client: string
  /** A model loaded before the answer started. */
  cold: boolean
  runs: number
  remote?: number
  first_word_ms: number
  first_word_p90_ms: number
  load_ms?: number
}

/** How much of chats' later turns each model read from its prompt cache (#838). */
export interface PromptCache {
  since: string
  models: PromptCacheModel[]
}

export interface PromptCacheModel {
  model_id: string
  /** Later turns of chats the model answered, already running, on this computer. */
  turns: number
  prompt_tokens: number
  cached_tokens: number
  /** cached_tokens over prompt_tokens, 0 to 1. */
  reuse: number
  /** Under half reused over at least 5 turns. */
  low?: boolean
}

/** One piece of AI news from toskar.ai (#750). */
export interface NewsItem {
  id: string
  /** YYYY-MM-DD */
  date: string
  kind: 'model' | 'runtime' | 'announcement'
  title: string
  /** One or two sentences, written by a local model. */
  summary: string
  source: { name: string; url: string }
  /** The catalog model it's about, for Install. */
  model_id?: string
  /** title and summary are this computer's translation (#794, contract 1.196). */
  translated?: boolean
}

/** GET /api/v1/news */
export interface NewsView {
  /** The ai_news setting is on. */
  enabled: boolean
  items: NewsItem[]
  updated?: string
  fetched_at?: string
  /** toskar.ai couldn't be reached; this is the copy kept from before. */
  stale?: boolean
  /** How translating into the App language goes; left out in English (#794, contract 1.196). */
  translation?: 'working' | 'failed' | 'done'
}

/** The model a new chat on the default profile uses, and what keeping it ready costs (#1472, contract 1.132). */
export interface MainModelView {
  model_id: string
  name: string
  memory_bytes: number
  memory_total_bytes: number
  /** It needs at most half of this computer's memory, so Toskar keeps it ready when it manages it. */
  fits: boolean
  always_running: boolean
  /** Someone chose it: it's the Fast model of profile_id, the profile new chats use. Otherwise Auto picked it (#1481, contract 1.134). */
  chosen?: boolean
  profile_id?: string
  profile_name?: string
}

/** A person's own phrases for voice chat while an answer waits on a tool (#1493), by kind. */
export interface VoiceFillers {
  replace: boolean
  language?: string
  phrases: Record<string, string[]>
}

/** A program Toskar installs for a feature and keeps up to date (#1564, contract 1.144). */
export interface Dependency {
  id: 'llamacpp' | 'sdcpp' | 'kitten' | 'reolink-cli' | string
  name: string
  installed: boolean
  version?: string
  /** The version this Toskar installs, when it's pinned. */
  wanted?: string
  /** off is an automatic one turned off for itself (#1574, contract 1.149). */
  updates: 'automatic' | 'off' | 'with_toskar' | 'bundled'
  state: 'current' | 'update_ready' | 'updating' | 'not_installed' | 'failed'
  can_update: boolean
  checked_at?: string
  updated_at?: string
  problem?: string
}

/** GET /api/v1/dependencies (#1564, contract 1.144). */
export interface Dependencies {
  automatic_updates: boolean
  /** TOSKAR_RUNTIME_UPDATES=off turns them off on this server. */
  forced_off?: boolean
  dependencies: Dependency[]
}

/** What a chat export holds, before anything is saved (#1359, contract 1.145). */
export interface ChatImportPreview {
  source: 'chatgpt' | 'claude' | 'openwebui' | string
  /** project is the export's project the chat was in (#1578, contract 1.155). */
  chats: { index: number; title: string; messages: number; created_at: string; updated_at: string; project?: string }[]
  messages: number
  /** The export's projects: Claude's by name, with no chats; ChatGPT's unnamed ones with their chats. */
  projects?: { name: string; chats: number }[]
}

export interface ChatImportResult {
  source: string
  imported: number
  messages: number
  /** How many projects the import made (#1578). */
  projects?: number
}

export type BackupSchedule = 'off' | 'daily' | 'weekly'

export interface BackupFile {
  name: string
  path: string
  size: number
  created_at: string
}

/** A backup to restore: a file on the computer Toskar runs on (#1581). */
export interface RestoreInput {
  path: string
  passphrase: string
  restart_now?: boolean
}

/** The backup waiting for Toskar's next start, if any. */
export interface RestoreStatus {
  staged: boolean
  created_at?: string
  version?: string
  files?: number
  restarting?: boolean
}

/** A paired computer, in a move (#1581). */
export interface MoveComputer {
  node_id: string
  name: string
}

/** This computer's part in moving Toskar to another computer (#1581). */
export interface MoveStatus {
  /** The paired computers a move could come from. */
  computers: MoveComputer[]
  /** The last move to this computer. */
  here?: {
    from: MoveComputer
    status: 'asking' | 'models' | 'data' | 'restarting' | 'refused' | 'stopped' | 'failed'
    error?: string
    bytes_done: number
    bytes_total: number
    current?: string
  }
  /** A paired computer that asked for everything here. */
  away?: { to: MoveComputer; asked_at: string; allowed: boolean; handing?: boolean }
  /** Where this computer's Toskar went, and where its data is kept here. */
  /** models_bytes is the size of the models it copied that are still here (#1706). */
  moved?: { to: string; at: string; folder: string; models_bytes?: number }
  restarting?: boolean
}

export interface BackupStatus {
  folder: string
  default_folder: string
  schedule: BackupSchedule
  keep: number
  has_passphrase: boolean
  running: boolean
  last_success_at?: string
  last_error?: string
  last_error_at?: string
  next_at?: string
  backups: BackupFile[]
  /** The folder is on the disk Toskar's data is on, so a failed disk loses both (#1581). */
  same_disk?: boolean
}

export interface BackupInput {
  folder: string
  schedule: BackupSchedule
  keep: number
  passphrase?: string
}

/** The folders in a folder on this computer (#1581, contract 1.154). */
export interface FolderList {
  path: string
  /** Empty at the top. */
  parent?: string
  home?: string
  folders: { name: string; path: string }[]
  /** There were more than were listed. */
  more?: boolean
}

/** A chat's read-only page on the network (#1585, contract 1.153); no token when it isn't shared. */
export interface ChatShare {
  token?: string
  path?: string
  created_at?: string
  /** When the link stops by itself (contract 1.221); none lasts until it's switched off. */
  expires_at?: string
  /** The link others on the network open. */
  url?: string
  /** False while this computer answers only itself. */
  reachable: boolean
}

/** One of the person's chats that is shared now (#1824, contract 1.221). */
export interface SharedChatLink extends ChatShare {
  conversation_id: string
  title: string
}

/** What a share link shows (#1585). */
export interface SharedChat {
  title: string
  messages: { role: 'user' | 'assistant'; content: string; created_at: string }[]
}

/** A chat in a shared project, to read. */
export interface ProjectChatView extends SharedChat {
  person_name: string
  mine: boolean
}

export interface ChatMatch {
  conversation_id: string
  title: string
  message_id: string
  role: 'user' | 'assistant'
  snippet: string
  created_at: string
  /** A match on what the chat was about, from the installed embedding model, rather than its words (#1585). */
  by_meaning?: boolean
}

export interface ChatImports {
  imported: number
  removed?: number
}

/** One thing a look through imported chats would remember (#1578). */
export interface MemorySuggestion {
  content: string
  category?: MemoryCategory
  /** The person's words it rests on. */
  evidence: string
  conversation_id: string
  title?: string
}

/** A look through imported chats for things to remember. */
export interface MemorySuggestions {
  state: 'idle' | 'running' | 'done' | 'failed'
  read: number
  total: number
  suggestions: MemorySuggestion[]
  problem?: string
}
