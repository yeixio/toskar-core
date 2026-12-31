import type {
  ModelURLPreview,
  FirstAnswers,
  PromptCache,
  BrowserInput,
  BrowserView,
  ChatTurn,
  ConversationSummary,
  Capabilities,
  Capability,
  PersonCapabilities,
  RoleCapabilities,
  DiagnosticsReport,
  RuntimeHistory,
  AIProfile,
  APIKeyPermissions,
  APIKeyRecord,
  MyDevice,
  DevicePairing,
  BrowseModel,
  ModelStore,
  QualityResults,
  ChatRequest,
  ChatResponse,
  Conversation,
  Swarm,
  ConversationsDeleted,
  FoundModel,
  ModelImportResult,
  CreateAPIKeyResponse,
  CreateConversationRequest,
  DiagnosticsExportResult,
  GenerationRun,
  BenchmarkJob,
  BenchmarkRequest,
  BenchmarkShare,
  BenchmarkWorkload,
  HardwareInventory,
  HealthResponse,
  InstallFromURLRequest,
  LogContent,
  LogEntry,
  Message,
  CameraMotion,
  CameraMoveInput,
  Connector,
  Device,
  CommunityRatings,
  SharedBenchmark,
  EgressRecord,
  JoinToken,
  JoinTokenCreated,
  ComfyUIStatus,
  ComfyUse,
  ComfyWorkflow,
  ComfyWorkflowInputs,
  ExternalServerInfo,
  ModelRating,
  RatingTag,
  AccessRecordPage,
  AccessSettings,
  NothingLeaves,
  PrivacyOverview,
  RunTrace,
  CapabilitySnapshot,
  CacheInfo,
  RunRecordCounts,
  MCPAdded,
  MCPAddRequest,
  MCPGalleryEntry,
  MCPSignIn,
  MCPImportCandidate,
  MCPLogLine,
  MCPBundle,
  PluginDirectory,
  PluginRules,
  MCPParsed,
  MCPPrompt,
  MCPServer,
  MCPShare,
  MCPSpec,
  MCPUpdate,
  PersonalStyle,
  NotificationDestination,
  NotificationDestinationInput,
  NotificationList,
  QuietHours,
  ToolActivityRecord,
  ToolRecord,
  ToolRun,
  Model,
  ModelsFitResponse,
  Node,
  PairingSession,
  Recommendation,
  RunningModelView,
  RuntimeInfo,
  SettingsPatch,
  SettingsView,
  Task,
  Automation,
  AutomationDetail,
  AutomationRunsPage,
  ParsedAutomation,
  AnimalAlerts,
  Dashboard,
  DashboardRange,
  AnimalCamera,
  AutomationInput,
  AutomationPreview,
  AutomationRun,
  UpdateConversationRequest,
  VersionResponse,
  BaseModelChoice,
  ClassifyResult,
  DatasetStats,
  EvalPrompt,
  ExportStatus,
  KnowledgeHit,
  KnowledgeKind,
  KnowledgeRemoteInput,
  KnowledgeSource,
  DataMeaning,
  DataMeaningVersion,
  MaterialUse,
  SpecializedAI,
  SpecializedAIPatch,
  SpecializedAIView,
  TrainingBackend,
  TrainingExample,
  TrainingJob,
  TrainingMaterial,
  TrainingMessage,
  TrainingPlan,
  TrainingPreset,
  SampleFile,
  MemoryCategory,
  MemoryItem,
  LearnedService,
  MemoryLearning,
  WebAPI,
  WebAPIInput,
  WebAPIPatch,
  ToolAccess,
  WebAPISpec,
  Artifact,
  SpeechResult,
  VoiceSettings,
  Feature,
  FeatureId,
  ImageSetup,
  NodeToolProviders,
  FileRef,
  StopChatResponse,
  LiveFigures,
  GPUSetup,
  NewsView,
  UpdatesStatus,
  Dependencies,
  Dependency,
  ChatImportPreview,
  ChatImportResult,
  ChatImports,
  MemoryChange,
  MemorySuggestions,
  ChatMatch,
  ChatShare,
  SharedChatLink,
  FolderList,
  SharedChat,
  BackupStatus,
  BackupInput,
  RestoreInput,
  MoveStatus,
  RestoreStatus,
  ProLicense,
  UnexpectedStop,
  APITLS,
  Principal,
  Person,
  PersonLink,
  ProfilePins,
  TopicActivity,
  TopicPolicy,
  TopicTrial,
  InviteView,
  Role,
  PortalPageView,
  Portal,
  PortalInput,
  PortalVisitorLink,
  PortalConversation,
  PortalMessage,
  Project,
  ProjectChat,
  ProjectChatView,
  ProjectInput,
  ProjectMember,
  Note,
  NotePatch,
  SharedList,
  SharedListItem,
  PrivateItem,
  PrivateItemInput,
  PrivateStatus,
  PortalUsage,
  VoicePersonaInput,
  VoicePersonas,
  ToolPage,
} from '@/types/api'
import type { Upload } from '@/lib/upload'
import { positionForMessage } from '@/lib/deviceLocation'

/** A kind of generated media with its own setup: images or video. */
export type MediaKind = 'images' | 'video'
import { clientKind, hasEventRelay, onRelayedEvent, saveFromDaemon, signInReturnAddress } from '@/lib/desktopBridge'
import { moveStored } from '@/lib/storage'
import { errorText } from '@/lib/errorText'

export { errorText }

/** The service's error envelope: a stable code, its English message, and the values the message needs. */
interface ServiceError {
  code?: string
  message?: string
  details?: Record<string, unknown>
}

/**
 * An error from the service. `message` is the text for its stable code in the
 * App language (multilingual spec §10); `serviceMessage` is the service's own
 * English text, for Diagnostics and logs.
 */
export class ApiError extends Error {
  readonly serviceMessage: string

  constructor(
    public readonly status: number,
    serviceMessage: string,
    public readonly code?: string,
    public readonly details?: Record<string, unknown>,
  ) {
    super(errorText(code, serviceMessage, details))
    this.name = 'ApiError'
    this.serviceMessage = serviceMessage
  }
}

function strField(raw: Record<string, unknown>, snake: string, pascal: string): string {
  const a = raw[snake]
  const b = raw[pascal]
  if (typeof a === 'string' && a) return a
  if (typeof b === 'string' && b) return b
  if (typeof a === 'string') return a
  if (typeof b === 'string') return b
  return ''
}

/** Accepts snake_case (current) or PascalCase (older daemon) pairing payloads. */
export function normalizePairingSession(raw: Record<string, unknown>): PairingSession {
  return {
    id: strField(raw, 'id', 'ID'),
    local_node_id: strField(raw, 'local_node_id', 'LocalNodeID'),
    remote_node_id: strField(raw, 'remote_node_id', 'RemoteNodeID'),
    remote_name: strField(raw, 'remote_name', 'RemoteName'),
    remote_address: strField(raw, 'remote_address', 'RemoteAddr') || undefined,
    code: strField(raw, 'code', 'Code'),
    state: strField(raw, 'state', 'State'),
    created_at: strField(raw, 'created_at', 'CreatedAt'),
    expires_at: strField(raw, 'expires_at', 'ExpiresAt'),
    incoming: Boolean(raw.incoming ?? raw.Incoming),
  }
}

/**
 * The client contract this app is built for (spec §68). Yggdrasil answers a
 * different major version with 426 and says which side to update.
 */
export const CLIENT_CONTRACT = '1.0'
// The name from before the Toskar rename, which every version of the daemon
// accepts and allows in CORS. Toskar-Client-Contract works only with newer
// ones, and the phone and desktop apps can point this UI at an older
// computer (#237).
export const CLIENT_CONTRACT_HEADER = 'Yggdrasil-Client-Contract'

const storedApiKeyName = 'toskar.apiKey'
const storedApiKeyIdName = 'toskar.apiKeyId'
if (typeof window !== 'undefined') {
  moveStored('yggdrasil.apiKey', storedApiKeyName)
  moveStored('yggdrasil.apiKeyId', storedApiKeyIdName)
}

export function storedApiKey(): string {
  if (typeof window === 'undefined') return ''
  return window.localStorage.getItem(storedApiKeyName) ?? ''
}

export function rememberApiKey(secret: string, id?: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(storedApiKeyName, secret)
  if (id) window.localStorage.setItem(storedApiKeyIdName, id)
}

export function forgetApiKey(id?: string) {
  if (typeof window === 'undefined') return
  if (id && window.localStorage.getItem(storedApiKeyIdName) !== id) return
  window.localStorage.removeItem(storedApiKeyName)
  window.localStorage.removeItem(storedApiKeyIdName)
}

/** The chat portal this page is (#205), or '' for the app. */
let portalSlug = ''

/**
 * Makes every request a chat portal's (#205): it names the portal, so the
 * portal's guest cookie counts, and sends no stored key, which would speak
 * for whoever made it instead of the visitor. '' goes back to the app.
 */
export function setPortal(slug: string) {
  portalSlug = slug
  portalSession = ''
}

/** A portal guest's session, when the page is in another website's frame. */
let portalSession = ''

/**
 * Sends a portal guest's session in a header (#205): in another website's
 * frame, browsers hold back the portal's cookie.
 */
export function setPortalSession(token: string) {
  portalSession = token
}

function authHeaders(): Record<string, string> {
  if (portalSlug) return { 'X-Toskar-Portal': portalSlug, ...(portalSession ? { 'X-Toskar-Portal-Session': portalSession } : {}) }
  const key = storedApiKey()
  if (!key) return {}
  return { Authorization: `Bearer ${key}` }
}

export function getApiBase(): string {
  if (typeof window === 'undefined') {
    return ''
  }
  const w = window as YggdrasilWindow
  return w.__TOSKAR_API_BASE__ ?? w.__YGGDRASIL_API_BASE__ ?? ''
}

async function parseJson<T>(response: Response): Promise<T | null> {
  const text = await response.text()
  if (!text) {
    return null
  }
  return JSON.parse(text) as T
}

