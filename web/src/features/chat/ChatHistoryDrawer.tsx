import { useEffect, useMemo, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useDialog } from '@/lib/useDialog'
import { LoadingSpinner } from '@/components/ui/LoadingSpinner'
import type { ChatMatch, Conversation, Project } from '@/types/api'
import { rovingKeyDown, useMenu } from '@/lib/roving'
import { searchItems } from '@/lib/search'
import { LoadError } from '@/components/ui/LoadError'
import { ProjectIcon } from './ChatProjectLine'
import { api } from '@/lib/api'
import { chatJSON, chatMarkdown, downloadText, exportName, type ExportFormat } from '@/lib/chatExport'

const PIN_MIN_WIDTH = 1100

export function useCanPinChatHistory(): boolean {
  const [canPin, setCanPin] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth >= PIN_MIN_WIDTH : true,
  )

  useEffect(() => {
    const mq = window.matchMedia(`(min-width: ${PIN_MIN_WIDTH}px)`)
    const sync = () => setCanPin(mq.matches)
    sync()
    mq.addEventListener('change', sync)
    return () => mq.removeEventListener('change', sync)
  }, [])

  return canPin
}

// Groups, in order; their names are chat:history.groups.<group> in the catalog.
type Group = 'pinned' | 'today' | 'yesterday' | 'week' | 'month' | 'older'

function recencyGroup(iso: string): Group {
  const d = new Date(iso)
  const now = new Date()
  const startToday = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const startYesterday = new Date(startToday)
  startYesterday.setDate(startYesterday.getDate() - 1)
  const start7 = new Date(startToday)
  start7.setDate(start7.getDate() - 7)
  const start30 = new Date(startToday)
  start30.setDate(start30.getDate() - 30)

  if (d >= startToday) return 'today'
  if (d >= startYesterday) return 'yesterday'
  if (d >= start7) return 'week'
  if (d >= start30) return 'month'
  return 'older'
}

// importSourceName is the assistant an imported chat came from (#1578).
function importSourceName(source: string): string {
  return ({ chatgpt: 'ChatGPT', claude: 'Claude', openwebui: 'Open WebUI' } as Record<string, string>)[source] ?? source
}

const GROUP_ORDER: Group[] = ['pinned', 'today', 'yesterday', 'week', 'month', 'older']

function groupConversations(
  items: Conversation[],
  pinnedIds: string[],
): { label: Group; items: Conversation[] }[] {
  const pinnedSet = new Set(pinnedIds)
  const pinned: Conversation[] = []
  const rest: Conversation[] = []
  for (const c of items) {
    if (pinnedSet.has(c.id)) pinned.push(c)
    else rest.push(c)
  }

  const map = new Map<Group, Conversation[]>()
  if (pinned.length > 0) {
    map.set('pinned', pinned)
  }
  for (const c of rest) {
    const label = recencyGroup(c.updated_at || c.created_at)
    if (!map.has(label)) map.set(label, [])
    map.get(label)!.push(c)
  }

  return GROUP_ORDER.filter((label) => map.has(label)).map((label) => ({
    label,
    items: map.get(label)!,
  }))
}

type ChatHistoryDrawerProps = {
  open: boolean
  mode: 'overlay' | 'pinned'
  conversations: Conversation[]
  pinnedIds: string[]
  selectedId: string | null
  loading?: boolean
  error?: string | null
  /** The list couldn't be read: shown with Retry instead of "no chats" (#217). */
  loadError?: unknown
  onRetry?: () => void
  retrying?: boolean
  onClose: () => void
  /** messageId is the message a search found, to show it (#1585). */
  onSelect: (id: string, messageId?: string) => void
  onNewChat: () => void
  onRename: (conversation: Conversation) => void
  onTogglePin: (id: string) => void
  onDelete: (conversation: Conversation, event: MouseEvent) => void
  /** Delete the chats chosen in select mode, after one confirmation (#452). */
  onDeleteMany: (conversations: Conversation[]) => void
  onToggleDrawerPinned: () => void
  drawerPinned: boolean
  canPinDrawer: boolean
  /** Days after their last use chats are deleted, when an Admin chose so (#232). */
  keepDays?: number
  renamingId: string | null
  renameValue: string
  onRenameValueChange: (value: string) => void
  onCommitRename: () => void
  onCancelRename: () => void
  /** The person's projects (#1136), listed above the dated groups; left out, there are none to show. */
  projects?: Project[]
  onOpenProject?: (id: string) => void
  onNewProject?: () => void
  /** Opens the lists everyone shares (#1364); left out for a Visitor, who has none. */
  onOpenLists?: () => void
  onOpenPrivate?: () => void
  onMoveToProject?: (conversation: Conversation) => void
  /** Share the chat as a page on the network (#1585); left out when sharing is off for the person. */
  onShare?: (conversation: Conversation) => void
}

