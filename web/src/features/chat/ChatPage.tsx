import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type MouseEvent } from 'react'
import { AnswerPages } from './AnswerPages'
import { ToolPermissionPrompt, type PendingToolPrompt } from './ToolPermissionPrompt'
import { shotsFrom } from './videoShots'
import { ModelReadyCard } from './ModelReadyCard'
import { thinkingToSend, type Thinking } from './thinking'
import { Trans, useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import i18n from '@/i18n'
import { formatNumber } from '@/i18n/format'
import { RealmKicker } from '@/components/ui/Realm'
import { Ratatoskr } from '@/components/ui/Ratatoskr'
import { useMascotState } from '@/lib/ratatoskr/useMascotState'
import { useRole } from '@/lib/role'
import { ApiError, api, streamChat } from '@/lib/api'
import { attachAccept, MAX_ATTACH_BYTES, isAttachable, readUpload } from '@/lib/upload'
import { useCapabilities } from '@/lib/capabilities'
import { subscribeEvents } from '@/lib/events'
import { useDialog } from '@/lib/useDialog'
import { useUIStore } from '@/stores/uiStore'
import type {
  SwarmMode,
  AIProfile,
  ChatTokenPayload,
  Conversation,
  FileRef,
  Message,
  OrchestrationRolePayload,
  ToolRequestedPayload,
} from '@/types/api'
import { capabilityGap, type CapabilityGap } from '@/features/models/capabilityGap'
import { activeCapabilities, capabilityLabel, setCapability } from '@/features/profiles/capabilities'
import { isTeamProfile, profileName } from '@/features/profiles/profilePresentation'
import { canChat, modelToolAssessment } from '@/features/models/modelPresentation'
import { CapabilityNotice } from './CapabilityNotice'
import { ChatActivity } from './ChatActivity'
import { MediaProgress } from './MediaProgress'
import { mediaKindOf, mediaProgressFrom, type MediaKind, type MediaProgressState } from './mediaProgressState'
import { ChatHistoryDrawer, useCanPinChatHistory } from './ChatHistoryDrawer'
import { ChatWorkPanel, useCanShowWorkPanel } from './ChatWorkPanel'
import { AnswerDetails } from './AnswerDetails'
import { FileChip, PendingFileChip, type PendingFile } from './FileChips'
import { MemoryToggle } from './MemoryToggle'
import { ChatFolder } from './ChatFolder'
import { ChatProjectLine } from './ChatProjectLine'
import { ShareAnswer } from './ShareAnswer'
import { PrivateAnswer } from '@/features/private/PrivateAnswer'
import { MoveToProjectDialog } from '@/features/projects/MoveToProjectDialog'
import { NewProjectDialog } from '@/features/projects/NewProjectDialog'
import { TaskModelHint } from './TaskModelHint'
import { BrowserPanel } from './BrowserPanel'
import { CommandOutput } from './CommandOutput'
import { useBrowserView } from './useBrowserView'
import { addOutput, folderName } from './outputText'
import { AnswerActions, EditAction, VersionSwitch } from './MessageActions'
import { ReadAloudButton, SystemReadAloudButton } from './ReadAloud'
import { VoiceMode, VoiceModeButton } from './VoiceMode'
import { hasSystemSpeech } from './speakableText'
import { SetupOfferCard } from './SetupOffer'
import { AutomationDraftCard, AutomationRunNote } from './AutomationDraftCard'
import { ChatErrorCard } from './ChatErrorCard'
import { ChatMarkdown } from './ChatMarkdown'
import { ContextUsageButton } from './ContextUsageButton'
import { ShareChatDialog } from './ShareChatDialog'
import { SummaryDialog } from './SummaryDialog'
import { contextWindow, parseContextUsage, type ContextUsage } from './contextUsage'
import { displayChatText } from './displayChatText'
import { parseModelFailure, type ModelFailure } from './modelFailure'
import { ModelFailureNotice } from './ModelFailureNotice'
import { toolDisplayName } from './toolNames'
import { useChatFollow } from './useChatFollow'
import { SwarmApprovals, SwarmLanes } from './SwarmLanes'
import { SwarmAgentLine } from './SwarmAgentLine'
import { swarmsByAnswer, type AgentApproval } from './swarmState'
import { useAgentChat, useChatSwarms } from './useChatSwarms'
import { chatToResume, lastContextUsage } from './resume'
import { RatingDialogHost, RatingPrompt } from '@/features/models/ratings'
import { Skeleton } from '@/components/ui/Skeleton'
import { YggdrasilMark } from '@/components/ui/YggdrasilMark'
import { moveStored } from '@/lib/storage'
import { shownError, type Shown } from '@/components/ui/ShownError'
import { errorText } from '@/lib/errorText'
import { LoadError } from '@/components/ui/LoadError'

type TeamStep = {
  role: string
  nodeId?: string
  nodeName?: string
}

type RunMode = 'automatic' | 'local'

/** How much work a message gets (spec §15). Auto lets Yggdrasil decide. */
type Effort = 'auto' | 'fast' | 'balanced' | 'thorough' | 'research'
const EFFORT_KEY = 'toskar.chat.effort'
moveStored('ygg.chat.effort', EFFORT_KEY)
// The efforts, in order; their names and hints are chat:effort.<id> in the catalog.
const EFFORTS: Effort[] = ['auto', 'fast', 'balanced', 'thorough', 'research']

const THINKING_KEY = 'toskar.chat.thinking'
// A model that answers first (#593) starts with thinking off, and its
// choice is remembered apart from the others'.
const ANSWERS_FIRST_THINKING_KEY = 'toskar.chat.thinking.answers_first'
// Their names and hints are chat:thinking.<id> in the catalog.
const THINKINGS: Thinking[] = ['on', 'off']

const WAIT_FOR_MODEL_KEY = 'toskar.chat.wait_for_model'

function savedWaitForModel(): boolean {
  try {
    return localStorage.getItem(WAIT_FOR_MODEL_KEY) === 'on'
  } catch {
    return false
  }
}

function savedThinking(key: string, fallback: Thinking): Thinking {
  try {
    const saved = localStorage.getItem(key)
    return saved === 'on' || saved === 'off' ? saved : fallback
  } catch {
    return fallback
  }
}

function savedEffort(): Effort {
  try {
    const v = localStorage.getItem(EFFORT_KEY)
    return EFFORTS.some((e) => e === v) ? (v as Effort) : 'auto'
  } catch {
    return 'auto'
  }
}

/** The Model choice that lets Yggdrasil pick an installed model for each message. */
const AUTO_MODEL_ID = 'auto'
// How long a deleted chat can be brought back with Undo (#452).
const UNDO_MS = 10_000

// The landing page's suggestions; each label and prompt is chat:landing.suggestions.<id>.
const SUGGESTIONS = ['explain', 'code', 'plan'] as const

const PROFILE_PURPOSE_ORDER = ['general', 'coding', 'research', 'custom'] as const

function sortProfiles(profiles: AIProfile[]): AIProfile[] {
  return [...profiles].sort((a, b) => {
    const ai = PROFILE_PURPOSE_ORDER.indexOf(
      a.purpose as (typeof PROFILE_PURPOSE_ORDER)[number],
    )
    const bi = PROFILE_PURPOSE_ORDER.indexOf(
      b.purpose as (typeof PROFILE_PURPOSE_ORDER)[number],
    )
    const ax = ai === -1 ? 99 : ai
    const bx = bi === -1 ? 99 : bi
    if (ax !== bx) return ax - bx
    return a.name.localeCompare(b.name)
  })
}

/** About how long a load takes, in whole seconds: "about 20 s" (#498). */
function aboutSeconds(ms: number): string {
  return i18n.t('common:units.seconds', { value: formatNumber(Math.max(1, Math.round(ms / 1000))) })
}

function formatRoleLabel(role: string): string {
  if (!role) return i18n.t('chat:roles.role')
  // A plan's worker slots are "worker:1", "worker:2", …
  const worker = /^worker:(\d+)$/.exec(role)
  if (worker) return i18n.t('chat:roles.worker', { n: worker[1] })
  // Deliberate's drafts are "drafter:2", "drafter:3", … (#459).
  const drafter = /^drafter:(\d+)$/.exec(role)
  if (drafter) return i18n.t('chat:roles.drafter', { n: drafter[1] })
  if (role === 'judge') return i18n.t('chat:roles.judge')
  if (role === 'planner') return i18n.t('chat:roles.planner')
  if (role === 'reviewer') return i18n.t('chat:roles.reviewer')
  const slot = /^([a-z]+):(\d+)$/.exec(role)
  if (slot) return `${slot[1].charAt(0).toUpperCase()}${slot[1].slice(1)} ${slot[2]}`
  return role.charAt(0).toUpperCase() + role.slice(1)
}

function hostLabel(value: string): string {
  try {
    return new URL(value).hostname || value
  } catch {
    return value.length > 48 ? `${value.slice(0, 48)}…` : value
  }
}

function friendlyToolDetail(args: Record<string, unknown> | undefined): string {
  if (!args) return ''
  for (const key of ['query', 'url', 'path', 'command', 'message', 'revision']) {
    const value = args[key]
    if (typeof value === 'string' && value.trim()) return value.trim()
  }
  return ''
}

/** The question a waiting tool puts to the person. */
function promptFor(payload: ToolRequestedPayload): PendingToolPrompt {
  return {
    requestId: payload.request_id,
    toolId: payload.tool_id,
    toolName: payload.tool_name,
    reason: payload.page_source ? i18n.getFixedT(null, 'chat')('pages.asks', { source: payload.page_source }) : payload.reason,
    argsSummary: friendlyToolDetail(payload.args) || i18n.getFixedT(null, 'chat')('tools.noDetails'),
    rawArgs: formatToolArgs(payload.args),
    command: typeof payload.args?.command === 'string' ? payload.args.command : undefined,
    alwaysAsks: payload.always_asks,
    cantUndo: payload.cant_undo,
    afterOutside: payload.after_outside,
    page: payload.page_site
      ? {
          site: payload.page_site,
          target: payload.page_target,
          text: typeof payload.args?.text === 'string' ? payload.args.text : undefined,
          allowSite: payload.allow_site,
        }
      : undefined,
    ...(payload.tool_id === 'video.shots'
      ? {
          shots: shotsFrom(payload.args),
          style: typeof payload.args?.style === 'string' && payload.args.style.trim() ? payload.args.style.trim() : undefined,
          videoSeconds: payload.video_seconds,
          estimateMinutes: payload.estimate_minutes,
        }
      : {}),
  }
}

function formatToolArgs(args: Record<string, unknown> | undefined): string {
  if (!args || Object.keys(args).length === 0) {
    return i18n.t('chat:tools.noArguments')
  }
  try {
    const raw = JSON.stringify(args, null, 2)
    return raw.length > 400 ? `${raw.slice(0, 400)}…` : raw
  } catch {
    return i18n.t('chat:tools.argumentsUnavailable')
  }
}

/** The activity line while a picture or clip is made: loading the model, making it, or finishing (#706). */
function mediaLabel(kind: MediaKind, progress: MediaProgressState, making: string | null): string {
  const t = i18n.getFixedT(null, 'chat')
  if (progress.stage === 'loading') return kind === 'video' ? t('mediaProgress.loadingVideo') : t('mediaProgress.loadingImage')
  if (progress.stage === 'finishing') return kind === 'video' ? t('mediaProgress.finishingVideo') : t('mediaProgress.finishingImage')
  return making || (kind === 'video' ? t('status.makingVideo') : kind === 'edit' ? t('status.changingImage') : t('status.makingImage'))
}

function toolProgress(toolId?: string, summary?: string, slow = false): string {
  const t = i18n.getFixedT(null, 'chat')
  if (toolId === 'internet.search') return t('status.searchingWeb')
  if (toolId === 'internet.open') return summary ? t('status.readingHost', { host: hostLabel(summary) }) : t('status.readingPage')
  if (toolId === 'filesystem.read') return t('status.readingFile')
  if (toolId === 'filesystem.search') return t('status.searchingFiles')
  if (toolId === 'spreadsheet.analyze') return t('status.readingSpreadsheet')
  if (toolId === 'files.create') return t('status.creatingFile')
  if (toolId === 'code.execute') return t('status.runningCode')
  if (toolId === 'image.generate') return slow ? t('status.makingImageSlow') : t('status.makingImage')
  if (toolId === 'image.edit') return slow ? t('status.changingImageSlow') : t('status.changingImage')
  if (toolId === 'video.generate' || toolId === 'video.extend' || toolId === 'video.shots') return slow ? t('status.makingVideoSlow') : t('status.makingVideo')
  if (toolId === 'terminal') return t('status.runningCommand')
  if (toolId === 'git.status' || toolId === 'git.diff' || toolId === 'git.log' || toolId === 'git.show') {
    return t('status.checkingGit')
  }
  return toolId ? t('status.usingTool', { tool: toolDisplayName(toolId) }) : t('status.working')
}

// Each chat's last context reading, kept while the app is open so leaving
// Chat and coming back shows it rather than an empty gauge (#230).
const usageByChat = new Map<string, ContextUsage>()

/** The Toskar mark beside each reply, in the column's start gutter from sm up. */
function ReplyMark() {
  return (
    <span className="chat-reply-mark" aria-hidden>
      <YggdrasilMark size={18} />
    </span>
  )
}

export function ChatPage() {
  const { t } = useTranslation('chat')
  // Setting up and rating models and tools is for Admins, automations for
  // Members (#203); until the role is known, the Owner's view, but nothing
  // an Admin's is asked for.
  const { role, atLeast } = useRole()
  const admin = role === undefined || atLeast('admin')
  const member = role === undefined || atLeast('member')
  const queryClient = useQueryClient()
  const [searchParams, setSearchParams] = useSearchParams()
  const advancedMode = useUIStore((s) => s.advancedMode)
  const chatHistoryPinned = useUIStore((s) => s.chatHistoryPinned)
  const setChatHistoryPinned = useUIStore((s) => s.setChatHistoryPinned)
  const pinnedConversationIds = useUIStore((s) => s.pinnedConversationIds)
  const togglePinnedConversation = useUIStore((s) => s.togglePinnedConversation)
  const canPinHistory = useCanPinChatHistory()
  // The experimental layout's panel beside the chat (see ChatWorkPanel).
  const experimentalLayout = useUIStore((s) => s.experimentalLayout)
  const workPanelOpen = useUIStore((s) => s.workPanelOpen)
  const setWorkPanelOpen = useUIStore((s) => s.setWorkPanelOpen)
  const canShowWorkPanel = useCanShowWorkPanel() && experimentalLayout

  const setLastChat = useUIStore((s) => s.setLastChat)
  // Coming back to Chat soon after leaving reopens the chat that was open,
  // unless the address asks for a chat or a new one.
  const [selectedId, setSelectedId] = useState<string | null>(() =>
    searchParams.get('c') || searchParams.get('new') === '1' ? null : chatToResume(useUIStore.getState().lastChat, Date.now()),
  )
  // A reopened chat that was deleted elsewhere since is let go once the list loads.
  const resumedRef = useRef(selectedId)
  const selectedRef = useRef(selectedId)
  selectedRef.current = selectedId
  useEffect(() => {
    setLastChat(selectedId ? { id: selectedId, at: Date.now() } : null)
  }, [selectedId, setLastChat])
  // Leaving Chat starts the clock on reopening the chat.
  useEffect(
    () => () => {
      const id = selectedRef.current
      if (id) setLastChat({ id, at: Date.now() })
    },
    [setLastChat],
  )
  const location = useLocation()
  // Another page can start a chat with text ready to send, such as a tool
  // source's ready-made prompt.
  const [draft, setDraft] = useState(() => (location.state as { draft?: string } | null)?.draft ?? '')
  const [effort, setEffortState] = useState<Effort>(savedEffort)
  // Where research looks (#1583): both, the web, or the connected knowledge.
  const [researchSources, setResearchSources] = useState<'both' | 'web' | 'knowledge'>('both')
  // Research shows its questions first, to edit before it starts (#1583).
  const [planFirst, setPlanFirst] = useState(true)
  const setEffort = (next: Effort) => {
    setEffortState(next)
    try {
      localStorage.setItem(EFFORT_KEY, next)
    } catch {
      // Remembering the choice is a convenience; the chat works without it.
    }
  }
  const [thinkingFirst, setThinkingFirst] = useState<Thinking>(() => savedThinking(THINKING_KEY, 'on'))
  const [answerFirstThinking, setAnswerFirstThinking] = useState<Thinking>(() =>
    savedThinking(ANSWERS_FIRST_THINKING_KEY, 'off'),
  )
  const [waitChosen, setWaitChosen] = useState(savedWaitForModel)
  // Files added to the composer for the next message.
  const [pendingFiles, setPendingFiles] = useState<PendingFile[]>([])
  // A swarm asked for the next message only (#1135).
  const [swarmMode, setSwarmMode] = useState<SwarmMode | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [draftProfileId, setDraftProfileId] = useState<string | null>(null)
  const [draftModelId, setDraftModelId] = useState<string | null>(null)
  const [modelChoice, setModelChoice] = useState<{ chatId: string | null; modelId: string } | null>(null)
  // The model Auto (or a fallback) used for the latest turn in a chat.
  const [routedModel, setRoutedModel] = useState<{ chatId: string; modelId: string } | null>(null)
  const [streamingContent, setStreamingContent] = useState<string | null>(null)
  const [sendingHere, setIsSending] = useState(false)
  // A chat whose running turn came from another app or window (#1017). It
  // shows and stops as one sent here does.
  const [watchedChat, setWatchedChat] = useState<string | null>(null)
  const watching = !sendingHere && !!selectedId && watchedChat === selectedId
  const isSending = sendingHere || watching
  const [commandOutput, setCommandOutput] = useState('')
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  // What Toskar learned from a chat after a reply, to review (#1589).
  const [learned, setLearned] = useState<{ conversationId: string; count: number } | null>(null)
  const [sendError, setSendError] = useState<string | null>(null)
  // The stable code of the error in sendError, kept with its text so a later error never takes it.
  const [sendErrorCode, setSendErrorCode] = useState<{ text: string; code: string } | null>(null)
  // Memory Off chosen before the conversation exists; applied when it is created.
  const [memoryOffDraft, setMemoryOffDraft] = useState(false)
  const [modelFailure, setModelFailure] = useState<ModelFailure | null>(null)
  const [responseInterrupted, setResponseInterrupted] = useState(false)
  const [capabilityNotice, setCapabilityNotice] = useState<CapabilityGap | null>(null)
  const [toolTraces, setToolTraces] = useState<{ label: string; detail: string; status: string }[]>([])
  const [toolDetailsOpen, setToolDetailsOpen] = useState(false)
  const [teamSteps, setTeamSteps] = useState<TeamStep[]>([])
  // The parts of a request Yggdrasil is working through, shown while it runs.
  const [planSteps, setPlanSteps] = useState<{ step: string; status: 'pending' | 'running' | 'done' | 'failed' }[]>([])
  const [pendingTool, setPendingTool] = useState<PendingToolPrompt | null>(null)
  const [toolDeciding, setToolDeciding] = useState(false)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [historyOpen, setHistoryOpen] = useState(false)
  // The chats a confirmation asks about: one from its menu, or several from
  // select mode (#452).
  const [pendingDelete, setPendingDelete] = useState<Conversation[] | null>(null)
  // Projects (#1136): the project a new chat starts in, the chat being
  // moved into one, and New project from the history.
  const [draftProjectId, setDraftProjectId] = useState<string | null>(null)
  const [movingChat, setMovingChat] = useState<Conversation | null>(null)
  const [sharingChat, setSharingChat] = useState<Conversation | null>(null)
  const [newProjectOpen, setNewProjectOpen] = useState(false)
  // A confirmed delete waits UNDO_MS for Undo before it's sent; its chats
  // are hidden meanwhile. reopen is the chat that was open, for Undo.
  const [undoable, setUndoable] = useState<{ ids: string[]; reopen: string | null } | null>(null)
  const undoRef = useRef<{ ids: string[]; reopen: string | null } | null>(null)
  const undoTimer = useRef<number | null>(null)
  const [hiddenIds, setHiddenIds] = useState<Set<string>>(() => new Set())
  const [listError, setListError] = useState<string | null>(null)
  const [runMode, setRunMode] = useState<RunMode | null>(null)
  const [executionAsked, setExecutionAsked] = useState(false)
  // Chat options (profile, run on, effort, memory) sit behind one button.
  const [optionsOpen, setOptionsOpen] = useState(false)
  const optionsRef = useRef<HTMLDivElement | null>(null)
  const optionsButtonRef = useRef<HTMLButtonElement | null>(null)
  useEffect(() => {
    if (!optionsOpen) return
    const onPointer = (event: globalThis.MouseEvent) => {
      if (!optionsRef.current?.contains(event.target as Node)) setOptionsOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      setOptionsOpen(false)
      optionsButtonRef.current?.focus()
    }
    document.addEventListener('mousedown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [optionsOpen])
  const { scrollerRef, contentRef, showJump, jumpToLatest, followLatest, showMessage } = useChatFollow(selectedId)
  // The message a History search found, shown once its chat is open (#1585).
  const [shownMessage, setShownMessage] = useState<string | null>(null)
  const [foundMessage, setFoundMessage] = useState<string | null>(null)

  // Each chat keeps its last reading, so switching back shows it rather
  // than an empty gauge until the next answer (#230).
  useEffect(() => {
    setContextUsage((selectedId && usageByChat.get(selectedId)) || null)
  }, [selectedId])
  const abortRef = useRef<AbortController | null>(null)
  const lastUserMessageRef = useRef('')
  // The sent message being edited (#447): its text is in the box, and
  // sending makes a new version of it.
  const [editing, setEditing] = useState<string | null>(null)
  const [toolFailure, setToolFailure] = useState<string | null>(null)
  const [contextUsage, setContextUsage] = useState<ContextUsage | null>(null)
  const streamingConvRef = useRef<string | null>(null)
  const watchedRef = useRef(watchedChat)
  watchedRef.current = watchedChat
  // The chat whose turn has been read in, once for each turn followed.
  const turnShownRef = useRef<string | null>(null)
  // Questions answered, which a slower reply about the turn can still list.
  const answeredRef = useRef(new Set<string>())
  // The picture or clip being made takes minutes here (chat.making_media).
  const mediaSlowRef = useRef(false)
  // A picture or clip being made, and how far it has got (#706).
  const [media, setMedia] = useState<{ kind: MediaKind; progress: MediaProgressState } | null>(null)
  const composerRef = useRef<HTMLTextAreaElement | null>(null)
  const profileSelectRef = useRef<HTMLSelectElement | null>(null)
  const modelSelectRef = useRef<HTMLSelectElement | null>(null)
  const streamingTextRef = useRef('')
  // The turn that just finished. Its stream can still deliver tokens after
  // chat.complete (a memory reply finishes instantly); they must not draw a
  // second copy of the saved answer.
  const completedConvRef = useRef<string | null>(null)
  // Set when the user presses Stop, so the closed stream is not shown as an error.
  const stoppedRef = useRef(false)

  const conversationsQuery = useQuery({
    queryKey: ['conversations'],
    queryFn: () => api.getConversations(),
    retry: false,
  })
  // A Core from before projects answers with an error: the history has none.
  const projectsQuery = useQuery({
    queryKey: ['projects'],
    queryFn: () => api.listProjects(),
    retry: false,
  })
  const navigate = useNavigate()

  const profilesQuery = useQuery({
    queryKey: ['profiles'],
    queryFn: () => api.getProfiles(),
    retry: false,
  })

  const modelsQuery = useQuery({
    queryKey: ['models'],
    queryFn: () => api.getModels(),
    retry: false,
  })

  const specializedQuery = useQuery({
    queryKey: ['training', 'deployed'],
    queryFn: () => api.listDeployedAIs(),
    retry: false,
  })

  const nodesQuery = useQuery({
    queryKey: ['nodes'],
    queryFn: () => api.getNodes(),
    retry: false,
    staleTime: 30_000,
  })

  const settingsQuery = useQuery({
    queryKey: ['settings'],
    queryFn: () => api.getSettings(),
    retry: false,
    staleTime: 60_000,
  })
  const toolsQuery = useQuery({
    queryKey: ['tools'],
    queryFn: () => api.listTools(),
    retry: false,
    staleTime: 60_000,
  })
  // What the person may use (#589): what's off isn't offered.
  const { allows } = useCapabilities()
  const accept = attachAccept({ files: allows('files'), pictures: allows('pictures_in'), voice: allows('voice') })
  // Read aloud runs on this computer, where speech can be installed.
  const speechTool = toolsQuery.data?.find((t) => t.id === 'speech.synthesize')
  const canReadAloud = allows('voice') && !!speechTool && speechTool.health !== 'unavailable'
  // Where it can't, such as the Mac App Store app, the device's own voices read instead.
  const systemReadAloud = allows('voice') && !!toolsQuery.data && !canReadAloud && hasSystemSpeech()
  // Live voice mode (#795) needs both halves of speech on this computer.
  const canTalk = canReadAloud && !!toolsQuery.data?.some((tool) => tool.id === 'speech.transcribe' && tool.health !== 'unavailable')
  const [voiceOpen, setVoiceOpen] = useState(false)

  const messagesQuery = useQuery({
    queryKey: ['messages', selectedId],
    queryFn: () => (selectedId ? api.getMessages(selectedId) : null),
    enabled: Boolean(selectedId),
    retry: false,
  })

  // A chat with no reading this session shows the one saved with its latest
  // answer (contract 1.6), so the gauge survives a restart too.
  useEffect(() => {
    if (!selectedId || usageByChat.has(selectedId)) return
    const saved = lastContextUsage(messagesQuery.data)
    if (!saved) return
    usageByChat.set(selectedId, saved)
    setContextUsage(saved)
  }, [selectedId, messagesQuery.data])

  useEffect(() => {
    const resumed = resumedRef.current
    const list = conversationsQuery.data
    if (!resumed || !list) return
    resumedRef.current = null
    if (selectedId === resumed && !list.some((c) => c.id === resumed)) setSelectedId(null)
  }, [conversationsQuery.data, selectedId])

  useEffect(() => {
    const fromQuery = searchParams.get('c')
    const profileFromQuery = searchParams.get('profile')
    const startNew = searchParams.get('new') === '1'
    // New chat on a project's page starts the chat in it.
    const projectFromQuery = searchParams.get('project')
    if (!fromQuery && !profileFromQuery && !startNew) return

    if (fromQuery) {
      setSelectedId(fromQuery)
    }
    if (profileFromQuery) {
      setDraftProfileId(profileFromQuery)
    } else if (startNew) {
      setDraftProfileId(null)
    }
    if (startNew) {
      setSelectedId(null)
      setDraftProjectId(projectFromQuery || null)
      setSendError(null)
      setStreamingContent(null)
      setTeamSteps([])
      setPlanSteps([])
      // A question brought along, as Home's Ask does, starts the new chat's box.
      setDraft((location.state as { draft?: string } | null)?.draft ?? '')
      setListError(null)
    }
    setSearchParams({}, { replace: true })
  }, [searchParams, setSearchParams, location.state])

  const conversations = conversationsQuery.data ?? []
  const visibleConversations = useMemo(() => {
    const all = conversationsQuery.data ?? []
    return hiddenIds.size === 0 ? all : all.filter((c) => !hiddenIds.has(c.id))
  }, [conversationsQuery.data, hiddenIds])
  const listedConversation = conversations.find((c) => c.id === selectedId) ?? null
  // History leaves a swarm's agents' chats out, so one opened is found through its swarm (#1135).
  const agentChat = useAgentChat(selectedId, conversationsQuery.isSuccess && Boolean(selectedId) && !listedConversation)
  const selectedConversation = listedConversation ?? agentChat?.conversation ?? null
  const chatSwarms = useChatSwarms(selectedId, selectedConversation)
  // The project the open chat is in, or the one a new chat will start in.
  const chatProjectId = selectedId ? (selectedConversation?.project_id ?? '') : (draftProjectId ?? '')
  const chatProject = chatProjectId ? projectsQuery.data?.find((p) => p.id === chatProjectId) : undefined
  // Each computer's fit, for the model a chat's folder work goes better with.
  const modelsFitQuery = useQuery({
    queryKey: ['models-fit'],
    queryFn: () => api.getModelsFit(),
    retry: false,
    enabled: admin && !!selectedConversation?.project,
  })
  // Embedding, reranker, and classifier models help Yggdrasil but cannot chat.
  const installedModels = (modelsQuery.data ?? []).filter(
    (m) => (m.installed || (m.installed_on?.length ?? 0) > 0) && canChat(m),
  )
  // Deployed specialized AIs answer through their base model, on this computer.
  const specializedModels = (specializedQuery.data ?? []).filter((m) => m.installed)
  // A person pinned to profiles chats with only those (#345).
  const meQuery = useQuery({ queryKey: ['me'], queryFn: () => api.getMe(), staleTime: 60_000, retry: false })
  const allowedProfiles = meQuery.data?.profiles
  const sortedProfiles = useMemo(() => {
    const all = sortProfiles(profilesQuery.data ?? [])
    return allowedProfiles ? all.filter((p) => allowedProfiles.includes(p.id)) : all
  }, [profilesQuery.data, allowedProfiles])
  const mayUse = (id?: string | null) => (id && (!allowedProfiles || allowedProfiles.includes(id)) ? id : null)

  const preferredProfileId = settingsQuery.data?.default_profile_id
  const preferredExists = preferredProfileId
    ? sortedProfiles.some((p) => p.id === preferredProfileId)
    : false

  // A new chat starts with the profile chosen for new chats, or General
  // Assistant. A profile picked once, in Profiles or another chat, doesn't
  // carry over to the next new chat: a test profile did, in a demo.
  const defaultProfileId =
    mayUse(preferredExists ? preferredProfileId : null) ||
    sortedProfiles.find((p) => p.id === 'general-assistant')?.id ||
    sortedProfiles.find((p) => p.purpose === 'general')?.id ||
    sortedProfiles[0]?.id ||
    null

  const profileIdForChat =
    mayUse(selectedConversation?.profile_id) ||
    mayUse(draftProfileId) ||
    defaultProfileId ||
    undefined

  const chosenModelId = modelChoice && modelChoice.chatId === selectedId ? modelChoice.modelId : null
  const modelIdForChat =
    chosenModelId ||
    selectedConversation?.model_id ||
    draftModelId ||
    (installedModels.length > 0 ? AUTO_MODEL_ID : undefined)
  const isAuto = modelIdForChat === AUTO_MODEL_ID

  // Start loading the model when chat opens and when someone starts typing,
  // so most of a sleeping model's load happens before Send (#498, #1472).
  const warmedAt = useRef(new Map<string, number>())
  const typing = draft.trim() !== ''
  useEffect(() => {
    if (!member || !modelIdForChat) return
    const key = `${profileIdForChat ?? ''}|${modelIdForChat}`
    const now = Date.now()
    if (now - (warmedAt.current.get(key) ?? 0) < 60_000) return
    warmedAt.current.set(key, now)
    api.warmModel({ profile_id: profileIdForChat, model_id: modelIdForChat }).catch(() => undefined)
  }, [member, profileIdForChat, modelIdForChat, typing])

  // Until an Admin chooses how the main chat model stays ready, chat asks (#1472).
  const mainModel = settingsQuery.data?.main_model
  const askModelReady = admin && role !== undefined && !!mainModel && (settingsQuery.data?.main_model_ready ?? '') === ''
  const pickMainModel = useMutation({
    mutationFn: (modelId: string) => api.updateSettings({ main_chat_model: modelId }),
    onSuccess: (view) => {
      queryClient.setQueryData(['settings'], view)
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
    },
  })
  const chooseModelReady = useMutation({
    mutationFn: (choice: 'always' | 'managed') => api.updateSettings({ main_model_ready: choice }),
    onSuccess: (view) => {
      queryClient.setQueryData(['settings'], view)
      void queryClient.invalidateQueries({ queryKey: ['models'] })
    },
  })
  // With Auto, the model shown is the one the latest turn used.
  const shownModelId = isAuto
    ? routedModel && routedModel.chatId === selectedId
      ? routedModel.modelId
      : null
    : modelIdForChat

  const modelLocations =
    installedModels.find((m) => m.id === shownModelId)?.installed_on ?? []

  const chatModel =
    [...(modelsQuery.data ?? []), ...specializedModels].find((model) => model.id === shownModelId) ?? null
  // Thinking is a choice only with a model that thinks before it answers (#840).
  const chatModelThinks = chatModel?.capabilities?.thinks ?? false
  const chatModelAnswersFirst = chatModel?.capabilities?.answers_first ?? false
  const thinking = chatModelAnswersFirst ? answerFirstThinking : thinkingFirst
  const setThinking = (next: Thinking) => {
    if (chatModelAnswersFirst) setAnswerFirstThinking(next)
    else setThinkingFirst(next)
    try {
      localStorage.setItem(chatModelAnswersFirst ? ANSWERS_FIRST_THINKING_KEY : THINKING_KEY, next)
    } catch {
      // Remembering the choice is a convenience; the chat works without it.
    }
  }
  const activeProfile =
    sortedProfiles.find((p) => p.id === profileIdForChat) ?? null
  // Waiting for a model is a choice once the chat names one; a profile can
  // make it for every chat.
  const canWaitForModel = !!modelIdForChat && !isAuto
  const profileWaits = activeProfile?.orchestration?.fallback === 'wait'
  const waitsForModel = profileWaits || (canWaitForModel && waitChosen)
  const chooseWait = (on: boolean) => {
    setWaitChosen(on)
    try {
      localStorage.setItem(WAIT_FOR_MODEL_KEY, on ? 'on' : 'off')
    } catch {
      // Remembering the choice is a convenience; the chat works without it.
    }
  }
  const terminalAllowed = activeProfile?.tools?.find((tool) => tool.tool_id === 'terminal')?.policy !== 'deny'
  const internetAllowed =
    activeProfile?.tools == null
      ? true
      : activeProfile.tools.some(
          (tool) =>
            (tool.tool_id === 'internet.search' || tool.tool_id === 'internet.open') &&
            tool.policy !== 'deny',
        )
  const chatToolAssessment = chatModel ? modelToolAssessment(chatModel, { terminalAllowed }) : null
  const capabilityLine = activeCapabilities(activeProfile?.tools).map((id) =>
    id === 'internet' ? t('composer.web') : capabilityLabel(id),
  )
  const activeIsTeam = isTeamProfile(activeProfile)

  const defaultExecution = settingsQuery.data?.default_execution ?? 'automatic'
  const downloadBehavior = settingsQuery.data?.download_behavior ?? 'ask'

  useEffect(() => {
    if (runMode != null) return
    if (defaultExecution === 'ask') return
    if (defaultExecution === 'local' || defaultExecution === 'automatic') {
      setRunMode(defaultExecution)
    }
  }, [defaultExecution, runMode])

  const effectiveRunMode: RunMode = runMode ?? (activeIsTeam ? 'automatic' : 'local')

  useEffect(() => {
    if (!draftProfileId && defaultProfileId) {
      setDraftProfileId(defaultProfileId)
    }
  }, [defaultProfileId, draftProfileId])

  useEffect(() => {
    if (!draftModelId && installedModels.length > 0) {
      setDraftModelId(AUTO_MODEL_ID)
    }
  }, [draftModelId, installedModels])

  // A new chat in a project starts with the project's profile and model,
  // once the project is known; the person can still change them.
  const draftProject = !selectedId && draftProjectId ? chatProject : undefined
  useEffect(() => {
    if (!draftProject) return
    if (draftProject.profile_id) setDraftProfileId(draftProject.profile_id)
    if (draftProject.model_id) {
      setModelChoice(null)
      setDraftModelId(draftProject.model_id)
    }
    // Only a different project, or its defaults changing, sets them again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draftProject?.id, draftProject?.profile_id, draftProject?.model_id])

  useEffect(() => {
    composerRef.current?.focus()
    // An edit belongs to the chat it started in.
    setEditing(null)
  }, [selectedId])

  // Sends a delete once its Undo has passed. A chat that was already gone
  // comes back skipped, and is gone all the same.
  const commitDelete = useCallback(
    async (ids: string[], keepalive = false) => {
      try {
        await api.deleteConversations(ids, { keepalive })
        queryClient.setQueryData<Conversation[]>(['conversations'], (current) =>
          (current ?? []).filter((c) => !ids.includes(c.id)),
        )
        for (const id of ids) queryClient.removeQueries({ queryKey: ['messages', id] })
        queryClient.invalidateQueries({ queryKey: ['conversations'] })
      } catch (error) {
        setListError(error instanceof Error ? error.message : t('send.deleteFailed'))
      } finally {
        setHiddenIds((current) => new Set([...current].filter((id) => !ids.includes(id))))
      }
    },
    [queryClient, t],
  )

  // Makes the waiting delete final now: when another is confirmed, the
  // page closes, or its time is up.
  const finishPendingDelete = useCallback(
    (keepalive = false) => {
      const pending = undoRef.current
      if (undoTimer.current !== null) window.clearTimeout(undoTimer.current)
      undoTimer.current = null
      undoRef.current = null
      setUndoable(null)
      if (pending) void commitDelete(pending.ids, keepalive)
    },
    [commitDelete],
  )

  useEffect(() => {
    const flush = () => finishPendingDelete(true)
    window.addEventListener('pagehide', flush)
    return () => {
      window.removeEventListener('pagehide', flush)
      flush()
    }
  }, [finishPendingDelete])

  const updateConversation = useMutation({
    mutationFn: ({
      id,
      model_id,
      profile_id,
      title,
      memory_off,
      compact_off,
    }: {
      id: string
      model_id?: string
      profile_id?: string
      title?: string
      memory_off?: boolean
      compact_off?: boolean
    }) => api.updateConversation(id, { model_id, profile_id, title, memory_off, compact_off }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['conversations'] })
      setRenamingId(null)
    },
  })

  // Auto-compact (#342): the open chat's summary, compacting it now, and a
  // new chat from it.
  const summaryQuery = useQuery({
    queryKey: ['summary', selectedId],
    queryFn: () => api.getConversationSummary(selectedId!),
    enabled: !!selectedId,
    staleTime: 30_000,
    retry: false,
  })
  const [summaryOpen, setSummaryOpen] = useState(false)
  const [compactError, setCompactError] = useState<Shown | null>(null)
  const compactNow = useMutation({
    mutationFn: (id: string) => api.compactConversation(id),
    onSuccess: (next, id) => {
      setCompactError(null)
      if (next) queryClient.setQueryData(['summary', id], next)
    },
    onError: (err) => setCompactError(shownError(err)),
  })
  const newChatFromSummary = useMutation({
    mutationFn: (id: string) => api.conversationFromSummary(id),
    onSuccess: (created) => {
      if (!created) return
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
      setSelectedId(created.id)
    },
    onError: (err) => setCompactError(shownError(err)),
  })

  const handleChatComplete = useCallback(
    (conversationId: string) => {
      if (conversationId && conversationId === streamingConvRef.current) {
        setStreamingContent(null)
        streamingConvRef.current = null
        completedConvRef.current = conversationId
        setIsSending(false)
        setStatusMessage(null)
        setPendingTool(null)
        // The saved answer now carries its sources and steps.
        setToolTraces([])
        abortRef.current = null
        queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
        queryClient.invalidateQueries({ queryKey: ['conversations'] })
      }
    },
    [queryClient],
  )

  const decidePendingTool = async (allow: boolean, allowSession = false) => {
    if (!pendingTool || toolDeciding) return
    setToolDeciding(true)
    try {
      answeredRef.current.add(pendingTool.requestId)
      await api.decideTool({
        request_id: pendingTool.requestId,
        allow,
        allow_session: allowSession,
      })
      setPendingTool(null)
      setStatusMessage(
        allow ? (allowSession ? t('status.toolAllowedSession') : t('status.toolAllowed')) : t('status.toolDenied'),
      )
    } catch (error) {
      setSendError(
        error instanceof Error
          ? error.message
          : t('tools.decideFailed'),
      )
    } finally {
      setToolDeciding(false)
    }
  }

  // Both dialogs keep keyboard focus inside while open. Escape is the safe
  // choice: keep the chat, or deny the tool.
  const deleteDialogRef = useDialog(Boolean(pendingDelete), () => setPendingDelete(null))
  // A chat an automation posts its results to: deleting it stops the posts,
  // not the automation, which the confirmation says (#452).
  const automationsQuery = useQuery({
    queryKey: ['automations'],
    queryFn: () => api.listAutomations(),
    enabled: Boolean(pendingDelete),
    retry: false,
  })
  const automationChats = (pendingDelete ?? []).filter((c) =>
    (automationsQuery.data ?? []).some((a) => a.conversation_id === c.id),
  ).length
  const toolDialogRef = useDialog(Boolean(pendingTool), () => {
    if (!toolDeciding) void decidePendingTool(false)
  })

  const clearWatched = useCallback(() => {
    setWatchedChat(null)
    turnShownRef.current = null
    setStreamingContent(null)
    setStatusMessage(null)
    setPendingTool(null)
    setToolTraces([])
    setPlanSteps([])
  }, [])

  // A turn running from elsewhere when this chat opens, and while it's
  // followed, in case the event for its end was missed.
  const turnQuery = useQuery({
    queryKey: ['turn', selectedId],
    queryFn: () => api.getChatTurn(selectedId!),
    enabled: !!selectedId && !sendingHere,
    retry: false,
    refetchInterval: watching ? 5000 : false,
  })
  const turn = turnQuery.data
  useEffect(() => {
    if (!selectedId || !turn || sendingHere || streamingConvRef.current === selectedId) return
    if (!turn.running) {
      if (watchedRef.current === selectedId) {
        clearWatched()
        void queryClient.invalidateQueries({ queryKey: ['messages', selectedId] })
      }
      return
    }
    setWatchedChat(selectedId)
    if (turnShownRef.current !== selectedId) {
      turnShownRef.current = selectedId
      const steps = turn.steps ?? []
      setToolTraces(
        steps.map((step) => ({
          label: toolDisplayName(step.tool_id),
          detail: step.summary || '',
          status:
            step.status === 'running' ? 'running' : step.status === 'failed' ? t('tools.traceFailed') : t('tools.completed'),
        })),
      )
      setCommandOutput(turn.output ?? '')
      setStreamingContent(turn.text || null)
      const last = steps[steps.length - 1]
      setStatusMessage(last?.status === 'running' ? toolProgress(last.tool_id, last.summary) : null)
    }
    const waiting = turn.waiting?.find((ask) => !answeredRef.current.has(ask.request_id))
    if (waiting) {
      setPendingTool((current) => current ?? promptFor(waiting))
      setStatusMessage(t('status.waitingForPermission', { tool: toolDisplayName(waiting.tool_id) }))
    }
    // t and queryClient are stable; dataUpdatedAt brings each new answer here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId, turn, turnQuery.dataUpdatedAt, sendingHere, clearWatched])

  // A followed turn belongs to its chat, and output ends with its turn.
  useEffect(() => {
    if (watchedRef.current && watchedRef.current !== selectedId) clearWatched()
    setCommandOutput('')
  }, [selectedId, clearWatched])
  useEffect(() => {
    if (!isSending) setCommandOutput('')
  }, [isSending])

  // The event stream is opened once. Its handler reads the current chat,
  // model locations, and completion handler from this ref; depending on
  // them reopened the stream on nearly every render and dropped events.
  const browser = useBrowserView(selectedId ?? null)
  const eventContext = useRef({ selectedId, handleChatComplete, modelLocations, swarmEvent: chatSwarms.onEvent, browserStep: browser.expect })
  eventContext.current = { selectedId, handleChatComplete, modelLocations, swarmEvent: chatSwarms.onEvent, browserStep: browser.expect }

  useEffect(() => {
    const unsubscribe = subscribeEvents({
      onEvent: (event) => {
        const { selectedId, handleChatComplete, modelLocations, swarmEvent, browserStep } = eventContext.current
        // A swarm's lanes, and its agents' questions (#1135).
        swarmEvent(event)
        const eventChat = event.payload?.conversation_id as string | undefined
        // A page under an answer uses its tools without an answer being made (#587).
        const forPage = Boolean(event.payload?.page)
        if (forPage && event.type.startsWith('tool.') && event.type !== 'tool.requested' && event.type !== 'tool.decided') return
        const inView = !eventChat || eventChat === selectedId || eventChat === streamingConvRef.current
        // A chat that's new here, such as one just started in the terminal.
        if (eventChat && !inView && (event.type === 'tool.started' || event.type === 'chat.complete')) {
          void queryClient.invalidateQueries({ queryKey: ['conversations'] })
        }
        // Work in this chat that wasn't sent from here: follow it (#1017).
        if (
          eventChat &&
          eventChat === selectedId &&
          !forPage &&
          eventChat !== streamingConvRef.current &&
          eventChat !== watchedRef.current &&
          (event.type === 'tool.requested' || event.type === 'tool.started' || event.type === 'tool.output')
        ) {
          completedConvRef.current = null
          setWatchedChat(eventChat)
          void queryClient.invalidateQueries({ queryKey: ['messages', eventChat] })
          void queryClient.invalidateQueries({ queryKey: ['turn', eventChat] })
        }
        if (event.type === 'tool.decided') {
          const requestId = event.payload?.request_id as string | undefined
          if (requestId) {
            answeredRef.current.add(requestId)
            setPendingTool((current) => (current?.requestId === requestId ? null : current))
          }
        }
        if (event.type === 'tool.output') {
          const text = event.payload?.text as string | undefined
          if (inView && text) setCommandOutput((current) => addOutput(current, text))
        }
        if (event.type === 'tool.requested') {
          const payload = event.payload as ToolRequestedPayload | undefined
          if (!payload?.request_id || !payload.tool_id) return
          const conversationId = payload.conversation_id
          if (
            conversationId &&
            conversationId !== selectedId &&
            conversationId !== streamingConvRef.current
          ) {
            return
          }
          setPendingTool(promptFor(payload))
          if (forPage) return
          setStatusMessage(t('status.waitingForPermission', { tool: toolDisplayName(payload.tool_id) }))
        }
        if (event.type === 'tool.started') {
          if (!inView) return
          setCommandOutput('')
          const toolId = event.payload?.tool_id as string | undefined
          if (toolId?.startsWith('browser.')) browserStep()
          const summary = event.payload?.summary as string | undefined
          setStatusMessage(toolProgress(toolId, summary, mediaSlowRef.current))
          const kind = mediaKindOf(toolId)
          setMedia(kind ? { kind, progress: { stage: 'starting', step: 0, steps: 0, secondsLeft: 0 } } : null)
          if (toolId) {
            setToolTraces((current) => [
              ...current,
              { label: toolDisplayName(toolId), detail: summary || '', status: 'running' },
            ])
          }
        }
        if (event.type === 'tool.progress') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const kind = mediaKindOf(event.payload?.tool_id as string | undefined)
          const progress = mediaProgressFrom(event.payload)
          if (kind && progress) setMedia({ kind, progress })
        }
        if ((event.type === 'tool.completed' || event.type === 'tool.failed') && !inView) return
        if (event.type === 'tool.completed' || event.type === 'tool.failed') {
          setMedia(null)
        }
        if (event.type === 'tool.completed') {
          const ms = Number(event.payload?.duration_ms)
          const done = Number.isFinite(ms) && ms >= 0 ? t('tools.completedIn', { ms: Math.round(ms) }) : t('tools.completed')
          setStatusMessage(t('status.checkingSources'))
          setToolFailure(null)
          setToolTraces((current) => {
            const next = [...current]
            for (let i = next.length - 1; i >= 0; i -= 1) {
              if (next[i].status === 'running') {
                next[i] = { ...next[i], status: done }
                break
              }
            }
            return next
          })
        }
        if (event.type === 'tool.failed') {
          if (event.payload?.malformed) return
          const toolId = event.payload?.tool_id as string | undefined
          const label = toolId ? toolDisplayName(toolId) : t('tools.unnamed')
          setToolFailure(label)
          setStatusMessage(t('status.toolFailed', { tool: label }))
          setToolTraces((current) => {
            const next = [...current]
            for (let i = next.length - 1; i >= 0; i -= 1) {
              if (next[i].status === 'running') {
                next[i] = { ...next[i], status: t('tools.traceFailed') }
                break
              }
            }
            return next
          })
        }
        // A turn that wouldn't fit compacts first (#342).
        if (event.type === 'chat.compacting') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && (conversationId === selectedId || conversationId === streamingConvRef.current)) {
            setStatusMessage(t('compact.compacting'))
          }
        }
        if (event.type === 'memory.learned') {
          const conversationId = event.payload?.conversation_id as string | undefined
          const count = Number(event.payload?.count ?? 0)
          if (conversationId && count > 0) {
            setLearned((prev) => ({ conversationId, count: (prev?.conversationId === conversationId ? prev.count : 0) + count }))
          }
        }
        if (event.type === 'chat.summarized') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId) void queryClient.invalidateQueries({ queryKey: ['summary', conversationId] })
        }
        if (event.type === 'orchestration.role') {
          const payload = event.payload as OrchestrationRolePayload | undefined
          const conversationId = payload?.conversation_id
          if (
            conversationId &&
            conversationId !== selectedId &&
            conversationId !== streamingConvRef.current
          ) {
            return
          }
          if (!payload?.role) return
          const nodeName =
            payload.node_name ||
            modelLocations.find((n) => n.node_id === payload.node_id)?.node_name ||
            payload.node_id
          setTeamSteps((current) => {
            if (current.some((step) => step.role === payload.role)) {
              return current.map((step) =>
                step.role === payload.role
                  ? { role: payload.role, nodeId: payload.node_id, nodeName }
                  : step,
              )
            }
            return [
              ...current,
              { role: payload.role, nodeId: payload.node_id, nodeName },
            ]
          })
          setStatusMessage(
            nodeName
              ? t('status.roleOn', { role: formatRoleLabel(payload.role), computer: nodeName })
              : t('status.roleRunning', { role: formatRoleLabel(payload.role) }),
          )
        }
        if (event.type === 'chat.model_routed') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (!conversationId || (conversationId !== selectedId && conversationId !== streamingConvRef.current)) return
          const routedId = event.payload?.model_id as string | undefined
          if (routedId) setRoutedModel({ chatId: conversationId, modelId: routedId })
          const name = (event.payload?.model_name as string | undefined) || routedId
          if (name) setStatusMessage(t(event.payload?.fallback ? 'status.switchingTo' : 'status.using', { model: name }))
        }
        if (event.type === 'plan.created' || event.type === 'plan.step' || event.type === 'chat.verifying') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          if (event.type === 'chat.verifying') {
            setStatusMessage(t('status.verifying'))
          } else if (event.type === 'plan.created') {
            const steps = (event.payload?.steps as string[] | undefined) ?? []
            setPlanSteps(steps.map((step) => ({ step, status: 'pending' })))
            setStatusMessage(t('status.workingThrough', { count: steps.length }))
          } else {
            const index = Number(event.payload?.index)
            const status = event.payload?.status as 'running' | 'done' | 'failed'
            setPlanSteps((cur) => cur.map((s, i) => (i === index ? { ...s, status } : s)))
            if (status === 'running') setStatusMessage(t('status.workingOn', { step: event.payload?.step as string }))
            else setStatusMessage(t('status.puttingTogether'))
          }
        }
        if (event.type === 'chat.stopped') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (!conversationId) return
          // The kept part of the answer is saved; show it in every window.
          queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
          if (conversationId === streamingConvRef.current) {
            streamingConvRef.current = null
            completedConvRef.current = conversationId
            setIsSending(false)
            setStreamingContent(null)
            setStatusMessage(null)
            setPendingTool(null)
            setPlanSteps([])
          } else if (conversationId === watchedRef.current) {
            clearWatched()
          }
          if (conversationId !== streamingConvRef.current && conversationId === completedConvRef.current) {
            completedConvRef.current = null
          }
        }
        if (event.type === 'chat.making_file') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const name = event.payload?.name as string | undefined
          setStatusMessage(name ? t('status.writingNamed', { name }) : t('status.writingFile'))
        }
        // A reasoning model thinks before it writes (#701).
        if (event.type === 'chat.reasoning') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          setStatusMessage(event.payload?.state === 'started' ? t('status.reasoning') : t('status.generating'))
        }
        // Toskar is making a picture or a clip the message asked for.
        if (event.type === 'chat.making_media') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const kind = event.payload?.kind as string | undefined
          // Without a GPU here, or short on memory, say it takes a while.
          const slow = event.payload?.slow === true
          mediaSlowRef.current = slow
          if (kind === 'video') setStatusMessage(slow ? t('status.makingVideoSlow') : t('status.makingVideo'))
          else if (kind === 'edit') setStatusMessage(slow ? t('status.changingImageSlow') : t('status.changingImage'))
          else setStatusMessage(slow ? t('status.makingImageSlow') : t('status.makingImage'))
        }
        // Only a sleeping computer has the model, so it's woken first (#1362).
        if (event.type === 'chat.waking') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const computer = event.payload?.node_name as string | undefined
          setStatusMessage(event.payload?.state === 'waking' && computer ? t('status.waking', { computer }) : t('status.generating'))
        }
        // The chosen model can't answer yet, and the turn waits for it.
        if (event.type === 'chat.waiting_for_model') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const model = (event.payload?.model_name as string | undefined) ?? ''
          const behind = (event.payload?.behind as string[] | undefined) ?? []
          if (event.payload?.state !== 'waiting') setStatusMessage(t('status.generating'))
          else if (behind.length > 0) setStatusMessage(t('status.waitingBehind', { model, behind: behind.join(', ') }))
          else setStatusMessage(t('status.waitingForModel', { model }))
        }
        if (event.type === 'chat.lookup') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const query = event.payload?.query as string | undefined
          setStatusMessage(query ? t('status.searchingWebFor', { query }) : t('status.searchingWeb'))
        }
        if (event.type === 'model.load.started') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const nodeId = event.payload?.node_id as string | undefined
          const role = event.payload?.role as string | undefined
          const nodeName =
            (event.payload?.node_name as string | undefined) ||
            modelLocations.find((n) => n.node_id === nodeId)?.node_name
          // A model already loaded starts answering at once (#498).
          if (event.payload?.cold === false) {
            setStatusMessage(nodeName ? t('status.generatingOn', { computer: nodeName }) : t('status.generating'))
            return
          }
          const model = event.payload?.model_name as string | undefined
          const expected = Number(event.payload?.expected_ms) || 0
          setStatusMessage(
            model && nodeName && expected > 0
              ? t('status.loadingNamedOnAbout', { model, computer: nodeName, time: aboutSeconds(expected) })
              : model && nodeName
                ? t('status.loadingNamedOn', { model, computer: nodeName })
                : role && nodeName
                  ? t('status.loadingRoleOn', { role: formatRoleLabel(role), computer: nodeName })
                  : nodeName
                    ? t('status.loadingModelOn', { computer: nodeName })
                    : t('status.loadingModel'),
          )
        }
        if (event.type === 'model.load.completed') {
          const nodeId = event.payload?.node_id as string | undefined
          const role = event.payload?.role as string | undefined
          const nodeName =
            (event.payload?.node_name as string | undefined) ||
            modelLocations.find((n) => n.node_id === nodeId)?.node_name
          setStatusMessage(
            role && nodeName
              ? t('status.roleGeneratingOn', { role: formatRoleLabel(role), computer: nodeName })
              : nodeName
                ? t('status.generatingOn', { computer: nodeName })
                : t('status.generating'),
          )
        }
        if (event.type === 'chat.token') {
          if (streamingConvRef.current) return
          const payload = event.payload as ChatTokenPayload | undefined
          if (!payload?.conversation_id || payload.conversation_id !== selectedId) {
            return
          }
          if (payload.conversation_id === completedConvRef.current) return
          setStatusMessage(null)
          if (payload.replace) {
            setStreamingContent(payload.content || null)
          } else if (payload.content) {
            setStreamingContent((current) => (current ?? '') + payload.content)
          }
        }
        // An automation made from this chat posted its result here (#204).
        if (event.type === 'automation.completed') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId) {
            void queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
            void queryClient.invalidateQueries({ queryKey: ['conversations'] })
          }
        }
        // An answer's links were checked after it was saved (#209): read
        // it again for what didn't open.
        if (event.type === 'chat.links_checked') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId) void queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
        }
        if (event.type === 'chat.complete') {
          const conversationId = event.payload?.conversation_id as string | undefined
          const nextUsage = parseContextUsage(event.payload?.context)
          if (nextUsage && conversationId) usageByChat.set(conversationId, nextUsage)
          if (
            nextUsage &&
            conversationId &&
            conversationId === (streamingConvRef.current ?? selectedId)
          ) {
            setContextUsage(nextUsage)
          }
          const answeredBy = event.payload?.model_id as string | undefined
          if (conversationId && answeredBy && conversationId === (streamingConvRef.current ?? selectedId)) {
            setRoutedModel({ chatId: conversationId, modelId: answeredBy })
          }
          if (conversationId) {
            // A turn finished that this tab did not start (another window),
            // so later turns in it may stream here again.
            if (conversationId !== streamingConvRef.current && conversationId === completedConvRef.current) {
              completedConvRef.current = null
            }
            handleChatComplete(conversationId)
            if (conversationId === watchedRef.current) clearWatched()
            // The answer is saved by now; the stream's end can come first,
            // and a fetch then would show the version it replaced (#447).
            if (conversationId === selectedId) {
              queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
            }
          }
        }
        if (event.type === 'knowledge.retrieved') {
          const conversationId = event.payload?.conversation_id as string | undefined
          if (conversationId && conversationId !== selectedId && conversationId !== streamingConvRef.current) return
          const passages = Number(event.payload?.passages) || 0
          const names = (event.payload?.sources as string[] | undefined) ?? []
          const source = names[0] ?? t('status.yourKnowledge')
          setStatusMessage(
            passages === 0
              ? t('status.checkedKnowledge')
              : names.length > 1
                ? t('status.foundPassagesMore', { count: passages, source, more: names.length - 1 })
                : t('status.foundPassages', { count: passages, source }),
          )
        }
        if (event.type === 'chat.error') {
          if (!inView) return
          if (eventChat && eventChat === watchedRef.current) clearWatched()
          setIsSending(false)
          setStreamingContent(null)
          streamingConvRef.current = null
          setStatusMessage(null)
          setPendingTool(null)
          setSendError((event.payload?.message as string) || t('send.generationFailed'))
        }
      },
    })
    return unsubscribe
    // queryClient and t are stable; everything else is read through eventContext.
  }, [queryClient, t, clearWatched])

  const setProfile = (profileId: string) => {
    setDraftProfileId(profileId)
    if (selectedId) {
      updateConversation.mutate({ id: selectedId, profile_id: profileId })
    }
  }

  const chooseRunMode = (mode: RunMode) => {
    setRunMode(mode)
    setExecutionAsked(true)
  }

  const enableInternet = async () => {
    if (!activeProfile) return
    const tools = setCapability(activeProfile.tools ?? [], 'internet', true)
    await api.updateProfile(activeProfile.id, { ...activeProfile, tools })
    await queryClient.invalidateQueries({ queryKey: ['profiles'] })
    setCapabilityNotice(null)
  }

  const setModel = (modelId: string) => {
    setModelChoice({ chatId: selectedId, modelId })
    setDraftModelId(modelId)
    if (selectedId) {
      updateConversation.mutate({ id: selectedId, model_id: modelId })
    }
  }

  const ensureModelReady = async (): Promise<string | null> => {
    if (modelIdForChat) return modelIdForChat
    const catalog = modelsQuery.data ?? []
    const candidate =
      catalog.find((m) => m.installed || (m.installed_on?.length ?? 0) > 0)?.id ||
      activeProfile?.roles?.find((r) => r.model_id)?.model_id ||
      catalog[0]?.id
    if (!candidate) return null

    const already =
      catalog.find((m) => m.id === candidate)?.installed ||
      (catalog.find((m) => m.id === candidate)?.installed_on?.length ?? 0) > 0
    if (already) return candidate

    if (downloadBehavior === 'ask') {
      const name =
        catalog.find((m) => m.id === candidate)?.display_name || candidate
      const ok = window.confirm(t('send.confirmDownload', { model: name }))
      if (!ok) return null
    }

    setStatusMessage(t('status.downloadingModel'))
    await api.installModel(candidate, { wait: true })
    await queryClient.invalidateQueries({ queryKey: ['models'] })
    setDraftModelId(candidate)
    return candidate
  }

  const addFiles = (list: FileList | File[]) => {
    for (const file of Array.from(list)) {
      const key = `${file.name}-${file.size}-${Math.random().toString(36).slice(2)}`
      const base: PendingFile = { key, name: file.name, size: file.size, status: 'uploading' }
      if (!isAttachable(file.name)) {
        setPendingFiles((cur) => [...cur, { ...base, status: 'error', error: t('attachments.unsupported') }])
        continue
      }
      if (file.size > MAX_ATTACH_BYTES) {
        setPendingFiles((cur) => [...cur, { ...base, status: 'error', error: t('attachments.tooLarge') }])
        continue
      }
      setPendingFiles((cur) => [...cur, base])
      void (async () => {
        try {
          const uploaded = await api.uploadArtifact(await readUpload(file), selectedId ?? undefined)
          if (!uploaded) throw new Error(t('attachments.addFailed'))
          setPendingFiles((cur) => cur.map((f) => (f.key === key ? { ...f, status: 'ready', file: uploaded } : f)))
        } catch (err) {
          const error = err instanceof Error ? err.message : t('attachments.addFailed')
          setPendingFiles((cur) => cur.map((f) => (f.key === key ? { ...f, status: 'error', error } : f)))
        }
      })()
    }
  }

  const removePendingFile = (key: string) => {
    setPendingFiles((cur) => {
      const gone = cur.find((f) => f.key === key)
      if (gone?.file) void api.deleteArtifact(gone.file.id).catch(() => undefined)
      return cur.filter((f) => f.key !== key)
    })
  }

  // A setup offered in an answer finishes the request once it is ready
  // (Gungnir §29); the card holds a stable callback to the latest send.
  const sendRef = useRef<(text: string, attachments?: string[]) => void>(() => {})
  useEffect(() => {
    sendRef.current = (text: string, attachments?: string[]) => {
      // The files are the ones already in the chat, found by id.
      const known = (queryClient.getQueryData<Message[]>(['messages', selectedId]) ?? []).flatMap((m) => m.meta?.files ?? [])
      const files = attachments?.flatMap((id) => known.filter((f) => f.id === id).slice(0, 1))
      void sendMessage(text, undefined, files && files.length > 0 ? files : undefined)
    }
  })
  const continueAfterSetup = useCallback((text: string, attachments?: string[]) => sendRef.current(text, attachments), [])

  /**
   * Sends a message, or with branch, answers from a point in the chat as a
   * new version there (#447): retryOf asks an answer's question again,
   * editOf sends the text in place of a sent message, and modelId answers
   * with another model.
   */
  const sendMessage = async (
    overrideText?: string,
    branch?: { retryOf?: string; editOf?: string; modelId?: string; makeRoom?: boolean; wait?: boolean },
    resendFiles?: FileRef[],
    researchPlan?: string[],
  ) => {
    if (!branch && editing && overrideText == null) branch = { editOf: editing }
    const current = queryClient.getQueryData<Message[]>(['messages', selectedId]) ?? []
    const branchAt = branch?.retryOf ?? branch?.editOf
    const branchIndex = branchAt ? current.findIndex((m) => m.id === branchAt) : -1
    if (branch?.retryOf) {
      const question = branchIndex > 0 ? current[branchIndex - 1] : undefined
      if (!question || question.role !== 'user') return
      overrideText = question.content
    }
    const readyFiles = overrideText == null ? pendingFiles.filter((f) => f.status === 'ready' && f.file) : []
    if (overrideText == null && pendingFiles.some((f) => f.status === 'uploading')) {
      setSendError(t('send.waitForFiles'))
      return
    }
    // A file on its own is a request to look at it.
    const typed = (overrideText ?? draft).trim()
    const message = typed || (readyFiles.length > 0 ? t('send.summarizeFile', { count: readyFiles.length }) : '')
    if (!message || isSending) return

    if (defaultExecution === 'ask' && !executionAsked && runMode == null) {
      setSendError(t('send.chooseRunOn'))
      return
    }

    let modelId: string | undefined = branch?.modelId ?? modelIdForChat
    if (!modelId) {
      try {
        modelId = (await ensureModelReady()) ?? undefined
      } catch (error) {
        setSendError(
          error instanceof Error
            ? error.message
            : t('send.downloadFailed'),
        )
        setStatusMessage(null)
        return
      }
      if (!modelId) {
        setSendError(t('send.installFirst'))
        return
      }
    }

    lastUserMessageRef.current = message
    followLatest()
    if (!branch?.retryOf) {
      setDraft('')
      setEditing(null)
    }
    // A request sent again after a setup keeps the files it was sent with.
    const attachments = resendFiles ?? readyFiles.map((f) => f.file!)
    // A swarm is for the message it was chosen for (#1135).
    const sentSwarm = overrideText == null && swarmMode ? swarmMode : undefined
    if (sentSwarm) setSwarmMode(null)
    if (overrideText == null) setPendingFiles([])
    setIsSending(true)
    setSendError(null)
    setModelFailure(null)
    setResponseInterrupted(false)
    setToolFailure(null)
    const catalog = modelsQuery.data ?? []
    // Auto chooses a capable model itself, so there is nothing to warn about.
    const activeModel = modelId === AUTO_MODEL_ID ? null : (catalog.find((item) => item.id === modelId) ?? chatModel)
    setCapabilityNotice(capabilityGap(message, activeModel, catalog, { terminalAllowed, internetAllowed }))
    setToolTraces([])
    setToolDetailsOpen(false)
    setStatusMessage(t('status.starting'))
    setTeamSteps([])
    setPlanSteps([])
    setPendingTool(null)
    setStreamingContent('')
    streamingTextRef.current = ''
    completedConvRef.current = null
    stoppedRef.current = false

    let conversationId = selectedId
    try {
      if (!conversationId) {
        const created = await api.createConversation({
          title: message.length > 48 ? `${message.slice(0, 48)}…` : message,
          profile_id: profileIdForChat,
          model_id: modelId,
          project_id: draftProjectId || undefined,
        })
        if (!created?.id) {
          throw new Error(t('send.startFailed'))
        }
        conversationId = created.id
        if (memoryOffDraft) {
          await api.updateConversation(created.id, { memory_off: true })
          setMemoryOffDraft(false)
        }
        setSelectedId(conversationId)
        await queryClient.invalidateQueries({ queryKey: ['conversations'] })
      }

      streamingConvRef.current = conversationId
      const controller = new AbortController()
      abortRef.current = controller

      // A new chat's first fetch can return before the message is saved and
      // wipe the message shown below; cancel it so the message stays.
      await queryClient.cancelQueries({ queryKey: ['messages', conversationId] })

      queryClient.setQueryData<Message[]>(['messages', conversationId], (current) => {
        // A retry or an edit ends the chat at its point until the answer
        // comes; the earlier version stays on the server.
        if (branchIndex >= 0) current = (current ?? []).slice(0, branchIndex)
        if (branch?.retryOf) return current ?? []
        const optimistic: Message = {
          id: `optimistic-${Date.now()}`,
          conversation_id: conversationId!,
          role: 'user',
          content: message,
          created_at: new Date().toISOString(),
          meta: attachments.length > 0 ? { files: attachments } : undefined,
        }
        return [...(current ?? []), optimistic]
      })

      await streamChat({
        body: {
          conversation_id: conversationId,
          profile_id: profileIdForChat,
          model_id: modelId,
          message,
          stream: true,
          execution: effectiveRunMode,
          effort: researchPlan ? 'research' : effort,
          research_sources: (researchPlan || effort === 'research') && researchSources !== 'both' ? researchSources : undefined,
          research_plan_first: !researchPlan && effort === 'research' && planFirst ? true : undefined,
          research_plan: researchPlan,
          thinking: thinkingToSend(chatModelThinks, chatModelAnswersFirst, thinking),
          attachments: attachments.length > 0 ? attachments.map((f) => f.id) : undefined,
          retry_of: branch?.retryOf,
          edit_of: branch?.editOf,
          make_room: branch?.makeRoom || undefined,
          wait_for_model: (modelId !== AUTO_MODEL_ID && (branch?.wait || waitChosen)) || undefined,
          swarm: sentSwarm,
        },
        signal: controller.signal,
        onToken: (content) => {
          if (streamingConvRef.current !== conversationId) return
          setStatusMessage(null)
          setToolFailure(null)
          streamingTextRef.current += content
          setStreamingContent((current) => (current ?? '') + content)
        },
        // What was shown changed, or was taken back for a tool call (#1006).
        onReplace: (content) => {
          if (streamingConvRef.current !== conversationId) return
          streamingTextRef.current = content
          setStreamingContent(content || null)
        },
        onDone: () => {
          if (streamingConvRef.current !== conversationId) return
          if (!streamingTextRef.current.trim()) {
            setIsSending(false)
            streamingConvRef.current = null
            setStatusMessage(null)
            setModelFailure({
              kind: 'model_health',
              reason: 'runtime_error',
              message: t('send.noReply'),
            })
            queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
            return
          }
          handleChatComplete(conversationId!)
        },
        onError: (errMessage, code) => {
          setIsSending(false)
          streamingConvRef.current = null
          setStatusMessage(null)
          if (stoppedRef.current) {
            queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
            return
          }
          const failure = parseModelFailure(errMessage)
          const partial = streamingTextRef.current.trim()
          if (failure) {
            setModelFailure(failure)
            setSendError(null)
            setResponseInterrupted(failure.interrupted || partial.length > 0)
            setStreamingContent(partial ? streamingTextRef.current : null)
          } else {
            setStreamingContent(null)
            setResponseInterrupted(false)
            setSendError(errMessage || t('send.couldNotRespond'))
            if (code && errMessage) setSendErrorCode({ text: errMessage, code })
          }
          queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
        },
      })
    } catch (error) {
      setIsSending(false)
      setStreamingContent(null)
      streamingConvRef.current = null
      setStatusMessage(null)
      // Stop closes this window's stream; that is not a failure. The kept
      // part of the answer arrives with chat.stopped.
      if (stoppedRef.current || (error instanceof DOMException && error.name === 'AbortError')) {
        if (conversationId) queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
        return
      }
      if (error instanceof ApiError && error.code) {
        // The card explains the code in the App language; the service's text goes under Details.
        setSendError(error.serviceMessage)
        setSendErrorCode({ text: error.serviceMessage, code: error.code })
      } else {
        setSendError(error instanceof Error ? error.message : t('send.unreachable'))
      }
      if (conversationId) {
        queryClient.invalidateQueries({ queryKey: ['messages', conversationId] })
      }
    }
  }

  // A folder needs a chat to belong to, and Core to check it, so a new chat
  // starts here, named for the folder until it's renamed.
  const chooseFolder = async (project: string) => {
    let created: string | null = null
    try {
      let id = selectedId
      if (!id) {
        const chat = await api.createConversation({
          title: folderName(project),
          profile_id: profileIdForChat,
          model_id: modelIdForChat,
          project_id: draftProjectId || undefined,
        })
        if (!chat?.id) throw new Error(t('send.startFailed'))
        id = created = chat.id
      }
      await api.updateConversation(id, { project })
      await queryClient.invalidateQueries({ queryKey: ['conversations'] })
      if (id !== selectedId) setSelectedId(id)
    } catch (err) {
      if (created) await api.deleteConversation(created).catch(() => undefined)
      const shown = shownError(err)
      throw new Error(errorText(shown.code, shown.error, shown.details), { cause: err })
    }
  }

  // Moves the open chat out of its project, or a new chat out of the one
  // it was going to start in.
  const removeFromProject = useMutation({
    mutationFn: (id: string) => api.updateConversation(id, { project_id: '' }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
      void queryClient.invalidateQueries({ queryKey: ['projects'] })
    },
    // Shown in the chat, where Remove from project was chosen.
    onError: (err) => {
      const shown = shownError(err)
      setSendError(errorText(shown.code, shown.error, shown.details))
    },
  })

  const handleStop = () => {
    stoppedRef.current = true
    // Stop the run on the computer too, not only this window's stream (§67).
    const running = streamingConvRef.current ?? selectedId
    if (running) void api.stopChat(running).catch(() => undefined)
    abortRef.current?.abort()
    setIsSending(false)
    setWatchedChat(null)
    turnShownRef.current = null
    completedConvRef.current = running
    // The saved answer carries its steps.
    setToolTraces([])
    setStreamingContent(null)
    streamingConvRef.current = null
    setStatusMessage(null)
    setPendingTool(null)
    if (selectedId) {
      queryClient.invalidateQueries({ queryKey: ['messages', selectedId] })
    }
  }

  // Ends the reply, and closes the page with its sign-ins (#1370).
  const stopBrowser = () => {
    if (!selectedId) return
    handleStop()
    browser.setView({ open: false, version: 0, taken_over: false })
    void api.closeBrowser(selectedId).catch(() => undefined)
  }

  // A swarm's lanes (#1135): each agent's computer and model by name, and
  // its Stop and Open.
  const nodeName = (id: string) => nodesQuery.data?.find((n) => n.id === id)?.name || id
  const modelName = (id: string) => (modelsQuery.data ?? []).find((m) => m.id === id)?.display_name || id
  const stopAgent = (conversationId: string) => void api.stopChat(conversationId).catch(() => undefined)
  const openChat = (conversationId: string) => setSelectedId(conversationId)
  const decideAgentTool = async (ask: AgentApproval, allow: boolean, allowSession: boolean) => {
    try {
      await api.decideTool({ request_id: ask.request_id, allow, allow_session: allowSession })
      chatSwarms.markAnswered(ask.request_id)
    } catch (error) {
      setSendError(error instanceof Error ? error.message : t('tools.decideFailed'))
    }
  }
  const swarmLanes = (view: (typeof chatSwarms.views)[number], defaultOpen: boolean) => (
    <SwarmLanes
      key={view.id}
      view={view}
      defaultOpen={defaultOpen}
      nodeName={nodeName}
      modelName={modelName}
      onStop={stopAgent}
      onOpen={openChat}
    />
  )

  const handleDelete = (conversation: Conversation, event: MouseEvent) => {
    event.preventDefault()
    event.stopPropagation()
    setListError(null)
    // Native window.confirm is unreliable in the Wails WebView — use in-app confirm.
    setPendingDelete([conversation])
  }

  const confirmDelete = () => {
    if (!pendingDelete) return
    const ids = pendingDelete.map((c) => c.id)
    setPendingDelete(null)
    setListError(null)
    finishPendingDelete()
    setHiddenIds((current) => new Set([...current, ...ids]))
    const reopen = selectedId && ids.includes(selectedId) ? selectedId : null
    if (reopen) {
      setSelectedId(null)
      setSendError(null)
      setStreamingContent(null)
      setTeamSteps([])
      setPlanSteps([])
    }
    const entry = { ids, reopen }
    undoRef.current = entry
    setUndoable(entry)
    undoTimer.current = window.setTimeout(() => finishPendingDelete(), UNDO_MS)
  }

  const undoDelete = () => {
    const pending = undoRef.current
    if (!pending) return
    if (undoTimer.current !== null) window.clearTimeout(undoTimer.current)
    undoTimer.current = null
    undoRef.current = null
    setUndoable(null)
    setHiddenIds((current) => new Set([...current].filter((id) => !pending.ids.includes(id))))
    if (pending.reopen) setSelectedId(pending.reopen)
  }

  const startRename = (conversation: Conversation, event?: MouseEvent) => {
    event?.stopPropagation()
    setRenamingId(conversation.id)
    setRenameValue(conversation.title)
  }

  const commitRename = () => {
    if (!renamingId || !renameValue.trim()) {
      setRenamingId(null)
      return
    }
    updateConversation.mutate({ id: renamingId, title: renameValue.trim() })
  }

  const startNewChat = () => {
    setSelectedId(null)
    // New chat in the header or history starts outside any project.
    setDraftProjectId(null)
    // A new chat starts with the default profile, not the last one used.
    setDraftProfileId(null)
    setSendError(null)
    setCapabilityNotice(null)
    setToolFailure(null)
    setToolTraces([])
    setToolDetailsOpen(false)
    setStreamingContent(null)
    setTeamSteps([])
    setPlanSteps([])
    setDraft('')
    setListError(null)
    if (defaultExecution === 'ask') {
      setRunMode(null)
      setExecutionAsked(false)
    }
    if (!(chatHistoryPinned && canPinHistory)) {
      setHistoryOpen(false)
    }
    composerRef.current?.focus()
  }

  useEffect(() => {
    if (chatHistoryPinned && canPinHistory) {
      setHistoryOpen(true)
    }
  }, [chatHistoryPinned, canPinHistory])

  const messages = messagesQuery.data ?? []
  useEffect(() => {
    if (!foundMessage || !messagesQuery.data?.some((m) => m.id === foundMessage)) return
    const frame = requestAnimationFrame(() => {
      if (showMessage(foundMessage)) setShownMessage(foundMessage)
      setFoundMessage(null)
    })
    return () => cancelAnimationFrame(frame)
  }, [foundMessage, messagesQuery.data, showMessage])
  useEffect(() => {
    if (!shownMessage) return
    const id = setTimeout(() => setShownMessage(null), 2500)
    return () => clearTimeout(id)
  }, [shownMessage])
  // Each finished swarm folds above its answer; one still at work shows live (#1135).
  const swarmAnswers = swarmsByAnswer(messages, chatSwarms.views)
  const attachedSwarms = new Set([...swarmAnswers.values()].flat().map((v) => v.id))
  const liveSwarms = chatSwarms.views.filter((v) => !attachedSwarms.has(v.id))

  // Retry and edit (#447).
  const startEdit = (message: Message) => {
    setEditing(message.id)
    setDraft(message.content)
    composerRef.current?.focus()
  }
  const cancelEdit = () => {
    setEditing(null)
    setDraft('')
  }
  const showVersion = async (id: string) => {
    if (!selectedId) return
    const shown = await api.showMessageVersion(selectedId, id)
    if (shown) queryClient.setQueryData(['messages', selectedId], shown)
  }
  const retryModels = [
    { id: AUTO_MODEL_ID, name: t('versions.auto') },
    ...installedModels.map((m) => ({ id: m.id, name: m.display_name || m.id })),
  ]
  const streamingText = streamingContent == null ? '' : displayChatText(streamingContent)
  const replyInProgress = isSending && streamingText.length === 0
  // Ratatoskr: thinking while a reply is written, delivering when it runs
  // on a paired computer. Only events for this chat, or with no chat, count.
  const replyMascot = useMascotState({
    busy: isSending,
    react: ['think', 'deliver'],
    localNodeId: nodesQuery.data?.find((n) => n.is_local)?.id,
    accept: (event) => {
      const conv = event.payload?.conversation_id as string | undefined
      return !conv || conv === selectedId || conv === streamingConvRef.current
    },
  })
  const showLanding = !selectedId && !draft.trim() && !isSending
  // On the landing page the hero's mascot shows a problem, so the cards below
  // it go without one (one mascot per view).
  const landingError = showLanding && Boolean(modelFailure || sendError)
  const historyMode = chatHistoryPinned && canPinHistory ? 'pinned' : 'overlay'
  const showPinnedSidebar = historyOpen && historyMode === 'pinned'

  const runOnTitle = effectiveRunMode === 'automatic' ? t('composer.runOnAutomatic') : t('composer.runOnLocal')
  // Run on stays in view while Settings asks for a choice before sending.
  const needsRunOn = defaultExecution === 'ask' && !executionAsked && runMode == null
  const memoryOff = selectedConversation ? Boolean(selectedConversation.memory_off) : memoryOffDraft
  // The Options button names what differs from the defaults, so the chat's
  // setup shows without opening it.
  const optionsSummary = [
    sortedProfiles.find((p) => p.id === profileIdForChat)?.name,
    effort !== 'auto' ? t(`effort.${effort}.label`) : '',
    !needsRunOn && runMode === 'local' ? t('composer.thisComputer') : '',
    canWaitForModel && waitsForModel ? t('composer.waitForModel') : '',
    settingsQuery.data?.memory_enabled !== false && memoryOff ? t('memory.off') : '',
  ]
    .filter(Boolean)
    .join(' · ')

  const keepTrying = () => {
    setModelFailure(null)
    setResponseInterrupted(false)
    void sendMessage(lastUserMessageRef.current, { wait: true })
  }

  const historyDrawer = (
    <ChatHistoryDrawer
      open={historyOpen}
      mode={historyMode}
      conversations={visibleConversations}
      pinnedIds={pinnedConversationIds}
      selectedId={selectedId}
      loading={conversationsQuery.isLoading}
      error={listError}
      loadError={conversationsQuery.isError ? conversationsQuery.error : undefined}
      onRetry={() => void conversationsQuery.refetch()}
      retrying={conversationsQuery.isFetching}
      drawerPinned={chatHistoryPinned}
      canPinDrawer={canPinHistory}
      keepDays={settingsQuery.data?.chat_keep_days}
      renamingId={renamingId}
      renameValue={renameValue}
      onRenameValueChange={setRenameValue}
      onCommitRename={commitRename}
      onCancelRename={() => setRenamingId(null)}
      onClose={() => setHistoryOpen(false)}
      onNewChat={startNewChat}
      onSelect={(id, messageId) => {
        setSelectedId(id)
        setFoundMessage(messageId ?? null)
        if (historyMode === 'overlay') {
          setHistoryOpen(false)
        }
      }}
      onRename={(conversation) => startRename(conversation)}
      onTogglePin={togglePinnedConversation}
      onDelete={handleDelete}
      onDeleteMany={(chats) => {
        setListError(null)
        setPendingDelete(chats)
      }}
      projects={projectsQuery.isSuccess ? projectsQuery.data : undefined}
      onOpenProject={(id) => navigate(`/projects/${encodeURIComponent(id)}`)}
      onNewProject={() => setNewProjectOpen(true)}
      onOpenLists={member ? () => navigate('/lists') : undefined}
      onOpenPrivate={member ? () => navigate('/private') : undefined}
      onMoveToProject={setMovingChat}
      onShare={allows('share_chats') ? setSharingChat : undefined}
      onToggleDrawerPinned={() => {
        const next = !chatHistoryPinned
        setChatHistoryPinned(next)
        if (next && canPinHistory) {
          setHistoryOpen(true)
        }
      }}
    />
  )

  const composer = (
    <form
      className={['composer', showLanding ? 'composer-landing' : ''].filter(Boolean).join(' ')}
      onSubmit={(event) => {
        event.preventDefault()
        void sendMessage()
      }}
      onDragOver={(event) => {
        if (event.dataTransfer.types.includes('Files')) event.preventDefault()
      }}
      onDrop={(event) => {
        if (event.dataTransfer.files.length === 0) return
        event.preventDefault()
        if (!isSending) addFiles(event.dataTransfer.files)
      }}
    >
      {pendingFiles.length > 0 ? (
        <div className="flex flex-wrap gap-1.5 px-3 pt-3">
          {pendingFiles.map((file) => (
            <PendingFileChip key={file.key} file={file} onRemove={() => removePendingFile(file.key)} />
          ))}
        </div>
      ) : null}
      <input
        ref={fileInputRef}
        type="file"
        multiple
        accept={accept}
        className="hidden"
        onChange={(event) => {
          if (event.target.files) addFiles(event.target.files)
          event.target.value = ''
        }}
      />
      {swarmMode ? (
        <div className="flex flex-wrap gap-1.5 px-3 pt-3">
          <span className="inline-flex items-center gap-1 rounded-full border border-norn/40 bg-norn/10 py-0.5 pe-1 ps-2.5 text-xs font-medium text-ink">
            {t('swarm.chip', { mode: t(`swarm.modes.${swarmMode}`) })}
            <button
              type="button"
              className="inline-flex h-5 w-5 items-center justify-center rounded-full text-ink-muted hover:bg-raised hover:text-ink"
              aria-label={t('swarm.chipRemove')}
              title={t('swarm.chipRemove')}
              disabled={isSending}
              onClick={() => setSwarmMode(null)}
            >
              <span aria-hidden>×</span>
            </button>
          </span>
        </div>
      ) : null}
      {editing ? (
        <div className="flex items-center justify-between gap-2 px-3 pt-2 text-xs text-ink-muted">
          <span>{t('versions.editing')}</span>
          <button type="button" className="text-primary hover:underline" onClick={cancelEdit}>
            {t('versions.cancelEdit')}
          </button>
        </div>
      ) : null}
      <textarea
        ref={composerRef}
        // What is typed takes its own direction; the empty box follows the page.
        dir={draft ? 'auto' : undefined}
        value={draft}
        rows={showLanding ? 3 : 1}
        onChange={(event) => setDraft(event.target.value)}
        onPaste={(event) => {
          if (event.clipboardData.files.length > 0) {
            event.preventDefault()
            addFiles(event.clipboardData.files)
          }
        }}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && !event.shiftKey) {
            event.preventDefault()
            void sendMessage()
          }
          // ↑ in an empty box edits the last message sent (#447).
          if (event.key === 'ArrowUp' && !draft && !editing) {
            const last = [...messages].reverse().find((m) => m.role === 'user' && !m.id.startsWith('optimistic-'))
            if (last && !last.meta?.private) {
              event.preventDefault()
              startEdit(last)
            }
          }
          if (event.key === 'Escape' && editing) {
            event.preventDefault()
            cancelEdit()
          }
        }}
        placeholder={t('composer.placeholder')}
        disabled={isSending}
        className="composer-input"
        aria-label={t('composer.message')}
      />
      <div className="composer-toolbar">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5 sm:gap-2">
{accept ? (
          <button
            type="button"
            className="composer-attach"
            onClick={() => fileInputRef.current?.click()}
            disabled={isSending}
            aria-label={t('composer.attach')}
            title={t('composer.attachHint')}
          >
            <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" aria-hidden>
              <path d="M13.5 7.5 8 13a3.5 3.5 0 0 1-5-5l6-6a2.3 2.3 0 0 1 3.3 3.3L6.4 11.2a1.2 1.2 0 0 1-1.6-1.6L10 4.4" />
            </svg>
          </button>
          ) : null}
          {needsRunOn ? (
            <label className="composer-select ring-1 ring-primary/50" title={runOnTitle}>
              <span className="composer-select-label">{t('composer.runOn')}</span>
              <select
                value={
                  runMode ??
                  (defaultExecution === 'ask' ? '' : effectiveRunMode)
                }
                disabled={isSending || updateConversation.isPending}
                onChange={(event) => chooseRunMode(event.target.value as RunMode)}
              >
                {defaultExecution === 'ask' && runMode == null ? (
                  <option value="" disabled>
                    {t('composer.choose')}
                  </option>
                ) : null}
                <option value="automatic">{t('composer.automatic')}</option>
                <option value="local">{t('composer.thisComputer')}</option>
              </select>
            </label>
          ) : null}
{/* Without choosing models, every chat uses Auto (#589). */}
          {allows('choose_model') ? (
          <label className="composer-select" title={t('composer.modelHint')}>
            <span className="composer-select-label">{t('composer.model')}</span>
            <select
              ref={modelSelectRef}
              value={modelIdForChat ?? ''}
              disabled={isSending || installedModels.length === 0}
              onChange={(event) => setModel(event.target.value)}
            >
              {installedModels.length === 0 ? (
                // "No model installed" only once the list has loaded.
                <option value="">
                  {modelsQuery.isError
                    ? t('composer.modelsFailed')
                    : modelsQuery.isSuccess
                      ? t('composer.noModel')
                      : t('composer.modelsLoading')}
                </option>
              ) : specializedModels.length === 0 ? (
                <>
                  <option value={AUTO_MODEL_ID}>{t('composer.auto')}</option>
                  {installedModels.map((model) => (
                    <option key={model.id} value={model.id}>
                      {model.display_name || model.id}
                      {model.status === 'external' ? t('composer.external') : ''}
                    </option>
                  ))}
                </>
              ) : (
                <>
                  <option value={AUTO_MODEL_ID}>{t('composer.auto')}</option>
                  <optgroup label={t('composer.models')}>
                    {installedModels.map((model) => (
                      <option key={model.id} value={model.id}>
                        {model.display_name || model.id}
                        {model.status === 'external' ? t('composer.external') : ''}
                      </option>
                    ))}
                  </optgroup>
                  <optgroup label={t('composer.specialized')}>
                    {specializedModels.map((model) => (
                      <option key={model.id} value={model.id}>
                        {model.display_name}
                      </option>
                    ))}
                  </optgroup>
                </>
              )}
            </select>
          </label>
          ) : null}
          <div ref={optionsRef} className="relative">
            <button
              ref={optionsButtonRef}
              type="button"
              className="composer-options-button"
              aria-expanded={optionsOpen}
              aria-controls="composer-options"
              title={t('composer.options')}
              onClick={() => setOptionsOpen((open) => !open)}
            >
              <svg viewBox="0 0 16 16" className="h-3.5 w-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" aria-hidden>
                <path d="M2.5 4.5h7M12.5 4.5h1M2.5 11.5h1M6.5 11.5h7" />
                <circle cx="11" cy="4.5" r="1.5" />
                <circle cx="5" cy="11.5" r="1.5" />
              </svg>
              <span className="sr-only">{t('composer.options')}: </span>
              <span className="truncate">{optionsSummary || t('composer.options')}</span>
            </button>
            {optionsOpen ? (
              <div id="composer-options" role="group" aria-label={t('composer.options')} className="composer-options">
                <label className="composer-select" title={t('composer.profileHint')}>
                  <span className="composer-select-label">{t('composer.profile')}</span>
                  <select
                    ref={profileSelectRef}
                    value={profileIdForChat ?? ''}
                    disabled={isSending || updateConversation.isPending}
                    onChange={(event) => setProfile(event.target.value)}
                  >
                    {/* Kept when the profiles couldn't be read, so the select isn't empty (#217). */}
                    {profileIdForChat && !sortedProfiles.some((p: AIProfile) => p.id === profileIdForChat) ? (
                      <option value={profileIdForChat}>{profileIdForChat}</option>
                    ) : null}
                    {sortedProfiles.map((profile: AIProfile) => (
                      <option key={profile.id} value={profile.id}>
                        {profileName(profile)}
                      </option>
                    ))}
                  </select>
                </label>
                {needsRunOn ? null : (
                  <label className="composer-select" title={runOnTitle}>
                    <span className="composer-select-label">{t('composer.runOn')}</span>
                    <select
                      value={
                        runMode ??
                        (defaultExecution === 'ask' ? '' : effectiveRunMode)
                      }
                      disabled={isSending || updateConversation.isPending}
                      onChange={(event) => chooseRunMode(event.target.value as RunMode)}
                    >
                      {defaultExecution === 'ask' && runMode == null ? (
                        <option value="" disabled>
                          {t('composer.choose')}
                        </option>
                      ) : null}
                      <option value="automatic">{t('composer.automatic')}</option>
                      <option value="local">{t('composer.thisComputer')}</option>
                    </select>
                  </label>
                )}
                <label className="composer-select" title={t(`effort.${effort}.hint`)}>
                  <span className="composer-select-label">{t('composer.effort')}</span>
                  <select value={effort} disabled={isSending} onChange={(event) => setEffort(event.target.value as Effort)}>
                    {EFFORTS.map((e) => (
                      <option key={e} value={e} title={t(`effort.${e}.hint`)}>
                        {t(`effort.${e}.label`)}
                      </option>
                    ))}
                  </select>
                </label>
                {effort === 'research' ? (
                  <label className="composer-select">
                    <span className="composer-select-label">{t('composer.researchSources')}</span>
                    <select value={researchSources} disabled={isSending} onChange={(event) => setResearchSources(event.target.value as typeof researchSources)}>
                      {(['both', 'web', 'knowledge'] as const).map((s) => (
                        <option key={s} value={s}>
                          {t(`researchSources.${s}`)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                {effort === 'research' ? (
                  <label className="composer-select">
                    <input type="checkbox" checked={planFirst} disabled={isSending} onChange={(event) => setPlanFirst(event.target.checked)} />
                    <span className="composer-select-label">{t('composer.planFirst')}</span>
                  </label>
                ) : null}
                {chatModelThinks ? (
                  <label className="composer-select" title={t(`thinking.${thinking}.hint`)}>
                    <span className="composer-select-label">{t('composer.thinking')}</span>
                    <select value={thinking} disabled={isSending} onChange={(event) => setThinking(event.target.value as Thinking)}>
                      {THINKINGS.map((v) => (
                        <option key={v} value={v} title={t(`thinking.${v}.hint`)}>
                          {t(`thinking.${v}.label`)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                {canWaitForModel ? (
                  <label className="composer-select" title={t('composer.waitForModelHint')}>
                    <span className="composer-select-label">{t('composer.waitForModel')}</span>
                    <input
                      type="checkbox"
                      checked={waitsForModel}
                      disabled={isSending || profileWaits}
                      onChange={(event) => chooseWait(event.target.checked)}
                    />
                  </label>
                ) : null}
                {member ? (
                  <label className="composer-select" title={t('swarm.useHint')}>
                    <span className="composer-select-label">{t('swarm.use')}</span>
                    <select
                      value={swarmMode ?? ''}
                      disabled={isSending}
                      onChange={(event) => setSwarmMode((event.target.value || null) as SwarmMode | null)}
                    >
                      <option value="">{t('swarm.off')}</option>
                      <option value="split">{t('swarm.modes.split')}</option>
                      <option value="race">{t('swarm.modes.race')}</option>
                    </select>
                  </label>
                ) : null}
                {admin ? (
                  <ChatFolder
                    folder={selectedConversation?.project ?? ''}
                    projectFolder={chatProject?.folder}
                    disabled={isSending}
                    onChange={chooseFolder}
                  />
                ) : null}
                <MemoryToggle
                  memoryEnabled={settingsQuery.data?.memory_enabled !== false}
                  off={memoryOff}
                  disabled={isSending}
                  onChange={(off) => {
                    if (selectedConversation) {
                      updateConversation.mutate({ id: selectedConversation.id, memory_off: off })
                    } else {
                      setMemoryOffDraft(off)
                    }
                  }}
                />
              </div>
            ) : null}
          </div>
        </div>
        <ContextUsageButton
          usage={contextUsage}
          windowLimit={contextWindow(chatModel?.context)}
          compact={
            selectedConversation
              ? {
                  hasSummary: !!summaryQuery.data,
                  off: !!selectedConversation.compact_off,
                  busy: compactNow.isPending,
                  error: compactError,
                  onView: () => setSummaryOpen(true),
                  onCompactNow: () => compactNow.mutate(selectedConversation.id),
                  onNewChat: () => newChatFromSummary.mutate(selectedConversation.id),
                  onVerbatim: (off) => updateConversation.mutate({ id: selectedConversation.id, compact_off: off }),
                }
              : undefined
          }
        />
        {summaryOpen && summaryQuery.data ? <SummaryDialog summary={summaryQuery.data} onClose={() => setSummaryOpen(false)} /> : null}
        {canTalk && !isSending ? <VoiceModeButton onStart={() => setVoiceOpen(true)} /> : null}
        {voiceOpen ? <VoiceMode onClose={() => setVoiceOpen(false)} /> : null}
        {isSending ? (
          <button type="button" className="composer-stop" onClick={handleStop}>
            <span className="h-2.5 w-2.5 rounded-[3px] bg-current" aria-hidden />
            {t('composer.stop')}
          </button>
        ) : (
          <button
            type="submit"
            className="composer-send"
            disabled={!draft.trim() && !pendingFiles.some((f) => f.status === 'ready')}
            aria-label={t('composer.send')}
            title={t('composer.send')}
          >
            <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <path d="M8 13V3.5M3.5 7.5 8 3l4.5 4.5" />
            </svg>
          </button>
        )}
      </div>
      {/* What Auto picked, and what the model can do. A chosen model's name is
          already in the Model menu, so it isn't repeated here. */}
      {isAuto || (chatModel && capabilityLine.length > 0) ? (
        <p
          className="composer-hint"
          title={isAuto ? t('composer.autoHint') : chatToolAssessment?.detail}
        >
          {[
            isAuto
              ? chatModel
                ? t('composer.autoLastUsed', { model: chatModel.display_name || chatModel.id })
                : t('composer.autoPicks')
              : '',
            ...capabilityLine,
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
      ) : null}
      {!modelIdForChat && modelsQuery.isError && !modelsQuery.data && (
        <p role="alert" className="mt-2 text-xs text-ink-muted">
          {t('composer.modelsFailedHint')}{' '}
          <button
            type="button"
            className="font-medium text-primary underline-offset-2 hover:underline"
            disabled={modelsQuery.isFetching}
            onClick={() => void modelsQuery.refetch()}
          >
            {t('loadError.retry', { ns: 'common' })}
          </button>
        </p>
      )}
      {!modelIdForChat && modelsQuery.isSuccess && (
        <p className="mt-2 text-xs text-ink-muted">
          {downloadBehavior === 'ask' ? t('composer.noModelAsk') : t('composer.noModelDownload')}{' '}
          <Link to="/models" className="font-medium text-primary underline-offset-2 hover:underline">
            {t('composer.openModels')}
          </Link>
        </p>
      )}
      {defaultExecution === 'ask' && !executionAsked && runMode == null && (
        <p className="mt-2 text-xs text-ink-muted">
          <Trans
            t={t}
            i18nKey="composer.chooseRunOn"
            components={{ strong: <span className="font-medium text-ink" /> }}
          />
        </p>
      )}
    </form>
  )

  const suggestions = (
    <div className="mt-5 flex flex-wrap justify-center gap-2">
      <span className="self-center text-xs text-ink-faint">{t('landing.try')}</span>
      {SUGGESTIONS.map((item) => (
        <button
          key={item}
          type="button"
          className="chat-suggestion"
          onClick={() => void sendMessage(t(`landing.suggestions.${item}.prompt`))}
          disabled={isSending}
        >
          {t(`landing.suggestions.${item}.label`)}
        </button>
      ))}
    </div>
  )

  return (
    <div className="page-fill gap-0">
      <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
        {showPinnedSidebar ? historyDrawer : null}

        <section className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
          {/* History on the start side, the chat's name in the middle, and
              its actions at the end, the same at every width. */}
          <div className="chat-header">
            <button
              type="button"
              className={[
                'chat-header-button',
                historyOpen && historyMode === 'overlay' ? 'bg-primary-soft text-primary-active' : '',
              ].join(' ')}
              aria-expanded={historyOpen}
              aria-controls="chat-history-drawer"
              onClick={() => setHistoryOpen((open) => !open)}
            >
              <svg viewBox="0 0 16 16" className="h-4 w-4 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" aria-hidden>
                <path d="M2.5 4h11M2.5 8h11M2.5 12h7" />
              </svg>
              <span className="hidden sm:inline">{t('header.history')}</span>
              <span className="sr-only sm:hidden">{t('header.history')}</span>
            </button>

            <div className="min-w-0 flex-1 px-1 text-center">
              {selectedId ? (
                <>
                  {/* The page's heading while a chat is open; the landing's is hidden then. */}
                  <h1 className="truncate font-display text-[15px] font-semibold leading-tight text-ink">
                    {selectedConversation?.title || t('header.untitledChat')}
                  </h1>
                  <p className="hidden truncate text-[11px] leading-tight text-ink-faint sm:block" title={runOnTitle}>
                    {activeProfile ? profileName(activeProfile) : t('header.assistant')}
                    <span className="mx-1.5" aria-hidden>·</span>
                    {effectiveRunMode === 'automatic' ? t('composer.automatic') : t('composer.thisComputer')}
                  </p>
                </>
              ) : null}
            </div>

            {selectedConversation ? (
              <button
                type="button"
                className="chat-header-button hover:bg-danger/10 hover:text-danger"
                title={t('header.deleteChat')}
                aria-label={t('header.deleteChat')}
                onClick={(e) => handleDelete(selectedConversation, e)}
              >
                <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                  <path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v4M9 7v4" />
                </svg>
              </button>
            ) : null}
            {canShowWorkPanel && selectedId ? (
              <button
                type="button"
                className={['chat-header-button', workPanelOpen ? 'bg-primary-soft text-primary-active' : ''].join(' ')}
                aria-pressed={workPanelOpen}
                title={t('workPanel.title')}
                onClick={() => setWorkPanelOpen(!workPanelOpen)}
              >
                <svg viewBox="0 0 16 16" className="h-4 w-4 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinejoin="round" aria-hidden>
                  <rect x="2" y="3" width="12" height="10" rx="1.5" />
                  <path d="M10 3v10" />
                </svg>
                <span className="sr-only">{t('workPanel.title')}</span>
              </button>
            ) : null}
            <button
              type="button"
              className="chat-header-button text-ink"
              title={t('header.newChat')}
              onClick={startNewChat}
            >
              <svg viewBox="0 0 16 16" className="h-4 w-4 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M8.5 2.5H4a1.5 1.5 0 0 0-1.5 1.5v8A1.5 1.5 0 0 0 4 13.5h8a1.5 1.5 0 0 0 1.5-1.5V7.5" />
                <path d="m12 2 2 2-5.5 5.5H6.5v-2z" />
              </svg>
              <span className="hidden sm:inline">{t('header.newChat')}</span>
              <span className="sr-only sm:hidden">{t('header.newChat')}</span>
            </button>
          </div>

          {agentChat && agentChat.agent > 0 ? (
            <SwarmAgentLine agent={agentChat.agent} onOpenCoordinator={() => openChat(agentChat.coordinatorId)} />
          ) : null}
          {chatProjectId ? (
            <ChatProjectLine
              projectId={chatProjectId}
              name={chatProject?.name}
              shared={!!chatProject && (!!chatProject.access || (chatProject.members ?? []).length > 0)}
              draft={!selectedId}
              busy={removeFromProject.isPending}
              onMove={() => selectedConversation && setMovingChat(selectedConversation)}
              onRemove={() => (selectedId ? removeFromProject.mutate(selectedId) : setDraftProjectId(null))}
            />
          ) : null}

          {askModelReady && mainModel ? (
            <div className="shrink-0 px-4">
              <ModelReadyCard
                model={mainModel}
                busy={chooseModelReady.isPending || pickMainModel.isPending}
                onChoose={(choice) => chooseModelReady.mutate(choice)}
                onPick={(modelId) => pickMainModel.mutate(modelId)}
              />
            </div>
          ) : null}

          {!showPinnedSidebar && historyMode === 'overlay' ? historyDrawer : null}

          <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            <div
              className={[
                'chat-landing-hero flex flex-col items-center px-4',
                showLanding
                  ? 'flex-1 justify-end pb-2 pt-[min(12vh,5rem)]'
                  : 'chat-landing-hero-exit',
              ].join(' ')}
              aria-hidden={!showLanding}
              inert={!showLanding}
            >
              <Ratatoskr state={landingError ? 'error' : 'idle'} size={96} className="mb-3" />
              <RealmKicker path="/chat" className="justify-center" />
              <h1 className="font-display text-2xl font-semibold tracking-tight text-ink sm:text-3xl">
                {t('landing.title')}
              </h1>
              <p className="mt-2 max-w-md text-center text-sm text-ink-muted">{t('landing.subtitle')}</p>
            </div>

            {selectedId ? (
              <div className="relative min-h-0 flex-1">
                <div
                  ref={scrollerRef}
                  className="chat-transcript absolute inset-0 overflow-y-auto pb-4 [overflow-anchor:none]"
                >
                  <div ref={contentRef} className="chat-column space-y-6 pt-2">
                {messagesQuery.isLoading && <Skeleton label={t('status.loadingChat')} shape="chat" />}
                {messagesQuery.isError ? (
                  <LoadError compact error={messagesQuery.error} onRetry={() => void messagesQuery.refetch()} retrying={messagesQuery.isFetching} />
                ) : null}
                {messages.map((message) => {
                  const text = displayChatText(message.content)
                  if (message.role === 'assistant' && !text) return null
                  return (
                  <Fragment key={message.id}>
                  {/* A swarm's lanes, folded, above the answer they made (#1135). */}
                  {message.role === 'assistant' ? swarmAnswers.get(message.id)?.map((view) => swarmLanes(view, false)) : null}
                  <div
                    key={message.id}
                    data-message-id={message.id}
                    className={[
                      message.role === 'user'
                        ? 'group relative ms-auto flex w-fit max-w-[85%] flex-col items-end'
                        : `group chat-reply${editing === message.id ? ' ring-2 ring-primary/40' : ''}`,
                      shownMessage === message.id ? 'rounded-lg ring-2 ring-accent/50 ring-offset-4 ring-offset-canvas transition' : '',
                    ].join(' ')}
                  >
                    {message.role === 'assistant' ? (
                      <>
                        <ReplyMark />
                        {message.meta?.automation_run ? <AutomationRunNote run={message.meta.automation_run} /> : null}
                        <ChatMarkdown
                          text={text}
                          linkCheck={message.meta?.link_check}
                          onChoose={!isSending && message.id === messages[messages.length - 1]?.id ? (choice) => void sendMessage(choice) : undefined}
                          onStartResearch={
                            !isSending && message.id === messages[messages.length - 1]?.id
                              ? (questions) => {
                                  const asked = messages[messages.length - 2]
                                  if (asked?.role === 'user') void sendMessage(asked.content, undefined, undefined, questions)
                                }
                              : undefined
                          }
                        />
                        <AnswerDetails meta={message.meta} runs={admin} />
                        {message.meta?.pages?.length ? (
                          <AnswerPages
                            conversationId={message.conversation_id}
                            pages={message.meta.pages}
                            newest={message.id === messages[messages.length - 1]?.id}
                            onMessage={(words) => {
                              setDraft((current) => (current.trim() ? `${current.trimEnd()}\n${words}` : words))
                              composerRef.current?.focus()
                              return true
                            }}
                          />
                        ) : null}
                        {message.meta?.private?.ids?.length ? <PrivateAnswer ids={message.meta.private.ids} askDelete={message.meta.private.delete} /> : null}

                        {message.meta?.setup && admin ? (
                          <SetupOfferCard
                            offer={message.meta.setup}
                            onContinue={continueAfterSetup}
                            onRetry={(modelId) => void sendMessage(undefined, { retryOf: message.id, modelId })}
                          />
                        ) : null}
                        {message.meta?.automation && member && allows('automations') ? (
                          <AutomationDraftCard draft={message.meta.automation} conversationId={message.conversation_id} />
                        ) : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                          <VersionSwitch message={message} disabled={isSending} onShow={(id) => void showVersion(id)} />
                          {canReadAloud ? (
                            <ReadAloudButton text={text} conversationId={message.conversation_id} />
                          ) : systemReadAloud ? (
                            <SystemReadAloudButton text={text} />
                          ) : null}
                          {!message.id.startsWith('optimistic-') && !message.meta?.private && text.trim() ? (
                            <ShareAnswer
                              message={message}
                              text={text}
                              question={[...messages.slice(0, messages.indexOf(message))].reverse().find((m) => m.role === 'user')?.content}
                              modelName={message.meta?.model}
                            />
                          ) : null}
                          {/* No model answered about private notes, and the question's words weren't kept (#453). */}
                          {!message.id.startsWith('optimistic-') && !message.meta?.private ? (
                            <AnswerActions
                              disabled={isSending}
                              models={retryModels}
                              onRetry={(modelId) => void sendMessage(undefined, { retryOf: message.id, modelId })}
                            />
                          ) : null}
                        </div>
                      </>
                    ) : (
                      <>
                        <div className={`chat-user-turn max-w-full${editing === message.id ? ' ring-2 ring-primary/40' : ''}`}>
                          <span dir="auto" className="whitespace-pre-wrap">{text}</span>
                          {message.meta?.files?.length ? (
                            <span className="mt-2 flex flex-wrap justify-end gap-1.5">
                              {message.meta.files.map((file) => (
                                <FileChip key={file.id} file={file} />
                              ))}
                            </span>
                          ) : null}
                        </div>
                        {/* Under the bubble, not inside it: with a mouse they show on
                            hover in the gap below, so a hidden Edit leaves no empty
                            band in the bubble; on touch they stay in view. */}
                        {!message.id.startsWith('optimistic-') ? (
                          <span className="mt-1 flex flex-wrap items-center justify-end gap-2 [@media(hover:hover)]:absolute [@media(hover:hover)]:end-0 [@media(hover:hover)]:top-full">
                            <VersionSwitch message={message} disabled={isSending} onShow={(id) => void showVersion(id)} />
                            {message.meta?.private ? null : <EditAction disabled={isSending} onEdit={() => startEdit(message)} />}
                          </span>
                        ) : null}
                      </>
                    )}
                  </div>
                  {/* Where auto-compact takes over (#342): the messages above are sent as its summary. */}
                  {summaryQuery.data && message.id === summaryQuery.data.through_message_id && !selectedConversation?.compact_off ? (
                    <div className="flex items-center gap-3 text-xs text-ink-faint" role="separator">
                      <span className="h-px flex-1 bg-line" aria-hidden />
                      <button type="button" className="hover:text-ink hover:underline" onClick={() => setSummaryOpen(true)}>
                        {t('compact.divider')}
                      </button>
                      <span className="h-px flex-1 bg-line" aria-hidden />
                    </div>
                  ) : null}
                  </Fragment>
                  )
                })}

                {isSending && planSteps.length > 0 && (
                  <ol className="chat-aside space-y-1.5 border-s-2 border-norn/40 ps-3" aria-label={t('transcript.plan')}>
                    {planSteps.map((s, i) => (
                      <li key={i} className="flex items-start gap-2 text-sm text-ink-muted">
                        <span aria-hidden className={s.status === 'done' ? 'text-success' : s.status === 'failed' ? 'text-warning' : s.status === 'running' ? 'text-norn' : 'text-ink-faint'}>
                          {s.status === 'done' ? '✓' : s.status === 'failed' ? '!' : s.status === 'running' ? '●' : '○'}
                        </span>
                        <span className={s.status === 'running' ? 'text-ink' : ''}>{s.step}</span>
                      </li>
                    ))}
                  </ol>
                )}

                {teamSteps.length > 0 && (
                  <ol className="chat-aside space-y-1.5 border-s-2 border-primary/30 ps-3">
                    {teamSteps.map((step) => (
                      <li key={step.role} className="text-sm text-ink-muted">
                        <span className="font-medium text-ink">
                          {formatRoleLabel(step.role)}
                        </span>
                        {step.nodeName ? (
                          <span>
                            {' '}
                            <Trans
                              t={t}
                              i18nKey="transcript.onComputer"
                              values={{ computer: step.nodeName }}
                              components={{ computer: <span className="text-info" /> }}
                            />
                          </span>
                        ) : null}
                      </li>
                    ))}
                  </ol>
                )}

                {liveSwarms.map((view) => swarmLanes(view, true))}
                {isSending && chatSwarms.note ? (
                  <p className="chat-aside text-xs text-ink-muted" role="status">
                    {t(`notices.swarm.${chatSwarms.note.reason}`, { defaultValue: chatSwarms.note.text })}
                  </p>
                ) : null}
                <SwarmApprovals
                  approvals={chatSwarms.approvals}
                  toPrompt={promptFor}
                  showRawArgs={advancedMode}
                  onDecide={decideAgentTool}
                />

                {learned && learned.conversationId === selectedId && !isSending ? (
                  <p className="chat-aside text-xs text-ink-muted" role="status">
                    {t('memory.learned', { count: learned.count })}
                    {' · '}
                    <Link to="/settings/memory" className="text-primary underline-offset-2 hover:underline">
                      {t('memory.learnedReview')}
                    </Link>
                  </p>
                ) : null}

                {toolFailure && !isSending && !statusMessage && (
                  <p className="chat-aside text-sm text-ink-muted">
                    {t('tools.failed', { tool: toolFailure })}
                    {' · '}
                    <button
                      type="button"
                      className="text-primary underline-offset-2 hover:underline"
                      onClick={() => void sendMessage(lastUserMessageRef.current)}
                    >
                      {t('tools.retry')}
                    </button>
                  </p>
                )}
                {toolTraces.length > 0 && (
                  <div className="chat-aside text-xs text-ink-muted">
                    <button
                      type="button"
                      className="underline-offset-2 hover:underline"
                      onClick={() => setToolDetailsOpen((open) => !open)}
                    >
                      {t('tools.used', { count: toolTraces.length })} {toolDetailsOpen ? '▾' : '▸'}
                    </button>
                    {toolDetailsOpen && (
                      <ul className="mt-2 space-y-1">
                        {toolTraces.map((trace, index) => (
                          <li key={`${trace.label}-${index}`}>
                            <span className="font-medium text-ink">{trace.label}</span>
                            {trace.detail ? ` — ${trace.detail}` : ''}
                            <span className="text-ink-faint"> · {trace.status}</span>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}

                {/* Waiting for the answer shows under the question, not down by the
                    composer with an empty gap between (#1270). */}
                {replyInProgress ? (
                  <div className="px-1" data-testid="chat-waiting">
                    {media ? (
                      <MediaProgress
                        kind={media.kind}
                        progress={media.progress}
                        label={mediaLabel(media.kind, media.progress, statusMessage)}
                        mascot={replyMascot}
                      />
                    ) : (
                      <ChatActivity label={statusMessage} mascot={replyMascot} />
                    )}
                  </div>
                ) : null}

                {streamingText ? (
                  <div className="chat-reply">
                    <ReplyMark />
                    <ChatMarkdown text={streamingText} />
                    {responseInterrupted && !isSending ? (
                      <p className="mt-2 text-xs text-ink-muted">{t('transcript.interrupted')}</p>
                    ) : null}
                    {isSending && (
                      <span className="chat-caret ms-0.5 inline-block h-4 w-0.5 bg-primary align-middle" />
                    )}
                  </div>
                ) : null}

                {capabilityNotice && (
                  <CapabilityNotice
                    gap={capabilityNotice}
                    onUse={(modelId) => {
                      setModel(modelId)
                      setCapabilityNotice(null)
                    }}
                    onEnableInternet={admin ? () => void enableInternet() : undefined}
                  />
                )}
                {modelFailure ? (
                  <ModelFailureNotice
                    failure={modelFailure}
                    advanced={advancedMode}
                    onRetry={() => {
                      setModelFailure(null)
                      setResponseInterrupted(false)
                      void sendMessage(lastUserMessageRef.current)
                    }}
                    onChooseModel={() => {
                      ;(profileSelectRef.current ?? modelSelectRef.current)?.focus()
                    }}
                    onMakeRoom={
                      atLeast('admin')
                        ? () => {
                            setModelFailure(null)
                            setResponseInterrupted(false)
                            void sendMessage(lastUserMessageRef.current, { makeRoom: true })
                          }
                        : undefined
                    }
                    onKeepTrying={canWaitForModel && !waitsForModel ? keepTrying : undefined}
                  />
                ) : null}
                {sendError && (
                  <ChatErrorCard
                    raw={sendError}
                    code={sendErrorCode?.text === sendError ? sendErrorCode.code : undefined}
                    mascot={!modelFailure}
                    onRetry={() => {
                      setSendError(null)
                      void sendMessage(lastUserMessageRef.current)
                    }}
                    onNewChat={startNewChat}
                  />
                )}
                {routedModel && routedModel.chatId === selectedId && !isSending && atLeast('admin') ? (
                  <RatingPrompt
                    modelId={routedModel.modelId}
                    modelName={(modelsQuery.data ?? []).find((m) => m.id === routedModel.modelId)?.display_name ?? routedModel.modelId}
                  />
                ) : null}
                <RatingDialogHost />
                  </div>
                </div>
                {showJump ? (
                  <button
                    type="button"
                    className="chat-jump absolute inset-x-0 bottom-3 z-10 mx-auto w-fit sm:me-4 sm:ms-auto rounded-full border border-line/80 bg-surface/95 px-3 py-1.5 text-xs font-medium text-ink-muted shadow-panel backdrop-blur transition hover:text-ink"
                    onClick={jumpToLatest}
                  >
                    <span aria-hidden>↓ </span>
                    {t('header.latest')}
                  </button>
                ) : null}
              </div>
            ) : (
              !showLanding && <div className="min-h-0 flex-1" aria-hidden />
            )}

            <div
              className={[
                'mx-auto w-full max-w-3xl px-2 transition-[margin,padding] duration-300 ease-out sm:px-6',
                showLanding ? 'mb-1 mt-10 pb-2' : 'mt-auto pb-1 pt-2',
              ].join(' ')}
            >
              {replyInProgress && !selectedId ? (
                <div className="mb-3 px-1">
                  {media ? (
                    <MediaProgress
                      kind={media.kind}
                      progress={media.progress}
                      label={mediaLabel(media.kind, media.progress, statusMessage)}
                      mascot={replyMascot}
                    />
                  ) : (
                    <ChatActivity label={statusMessage} mascot={replyMascot} />
                  )}
                </div>
              ) : null}
              {isSending && commandOutput ? (
                <div className="mb-3 px-1">
                  <CommandOutput text={commandOutput} />
                </div>
              ) : null}
              {selectedId && browser.view.open ? (
                <BrowserPanel key={selectedId} conversationId={selectedId} view={browser.view} onView={browser.setView} onStop={stopBrowser} />
              ) : null}
              {watching ? <p className="mb-2 px-1 text-xs text-ink-muted">{t('task.elsewhere')}</p> : null}
              {admin && selectedConversation?.project ? (
                <p className="mb-2 truncate px-1 text-xs text-ink-muted" title={selectedConversation.project}>
                  {t('task.workingIn', { path: selectedConversation.project })}
                </p>
              ) : null}
              {admin && selectedConversation?.project && modelsQuery.data ? <TaskModelHint models={modelsQuery.data} fits={modelsFitQuery.data} /> : null}
              {composer}
              {showLanding ? suggestions : null}
              {!selectedId && capabilityNotice ? (
                <div className="mt-3">
                  <CapabilityNotice
                    gap={capabilityNotice}
                    onUse={(modelId) => {
                      setModel(modelId)
                      setCapabilityNotice(null)
                    }}
                    onEnableInternet={admin ? () => void enableInternet() : undefined}
                  />
                </div>
              ) : null}
              {!selectedId && modelFailure ? (
                <div className="mt-3">
                  <ModelFailureNotice
                    failure={modelFailure}
                    advanced={advancedMode}
                    mascot={!showLanding}
                    onRetry={() => {
                      setModelFailure(null)
                      setResponseInterrupted(false)
                      void sendMessage(lastUserMessageRef.current)
                    }}
                    onChooseModel={() => {
                      ;(profileSelectRef.current ?? modelSelectRef.current)?.focus()
                    }}
                    onMakeRoom={
                      atLeast('admin')
                        ? () => {
                            setModelFailure(null)
                            setResponseInterrupted(false)
                            void sendMessage(lastUserMessageRef.current, { makeRoom: true })
                          }
                        : undefined
                    }
                    onKeepTrying={canWaitForModel && !waitsForModel ? keepTrying : undefined}
                  />
                </div>
              ) : null}
              {!selectedId && sendError ? (
                <div className="mt-3 flex justify-center">
                  <ChatErrorCard
                    raw={sendError}
                    code={sendErrorCode?.text === sendError ? sendErrorCode.code : undefined}
                    mascot={!showLanding && !modelFailure}
                  />
                </div>
              ) : null}
            </div>
          </div>
        </section>
        {canShowWorkPanel && workPanelOpen && selectedId ? <ChatWorkPanel messages={messages} /> : null}
      </div>

      {pendingDelete && (
        <div
          ref={deleteDialogRef}
          className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center"
          role="dialog"
          aria-modal="true"
          aria-labelledby="delete-chat-title"
        >
          <div className="card w-full max-w-sm space-y-4 shadow-panel">
            <div>
              <h2
                id="delete-chat-title"
                className="font-display text-lg font-semibold text-ink"
              >
                {pendingDelete.length === 1 ? t('deleteDialog.title') : t('deleteDialog.titleMany', { count: pendingDelete.length })}
              </h2>
              <p className="mt-1 break-words text-sm text-ink-muted">
                {pendingDelete.length === 1
                  ? t('deleteDialog.body', { title: pendingDelete[0].title || t('deleteDialog.untitled') })
                  : t('deleteDialog.bodyMany')}
              </p>
              {pendingDelete.length > 1 && selectedId && pendingDelete.some((c) => c.id === selectedId) ? (
                <p className="mt-1 text-sm text-ink-muted">{t('deleteDialog.includesOpen')}</p>
              ) : null}
              {automationChats > 0 ? (
                <p className="mt-1 text-sm text-ink-muted">
                  {pendingDelete.length === 1
                    ? t('deleteDialog.automationOne')
                    : t('deleteDialog.automationMany', { count: automationChats })}
                </p>
              ) : null}
            </div>
            <div className="flex flex-wrap justify-end gap-2">
              <button
                type="button"
                className="btn-secondary"
                data-autofocus
                onClick={() => setPendingDelete(null)}
              >
                {t('deleteDialog.cancel')}
              </button>
              <button type="button" className="btn-danger" onClick={confirmDelete}>
                {pendingDelete.length === 1 ? t('deleteDialog.delete') : t('deleteDialog.deleteMany', { count: pendingDelete.length })}
              </button>
            </div>
          </div>
        </div>
      )}

      {movingChat ? <MoveToProjectDialog conversation={movingChat} onClose={() => setMovingChat(null)} /> : null}
      {sharingChat ? <ShareChatDialog conversation={sharingChat} onClose={() => setSharingChat(null)} /> : null}
      {newProjectOpen ? (
        <NewProjectDialog
          onClose={() => setNewProjectOpen(false)}
          onCreated={(project) => navigate(`/projects/${encodeURIComponent(project.id)}`)}
        />
      ) : null}

      {undoable && (
        <div className="pointer-events-none fixed inset-x-0 bottom-4 z-40 flex justify-center px-4">
          <div
            role="status"
            className="pointer-events-auto flex items-center gap-3 rounded-xl border border-line/70 bg-surface px-4 py-2.5 text-sm text-ink shadow-panel"
          >
            <span>{t('deleteDialog.deleted', { count: undoable.ids.length })}</span>
            <button type="button" className="font-medium text-primary hover:underline" onClick={undoDelete}>
              {t('deleteDialog.undo')}
            </button>
          </div>
        </div>
      )}

      {pendingTool && (
        <div
          ref={toolDialogRef}
          className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center"
          role="dialog"
          aria-modal="true"
          aria-labelledby="tool-permission-title"
        >
          <div className="card w-full max-w-md space-y-4 shadow-panel">
            <ToolPermissionPrompt
              tool={pendingTool}
              toolName={pendingTool.toolName ?? toolDisplayName(pendingTool.toolId)}
              showRawArgs={advancedMode}
              deciding={toolDeciding}
              onDecide={(allow, allowSession) => void decidePendingTool(allow, allowSession)}
            />
          </div>
        </div>
      )}
    </div>
  )
}