/** A cancelled request, which callers ignore rather than show. */
function isAbort(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

/** The service could not be reached at all. */
function unreachable(err: unknown): ApiError {
  const detail = err instanceof Error ? err.message : 'network error'
  return new ApiError(
    0,
    `Could not reach the local Toskar service (${detail}). If this is the desktop app, quit and reopen it so the daemon restarts.`,
    'SERVICE_UNREACHABLE',
    { detail },
  )
}

/**
 * A failed response as an ApiError with a code (#588): the service's own,
 * or BAD_RESPONSE when the body isn't the service's JSON error, as from a
 * proxy's error page or an empty 405.
 */
async function responseError(response: Response): Promise<ApiError> {
  const text = await response.text().catch(() => '')
  try {
    const body = JSON.parse(text) as { error?: ServiceError }
    if (body?.error?.code) {
      return new ApiError(response.status, body.error.message ?? '', body.error.code, body.error.details)
    }
  } catch {
    // not JSON: described below
  }
  return badResponse(response.status)
}

function badResponse(status: number): ApiError {
  return new ApiError(status, `The service sent an answer the app couldn't read (HTTP ${status}).`, 'BAD_RESPONSE', { status })
}

/** What a page asked for, or an error when its page or source is gone. */
async function forPage(answer: Promise<unknown>): Promise<unknown> {
  const got = await answer
  if (got === null) throw new Error('not found')
  return got
}

async function request<T>(path: string, init?: RequestInit): Promise<T | null> {
  const url = `${getApiBase()}${path}`

  let response: Response
  try {
    response = await fetch(url, {
      ...init,
      headers: {
        Accept: 'application/json',
        [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT,
        ...authHeaders(),
        ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
        ...init?.headers,
      },
    })
  } catch (err) {
    if (isAbort(err)) throw err
    throw unreachable(err)
  }

  if (response.status === 404) {
    return null
  }

  if (!response.ok) {
    throw await responseError(response)
  }

  if (response.status === 204) {
    return null
  }

  try {
    return await parseJson<T>(response)
  } catch (err) {
    if (isAbort(err)) throw err
    throw badResponse(response.status)
  }
}

/**
 * Sends a GGUF file to be added as a model (#467), reporting how much has
 * gone; an XMLHttpRequest, since fetch can't report an upload's progress.
 */
export function uploadModel(
  file: File,
  onProgress: (sent: number, total: number) => void,
  displayName?: string,
): Promise<ModelImportResult> {
  return new Promise((resolve, reject) => {
    const query = new URLSearchParams({ filename: file.name })
    if (displayName) query.set('display_name', displayName)
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `${getApiBase()}/api/v1/models/import?${query}`)
    xhr.setRequestHeader('Accept', 'application/json')
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')
    xhr.setRequestHeader(CLIENT_CONTRACT_HEADER, CLIENT_CONTRACT)
    for (const [k, v] of Object.entries(authHeaders())) xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => onProgress(e.loaded, e.lengthComputable ? e.total : file.size)
    xhr.onerror = () => reject(new ApiError(0, 'Could not reach the local Toskar service.', 'SERVICE_UNREACHABLE', {}))
    xhr.onload = () => {
      let body: { error?: ServiceError } & Partial<ModelImportResult> = {}
      try {
        body = JSON.parse(xhr.responseText || '{}')
      } catch {
        // Not JSON: the status says what failed.
      }
      if (xhr.status >= 200 && xhr.status < 300) resolve(body as ModelImportResult)
      else if (body.error?.code) reject(new ApiError(xhr.status, body.error.message ?? '', body.error.code, body.error.details))
      else reject(badResponse(xhr.status))
    }
    xhr.send(file)
  })
}

export async function endpointExists(path: string): Promise<boolean> {
  try {
    const response = await fetch(`${getApiBase()}${path}`, {
      method: 'HEAD',
      headers: authHeaders(),
    })
    return response.ok
  } catch {
    return false
  }
}

export interface StreamChatOptions {
  body: ChatRequest
  signal?: AbortSignal
  onToken: (content: string) => void
  onReplace?: (content: string) => void
  onDone?: () => void
  /** The error's text, and its stable code when the service sent one (error_code, contract 1.3). */
  onError?: (message: string, code?: string) => void
}

/** Save a stored file to the user's computer. It is fetched with the same
 * credentials as other API calls, so it works when the API needs a key. */
export async function downloadArtifact(file: Pick<FileRef, 'id' | 'name'>): Promise<void> {
  // The desktop app's web view can't download; its shell saves the file.
  await saveFile(file.name, `/api/v1/artifacts/${file.id}/content`, (response) =>
    response.status === 404 ? new ApiError(404, 'This file is no longer available.', 'FILE_NOT_FOUND') : undefined,
  )
}

/** Saves what path answers as a file named name. */
async function saveFile(name: string, path: string, explain?: (response: Response) => ApiError | undefined): Promise<void> {
  if ((await saveFromDaemon(name, path)) !== null) return
  const response = await fetch(`${getApiBase()}${path}`, { headers: authHeaders() })
  if (!response.ok) throw explain?.(response) ?? (await responseError(response))
  const url = URL.createObjectURL(await response.blob())
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/** A stored file's contents as a URL the page can play or show; revoke it when done. */
export async function artifactObjectUrl(id: string): Promise<string> {
  const response = await fetch(`${getApiBase()}/api/v1/artifacts/${id}/content?inline=1`, { headers: authHeaders() })
  if (!response.ok) {
    throw response.status === 404
      ? new ApiError(404, 'This file is no longer available.', 'FILE_NOT_FOUND')
      : await responseError(response)
  }
  return URL.createObjectURL(await response.blob())
}

/** What a Reolink camera sees now, as a URL the page can show (#1476); revoke it when done. */
export async function cameraPictureUrl(device: string): Promise<string> {
  const response = await fetch(`${getApiBase()}/api/v1/cameras/picture?device=${encodeURIComponent(device)}`, { headers: authHeaders() })
  if (!response.ok) throw await responseError(response)
  return URL.createObjectURL(await response.blob())
}

export async function streamChat({
  body,
  signal,
  onToken,
  onReplace,
  onDone,
  onError,
}: StreamChatOptions): Promise<void> {
  // In the desktop app the reply's text comes from the shell's event relay:
  // on Windows the response below arrives only once it ends, so its tokens
  // would show all at once. The response still says when the reply is done.
  const relayed = hasEventRelay() && Boolean(body.conversation_id)
  if (!relayed) return readChatStream({ body, signal, onToken, onReplace, onDone, onError })
  // The daemon publishes chat.complete after a reply's last token, and the
  // relay keeps their order, so once it arrives every token has.
  let finished = () => {}
  const relayFinished = new Promise<void>((resolve) => {
    finished = resolve
  })
  const stopRelay = onRelayedEvent((json) => {
    let event: { type?: string; payload?: { conversation_id?: string; content?: string; replace?: boolean } }
    try {
      event = JSON.parse(json)
    } catch {
      return
    }
    if (event.payload?.conversation_id !== body.conversation_id) return
    if (event.type === 'chat.token' && event.payload.replace) onReplace?.(event.payload.content ?? '')
    else if (event.type === 'chat.token' && event.payload.content) onToken(event.payload.content)
    if (event.type === 'chat.complete' || event.type === 'chat.stopped') finished()
  })
  let done = false
  try {
    await readChatStream({ body, signal, onToken: () => {}, onDone: () => (done = true), onError })
    if (done) {
      // The response can end before the relay delivers the last tokens.
      await Promise.race([relayFinished, new Promise((resolve) => setTimeout(resolve, relayDrainMs))])
      onDone?.()
    }
  } finally {
    stopRelay()
  }
}

/** The browser's time zone, such as America/Juneau, so answers know the person's date and time. */
export function localTimeZone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
  } catch {
    return undefined
  }
}

/** How long a finished reply waits for the desktop relay to deliver its last tokens. */
const relayDrainMs = 3000

async function readChatStream({
  body,
  signal,
  onToken,
  onReplace,
  onDone,
  onError,
}: StreamChatOptions): Promise<void> {
  const url = `${getApiBase()}/api/v1/chat`
  let response: Response
  try {
    response = await fetch(url, {
      method: 'POST',
      headers: {
        Accept: 'text/event-stream',
        'Content-Type': 'application/json',
        ...authHeaders(),
      },
      // live: the answer as it's written, and what replaces it if that changes (#1006).
      body: JSON.stringify({ time_zone: localTimeZone(), device_location: positionForMessage(), client: clientKind(), ...body, stream: true, live: true }),
      signal,
    })
  } catch (err) {
    if (isAbort(err)) throw err
    throw unreachable(err)
  }

  if (!response.ok) {
    throw await responseError(response)
  }

  const reader = response.body?.getReader()
  if (!reader) {
    throw new ApiError(500, 'Streaming not supported', 'SSE_UNSUPPORTED')
  }

  const decoder = new TextDecoder()
  let buffer = ''
  let currentEvent = 'message'
  // error_code arrives just before error, which carries the text.
  let errorCode: string | undefined

  while (true) {
    let chunk: ReadableStreamReadResult<Uint8Array>
    try {
      chunk = await reader.read()
    } catch (err) {
      if (isAbort(err)) throw err
      throw interrupted()
    }
    const { done, value } = chunk
    if (done) {
      break
    }

    buffer += decoder.decode(value, { stream: true })
    const lines = buffer.split('\n')
    buffer = lines.pop() ?? ''

    for (const line of lines) {
      if (line.startsWith('event:')) {
        currentEvent = line.slice(6).trim()
        continue
      }
      if (!line.startsWith('data:')) {
        continue
      }
      const data = line.slice(5).trim()
      if (currentEvent === 'error_code') {
        try {
          errorCode = (JSON.parse(data) as ServiceError).code
        } catch {
          // an unreadable code: the text in error still says what failed
        }
        continue
      }
      if (currentEvent === 'error') {
        onError?.(data, errorCode)
        return
      }
      if (currentEvent === 'token') {
        try {
          const parsed = JSON.parse(data) as { content?: string }
          if (parsed.content) {
            onToken(parsed.content)
          }
        } catch {
          // ignore malformed token payloads
        }
      }
      if (currentEvent === 'replace') {
        try {
          onReplace?.((JSON.parse(data) as { content?: string }).content ?? '')
        } catch {
          // ignore malformed payloads: the saved answer shows when the reply ends
        }
      }
      if (currentEvent === 'done') {
        onDone?.()
        return
      }
    }
  }

  // The service ends every reply with done or error, so a stream without
  // either was cut off (#588).
  throw interrupted()
}

function interrupted(): ApiError {
  return new ApiError(0, 'The reply stopped before it finished: the connection to the service was lost.', 'REPLY_INTERRUPTED')
}

/** A setup route, on a paired computer when nodeId is set. */
function mediaSetupPath(kind: MediaKind, nodeId?: string): string {
  const path = `/api/v1/${kind}/setup`
  return nodeId ? `${path}?node_id=${encodeURIComponent(nodeId)}` : path
}

/** One way in, as the relay found it from the internet (#546). */
export type ReachWay = {
  address?: string
  ok: boolean
  reason?: 'no_tunnel' | 'not_public' | 'unresolved' | 'refused' | 'timeout' | 'unreachable' | 'tls' | 'wrong_computer' | 'http'
  ms?: number
  /** The HTTP status that answered, for http (#602). */
  status?: number
  /** The other Toskar that answered, for wrong_computer, such as "Toskar on linix-rig". */
  answered?: string
}

/** The last outside check (#546): through the relay, and each direct way in. */
export type ReachCheck = {
  at?: string
  relay?: ReachWay
  direct?: ReachWay[]
  tried?: string
  error?: string
}

/** Access from anywhere on Toskar's relay, as GET /remote-access says (#639). */
export type AnywhereSubscription = {
  state: 'none' | 'pending' | 'active' | 'ended'
  /** stripe when bought here in Settings, app when bought in the Toskar app, grant when the relay's operator granted it. */
  store?: 'stripe' | 'app' | 'grant'
  /** Why it ended early: revoked (moved or refunded) or blocked by the relay (#1256). */
  reason?: 'revoked' | 'blocked'
  expires?: string
  /** Whether Toskar's relay takes new subscriptions now; missing until it's been asked. */
  open?: boolean
  /** The open checkout's page, while pending. */
  checkout?: string
  error?: string
  /** This copy is the Mac App Store's, which sells nothing: the Toskar app on a phone or tablet does (#630). */
  in_app_only?: boolean
  /** The relay it's for when that isn't Toskar's own, such as a developer's (#1266). */
  relay?: string
  /** What the checkout charges for each plan, from billing; missing until billing answers (#1257). */
  prices?: Partial<Record<'monthly' | 'yearly', { amount: number; currency: string }>>
}

/** What a request answers, for one that always has a body. */
async function answered<T>(answer: Promise<T | null>): Promise<T> {
  return (await answer) as T
}