export function ChatHistoryDrawer({
  open,
  mode,
  conversations,
  pinnedIds,
  selectedId,
  loading,
  error,
  loadError,
  onRetry,
  retrying,
  onClose,
  onSelect,
  onNewChat,
  onRename,
  onTogglePin,
  onDelete,
  onDeleteMany,
  onToggleDrawerPinned,
  drawerPinned,
  canPinDrawer,
  keepDays = 0,
  renamingId,
  renameValue,
  onRenameValueChange,
  onCommitRename,
  onCancelRename,
  projects,
  onOpenProject,
  onNewProject,
  onOpenLists,
  onOpenPrivate,
  onMoveToProject,
  onShare,
}: ChatHistoryDrawerProps) {
  const { t } = useTranslation('chat')
  const [search, setSearch] = useState('')
  const [menuOpenId, setMenuOpenId] = useState<string | null>(null)
  const menuRef = useMenu(menuOpenId, () => setMenuOpenId(null))
  // As an overlay it is a modal dialog: focus moves in and stays, and Escape
  // closes it. Pinned, it is a side panel the page works alongside.
  const overlay = mode === 'overlay'
  // Select mode (#452): chats show checkboxes and the header and footer
  // turn into an action bar. anchor is where a Shift-click range starts.
  const [selecting, setSelecting] = useState(false)
  const [chosen, setChosen] = useState<Set<string>>(() => new Set())
  const [anchor, setAnchor] = useState<string | null>(null)
  const leaveSelect = () => {
    setSelecting(false)
    setChosen(new Set())
    setAnchor(null)
  }
  // Escape leaves select mode first, then closes the drawer.
  const panelRef = useDialog<HTMLElement>(open && overlay, () => (selecting ? leaveSelect() : onClose()))

  // Projects open to their chats; the open chat's project opens with it.
  const [openProjects, setOpenProjects] = useState<Set<string>>(() => new Set())
  const selectedProject = conversations.find((c) => c.id === selectedId)?.project_id
  useEffect(() => {
    if (selectedProject) setOpenProjects((current) => (current.has(selectedProject) ? current : new Set([...current, selectedProject])))
  }, [selectedProject])
  const toggleProject = (id: string) =>
    setOpenProjects((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  // Each project's chats, newest first, as the list comes.
  const chatsByProject = useMemo(() => {
    const map = new Map<string, Conversation[]>()
    for (const c of conversations) {
      if (!c.project_id) continue
      map.set(c.project_id, [...(map.get(c.project_id) ?? []), c])
    }
    return map
  }, [conversations])

  const filtered = useMemo(() => {
    // Typos forgiven (#451); exact matches first.
    return searchItems(conversations, search, (c) => [c.title])
  }, [conversations, search])

  // What was said in each chat, found on the Toskar computer (#1365):
  // chats whose title didn't match, with the matching line.
  const [debounced, setDebounced] = useState('')
  useEffect(() => {
    const id = setTimeout(() => setDebounced(search.trim()), 300)
    return () => clearTimeout(id)
  }, [search])
  const [found, setFound] = useState<{ q: string; items: ChatMatch[] }>({ q: '', items: [] })
  useEffect(() => {
    if (debounced.length < 2) return
    let live = true
    api
      .searchConversations(debounced)
      .then((items) => live && setFound({ q: debounced, items: items ?? [] }))
      .catch(() => live && setFound({ q: debounced, items: [] }))
    return () => {
      live = false
    }
  }, [debounced])
  const messageMatches = useMemo(() => {
    if (debounced.length < 2 || found.q !== debounced) return []
    const shownIds = new Set(filtered.map((c) => c.id))
    return found.items.filter((m) => !shownIds.has(m.conversation_id))
  }, [debounced, found, filtered])

  const exportChat = async (conversation: Conversation, format: ExportFormat) => {
    const messages = (await api.getMessages(conversation.id)) ?? []
    const text =
      format === 'markdown'
        ? chatMarkdown(conversation, messages, { you: t('history.exportYou'), toskar: 'Toskar' })
        : chatJSON(conversation, messages)
    downloadText(exportName(conversation.title, format), text, format === 'markdown' ? 'text/markdown' : 'application/json')
  }

  // PDF (#1585): the print dialog's Save as PDF. Loaded when asked, since
  // it renders the chat's Markdown to a page.
  const printChat = async (conversation: Conversation) => {
    const [messages, { chatPrintHTML, printHTML }] = await Promise.all([api.getMessages(conversation.id), import('@/lib/chatPrint')])
    printHTML(chatPrintHTML(conversation, messages ?? [], { you: t('history.exportYou'), toskar: 'Toskar', sources: t('history.exportSources') }))
  }

  const grouped = useMemo(
    () => groupConversations(filtered, pinnedIds),
    [filtered, pinnedIds],
  )
  // The chats in the order shown, for ranges and Select all.
  const shown = useMemo(() => grouped.flatMap((g) => g.items), [grouped])

  // Deleted chats drop out of the selection; when the chosen chats are
  // deleted, select mode ends. A cancelled confirmation keeps it.
  useEffect(() => {
    const ids = new Set(conversations.map((c) => c.id))
    const kept = [...chosen].filter((id) => ids.has(id))
    if (kept.length === chosen.size) return
    setChosen(new Set(kept))
    if (kept.length === 0) setSelecting(false)
    // Only the list changing prunes; choosing doesn't.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversations])

  const toggle = (id: string) => {
    setChosen((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
    setAnchor(id)
  }
  const selectRange = (from: string, to: string) => {
    const a = shown.findIndex((c) => c.id === from)
    const b = shown.findIndex((c) => c.id === to)
    if (a < 0 || b < 0) return toggle(to)
    const [lo, hi] = a < b ? [a, b] : [b, a]
    setChosen((current) => new Set([...current, ...shown.slice(lo, hi + 1).map((c) => c.id)]))
  }
  // A click in select mode chooses; outside it, Cmd/Ctrl-click and
  // Shift-click start choosing (Shift from the open chat).
  const clickChat = (id: string, event: MouseEvent) => {
    const range = event.shiftKey
    const one = event.metaKey || event.ctrlKey
    if (!selecting && !range && !one) {
      onSelect(id)
      return
    }
    event.preventDefault()
    setSelecting(true)
    const from = anchor ?? (selecting ? null : selectedId)
    if (range && from) selectRange(from, id)
    else toggle(id)
  }
  const allShown = shown.length > 0 && shown.every((c) => chosen.has(c.id))
  const chosenChats = conversations.filter((c) => chosen.has(c.id))

  useEffect(() => {
    if (!menuOpenId) return
    const close = () => setMenuOpenId(null)
    window.addEventListener('click', close)
    return () => window.removeEventListener('click', close)
  }, [menuOpenId])

  if (!open) return null

  const panel = (
    <aside
      ref={panelRef}
      id="chat-history-drawer"
      className={[
        'chat-history-drawer flex min-h-0 w-[min(20rem,100%)] flex-col bg-surface',
        mode === 'overlay'
          ? 'absolute inset-y-0 start-0 z-30 border-e border-line/40 shadow-panel animate-chat-drawer'
          : 'relative z-10 h-full shrink-0 border-e border-line/50',
      ].join(' ')}
      role={overlay ? 'dialog' : undefined}
      aria-modal={overlay ? true : undefined}
      aria-label={t('history.label')}
      onKeyDown={(e: KeyboardEvent) => {
        // Pinned, there's no dialog to catch Escape.
        if (!overlay && selecting && e.key === 'Escape') {
          e.stopPropagation()
          leaveSelect()
        }
      }}
    >
      {/* The same height and border as the chat's header, so the two line up. */}
      {selecting ? (
        <div className="chat-header ps-4">
          <h2 className="flex-1 font-display text-[15px] font-semibold text-ink" aria-live="polite">
            {t('history.selected', { count: chosen.size })}
          </h2>
          <button type="button" className="chat-header-button text-sm" onClick={leaveSelect}>
            {t('history.cancelSelect')}
          </button>
        </div>
      ) : (
      <div className="chat-header ps-4">
        <h2 className="flex-1 font-display text-[15px] font-semibold text-ink">{t('history.title')}</h2>
        {conversations.length > 0 && (
          <button
            type="button"
            className="chat-header-button text-sm"
            title={t('history.selectHint')}
            onClick={() => setSelecting(true)}
          >
            {t('history.select')}
          </button>
        )}
        {canPinDrawer && (
          <button
            type="button"
            className={['chat-header-button px-0', drawerPinned ? 'bg-primary-soft text-primary-active' : ''].join(' ')}
            title={drawerPinned ? t('history.unpinSidebar') : t('history.pinSidebar')}
            aria-label={drawerPinned ? t('history.unpinSidebar') : t('history.pinSidebar')}
            aria-pressed={drawerPinned}
            onClick={onToggleDrawerPinned}
          >
            {/* A panel docked to the side, filled in while it is. */}
            <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinejoin="round" aria-hidden>
              <rect x="2" y="2.5" width="12" height="11" rx="2" />
              <path d="M6.5 2.5v11" />
              {drawerPinned ? <path d="M2.7 3.2h3.8v9.6H2.7z" fill="currentColor" stroke="none" /> : null}
            </svg>
          </button>
        )}
        <button
          type="button"
          className="chat-header-button px-0"
          title={t('history.close')}
          aria-label={t('history.close')}
          onClick={onClose}
        >
          <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" aria-hidden>
            <path d="m4 4 8 8M12 4l-8 8" />
          </svg>
        </button>
      </div>
      )}

      <div className="shrink-0 px-3 pt-3">
        <label className="relative block">
          <span className="sr-only">{t('history.search')}</span>
          <svg viewBox="0 0 16 16" className="pointer-events-none absolute start-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-faint" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" aria-hidden>
            <circle cx="7" cy="7" r="4.5" />
            <path d="m10.5 10.5 3 3" />
          </svg>
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('history.searchPlaceholder')}
            className="field w-full py-1.5 ps-8 pe-3 text-sm"
            data-autofocus={overlay ? true : undefined}
          />
        </label>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-2 py-3">
        {loading && <LoadingSpinner label={t('history.loading')} />}
        {loadError ? (
          <div className="px-2">
            <LoadError compact error={loadError} onRetry={() => onRetry?.()} retrying={retrying} />
          </div>
        ) : null}
        {error && (
          <p className="px-2 text-xs text-danger" role="alert">
            {error}
          </p>
        )}

        {onOpenLists && !selecting && !search.trim() ? (
          <button
            type="button"
            className="mb-1 flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-start text-sm text-ink hover:bg-raised/80"
            onClick={onOpenLists}
          >
            <svg viewBox="0 0 16 16" className="h-3.5 w-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <path d="m2 4.2 1.1 1.1L5.2 3M2 10.7l1.1 1.1 2.1-2.3M8 4.5h6M8 11h6" />
            </svg>
            {t('lists:title')}
          </button>
        ) : null}
        {onOpenPrivate && !selecting && !search.trim() ? (
          <button
            type="button"
            className="mb-3 flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-start text-sm text-ink hover:bg-raised/80"
            onClick={onOpenPrivate}
          >
            <svg viewBox="0 0 16 16" className="h-3.5 w-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <path d="M3.5 7.5h9V14h-9zM5.5 7.5V5a2.5 2.5 0 0 1 5 0v2.5" />
            </svg>
            {t('private:title')}
          </button>
        ) : null}

        {/* Projects come first; a search or select mode shows chats only. */}
        {projects && !selecting && !search.trim() ? (
          <div className="mb-4">
            <div className="mb-1 flex items-center justify-between gap-2 px-2.5">
              <p className="label-caps">{t('history.projects')}</p>
              {onNewProject ? (
                <button type="button" className="text-xs font-medium text-primary-active hover:underline" onClick={onNewProject}>
                  {t('history.newProject')}
                </button>
              ) : null}
            </div>
            <ul className="space-y-0.5">
              {projects.map((project) => {
                const expanded = openProjects.has(project.id)
                const chats = chatsByProject.get(project.id) ?? []
                return (
                  <li key={project.id} className="group relative">
                    <button
                      type="button"
                      className="flex w-full items-center gap-1.5 rounded-lg py-2 ps-2.5 pe-9 text-start text-sm text-ink hover:bg-raised/80"
                      aria-expanded={expanded}
                      title={project.name}
                      onClick={() => toggleProject(project.id)}
                    >
                      <svg
                        viewBox="0 0 16 16"
                        className={['h-3 w-3 shrink-0 text-ink-faint transition rtl:-scale-x-100', expanded ? 'rotate-90' : ''].join(' ')}
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={1.6}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden
                      >
                        <path d="m6 3.5 4.5 4.5L6 12.5" />
                      </svg>
                      <ProjectIcon />
                      <span className="min-w-0 truncate">{project.name}</span>
                    </button>
                    {onOpenProject ? (
                      <button
                        type="button"
                        className="absolute end-1 top-1 inline-flex h-7 w-7 items-center justify-center rounded-md text-ink-faint opacity-0 transition hover:bg-raised hover:text-ink focus:opacity-100 group-hover:opacity-100"
                        title={t('history.openProject', { name: project.name })}
                        aria-label={t('history.openProject', { name: project.name })}
                        onClick={() => onOpenProject(project.id)}
                      >
                        <svg viewBox="0 0 16 16" className="h-3.5 w-3.5" fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                          <circle cx="8" cy="8" r="2" />
                          <path d="M8 1.8v1.7M8 12.5v1.7M1.8 8h1.7M12.5 8h1.7M3.6 3.6l1.2 1.2M11.2 11.2l1.2 1.2M3.6 12.4l1.2-1.2M11.2 4.8l1.2-1.2" />
                        </svg>
                      </button>
                    ) : null}
                    {expanded ? (
                      chats.length === 0 ? (
                        <p className="py-1.5 ps-9 pe-2.5 text-xs text-ink-faint">{t('history.projectEmpty')}</p>
                      ) : (
                        <ul className="space-y-0.5 ps-5">
                          {chats.map((chat) => (
                            <li key={chat.id}>
                              <button
                                type="button"
                                title={chat.title}
                                aria-current={selectedId === chat.id ? 'true' : undefined}
                                className={[
                                  'w-full truncate rounded-lg px-2.5 py-1.5 text-start text-sm transition',
                                  selectedId === chat.id
                                    ? 'bg-primary-soft font-medium text-primary-active'
                                    : 'text-ink-muted hover:bg-raised/80 hover:text-ink',
                                ].join(' ')}
                                onClick={() => onSelect(chat.id)}
                              >
                                {chat.title || t('history.untitled')}
                              </button>
                            </li>
                          ))}
                        </ul>
                      )
                    ) : null}
                  </li>
                )
              })}
            </ul>
          </div>
        ) : null}

        {!loading && !loadError && conversations.length === 0 && (
          <div className="px-2 py-6 text-center">
            <p className="text-sm text-ink-muted">{t('history.empty')}</p>
            <button type="button" className="btn-primary mt-4 text-xs" onClick={onNewChat}>
              {t('history.startNew')}
            </button>
          </div>
        )}

        {!loading && conversations.length > 0 && grouped.length === 0 && messageMatches.length === 0 && (
          <p className="px-2 text-xs text-ink-faint">{t('history.noMatches')}</p>
        )}

        {grouped.map((group) => (
          <div key={group.label} className="mb-4">
            <p className="label-caps mb-1 px-2.5">
              {t(`history.groups.${group.label}`)}
            </p>
            <ul className="space-y-0.5">
              {group.items.map((conversation) => {
                const isSelected = selectedId === conversation.id
                const isPinned = pinnedIds.includes(conversation.id)
                const isChosen = chosen.has(conversation.id)
                return (
                  <li key={conversation.id} className="group relative">
                    {renamingId === conversation.id ? (
                      <input
                        className="field w-full py-1.5 text-sm"
                        value={renameValue}
                        autoFocus
                        onChange={(e) => onRenameValueChange(e.target.value)}
                        onBlur={onCommitRename}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') onCommitRename()
                          if (e.key === 'Escape') onCancelRename()
                        }}
                      />
                    ) : (
                      <>
                        <button
                          type="button"
                          title={conversation.title}
                          role={selecting ? 'checkbox' : undefined}
                          aria-checked={selecting ? isChosen : undefined}
                          onClick={(e) => clickChat(conversation.id, e)}
                          className={[
                            'w-full rounded-lg py-2 ps-2.5 text-start text-sm transition',
                            selecting ? 'pe-2.5' : 'pe-9',
                            selecting && isChosen
                              ? 'bg-primary-soft text-ink'
                              : isSelected && !selecting
                                ? 'bg-primary-soft font-medium text-primary-active'
                                : 'text-ink-muted hover:bg-raised/80 hover:text-ink',
                            isPinned && !isSelected ? 'text-ink' : '',
                          ].join(' ')}
                        >
                          <span className="flex min-w-0 items-center gap-1.5">
                            {selecting ? (
                              <span
                                className={[
                                  'inline-flex h-4 w-4 shrink-0 items-center justify-center rounded border',
                                  isChosen ? 'border-primary bg-primary text-white' : 'border-line bg-surface',
                                ].join(' ')}
                                aria-hidden
                              >
                                {isChosen ? (
                                  <svg viewBox="0 0 16 16" className="h-3 w-3" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round">
                                    <path d="m3.5 8.5 3 3 6-7" />
                                  </svg>
                                ) : null}
                              </span>
                            ) : null}
                            {isPinned ? (
                              <span
                                className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent"
                                aria-hidden
                                title={t('history.pinned')}
                              />
                            ) : null}
                            <span className="min-w-0 truncate">
                              {conversation.title || t('history.untitled')}
                            </span>
                            {conversation.imported_from ? (
                              <span
                                className="shrink-0 rounded border border-line px-1 text-[10px] leading-4 text-ink-faint"
                                title={t('history.importedFrom', { source: importSourceName(conversation.imported_from) })}
                              >
                                {t('history.imported')}
                              </span>
                            ) : null}
                          </span>
                        </button>
                        <div className={['absolute end-1 top-1/2 -translate-y-1/2', selecting ? 'hidden' : ''].join(' ')}>
                          <button
                            type="button"
                            className={[
                              'inline-flex h-7 w-7 items-center justify-center rounded-md text-ink-faint transition hover:bg-raised hover:text-ink',
                              isSelected || menuOpenId === conversation.id
                                ? 'opacity-100'
                                : 'opacity-0 group-hover:opacity-100 focus:opacity-100',
                            ].join(' ')}
                            aria-label={t('history.actionsFor', { title: conversation.title || t('history.chat') })}
                            aria-expanded={menuOpenId === conversation.id}
                            onClick={(e) => {
                              e.stopPropagation()
                              setMenuOpenId((id) =>
                                id === conversation.id ? null : conversation.id,
                              )
                            }}
                          >
                            <svg viewBox="0 0 16 16" className="h-4 w-4" fill="currentColor" aria-hidden>
                              <circle cx="3.5" cy="8" r="1.2" />
                              <circle cx="8" cy="8" r="1.2" />
                              <circle cx="12.5" cy="8" r="1.2" />
                            </svg>
                          </button>
                          {menuOpenId === conversation.id && (
                            <div
                              className="absolute end-0 top-full z-40 mt-1 min-w-[9rem] rounded-xl border border-line/70 bg-surface p-1 shadow-panel"
                              ref={menuRef}
                              role="menu"
                              onKeyDown={rovingKeyDown}
                              onClick={(e) => e.stopPropagation()}
                            >
                              <button
                                type="button"
                                role="menuitem"
                                className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                onClick={(e) => {
                                  setMenuOpenId(null)
                                  onRename(conversation)
                                  e.stopPropagation()
                                }}
                              >
                                {t('history.rename')}
                              </button>
                              <button
                                type="button"
                                role="menuitem"
                                className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                onClick={(e) => {
                                  setMenuOpenId(null)
                                  onTogglePin(conversation.id)
                                  e.stopPropagation()
                                }}
                              >
                                {isPinned ? t('history.unpin') : t('history.pin')}
                              </button>
                              {(['markdown', 'json'] as const).map((format) => (
                                <button
                                  key={format}
                                  type="button"
                                  role="menuitem"
                                  className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                  onClick={(e) => {
                                    setMenuOpenId(null)
                                    e.stopPropagation()
                                    void exportChat(conversation, format)
                                  }}
                                >
                                  {t(format === 'markdown' ? 'history.exportMarkdown' : 'history.exportJSON')}
                                </button>
                              ))}
                              <button
                                type="button"
                                role="menuitem"
                                className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                onClick={(e) => {
                                  setMenuOpenId(null)
                                  e.stopPropagation()
                                  void printChat(conversation)
                                }}
                              >
                                {t('history.exportPDF')}
                              </button>
                              {onShare ? (
                                <button
                                  type="button"
                                  role="menuitem"
                                  className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                  onClick={(e) => {
                                    setMenuOpenId(null)
                                    e.stopPropagation()
                                    onShare(conversation)
                                  }}
                                >
                                  {t('share.menu')}
                                </button>
                              ) : null}
                              {onMoveToProject ? (
                                <button
                                  type="button"
                                  role="menuitem"
                                  className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised"
                                  onClick={(e) => {
                                    setMenuOpenId(null)
                                    onMoveToProject(conversation)
                                    e.stopPropagation()
                                  }}
                                >
                                  {t('history.moveToProject')}
                                </button>
                              ) : null}
                              <button
                                type="button"
                                role="menuitem"
                                className="block w-full rounded-lg px-3 py-1.5 text-start text-sm text-danger hover:bg-danger/10"
                                onClick={(e) => {
                                  setMenuOpenId(null)
                                  onDelete(conversation, e)
                                }}
                              >
                                {t('history.delete')}
                              </button>
                            </div>
                          )}
                        </div>
                      </>
                    )}
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
        {[
          { key: 'words', label: t('history.inMessages'), items: messageMatches.filter((m) => !m.by_meaning) },
          { key: 'meaning', label: t('history.byMeaning'), items: messageMatches.filter((m) => m.by_meaning) },
        ].map((group) =>
          group.items.length > 0 ? (
            <div key={group.key} className="mb-4">
              <p className="label-caps mb-1 px-2.5">{group.label}</p>
              <ul className="space-y-0.5">
                {group.items.map((m) => (
                  <li key={m.conversation_id}>
                    <button
                      type="button"
                      className="block w-full rounded-lg px-2.5 py-1.5 text-start hover:bg-raised"
                      onClick={() => onSelect(m.conversation_id, m.message_id)}
                    >
                      <span className="block truncate text-sm text-ink">{m.title || t('history.untitled')}</span>
                      <span className="line-clamp-2 block text-xs text-ink-muted">{m.snippet}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          ) : null,
        )}
      </div>
      {keepDays > 0 ? <p className="shrink-0 border-t border-line/50 px-3 py-2 text-xs text-ink-muted">{t('history.autoDeleted', { count: keepDays })}</p> : null}
      {selecting ? (
        <div className="flex shrink-0 items-center justify-between gap-2 border-t border-line/50 px-3 py-2.5">
          <button
            type="button"
            className="btn-secondary px-3 py-1.5 text-xs"
            disabled={shown.length === 0}
            onClick={() =>
              setChosen((current) => {
                const next = new Set(current)
                for (const c of shown) {
                  if (allShown) next.delete(c.id)
                  else next.add(c.id)
                }
                return next
              })
            }
          >
            {allShown ? t('history.selectNone') : t('history.selectAll')}
          </button>
          <button
            type="button"
            className="btn-danger px-3 py-1.5 text-xs"
            disabled={chosenChats.length === 0}
            onClick={() => {
              onDeleteMany(chosenChats)
            }}
          >
            {t('history.deleteSelected', { count: chosenChats.length })}
          </button>
        </div>
      ) : null}
    </aside>
  )

  if (mode === 'overlay') {
    return (
      <>
        <button
          type="button"
          className="absolute inset-0 z-20 scrim animate-fade"
          aria-label={t('history.close')}
          onClick={onClose}
        />
        {panel}
      </>
    )
  }

  return panel
}