export const api = {
  /** How the API speaks HTTPS on the local network (#213). */
  /** Access from anywhere's setting and what its listener is doing (#456). */
  getRemoteAccess: () =>
    request<{
      enabled: boolean
      port?: number
      address?: string
      listening?: string
      error?: string
      port_mapping?: boolean
      mapped?: string
      mapped_by?: 'pcp' | 'nat-pmp' | 'upnp'
      map_error?: string
      /** Why the router's port doesn't reach the internet (#602); missing when it does or while still asking. */
      map_reason?: 'off' | 'no_gateway' | 'no_answer' | 'refused' | 'port_taken' | 'no_public_address' | 'double_nat' | 'carrier_nat'
      ipv6?: string[]
      reachable?: 'direct' | 'ipv6' | 'manual' | 'relay' | 'none'
      reason?: 'off' | 'not_listening' | 'carrier_nat' | 'no_port'
      relay?: { name: string; state: 'no_token' | 'ended' | 'connecting' | 'connected' | 'error'; error?: string; route?: string }
      check?: ReachCheck
      /** Other Toskars running on this computer (#602). */
      others?: { name: string; pid: number; api_port: number; data_dir: string; version: string; remote?: boolean }[]
      /** Access from anywhere on Toskar's relay as this computer has it (#639); missing with an organization's relay. */
      subscription?: AnywhereSubscription
    }>('/api/v1/remote-access'),

  /** Opens a Stripe checkout for access from anywhere on this computer (#639); answers its page. */
  startSubscriptionCheckout: (plan: 'monthly' | 'yearly') =>
    request<{ url: string }>('/api/v1/remote-access/subscription/checkout', { method: 'POST', body: JSON.stringify({ plan }) }),

  /** Closes the checkout opened here before it's paid (#1257). */
  cancelSubscriptionCheckout: () => request<void>('/api/v1/remote-access/subscription/checkout', { method: 'DELETE' }),

  /** Moves the subscription bought here onto this computer when it's tied to another (#1257). */
  moveSubscriptionHere: () => request<void>('/api/v1/remote-access/subscription/move', { method: 'POST' }),

  /** Stripe's billing page for the subscription bought here (#639). */
  manageSubscription: () => request<{ url: string }>('/api/v1/remote-access/subscription/manage', { method: 'POST' }),

  /** Has the relay reach this computer from the internet now (#546); answers what getRemoteAccess does. */
  checkRemoteAccess: () =>
    request<Awaited<ReturnType<typeof api.getRemoteAccess>>>('/api/v1/remote-access/check', { method: 'POST' }),

  getApiTLS: () => request<APITLS>('/api/v1/tls'),

  /** Who this browser is (#206). */
  getMe: () => request<Principal>('/api/v1/me'),

  /** Save this person's own App language, assistant language (#206), model suggestions (#707), and thinking sound (#1334). */
  setMyPreferences: (patch: Pick<SettingsPatch, 'ui_locale' | 'assistant_language_mode' | 'assistant_language' | 'suggest_models' | 'thinking_sound' | 'notify_task_finish' | 'voice_avatar' | 'voice_fillers'>) =>
    request<SettingsView>('/api/v1/me/preferences', { method: 'PATCH', body: JSON.stringify(patch) }),

  /** Sign this browser in with a username and password. */
  signIn: (username: string, password: string) =>
    request<Principal>('/api/v1/session', { method: 'POST', body: JSON.stringify({ username, password }) }),

  /** Every chat portal, for Admins (#205). */
  listPortals: () => request<Portal[]>('/api/v1/portals'),

  /** Add a chat portal (#205). */
  createPortal: (input: PortalInput) => request<Portal>('/api/v1/portals', { method: 'POST', body: JSON.stringify(input) }),

  /** Change a chat portal; turning it off stops its visitors at once (#205). */
  updatePortal: (id: string, input: PortalInput) =>
    request<Portal>(`/api/v1/portals/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(input) }),

  /** A chat portal's visitors' conversations, for Admins (#205). */
  listPortalConversations: (id: string) => request<PortalConversation[]>(`/api/v1/portals/${encodeURIComponent(id)}/conversations`),

  /** One visitor's conversation in a chat portal, to read (#205). */
  getPortalMessages: (id: string, conversation: string) =>
    request<PortalMessage[]>(`/api/v1/portals/${encodeURIComponent(id)}/conversations/${encodeURIComponent(conversation)}/messages`),

  /** How much a chat portal is used (#205). */
  getPortalUsage: (id: string) => request<PortalUsage>(`/api/v1/portals/${encodeURIComponent(id)}/usage`),

  /** A chat portal's invited visitors (#205). */
  listPortalVisitors: (id: string) => request<Person[]>(`/api/v1/portals/${encodeURIComponent(id)}/visitors`),

  /** Invite someone to a chat portal by name; the answer has their one-time link (#205). */
  invitePortalVisitor: (id: string, name: string) =>
    request<{ person: Person; link: PortalVisitorLink }>(`/api/v1/portals/${encodeURIComponent(id)}/visitors`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),

  /** A new one-time link for an invited visitor (#205). */
  portalVisitorLink: (id: string, visitor: string) =>
    request<PortalVisitorLink>(`/api/v1/portals/${encodeURIComponent(id)}/visitors/${encodeURIComponent(visitor)}/link`, { method: 'POST' }),

  /** Remove an invited visitor; they're signed out at once (#205). */
  removePortalVisitor: (id: string, visitor: string) =>
    request<null>(`/api/v1/portals/${encodeURIComponent(id)}/visitors/${encodeURIComponent(visitor)}`, { method: 'DELETE' }),

  /** Remove a chat portal (#205). */
  deletePortal: (id: string) => request<null>(`/api/v1/portals/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  /** What a chat portal's page shows (#205); null when there's none, or it's off. */
  getPortalPage: (slug: string) => request<PortalPageView>(`/api/v1/portals/${encodeURIComponent(slug)}/page`),

  /** Enter a chat portal as its guest, with its passcode when it has one (#205). */
  enterPortal: (slug: string, passcode = '', invite = '', embed = false) =>
    request<Principal & { session?: string }>(`/api/v1/portals/${encodeURIComponent(slug)}/enter`, {
      method: 'POST',
      body: JSON.stringify({ passcode, invite, embed }),
    }),

  /** Whether sign-in with an OpenID Connect provider is offered, and its name (#206). */
  getOIDC: () => request<{ enabled: boolean; label?: string }>('/api/v1/oidc'),

  /** Sign this browser out. */
  /** What each role may use (#589). */
  getRoleCapabilities: () => request<RoleCapabilities>('/api/v1/roles/capabilities'),
  setRoleCapabilities: (role: Role, caps: Capabilities) =>
    request<Capabilities>(`/api/v1/roles/${role}/capabilities`, { method: 'PUT', body: JSON.stringify(caps) }),
  /** One person's Allows and Blocks (#589); null is as their role's. */
  getPersonCapabilities: (id: string) => request<PersonCapabilities>(`/api/v1/people/${encodeURIComponent(id)}/capabilities`),
  setPersonCapabilities: (id: string, set: Partial<Record<Capability, boolean | null>>) =>
    request<PersonCapabilities>(`/api/v1/people/${encodeURIComponent(id)}/capabilities`, { method: 'PUT', body: JSON.stringify(set) }),
  /** Changes your own password, with your current one, as when an Admin set it (#592). */
  changeMyPassword: (current: string, next: string) =>
    request<Principal>('/api/v1/me/password', { method: 'POST', body: JSON.stringify({ current, new: next }) }),
  /** idle says nobody used this browser for a while (#232). */
  signOut: (idle = false) => request<void>(`/api/v1/session${idle ? '?idle=1' : ''}`, { method: 'DELETE' }),

  /** What a one-time sign-in link is for. */
  peekInvite: (token: string) => request<InviteView>(`/api/v1/invites/${encodeURIComponent(token)}`),

  /** Use a one-time link: choose a username and password (or a new password) and sign in. */
  acceptInvite: (token: string, username: string, password: string) =>
    request<Principal>(`/api/v1/invites/${encodeURIComponent(token)}`, {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  /** Everyone who uses this Toskar (Admins and the Owner). */
  listPeople: () => request<Person[]>('/api/v1/people'),

  /** Add a person; the answer has their one-time invite link. */
  addPerson: (name: string, role: Role) =>
    request<{ person: Person; link: PersonLink }>('/api/v1/people', { method: 'POST', body: JSON.stringify({ name, role }) }),

  /** Rename, change the role of, disable, or enable a person. */
  changePerson: (id: string, change: { name?: string; role?: Role; disabled?: boolean }) =>
    request<Person>(`/api/v1/people/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(change) }),

  /** Pin a person to profiles (#345): a list replaces their role's, [] is any, null is their role's again. */
  setPersonProfiles: (id: string, profiles: string[] | null) =>
    request<Person>(`/api/v1/people/${encodeURIComponent(id)}/profiles`, { method: 'PUT', body: JSON.stringify({ profiles }) }),

  /** The profiles Members and Visitors are kept to (#345). */
  getProfilePins: () => request<ProfilePins>('/api/v1/profile-pins'),

  /** Pin a role to profiles (#345); [] is any profile. */
  setRoleProfiles: (role: 'member' | 'visitor', profiles: string[]) =>
    request<ProfilePins>(`/api/v1/profile-pins/${role}`, { method: 'PUT', body: JSON.stringify({ profiles }) }),

  /** A new one-time link for a person: an invite, or a reset once they have a sign-in. */
  personLink: (id: string) => request<PersonLink>(`/api/v1/people/${encodeURIComponent(id)}/link`, { method: 'POST' }),

  getHealth: (init?: RequestInit) => request<HealthResponse>('/api/v1/health', init),

  getVersion: () => request<VersionResponse>('/api/v1/version'),
  getUpdates: () => request<UpdatesStatus>('/api/v1/updates'),
  /** The programs Toskar installs and keeps up to date (#1564). Admins only. */
  /** Another assistant's chat export, read on the Toskar computer (#1359). */
  previewChatImport: (file: Blob) =>
    request<ChatImportPreview>('/api/v1/imports/chats?preview=true', { method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' } }),
  importChats: (file: Blob, chats: number[], projectId?: string, withProjects?: boolean) => {
    const q = new URLSearchParams({ chats: chats.join(',') })
    if (projectId) q.set('project_id', projectId)
    if (withProjects) q.set('projects', 'true')
    return request<ChatImportResult>(`/api/v1/imports/chats?${q}`, { method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' } })
  },
  getChatImports: () => request<ChatImports>('/api/v1/imports/chats'),
  /** Things the main model would remember from imported chats; nothing is saved (#1578). */
  getImportSuggestions: () => request<MemorySuggestions>('/api/v1/imports/chats/suggestions'),
  startImportSuggestions: () => request<MemorySuggestions>('/api/v1/imports/chats/suggestions', { method: 'POST' }),
  getBackup: () => request<BackupStatus>('/api/v1/backup'),
  setBackup: (input: BackupInput) => request<BackupStatus>('/api/v1/backup', { method: 'PUT', body: JSON.stringify(input) }),
  runBackup: () => request<BackupStatus>('/api/v1/backup/run', { method: 'POST' }),
  /** The backup waiting to be restored at the next start (#1581). */
  getRestoreStatus: () => request<RestoreStatus>('/api/v1/backup/restore'),
  restoreBackup: (input: RestoreInput) =>
    request<RestoreStatus>('/api/v1/backup/restore', { method: 'POST', body: JSON.stringify(input) }),
  cancelRestore: () => request<RestoreStatus>('/api/v1/backup/restore', { method: 'DELETE' }),
  /** Moving Toskar to another computer (#1581). */
  getMove: () => request<MoveStatus>('/api/v1/move'),
  startMove: (from: string, skipModels: boolean) =>
    request<MoveStatus>('/api/v1/move', { method: 'POST', body: JSON.stringify({ from, skip_models: skipModels }) }),
  /** Stops a move to this computer, or takes back the permission for one from it. */
  stopMove: () => request<MoveStatus>('/api/v1/move', { method: 'DELETE' }),
  answerMove: (nodeId: string, allow: boolean) =>
    request<MoveStatus>('/api/v1/move/answer', { method: 'POST', body: JSON.stringify({ node_id: nodeId, allow }) }),
  takeBackMove: () => request<MoveStatus>('/api/v1/move/take-back', { method: 'POST' }),
  /** Deletes the models the new computer copied from this one (#1706). */
  deleteMovedModels: () => request<MoveStatus>('/api/v1/move/models', { method: 'DELETE' }),
  /** Sends a backup file from this browser; restore it by the path it returns. */
  uploadBackup: (file: Blob) =>
    request<{ path: string }>('/api/v1/backup/upload', {
      method: 'POST',
      body: file,
      headers: { 'Content-Type': 'application/octet-stream' },
    }),
  removeImportedChats: () => request<ChatImports>('/api/v1/imports/chats', { method: 'DELETE' }),
  getDependencies: () => request<Dependencies>('/api/v1/dependencies'),
  updateDependency: (id: string) => request<Dependency>(`/api/v1/dependencies/${encodeURIComponent(id)}/update`, { method: 'POST' }),
  setDependencyUpdates: (id: string, updates: 'automatic' | 'off') =>
    request<Dependency>(`/api/v1/dependencies/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ updates }) }),
  /** In an App language other than English, Core's own model translates it; ask again while translation is working (#794). */
  getNews: (language?: string) => request<NewsView>(`/api/v1/news${language && language !== 'en' ? `?language=${encodeURIComponent(language)}` : ''}`),
  getLicense: () => request<ProLicense>('/api/v1/license'),

  getHardware: () => request<HardwareInventory>('/api/v1/hardware'),

  getModels: () => request<Model[]>('/api/v1/models'),

  recommendModels: (purpose: string) =>
    request<Recommendation>(`/api/v1/models/recommend?purpose=${encodeURIComponent(purpose)}`),

  getModelsFit: () => request<ModelsFitResponse[]>('/api/v1/models/fit'),

  getModelStore: () => request<ModelStore>('/api/v1/models/store'),

  getQualityResults: () => request<QualityResults>('/api/v1/models/results'),

  browseModels: (q = '', limit = 24) => {
    const params = new URLSearchParams()
    if (q) params.set('q', q)
    params.set('limit', String(limit))
    return request<BrowseModel[]>(`/api/v1/models/browse?${params}`)
  },

  listRunningModels: () => request<RunningModelView[]>('/api/v1/models/running'),

  /** accept_license: the person accepted the model's license terms, which Core keeps a record of (#593). */
  installModel: (id: string, opts?: { wait?: boolean; node_id?: string; accept_license?: boolean }) => {
    const params = new URLSearchParams()
    if (opts?.wait) params.set('wait', 'true')
    if (opts?.node_id) params.set('node_id', opts.node_id)
    const qs = params.toString()
    const body = {
      ...(opts?.node_id ? { node_id: opts.node_id } : {}),
      ...(opts?.accept_license ? { accept_license: true } : {}),
    }
    return request<{ status: string; model_id: string }>(
      `/api/v1/models/${id}/install${qs ? `?${qs}` : ''}`,
      {
        method: 'POST',
        body: Object.keys(body).length > 0 ? JSON.stringify(body) : undefined,
      },
    )
  },

  installModelFromURL: (body: InstallFromURLRequest) =>
    request<{ status: string; model_id: string }>('/api/v1/models/install-from-url', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  /** Adds a GGUF file on this computer as a model, copied or used in place (#467). */
  importModelPath: (body: { path: string; in_place?: boolean; display_name?: string }) =>
    request<ModelImportResult>('/api/v1/models/import', { method: 'POST', body: JSON.stringify(body) }),

  /** Renames or retags a model added from a file or a link (#467). */
  updateAddedModel: (id: string, body: { display_name?: string; tags?: string[] }) =>
    request<{ model_id: string; display_name: string; tags: string[] }>(`/api/v1/models/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),

  /** Gives an added model its vision projector, a file on this computer (#467). */
  /** Speculative decoding for a model on this computer: auto or off, from its next start (#835). */
  setModelSpeculation: (id: string, speculation: 'auto' | 'off') =>
    request<{ model_id: string; speculation: string }>(`/api/v1/models/${encodeURIComponent(id)}/speculation`, {
      method: 'PUT',
      body: JSON.stringify({ speculation }),
    }),

  /** Keeps a chat model on this computer loaded, or lets it unload again (#966); memory_left_bytes is what the models kept running leave (contract 1.95). */
  setModelAlwaysRunning: (id: string, on: boolean) =>
    request<{ model_id: string; always_running: boolean; memory_left_bytes?: number }>(
      `/api/v1/models/${encodeURIComponent(id)}/always-running`,
      { method: 'PUT', body: JSON.stringify({ always_running: on }) },
    ),

  /** A model's context window on this computer, in tokens, or 0 for Auto; a loaded model reloads with it on its next request (#962). */
  setModelContext: (id: string, contextWindow: number) =>
    request<{ model_id: string; context_window: number }>(`/api/v1/models/${encodeURIComponent(id)}/context`, {
      method: 'PUT',
      body: JSON.stringify({ context_window: contextWindow }),
    }),

  /** How many of a swarm's agents a model on this computer runs at once, 1 to 4; it reloads on its next message (#1135). */
  setModelSlots: (id: string, slots: number) =>
    request<{ model_id: string; slots: number }>(`/api/v1/models/${encodeURIComponent(id)}/slots`, {
      method: 'PUT',
      body: JSON.stringify({ slots }),
    }),

  setModelProjector: (id: string, path: string) =>
    request<{ model_id: string; vision: boolean }>(`/api/v1/models/${encodeURIComponent(id)}/projector`, {
      method: 'PUT',
      body: JSON.stringify({ path }),
    }),

  /** Models other local AI apps already downloaded on this computer (#467). */
  findModelsInOtherApps: () => request<{ models: FoundModel[] }>('/api/v1/models/import/found'),

  /** What a download from a link would bring, without downloading it (#611). */
  previewModelURL: (sourceURL: string) =>
    request<ModelURLPreview>('/api/v1/models/install-from-url/preview', {
      method: 'POST',
      body: JSON.stringify({ source_url: sourceURL }),
    }),

  startModel: (id: string, nodeId?: string) =>
    request<RunningModelView>(`/api/v1/models/${id}/start`, {
      method: 'POST',
      body: JSON.stringify({ node_id: nodeId ?? '' }),
    }),

  stopModel: (id: string, opts?: { instance_id?: string; node_id?: string }) =>
    request<{ ok: boolean }>(`/api/v1/models/${id}/stop`, {
      method: 'POST',
      body: JSON.stringify({
        instance_id: opts?.instance_id ?? '',
        node_id: opts?.node_id ?? '',
      }),
    }),

  deleteModel: (id: string, opts?: { node_id?: string }) => {
    const params = new URLSearchParams()
    if (opts?.node_id) params.set('node_id', opts.node_id)
    const qs = params.toString()
    return request<null>(`/api/v1/models/${id}${qs ? `?${qs}` : ''}`, {
      method: 'DELETE',
      body: opts?.node_id ? JSON.stringify({ node_id: opts.node_id }) : undefined,
    })
  },

  listRuntimes: () => request<RuntimeInfo[]>('/api/v1/runtimes'),

  installRuntime: (id: string) =>
    request<{ status: string; runtime_id: string }>(`/api/v1/runtimes/${id}/install`, {
      method: 'POST',
    }),

  getProfiles: () => request<AIProfile[]>('/api/v1/profiles'),

  createProfile: (profile: Omit<AIProfile, 'id'> & { id?: string }) =>
    request<AIProfile>('/api/v1/profiles', {
      method: 'POST',
      body: JSON.stringify(profile),
    }),

  /** Try one message against a profile's topic controls, or draft ones, without saving (#345). */
  tryTopics: (id: string, message: string, topics?: TopicPolicy) =>
    request<TopicTrial>(`/api/v1/profiles/${encodeURIComponent(id)}/try-topics`, {
      method: 'POST',
      body: JSON.stringify({ message, topics }),
    }),

  /** A profile's off-topic attempts over the last days (#345). */
  getTopicAttempts: (id: string, days = 30) =>
    request<TopicActivity>(`/api/v1/profiles/${encodeURIComponent(id)}/topic-attempts?days=${days}`),

  /** Add an off-topic attempt's message to the profile's example questions (#345). */
  markOnTopic: (id: string, attemptId: string) =>
    request<void>(`/api/v1/profiles/${encodeURIComponent(id)}/topic-attempts/${encodeURIComponent(attemptId)}/on-topic`, {
      method: 'POST',
    }),

  updateProfile: (id: string, profile: Partial<AIProfile> & { roles?: AIProfile['roles'] }) =>
    request<AIProfile>(`/api/v1/profiles/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(profile),
    }),

  deleteProfile: (id: string) =>
    request<null>(`/api/v1/profiles/${id}`, { method: 'DELETE' }),

  /** Puts a built-in profile back to how Yggdrasil ships it. */
  resetProfile: (id: string) => request<AIProfile>(`/api/v1/profiles/${id}/reset`, { method: 'POST' }),

  listTools: () => request<ToolRecord[]>('/api/v1/tools'),
  listToolRuns: async (toolId?: string) =>
    (await request<ToolRun[]>(`/api/v1/tools/runs?limit=20${toolId ? `&tool_id=${encodeURIComponent(toolId)}` : ''}`)) ?? [],
  toolActivity: () => request<ToolActivityRecord[]>('/api/v1/tools/activity'),

  /** Each computer's providers for tools that can run on any paired computer. */
  toolProviders: () => request<NodeToolProviders[]>('/api/v1/tools/providers'),
  setToolEnabled: (id: string, enabled: boolean) =>
    request<{ id: string; enabled: boolean }>(`/api/v1/tools/${encodeURIComponent(id)}/enabled`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),
  testTool: (id: string, args: Record<string, unknown>) =>
    request<Record<string, unknown>>(`/api/v1/tools/${encodeURIComponent(id)}/test`, {
      method: 'POST',
      body: JSON.stringify({ args }),
    }),

  decideTool: (body: {
    request_id: string
    allow: boolean
    allow_session?: boolean
  }) =>
    request<{ status: string }>('/api/v1/tools/decide', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  getNodes: () => request<Node[]>('/api/v1/nodes'),

  refreshNodes: () =>
    request<Node[]>('/api/v1/nodes/refresh', {
      method: 'POST',
      body: '{}',
    }),

  pairNode: async (nodeId: string) => {
    const raw = await request<Record<string, unknown>>('/api/v1/nodes/pair', {
      method: 'POST',
      body: JSON.stringify({ node_id: nodeId }),
    })
    return raw ? normalizePairingSession(raw) : null
  },

  listPairingOffers: async () => {
    const raw = await request<Record<string, unknown>[]>('/api/v1/nodes/pairing/pending')
    return (raw ?? []).map(normalizePairingSession)
  },

  claimPairing: async (nodeId: string, code: string) => {
    const raw = await request<Record<string, unknown>>('/api/v1/nodes/pair/claim', {
      method: 'POST',
      body: JSON.stringify({ node_id: nodeId, code }),
    })
    return raw ? normalizePairingSession(raw) : null
  },

  approvePairing: async (sessionId: string, code?: string) => {
    const raw = await request<Record<string, unknown>>(`/api/v1/nodes/${sessionId}/pair/approve`, {
      method: 'POST',
      body: JSON.stringify({ code: code ?? '' }),
    })
    return raw ? normalizePairingSession(raw) : null
  },

  updateNode: (id: string, patch: { wake_when_needed?: boolean }) =>
    request<Node>(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),

  /** Starts waking a sleeping computer; getNodes says when it's online (#1362). */
  wakeNode: (id: string) => request<null>(`/api/v1/nodes/${encodeURIComponent(id)}/wake`, { method: 'POST' }),

  revokeNode: (id: string) =>
    request<null>(`/api/v1/nodes/${id}/revoke`, { method: 'POST' }),

  listApiKeys: () => request<APIKeyRecord[]>('/api/v1/api-keys'),

  /** A preset sets the key's permissions from the start: ci is chat only, for a CI job (#455). */
  createApiKey: (name: string, preset?: 'ci') =>
    request<CreateAPIKeyResponse>('/api/v1/api-keys', {
      method: 'POST',
      body: JSON.stringify(preset ? { name, preset } : { name }),
    }),

  deleteApiKey: (id: string) =>
    request<null>(`/api/v1/api-keys/${id}`, { method: 'DELETE' }),

  /** Shows a new code a phone connects with; enableLan turns on local network access first. */
  startDevicePairing: (enableLan = false) =>
    request<DevicePairing>('/api/v1/devices/pairing', { method: 'POST', body: JSON.stringify({ enable_lan: enableLan }) }),

  getDevicePairing: () => request<DevicePairing>('/api/v1/devices/pairing'),

  cancelDevicePairing: () => request<null>('/api/v1/devices/pairing', { method: 'DELETE' }),

  /** The devices connected as this person (#206). */
  listMyDevices: () => request<MyDevice[]>('/api/v1/me/devices'),

  /** Disconnect one of this person's devices; it needs a new code to connect again. */
  disconnectMyDevice: (id: string) => request<null>(`/api/v1/me/devices/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  setApiKeyPermissions: (id: string, permissions: APIKeyPermissions) =>
    request<APIKeyRecord>(`/api/v1/api-keys/${id}/permissions`, { method: 'PUT', body: JSON.stringify(permissions) }),

  rotateApiKey: (id: string) =>
    request<CreateAPIKeyResponse>(`/api/v1/api-keys/${id}/rotate`, {
      method: 'POST',
    }),

  getSettings: () => request<SettingsView>('/api/v1/settings'),

  /** Start loading the model a chat would use, without waiting for it (#498, #1472). */
  warmModel: (body: { profile_id?: string; model_id?: string }) =>
    request<{ model_id?: string; status: string }>('/api/v1/models/warm', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  updateSettings: (patch: SettingsPatch) =>
    request<SettingsView>('/api/v1/settings', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  resetApp: (opts?: { delete_models?: boolean }) =>
    request<SettingsView>('/api/v1/settings/reset', {
      method: 'POST',
      body: JSON.stringify({ delete_models: Boolean(opts?.delete_models) }),
    }),

  getConversations: () => request<Conversation[]>('/api/v1/conversations'),
  /** One project's chats, newest first (#1136). */
  getProjectConversations: async (projectId: string) =>
    (await request<Conversation[]>(`/api/v1/conversations?project_id=${encodeURIComponent(projectId)}`)) ?? [],

  /** A swarm's chats: its coordinator's and its agents' (#1135). */
  getSwarmConversations: async (swarmId: string) =>
    (await request<Conversation[]>(`/api/v1/conversations?swarm_id=${encodeURIComponent(swarmId)}`)) ?? [],
  /** The person's swarms, newest first, or one project's (#1135). */
  listSwarms: async (projectId?: string) =>
    (await request<Swarm[]>(`/api/v1/swarms${projectId ? `?project_id=${encodeURIComponent(projectId)}` : ''}`)) ?? [],
  /** One swarm, with its agents and the approvals they wait on (#1135). */
  getSwarm: (id: string) => request<Swarm>(`/api/v1/swarms/${encodeURIComponent(id)}`),

  /** The person's projects, newest activity first (#1136). */
  listProjects: async () => (await request<Project[]>('/api/v1/projects')) ?? [],
  /** One project, or null when there's none with that id. */
  getProject: (id: string) => request<Project>(`/api/v1/projects/${encodeURIComponent(id)}`),
  createProject: (body: ProjectInput & { name: string }) =>
    request<Project>('/api/v1/projects', { method: 'POST', body: JSON.stringify(body) }),
  updateProject: (id: string, body: ProjectInput) =>
    request<Project>(`/api/v1/projects/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  /** Deletes a project with its files and memories; its chats move out of it, or are deleted too. */
  deleteProject: (id: string, opts?: { deleteChats?: boolean }) =>
    request<null>(`/api/v1/projects/${encodeURIComponent(id)}${opts?.deleteChats ? '?chats=delete' : ''}`, { method: 'DELETE' }),
  /** Everyone the person's project can be shared with, and the access each has (#1364). */
  getProjectMembers: async (id: string) =>
    (await request<ProjectMember[]>(`/api/v1/projects/${encodeURIComponent(id)}/members`)) ?? [],
  /** Replaces who the project is shared with. */
  shareProject: (id: string, members: ProjectMember[]) =>
    request<Project>(`/api/v1/projects/${encodeURIComponent(id)}/members`, { method: 'PUT', body: JSON.stringify({ members }) }),
  /** Leaves a project someone shared; the person's chats move out of it. */
  leaveProject: (id: string) => request<null>(`/api/v1/projects/${encodeURIComponent(id)}/members/me`, { method: 'DELETE' }),
  /** Every person's chats in a shared project. */
  getProjectChats: async (id: string) =>
    (await request<ProjectChat[]>(`/api/v1/projects/${encodeURIComponent(id)}/chats`)) ?? [],
  getProjectChat: (id: string, chatId: string) =>
    request<ProjectChatView>(`/api/v1/projects/${encodeURIComponent(id)}/chats/${encodeURIComponent(chatId)}`),
  /** One's own encrypted notes and checklists (#453). They answer PRIVATE_LOCKED until unlocked. */
  getPrivateStatus: () => request<PrivateStatus>('/api/v1/private'),
  startPrivateOver: () => request<PrivateStatus>('/api/v1/private', { method: 'DELETE' }),
  setPrivatePassphrase: (passphrase: string) =>
    request<{ recovery_code: string }>('/api/v1/private/passphrase', { method: 'PUT', body: JSON.stringify({ passphrase }) }),
  removePrivatePassphrase: () => request<PrivateStatus>('/api/v1/private/passphrase', { method: 'DELETE' }),
  unlockPrivate: (passphrase: string) => request<PrivateStatus>('/api/v1/private/unlock', { method: 'POST', body: JSON.stringify({ passphrase }) }),
  lockPrivate: () => request<PrivateStatus>('/api/v1/private/lock', { method: 'POST' }),
  listPrivateItems: async () => (await request<PrivateItem[]>('/api/v1/private/items')) ?? [],
  createPrivateItem: (item: PrivateItemInput) => request<PrivateItem>('/api/v1/private/items', { method: 'POST', body: JSON.stringify(item) }),
  updatePrivateItem: (id: string, item: PrivateItemInput) =>
    request<PrivateItem>(`/api/v1/private/items/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(item) }),
  deletePrivateItems: (ids: string[]) =>
    request<{ deleted: number }>('/api/v1/private/items/delete', { method: 'POST', body: JSON.stringify({ ids }) }),
  /** The person's own notes, newest first; query finds words in them (contract 1.223). */
  listNotes: async (query = '') => (await request<Note[]>(`/api/v1/notes${query ? `?q=${encodeURIComponent(query)}` : ''}`)) ?? [],
  getNote: (id: string) => answered(request<Note>(`/api/v1/notes/${encodeURIComponent(id)}`)),
  createNote: () => answered(request<Note>('/api/v1/notes', { method: 'POST', body: '{}' })),
  updateNote: (id: string, patch: NotePatch) =>
    answered(request<Note>(`/api/v1/notes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) })),
  deleteNote: (id: string) => request<null>(`/api/v1/notes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Gives a note its recording, an uploaded file, and starts writing it out. */
  recordNote: (id: string, artifactId: string) =>
    answered(request<Note>(`/api/v1/notes/${encodeURIComponent(id)}/recording`, { method: 'POST', body: JSON.stringify({ artifact_id: artifactId }) })),
  deleteNoteRecording: (id: string) => answered(request<Note>(`/api/v1/notes/${encodeURIComponent(id)}/recording`, { method: 'DELETE' })),
  summarizeNote: (id: string) => answered(request<Note>(`/api/v1/notes/${encodeURIComponent(id)}/summarize`, { method: 'POST' })),
  /** Starts a chat that has read the note. */
  chatAboutNote: (id: string) => answered(request<Conversation>(`/api/v1/notes/${encodeURIComponent(id)}/chat`, { method: 'POST' })),
  /** The lists every Member shares, such as the shopping list (#1364). */
  listSharedLists: async () => (await request<SharedList[]>('/api/v1/lists')) ?? [],
  createSharedList: (name: string) => request<SharedList>('/api/v1/lists', { method: 'POST', body: JSON.stringify({ name }) }),
  deleteSharedList: (id: string) => request<null>(`/api/v1/lists/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  addToSharedList: (id: string, text: string) =>
    request<SharedListItem>(`/api/v1/lists/${encodeURIComponent(id)}/items`, { method: 'POST', body: JSON.stringify({ text }) }),
  /** Rewords an item, checks it off, or puts it back. */
  updateSharedListItem: (id: string, itemId: string, patch: { text?: string; done?: boolean }) =>
    request<SharedListItem>(`/api/v1/lists/${encodeURIComponent(id)}/items/${encodeURIComponent(itemId)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  removeFromSharedList: (id: string, itemId: string) =>
    request<null>(`/api/v1/lists/${encodeURIComponent(id)}/items/${encodeURIComponent(itemId)}`, { method: 'DELETE' }),
  removeDoneFromSharedList: (id: string) => request<null>(`/api/v1/lists/${encodeURIComponent(id)}/done`, { method: 'DELETE' }),
  /** Adds a file to a project's knowledge, replacing one with the same name. */
  addProjectFile: (id: string, upload: Upload) =>
    request<Project>(`/api/v1/projects/${encodeURIComponent(id)}/files`, {
      method: 'POST',
      body: JSON.stringify({ filename: upload.filename, text: upload.text, content_base64: upload.contentBase64 }),
    }),
  removeProjectFile: (id: string, name: string) =>
    request<null>(`/api/v1/projects/${encodeURIComponent(id)}/files/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  createConversation: (body: CreateConversationRequest) =>
    request<Conversation>('/api/v1/conversations', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  /** A chat's auto-compact summary, or null before it's compacted (#342). */
  // A Core from before contract 1.86 can't say, so nothing shows as running.
  getChatTurn: async (id: string): Promise<ChatTurn> => {
    try {
      return (await request<ChatTurn>(`/api/v1/conversations/${encodeURIComponent(id)}/turn`)) ?? { running: false }
    } catch {
      return { running: false }
    }
  },

  /** What the chat's browser shows; with after, once there's something newer (#1370). */
  browserView: (id: string, after: number, signal?: AbortSignal) =>
    request<BrowserView>(`/api/v1/conversations/${encodeURIComponent(id)}/browser?after=${after}`, { signal }),
  takeOverBrowser: (id: string) =>
    request<BrowserView>(`/api/v1/conversations/${encodeURIComponent(id)}/browser/take-over`, { method: 'POST' }),
  handBackBrowser: (id: string, done: boolean) =>
    request<BrowserView>(`/api/v1/conversations/${encodeURIComponent(id)}/browser/hand-back`, {
      method: 'POST',
      body: JSON.stringify({ done }),
    }),
  browserInput: (id: string, events: BrowserInput[]) =>
    request<null>(`/api/v1/conversations/${encodeURIComponent(id)}/browser/input`, { method: 'POST', body: JSON.stringify({ events }) }),
  closeBrowser: (id: string) => request<null>(`/api/v1/conversations/${encodeURIComponent(id)}/browser`, { method: 'DELETE' }),

  /** A page a tool answered with, to show in a frame (#587). */
  toolPage: (id: string, page: string) =>
    request<ToolPage>(`/api/v1/conversations/${encodeURIComponent(id)}/pages/${encodeURIComponent(page)}`),
  /** Runs one of the page's own source's tools for it; waits while the person decides. */
  callPageTool: (id: string, page: string, name: string, args: Record<string, unknown>, signal?: AbortSignal) =>
    forPage(
      request<unknown>(`/api/v1/conversations/${encodeURIComponent(id)}/pages/${encodeURIComponent(page)}/call`, {
        method: 'POST',
        body: JSON.stringify({ name, arguments: args }),
        signal,
      }),
    ),
  readPageResource: (id: string, page: string, uri: string, signal?: AbortSignal) =>
    forPage(
      request<unknown>(`/api/v1/conversations/${encodeURIComponent(id)}/pages/${encodeURIComponent(page)}/resource`, {
        method: 'POST',
        body: JSON.stringify({ uri }),
        signal,
      }),
    ),

  getConversationSummary: async (id: string): Promise<ConversationSummary | null> => {
    try {
      const sum = await request<ConversationSummary>(`/api/v1/conversations/${encodeURIComponent(id)}/summary`)
      // An older service answers something else for a route it doesn't know.
      return sum && typeof sum.summary === 'string' ? sum : null
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) return null
      throw err
    }
  },
  /** Corrects a chat's summary; later summaries keep the correction. */
  editConversationSummary: (id: string, summary: string) =>
    request<ConversationSummary>(`/api/v1/conversations/${encodeURIComponent(id)}/summary`, {
      method: 'PUT',
      body: JSON.stringify({ summary }),
    }),
  /** Compacts a chat now, whatever its size. */
  compactConversation: (id: string) =>
    request<ConversationSummary>(`/api/v1/conversations/${encodeURIComponent(id)}/compact`, { method: 'POST' }),
  /** A new chat that begins with this chat's summary. */
  conversationFromSummary: (id: string) =>
    request<Conversation>(`/api/v1/conversations/${encodeURIComponent(id)}/from-summary`, { method: 'POST' }),
  updateConversation: (id: string, body: UpdateConversationRequest) =>
    request<Conversation>(`/api/v1/conversations/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),

  deleteConversation: (id: string) =>
    request<null>(`/api/v1/conversations/${id}`, {
      method: 'DELETE',
    }),

  /**
   * Deletes several chats at once (#452). keepalive lets it finish while
   * the page closes, for a delete still waiting on its Undo.
   */
  deleteConversations: (ids: string[], opts?: { keepalive?: boolean }) =>
    request<ConversationsDeleted>('/api/v1/conversations/delete', {
      method: 'POST',
      body: JSON.stringify({ ids }),
      keepalive: opts?.keepalive,
    }),

  listFolders: (path: string) => request<FolderList>(`/api/v1/folders${path ? `?path=${encodeURIComponent(path)}` : ''}`),
  getChatShare: (id: string) => request<ChatShare>(`/api/v1/conversations/${id}/share`),
  /** Share a chat, or change how many days its link lasts from now; 0 is until it's switched off. */
  shareChat: (id: string, days: number) =>
    request<ChatShare>(`/api/v1/conversations/${id}/share`, { method: 'POST', body: JSON.stringify({ days }) }),
  getSharedChats: () => request<SharedChatLink[]>('/api/v1/shared'),
  stopSharingChat: (id: string) => request<null>(`/api/v1/conversations/${id}/share`, { method: 'DELETE' }),
  getSharedChat: (token: string) => request<SharedChat>(`/api/v1/shared/${encodeURIComponent(token)}`),
  searchConversations: (q: string) => request<ChatMatch[]>(`/api/v1/conversations/search?q=${encodeURIComponent(q)}`),

  getMessages: (conversationId: string) =>
    request<Message[]>(`/api/v1/conversations/${conversationId}/messages`),

  /** Show a version of its point in a chat, with what followed it; returns the chat as shown (#447). */
  showMessageVersion: (conversationId: string, messageId: string) =>
    request<Message[]>(`/api/v1/conversations/${conversationId}/messages/${encodeURIComponent(messageId)}/shown`, {
      method: 'PUT',
    }),

  sendChat: (body: ChatRequest) =>
    request<ChatResponse>('/api/v1/chat', {
      method: 'POST',
      body: JSON.stringify({ time_zone: localTimeZone(), device_location: positionForMessage(), client: clientKind(), ...body, stream: false }),
    }),

  listLogs: () => request<LogEntry[]>('/api/v1/logs'),

  getPerformance: (opts?: { sort?: string; order?: 'asc' | 'desc'; limit?: number }) => {
    const params = new URLSearchParams()
    if (opts?.sort) params.set('sort', opts.sort)
    if (opts?.order) params.set('order', opts.order)
    if (opts?.limit) params.set('limit', String(opts.limit))
    const qs = params.toString()
    return request<GenerationRun[]>(`/api/v1/performance${qs ? `?${qs}` : ''}`)
  },

  listTasks: () => request<Task[]>('/api/v1/tasks'),

  listAutomations: () => request<Automation[]>('/api/v1/automations'),

  getAutomation: (id: string) => request<AutomationDetail>(`/api/v1/automations/${id}`),

  /** Runs older than the run before, newest first. */
  listAutomationRuns: (id: string, before: string) =>
    request<AutomationRunsPage>(`/api/v1/automations/${id}/runs?before=${encodeURIComponent(before)}`),

  /** Removes an automation's finished runs, and with files, the pictures they took (#1335). */
  clearAutomationRuns: (id: string, files: boolean) =>
    request<{ runs: number; files: number }>(`/api/v1/automations/${id}/runs${files ? '?files=true' : ''}`, { method: 'DELETE' }),

  /** Removes one finished run (#1335). */
  deleteAutomationRun: (id: string, runId: string) =>
    request<void>(`/api/v1/automations/${id}/runs/${runId}`, { method: 'DELETE' }),

  /** Makes a webhook trigger's new link; its token is shown only now (#204). */
  makeAutomationHook: (id: string) => request<{ token: string; path: string }>(`/api/v1/automations/${id}/hook`, { method: 'POST' }),

  /** Opens a run's result in a chat to reply to: the one it was posted to, or a new one (#204). */
  continueAutomationRun: (id: string, runId: string) =>
    request<{ conversation_id: string }>(`/api/v1/automations/${id}/runs/${runId}/chat`, { method: 'POST' }),

  /** Reads a request such as "every morning at 8, tell me if the price is below $500" on the computer. */
  parseAutomation: (text: string, timeZone: string, language: string) =>
    request<ParsedAutomation>('/api/v1/automations/parse', {
      method: 'POST',
      body: JSON.stringify({ text, time_zone: timeZone, language }),
    }),

  /** What Toskar did over a range of days (#344). Admin only. */
  getDashboard: (range: DashboardRange) => request<Dashboard>(`/api/v1/dashboard?range=${range}`),

  /** The cameras that can tell about animals (#1508). Admin only. */
  getAnimalAlerts: () => request<AnimalAlerts>('/api/v1/animal-alerts'),

  setAnimalAlert: (body: Pick<AnimalCamera, 'connector' | 'device' | 'enabled'> & { animals?: string[] }) =>
    request<AnimalAlerts>('/api/v1/animal-alerts', { method: 'PUT', body: JSON.stringify(body) }),

  previewAutomation: (body: AutomationInput) =>
    request<AutomationPreview>('/api/v1/automations/preview', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  createAutomation: (body: AutomationInput) =>
    request<Automation>('/api/v1/automations', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  updateAutomation: (id: string, body: Partial<AutomationInput>) =>
    request<Automation>(`/api/v1/automations/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),

  deleteAutomation: (id: string) =>
    request<null>(`/api/v1/automations/${id}`, { method: 'DELETE' }),

  runAutomation: (id: string) =>
    request<AutomationRun>(`/api/v1/automations/${id}/run`, { method: 'POST' }),

  pauseAutomation: (id: string) =>
    request<Automation>(`/api/v1/automations/${id}/pause`, { method: 'POST' }),

  resumeAutomation: (id: string) =>
    request<Automation>(`/api/v1/automations/${id}/resume`, { method: 'POST' }),

  listBenchmarkWorkloads: () =>
    request<BenchmarkWorkload[]>('/api/v1/benchmarks/workloads'),

  listBenchmarks: () => request<BenchmarkJob[]>('/api/v1/benchmarks'),

  startBenchmark: (body: BenchmarkRequest) =>
    request<BenchmarkJob>('/api/v1/benchmarks', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  getBenchmark: (id: string) => request<BenchmarkJob>(`/api/v1/benchmarks/${id}`),

  cancelBenchmark: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/benchmarks/${id}/cancel`, { method: 'POST' }),

  getBenchmarkShare: (id: string) => request<BenchmarkShare[]>(`/api/v1/benchmarks/${encodeURIComponent(id)}/share`),

  shareBenchmark: (id: string) =>
    request<BenchmarkShare[]>(`/api/v1/benchmarks/${encodeURIComponent(id)}/share`, { method: 'POST', body: '{}' }),

  listSharedBenchmarks: () => request<SharedBenchmark[]>('/api/v1/benchmarks/shared'),

  withdrawBenchmarks: (modelId: string) =>
    request<void>(`/api/v1/benchmarks/shared/${encodeURIComponent(modelId)}`, { method: 'DELETE' }),

  getLog: (name: string, tailBytes = 262144) =>
    request<LogContent>(
      `/api/v1/logs/${encodeURIComponent(name)}?tail_bytes=${tailBytes}`,
    ),

  listMemory: () => request<{ memories: MemoryItem[]; everyone?: MemoryItem[]; categories: MemoryCategory[] }>('/api/v1/memory'),

  /** everyone saves it for every Member's chats; Admins only (#1364). */
  addMemory: (content: string, category?: MemoryCategory, everyone?: boolean) =>
    request<MemoryItem>('/api/v1/memory', { method: 'POST', body: JSON.stringify({ content, category, everyone: everyone || undefined }) }),

  updateMemory: (
    id: string,
    /** project_id '' moves a project's memory to personal memory; one already there is kept and returned instead. */
    body: { content?: string; category?: MemoryCategory; enabled?: boolean; local_only?: boolean; project_id?: ''; everyone?: boolean },
  ) =>
    request<MemoryItem>(`/api/v1/memory/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  deleteMemory: (id: string) => request<null>(`/api/v1/memory/${id}`, { method: 'DELETE' }),

  // Learn from conversations (#1371): the person's switch and what was learned.
  getMemoryLearning: () => request<MemoryLearning>('/api/v1/memory/learning'),
  setMemoryLearning: (enabled: boolean) =>
    request<MemoryLearning>('/api/v1/memory/learning', { method: 'PUT', body: JSON.stringify({ enabled }) }),
  /** Which connected services the person uses for what (#192). */
  getLearnedServices: () => request<{ services: LearnedService[] }>('/api/v1/memory/services'),
  forgetLearnedServices: (service?: string) =>
    request<null>(`/api/v1/memory/services${service ? `/${encodeURIComponent(service)}` : ''}`, { method: 'DELETE' }),
  undoMemoryChange: (id: string) => request<null>(`/api/v1/memory/changes/${id}/undo`, { method: 'POST' }),
  /** A suggested change to a memory the person saved (#1589). */
  acceptMemoryChange: (id: string) => request<MemoryChange>(`/api/v1/memory/changes/${id}/accept`, { method: 'POST' }),
  dismissMemoryChange: (id: string) => request<null>(`/api/v1/memory/changes/${id}/dismiss`, { method: 'POST' }),
  restoreMemory: (before: string) =>
    request<{ undone: number }>('/api/v1/memory/restore', { method: 'POST', body: JSON.stringify({ before }) }),

  /** Upload a file to attach to a chat message. */
  uploadArtifact: (upload: Upload, conversationId?: string) =>
    request<Artifact>('/api/v1/artifacts', {
      method: 'POST',
      body: JSON.stringify({
        name: upload.filename,
        text: upload.text,
        content_base64: upload.contentBase64,
        conversation_id: conversationId,
      }),
    }),

  /** Read text aloud on this computer; the audio is kept as a file in the chat. */
  readAloud: (text: string, conversationId?: string) =>
    request<SpeechResult>('/api/v1/speech', {
      method: 'POST',
      body: JSON.stringify({ text, conversation_id: conversationId }),
    }),

  /** The Voice settings: Kitten TTS 2 mini's install and each language's voice (#1304). Admins only. */
  getVoiceSettings: () => request<VoiceSettings>('/api/v1/speech/voices'),

  /** Choose the voice a language is read aloud in; empty goes back to automatic. */
  setSpeechVoice: (language: string, voice: string) =>
    request<VoiceSettings>(`/api/v1/speech/voices/${encodeURIComponent(language)}`, {
      method: 'PUT',
      body: JSON.stringify({ voice }),
    }),

  /** Start installing Kitten TTS 2 mini in the background. */
  /** Each feature and what it still needs on this computer (#1355). */
  listFeatures: () => request<Feature[]>('/api/v1/features'),

  /** Starts installing everything a feature still needs, in one step (#1355). */
  setUpFeature: (id: FeatureId) => request<Feature>(`/api/v1/features/${id}/setup`, { method: 'POST' }),

  installKitten: () => request<VoiceSettings>('/api/v1/speech/kitten', { method: 'POST' }),

  /** Remove Kitten TTS 2 mini. */
  removeKitten: () => request<VoiceSettings>('/api/v1/speech/kitten', { method: 'DELETE' }),

  /** Start installing voice cloning in the background (#1319). */
  installCloning: () => request<VoiceSettings>('/api/v1/speech/cloning', { method: 'POST' }),

  /** Remove voice cloning; the voices made are kept. */
  removeCloning: () => request<VoiceSettings>('/api/v1/speech/cloning', { method: 'DELETE' }),

  /** Make a voice from a recording: audio is a 16-bit WAV, as base64. */
  addClonedVoice: (name: string, audio: string) =>
    request<VoiceSettings>('/api/v1/speech/cloned-voices', { method: 'POST', body: JSON.stringify({ name, audio }) }),

  /** Delete a voice made from a recording. */
  removeClonedVoice: (id: string) =>
    request<VoiceSettings>(`/api/v1/speech/cloned-voices/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  /** The voice personas, and the one the caller picked (#1319). */
  getVoicePersonas: () => request<VoicePersonas>('/api/v1/voice/personas'),

  /** Pick the persona the caller is read aloud in; empty is each language's own voice. */
  pickVoicePersona: (id: string) => request<VoicePersonas>('/api/v1/voice/persona', { method: 'PUT', body: JSON.stringify({ id }) }),

  /** Make a voice persona. Admins only. */
  createVoicePersona: (p: VoicePersonaInput) => request<VoicePersonas>('/api/v1/voice/personas', { method: 'POST', body: JSON.stringify(p) }),

  /** Change a voice persona. Admins only. */
  updateVoicePersona: (id: string, p: VoicePersonaInput) =>
    request<VoicePersonas>(`/api/v1/voice/personas/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(p) }),

  /** Delete a voice persona. Admins only. */
  deleteVoicePersona: (id: string) => request<VoicePersonas>(`/api/v1/voice/personas/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  /** This person's own thinking sound as WAV, or null when they have none (#1484). */
  getOwnThinkingSound: async (): Promise<ArrayBuffer | null> => {
    let res: Response
    try {
      res = await fetch(`${getApiBase()}/api/v1/me/thinking-sound`, { headers: { [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT, ...authHeaders() } })
    } catch (err) {
      throw unreachable(err)
    }
    if (res.status === 404) return null
    if (!res.ok) throw await responseError(res)
    return res.arrayBuffer()
  },

  /** Keep a WAV recording as this person's own thinking sound; Toskar makes it short and soft (#1484). */
  setOwnThinkingSound: async (wav: Blob): Promise<void> => {
    let res: Response
    try {
      res = await fetch(`${getApiBase()}/api/v1/me/thinking-sound`, {
        method: 'PUT',
        headers: { 'Content-Type': 'audio/wav', [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT, ...authHeaders() },
        body: wav,
      })
    } catch (err) {
      throw unreachable(err)
    }
    if (!res.ok) throw await responseError(res)
  },

  /** Go back to the built-in thinking bubbles (#1484). */
  forgetOwnThinkingSound: () => request<void>('/api/v1/me/thinking-sound', { method: 'DELETE' }),

  /** This person's own voice chat avatar as cleaned SVG text, or null when they have none (#1477). */
  getOwnAvatar: async (): Promise<string | null> => {
    let res: Response
    try {
      res = await fetch(`${getApiBase()}/api/v1/me/avatar`, { headers: { [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT, ...authHeaders() } })
    } catch (err) {
      throw unreachable(err)
    }
    if (res.status === 404) return null
    if (!res.ok) throw await responseError(res)
    return res.text()
  },

  /** Keep an SVG as this person's own avatar; Toskar cleans it and says how many parts it left out (#1477). */
  setOwnAvatar: async (svg: Blob): Promise<{ removed: number }> => {
    let res: Response
    try {
      res = await fetch(`${getApiBase()}/api/v1/me/avatar`, {
        method: 'PUT',
        headers: { 'Content-Type': 'image/svg+xml', [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT, ...authHeaders() },
        body: svg,
      })
    } catch (err) {
      throw unreachable(err)
    }
    if (!res.ok) throw await responseError(res)
    return res.json() as Promise<{ removed: number }>
  },

  /** Remove this person's own avatar; voice chat goes back to Ratatoskr (#1477). */
  forgetOwnAvatar: () => request<void>('/api/v1/me/avatar', { method: 'DELETE' }),

  /** A little text read aloud in the computer's voice, as a WAV file, to preview a voice (#795). */
  /** speed is how fast to read, 0.5 to 2, such as to preview a voice persona (#1319); omitted is normal. */
  previewVoice: async (text: string, voice: string, language: string, speed?: number): Promise<Blob> => {
    let res: Response
    try {
      res = await fetch(`${getApiBase()}/api/v1/speech/say`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT, ...authHeaders() },
        body: JSON.stringify({ text, voice, language, ...(speed ? { speed } : {}) }),
      })
    } catch (err) {
      throw unreachable(err)
    }
    if (!res.ok) throw await responseError(res)
    return res.blob()
  },

  /** What image (images) or video generation has installed, and any setup in progress; on a paired computer with nodeId (#153). */
  getMediaSetup: (kind: MediaKind, nodeId?: string) => request<ImageSetup>(mediaSetupPath(kind, nodeId)),

  /** Install stable-diffusion.cpp and a model of that kind in the background, here or on a paired computer. */
  /** acceptLicense confirms the person's license covers a model behind one (#551); acceptTight agrees to a model that would be slow or near the limit here (#550). */
  startMediaSetup: (kind: MediaKind, modelId: string, nodeId?: string, opts?: { acceptLicense?: boolean; acceptTight?: boolean }) =>
    request<ImageSetup>(mediaSetupPath(kind, nodeId), {
      method: 'POST',
      body: JSON.stringify({
        model_id: modelId,
        ...(opts?.acceptLicense ? { accept_license: true } : {}),
        ...(opts?.acceptTight ? { accept_tight: true } : {}),
      }),
    }),

  /** Stop the setup; what was downloaded is kept. */
  cancelMediaSetup: (kind: MediaKind, nodeId?: string) => request<ImageSetup>(mediaSetupPath(kind, nodeId), { method: 'DELETE' }),

  /** Switch stable-diffusion.cpp to its CPU build, or back to its GPU build; images and video share it (#154). */
  useMediaBuild: (kind: MediaKind, build: 'gpu' | 'cpu') =>
    request<ImageSetup>(`/api/v1/${kind}/setup/build`, { method: 'POST', body: JSON.stringify({ build }) }),

  /** Delete an installed model of that kind. */
  removeMediaModel: (kind: MediaKind, id: string) => request<ImageSetup>(`/api/v1/${kind}/models/${id}`, { method: 'DELETE' }),

  /** What image generation has installed, and any setup in progress. */
  getImageSetup: () => request<ImageSetup>('/api/v1/images/setup'),

  /** Install stable-diffusion.cpp and an image model in the background. */
  startImageSetup: (modelId: string) =>
    request<ImageSetup>('/api/v1/images/setup', { method: 'POST', body: JSON.stringify({ model_id: modelId }) }),

  /** Stop the image setup; what was downloaded is kept. */
  cancelImageSetup: () => request<ImageSetup>('/api/v1/images/setup', { method: 'DELETE' }),

  /** Delete an installed image model. */
  removeImageModel: (id: string) => request<ImageSetup>(`/api/v1/images/models/${id}`, { method: 'DELETE' }),

  /** Stop a conversation's running turn on the computer running it; what was written is kept. */
  stopChat: (conversationId: string) =>
    request<StopChatResponse>('/api/v1/chat/stop', { method: 'POST', body: JSON.stringify({ conversation_id: conversationId }) }),

  getPersonalStyle: async () => (await request<PersonalStyle>('/api/v1/personalization')) ?? {},

  setPersonalStyle: (style: PersonalStyle) =>
    request<PersonalStyle>('/api/v1/personalization', { method: 'PUT', body: JSON.stringify(style) }),

  listCaches: async () => (await request<CacheInfo[]>('/api/v1/caches')) ?? [],

  clearCache: (name: string) => request<null>(`/api/v1/caches/${encodeURIComponent(name)}/clear`, { method: 'POST' }),

  getCapabilities: () => request<CapabilitySnapshot>('/api/v1/capabilities'),

  getRun: (id: string) => request<RunTrace>(`/api/v1/runs/${encodeURIComponent(id)}`),

  listEgress: async (conversationId?: string) =>
    (await request<EgressRecord[]>(`/api/v1/egress${conversationId ? `?conversation_id=${encodeURIComponent(conversationId)}` : ''}`)) ?? [],

  getPrivacy: () => request<PrivacyOverview>('/api/v1/privacy'),

  /** Who did what (#232), newest first; before is the last page's next. */
  getAccessRecord: (action = '', before = 0) => {
    const q = new URLSearchParams({ limit: '50' })
    if (action) q.set('action', action)
    if (before) q.set('before', String(before))
    return request<AccessRecordPage>(`/api/v1/access-record?${q}`)
  },

  setAccessRecord: (on: boolean, keepDays: number) =>
    request<AccessSettings>('/api/v1/access-record', { method: 'PUT', body: JSON.stringify({ on, keep_days: keepDays }) }),

  downloadAccessRecord: (action = '') => saveFile('access-record.csv', `/api/v1/access-record?format=csv${action ? `&action=${encodeURIComponent(action)}` : ''}`),

  setNothingLeaves: (on: boolean, allowed: string[]) =>
    request<NothingLeaves>('/api/v1/privacy/nothing-leaves', { method: 'PUT', body: JSON.stringify({ on, allowed }) }),

  setRunRetention: (days: number) =>
    request<PrivacyOverview>('/api/v1/privacy', { method: 'PUT', body: JSON.stringify({ retention_days: days }) }),

  /** Makes a one-time join token for adding a computer (#40); the token is in the answer only. */
  createJoinToken: (ttlMinutes?: number) =>
    request<JoinTokenCreated>('/api/v1/join-tokens', { method: 'POST', body: JSON.stringify(ttlMinutes ? { ttl_minutes: ttlMinutes } : {}) }),

  getComfyUI: () => request<ComfyUIStatus>('/api/v1/comfyui'),

  setComfyUI: (body: { base_url: string; token?: string; clear_token?: boolean }) =>
    request<ComfyUIStatus>('/api/v1/comfyui', { method: 'PUT', body: JSON.stringify(body) }),

  listComfyWorkflows: async () => (await request<{ workflows: ComfyWorkflow[] }>('/api/v1/comfyui/workflows'))?.workflows ?? [],

  detectComfyWorkflow: (graph: unknown) =>
    request<ComfyWorkflowInputs>('/api/v1/comfyui/workflows/detect', { method: 'POST', body: JSON.stringify({ graph }) }),

  saveComfyWorkflow: (body: { name: string; description?: string; graph: unknown; inputs?: ComfyWorkflowInputs }) =>
    request<ComfyWorkflow>('/api/v1/comfyui/workflows', { method: 'POST', body: JSON.stringify(body) }),

  /** What a workflow is used for: new pictures, new clips, or only by name. */
  useComfyWorkflow: (name: string, use: ComfyUse) =>
    request<ComfyWorkflow>(`/api/v1/comfyui/workflows/${encodeURIComponent(name)}`, { method: 'PATCH', body: JSON.stringify({ use_for: use }) }),

  deleteComfyWorkflow: (name: string) => request<null>(`/api/v1/comfyui/workflows/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  getExternalServer: () => request<ExternalServerInfo>('/api/v1/external-server'),

  setExternalServer: (body: { base_url: string; api_key?: string; clear_key?: boolean }) =>
    request<ExternalServerInfo>('/api/v1/external-server', { method: 'PUT', body: JSON.stringify(body) }),

  listJoinTokens: async () => (await request<JoinToken[]>('/api/v1/join-tokens')) ?? [],

  revokeJoinToken: (id: string) => request<JoinToken>(`/api/v1/join-tokens/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  getModelRating: (id: string) => request<ModelRating>(`/api/v1/models/${encodeURIComponent(id)}/rating`),

  /** Saves a rating; share sends it to the community, false keeps it here and withdraws it if it was shared. */
  putModelRating: (id: string, body: { stars: number; tags: RatingTag[]; share: boolean; observations?: boolean; language?: string }) =>
    request<ModelRating>(`/api/v1/models/${encodeURIComponent(id)}/rating`, { method: 'PUT', body: JSON.stringify(body) }),

  deleteModelRating: (id: string) => request<null>(`/api/v1/models/${encodeURIComponent(id)}/rating`, { method: 'DELETE' }),

  dismissModelRating: (id: string) => request<null>(`/api/v1/models/${encodeURIComponent(id)}/rating/dismiss`, { method: 'POST' }),

  getCommunityRatings: () => request<CommunityRatings>('/api/v1/ratings/community'),

  deleteRunRecords: () => request<RunRecordCounts>('/api/v1/privacy/delete-runs', { method: 'POST' }),

  listMCPServers: async () => (await request<MCPServer[]>('/api/v1/mcp/servers')) ?? [],

  /** Checks the source connects and lists its tools, then stores it. The first start of a local one can take a minute. */
  addMCPServer: async (body: MCPAddRequest) => {
    const added = await request<MCPAdded>('/api/v1/mcp/servers', {
      method: 'POST',
      body: JSON.stringify({ redirect_base: await signInReturnAddress(), ...body }),
    })
    if (!added) throw new ApiError(404, 'That gallery entry or app setting was not found.', 'TOOL_SOURCE_ENTRY_NOT_FOUND')
    return added
  },

  updateMCPServer: (id: string, update: MCPUpdate) =>
    request<MCPServer>(`/api/v1/mcp/servers/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(update) }),

  /** Changes how a source is reached, then checks it. Blank secret values keep the stored ones. */
  replaceMCPServer: (id: string, spec: MCPSpec, values?: Record<string, string>) =>
    request<MCPServer>(`/api/v1/mcp/servers/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify({ spec, values }) }),

  removeMCPServer: (id: string) => request<null>(`/api/v1/mcp/servers/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  checkMCPServer: (id: string) =>
    request<MCPServer>(`/api/v1/mcp/servers/${encodeURIComponent(id)}/check`, { method: 'POST' }),

  /** Starts a sign-in: returns the address to open in the browser. */
  signInMCPServer: async (id: string) =>
    (await request<MCPSignIn>(`/api/v1/mcp/servers/${encodeURIComponent(id)}/sign-in`, {
      method: 'POST',
      body: JSON.stringify({ redirect_base: await signInReturnAddress() }),
    })) ?? { url: '' },

  /** Completes a sign-in with the address the browser ended on. */
  finishMCPSignIn: async (address: string) =>
    (await request<{ name: string }>('/api/v1/mcp/sign-in/finish', { method: 'POST', body: JSON.stringify({ address }) })) ?? { name: '' },

  signOutMCPServer: (id: string) =>
    request<MCPServer>(`/api/v1/mcp/servers/${encodeURIComponent(id)}/sign-out`, { method: 'POST' }),

  mcpServerLogs: async (id: string) =>
    (await request<MCPLogLine[]>(`/api/v1/mcp/servers/${encodeURIComponent(id)}/logs`)) ?? [],

  mcpServerPrompts: async (id: string) =>
    (await request<MCPPrompt[]>(`/api/v1/mcp/servers/${encodeURIComponent(id)}/prompts`)) ?? [],

  getMCPPrompt: async (id: string, name: string, args: Record<string, string>) =>
    (
      await request<{ text: string }>(
        `/api/v1/mcp/servers/${encodeURIComponent(id)}/prompts/${encodeURIComponent(name)}`,
        { method: 'POST', body: JSON.stringify({ arguments: args }) },
      )
    )?.text ?? '',

  mcpGallery: async () =>
    (await request<MCPGalleryEntry[]>(`/api/v1/mcp/gallery?redirect_base=${encodeURIComponent(await signInReturnAddress())}`)) ?? [],

  mcpImportCandidates: async () => (await request<MCPImportCandidate[]>('/api/v1/mcp/import')) ?? [],

  /** Reads pasted settings, a web address, or a command line into servers. */
  parseMCP: async (text: string) =>
    (await request<MCPParsed[]>('/api/v1/mcp/parse', { method: 'POST', body: JSON.stringify({ text }) })) ?? [],

  /** Reads a plugin's file, on the Toskar computer, without running it. */
  readMCPBundle: (file: Blob, lang: string) =>
    request<MCPBundle>(`/api/v1/mcp/bundles?lang=${encodeURIComponent(lang)}`, { method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' } }),

  /** The Official MCP Registry's plugins, 30 at a time (#587). */
  pluginDirectory: async (q: string, offset: number) =>
    (await request<PluginDirectory>(`/api/v1/mcp/directory?q=${encodeURIComponent(q)}&offset=${offset}`)) ?? { plugins: [], total: 0 },

  /** Downloads a listed plugin and reads it. Nothing of it runs. */
  readListedPlugin: (name: string, lang: string) =>
    request<MCPBundle>(`/api/v1/mcp/directory/bundle?lang=${encodeURIComponent(lang)}`, { method: 'POST', body: JSON.stringify({ name }) }),

  /** Which plugins may run on the Toskar computer. */
  getPluginRules: () => request<PluginRules>('/api/v1/mcp/plugin-rules'),
  setPluginRules: (mode: PluginRules['mode'], allowed: string[]) =>
    request<PluginRules>('/api/v1/mcp/plugin-rules', { method: 'PUT', body: JSON.stringify({ mode, allowed }) }),

  mcpShare: () => request<MCPShare>('/api/v1/mcp/share'),

  // Web APIs as tools (#1139), Admin.
  /** Who gets each connected source's tools, by source such as webapi:<id> or mcp:<id> (#1593). */
  getToolAccess: async () => (await request<{ sources: Record<string, ToolAccess> }>('/api/v1/tools/access'))?.sources ?? {},
  setToolAccess: (source: string, access: ToolAccess) =>
    request<{ sources: Record<string, ToolAccess> }>('/api/v1/tools/access', { method: 'PUT', body: JSON.stringify({ source, ...access }) }),
  listWebAPIs: async () => (await request<{ apis: WebAPI[] }>('/api/v1/web-apis'))?.apis ?? [],
  previewWebAPI: (input: { openapi?: string; openapi_url?: string; local_network?: boolean }) =>
    request<WebAPISpec>('/api/v1/web-apis/preview', { method: 'POST', body: JSON.stringify(input) }),
  updateWebAPI: (id: string, patch: WebAPIPatch) => request<WebAPI>(`/api/v1/web-apis/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  addWebAPI: (input: WebAPIInput) => request<WebAPI>('/api/v1/web-apis', { method: 'POST', body: JSON.stringify(input) }),
  deleteWebAPI: (id: string) => request<null>(`/api/v1/web-apis/${id}`, { method: 'DELETE' }),
  startWebAPISignIn: (id: string) => request<{ url: string; redirect_uri: string }>(`/api/v1/web-apis/${id}/oauth/start`, { method: 'POST' }),

  listConnectors: async () => (await request<Connector[]>('/api/v1/connectors')) ?? [],
  listDevices: async (kind?: Device['kind']) =>
    (await request<{ devices: Device[] }>(`/api/v1/devices${kind ? `?kind=${kind}` : ''}`))?.devices ?? [],

  /** Checks the values with the service, then stores them. A blank secret keeps the stored one. */
  connectService: (id: string, values: Record<string, string>) =>
    request<Connector>(`/api/v1/connectors/${id}`, { method: 'PUT', body: JSON.stringify({ values }) }),

  checkConnector: (id: string) => request<Connector>(`/api/v1/connectors/${id}/check`, { method: 'POST' }),

  /** Installs, updates, or repairs what a service runs on this computer, such as reolink-cli (#1559). */
  installConnectorHelper: (id: string) => request<Connector>(`/api/v1/connectors/${id}/helper`, { method: 'POST' }),

  /** Connects a Reolink camera with an address of its own beside the connection's, or changes one (#1476). */
  saveReolinkCamera: (id: string | undefined, values: Record<string, string>) =>
    request<Connector>(`/api/v1/connectors/reolink/cameras${id ? `/${id}` : ''}`, { method: id ? 'PUT' : 'POST', body: JSON.stringify({ values }) }),
  removeReolinkCamera: (id: string) => request<Connector>(`/api/v1/connectors/reolink/cameras/${id}`, { method: 'DELETE' }),
  /** The cameras that turn, and how (#1476). */
  listCameraMotions: async () => (await request<{ cameras: CameraMotion[] }>('/api/v1/cameras/motion'))?.cameras ?? [],
  moveCamera: (input: CameraMoveInput) => request<null>('/api/v1/cameras/move', { method: 'POST', body: JSON.stringify(input) }),

  disconnectService: (id: string) => request<null>(`/api/v1/connectors/${id}`, { method: 'DELETE' }),

  listNotifications: async (unreadOnly = false) =>
    (await request<NotificationList>(`/api/v1/notifications${unreadOnly ? '?unread=1' : ''}`)) ?? {
      notifications: [],
      unread: 0,
    },

  /** Marks notifications read; no ids marks every one read. */
  markNotificationsRead: (ids: string[] = []) =>
    request<null>('/api/v1/notifications/read', { method: 'POST', body: JSON.stringify({ ids }) }),

  dismissNotification: (id: string) => request<null>(`/api/v1/notifications/${id}/dismiss`, { method: 'POST' }),

  listNotificationDestinations: async () =>
    (await request<NotificationDestination[]>('/api/v1/notifications/destinations')) ?? [],
  createNotificationDestination: (input: NotificationDestinationInput) =>
    request<{ destination: NotificationDestination; secret?: string }>('/api/v1/notifications/destinations', {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  updateNotificationDestination: (id: string, input: NotificationDestinationInput) =>
    request<NotificationDestination>(`/api/v1/notifications/destinations/${id}`, { method: 'PATCH', body: JSON.stringify(input) }),
  deleteNotificationDestination: (id: string) =>
    request<null>(`/api/v1/notifications/destinations/${id}`, { method: 'DELETE' }),
  testNotificationDestination: async (id: string) =>
    (await request<{ ok: boolean; error?: string; permanent?: boolean }>(`/api/v1/notifications/destinations/${id}/test`, {
      method: 'POST',
    })) ?? { ok: false, error: 'No response' },
  rotateNotificationSecret: (id: string) =>
    request<{ secret: string }>(`/api/v1/notifications/destinations/${id}/rotate-secret`, { method: 'POST' }),
  getQuietHours: () => request<QuietHours>('/api/v1/notifications/quiet-hours'),
  setQuietHours: (q: QuietHours) =>
    request<QuietHours>('/api/v1/notifications/quiet-hours', { method: 'PUT', body: JSON.stringify(q) }),

  deleteArtifact: (id: string) => request<null>(`/api/v1/artifacts/${id}`, { method: 'DELETE' }),

  listKnowledge: () => request<KnowledgeSource[]>('/api/v1/knowledge/sources'),

  createKnowledge: (body: {
    name?: string
    kind: KnowledgeKind
    path?: string
    filename?: string
    text?: string
    content_base64?: string
    remote?: KnowledgeRemoteInput
  }) =>
    request<KnowledgeSource>('/api/v1/knowledge/sources', { method: 'POST', body: JSON.stringify(body) }),

  updateKnowledge: (id: string, body: { name?: string; text?: string; local_only?: boolean }) =>
    request<KnowledgeSource>(`/api/v1/knowledge/sources/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  knowledgeContent: (id: string) => request<{ text: string }>(`/api/v1/knowledge/sources/${id}/content`),

  refreshKnowledge: (id: string) =>
    request<KnowledgeSource>(`/api/v1/knowledge/sources/${id}/refresh`, { method: 'POST' }),

  deleteKnowledge: (id: string) => request<null>(`/api/v1/knowledge/sources/${id}`, { method: 'DELETE' }),

  /** What words mean in a data source, as Toskar saved them (#1587). */
  dataMeanings: (id: string) => request<DataMeaning[]>(`/api/v1/knowledge/sources/${id}/meanings`),

  /** Saves what a word means, replacing what it meant. */
  putDataMeaning: (id: string, body: { term: string; meaning: string }) =>
    request<DataMeaning>(`/api/v1/knowledge/sources/${id}/meanings`, { method: 'PUT', body: JSON.stringify(body) }),

  dataMeaningVersions: (id: string, term: string) =>
    request<DataMeaningVersion[]>(`/api/v1/knowledge/sources/${id}/meanings/versions?term=${encodeURIComponent(term)}`),
  deleteDataMeaning: (id: string, meaningID: string) =>
    request<null>(`/api/v1/knowledge/sources/${id}/meanings/${meaningID}`, { method: 'DELETE' }),

  searchKnowledge: (query: string, sourceIds?: string[]) =>
    request<KnowledgeHit[]>('/api/v1/knowledge/search', {
      method: 'POST',
      body: JSON.stringify({ query, source_ids: sourceIds }),
    }),

  trainingBackends: () => request<TrainingBackend[]>('/api/v1/training/backends'),

  baseModels: (goal: string) =>
    request<BaseModelChoice[]>(`/api/v1/training/base-models?goal=${encodeURIComponent(goal)}`),

  classifyMaterial: (filename: string, text: string, use?: MaterialUse, contentBase64?: string) =>
    request<ClassifyResult>('/api/v1/training/classify', {
      method: 'POST',
      body: JSON.stringify({ filename, text, use, content_base64: contentBase64 }),
    }),

  listAIs: () => request<SpecializedAI[]>('/api/v1/training/ais'),

  trainingSamples: () => request<SampleFile[]>('/api/v1/training/samples'),

  createExampleAI: () => request<SpecializedAI>('/api/v1/training/example', { method: 'POST' }),

  listDeployedAIs: () => request<Model[]>('/api/v1/training/deployed'),

  createAI: (body: { name: string; goal: string; instructions?: string; base_model_id?: string; preset?: TrainingPreset }) =>
    request<SpecializedAI>('/api/v1/training/ais', { method: 'POST', body: JSON.stringify(body) }),

  getAI: (id: string) => request<SpecializedAIView>(`/api/v1/training/ais/${id}`),

  updateAI: (id: string, body: SpecializedAIPatch) =>
    request<SpecializedAI>(`/api/v1/training/ais/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  deleteAI: (id: string) => request<null>(`/api/v1/training/ais/${id}`, { method: 'DELETE' }),

  addMaterial: (id: string, body: { name?: string; filename: string; text: string; use?: MaterialUse; content_base64?: string }) =>
    request<TrainingMaterial>(`/api/v1/training/ais/${id}/materials`, { method: 'POST', body: JSON.stringify(body) }),

  deleteMaterial: (id: string, materialId: string) =>
    request<null>(`/api/v1/training/ais/${id}/materials/${materialId}`, { method: 'DELETE' }),

  addConversations: (id: string, conversationIds: string[]) =>
    request<TrainingMaterial>(`/api/v1/training/ais/${id}/conversations`, {
      method: 'POST',
      body: JSON.stringify({ conversation_ids: conversationIds }),
    }),

  listExamples: (id: string) =>
    request<{ examples: TrainingExample[]; stats: DatasetStats }>(`/api/v1/training/ais/${id}/examples`),

  addExample: (id: string, messages: TrainingMessage[]) =>
    request<null>(`/api/v1/training/ais/${id}/examples`, { method: 'POST', body: JSON.stringify({ messages }) }),

  updateExample: (id: string, exampleId: string, body: { messages?: TrainingMessage[]; excluded?: boolean }) =>
    request<null>(`/api/v1/training/ais/${id}/examples/${exampleId}`, { method: 'PATCH', body: JSON.stringify(body) }),

  deleteExample: (id: string, exampleId: string) =>
    request<null>(`/api/v1/training/ais/${id}/examples/${exampleId}`, { method: 'DELETE' }),

  trainingPlan: (id: string) => request<TrainingPlan>(`/api/v1/training/ais/${id}/plan`),

  startTraining: (id: string, nodeId?: string) =>
    request<TrainingJob>(`/api/v1/training/ais/${id}/train`, {
      method: 'POST',
      ...(nodeId ? { body: JSON.stringify({ node_id: nodeId }) } : {}),
    }),

  cancelTraining: (jobId: string) => request<TrainingJob>(`/api/v1/training/jobs/${jobId}/cancel`, { method: 'POST' }),

  setTestPrompts: (id: string, prompts: string[]) =>
    request<EvalPrompt[]>(`/api/v1/training/ais/${id}/test-prompts`, { method: 'PUT', body: JSON.stringify({ prompts }) }),

  evaluateRevision: (id: string, revision: number) =>
    request<{ status: string }>(`/api/v1/training/ais/${id}/revisions/${revision}/evaluate`, { method: 'POST' }),

  deployRevision: (id: string, revision: number) =>
    request<SpecializedAI>(`/api/v1/training/ais/${id}/revisions/${revision}/deploy`, { method: 'POST' }),

  undeployAI: (id: string) => request<SpecializedAI>(`/api/v1/training/ais/${id}/undeploy`, { method: 'POST' }),

  exportStatus: (id: string, revision: number) =>
    request<ExportStatus>(`/api/v1/training/ais/${id}/revisions/${revision}/export`),

  startExport: (id: string, revision: number) =>
    request<ExportStatus>(`/api/v1/training/ais/${id}/revisions/${revision}/export`, { method: 'POST' }),

  deleteExport: (id: string, revision: number) =>
    request<null>(`/api/v1/training/ais/${id}/revisions/${revision}/export`, { method: 'DELETE' }),

  // The exported file is several GB, so the browser downloads it directly
  // instead of through fetch.
  exportFilePath: (id: string, revision: number) => `/api/v1/training/ais/${id}/revisions/${revision}/export/file`,

  exportFileUrl: (id: string, revision: number) =>
    `${getApiBase()}/api/v1/training/ais/${id}/revisions/${revision}/export/file`,

  getRuntimeHistory: () => request<RuntimeHistory>('/api/v1/diagnostics/runtime'),
  /** What a problem report sends, scrubbed (#588). */
  getReport: (lastStop = false) => request<DiagnosticsReport>(`/api/v1/diagnostics/report${lastStop ? '?last_stop=true' : ''}`),
  /** The last time Toskar stopped unexpectedly, for an Admin, until dismissed (#1661). */
  getLastStop: () => request<{ stop?: UnexpectedStop }>('/api/v1/diagnostics/last-stop'),
  dismissLastStop: () => request<void>('/api/v1/diagnostics/last-stop', { method: 'DELETE' }),
  /** Sends a problem report to Toskar's report service through this computer (#588). */
  sendReport: (body: {
    product: 'core'
    app: string
    where: string
    code?: string
    error: string
    note?: string
    email?: string
    details: boolean
    last_stop?: boolean
  }) =>
    request<{ status: 'created' | 'added'; number: number }>('/api/v1/diagnostics/report', { method: 'POST', body: JSON.stringify(body) }),
  getFirstAnswers: (days = 7) => request<FirstAnswers>(`/api/v1/diagnostics/first-answers?days=${days}`),
  getPromptCache: (days = 7) => request<PromptCache>(`/api/v1/diagnostics/prompt-cache?days=${days}`),
  /** Each computer's live CPU, memory, and GPU figures, this one first (#317). */
  getLiveFigures: () => request<LiveFigures[]>('/api/v1/performance/live'),
  /** What this computer still needs for Toskar to use its GPU (#317). */
  getGPUSetup: () => request<GPUSetup>('/api/v1/diagnostics/gpu'),

  exportDiagnostics: (includeConversations = false) =>
    request<DiagnosticsExportResult>('/api/v1/diagnostics', {
      method: 'POST',
      body: JSON.stringify({ include_conversations: includeConversations }),
    }),
}
