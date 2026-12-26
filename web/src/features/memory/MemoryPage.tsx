import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { HowItWorks, stepIcons } from '@/components/ui/HowItWorks'
import { Toggle } from '@/components/ui/Toggle'
import { useRole } from '@/lib/role'
import { api } from '@/lib/api'
import { rovingKeyDown, useMenu } from '@/lib/roving'
import { subscribeEvents } from '@/lib/events'
import type { MemoryCategory, MemoryChange, MemoryItem, Project } from '@/types/api'
import { RealmKicker } from '@/components/ui/Realm'
import { formatDate } from '@/i18n/format'
import { nameInItself } from '@/i18n/answerLanguages'
import { LoadError } from '@/components/ui/LoadError'
import { Skeleton } from '@/components/ui/Skeleton'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { ServicesUsed } from './ServicesUsed'

// The categories, in order; their names are memory:categories.<category> in the catalog.
const CATEGORIES: MemoryCategory[] = ['identity', 'preferences', 'projects', 'technical', 'interests', 'people', 'other']

function useCategoryLabel(): (category: MemoryCategory) => string {
  const { t } = useTranslation('memory')
  return (category) => (CATEGORIES.includes(category) ? t(`categories.${category}`) : category)
}

export function MemoryPage() {
  const { t } = useTranslation('memory')
  // Memory for every chat is an Admin's switch (#203).
  const { role, atLeast } = useRole()
  const admin = role === undefined || atLeast('admin')
  const categoryLabel = useCategoryLabel()
  const queryClient = useQueryClient()
  const memory = useQuery({ queryKey: ['memory'], queryFn: () => api.listMemory() })
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings() })
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['memory'] })

  useEffect(
    () =>
      subscribeEvents({
        onEvent: (e) => {
          if (e.type.startsWith('memory.')) refresh()
        },
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  )

  const toggleAll = useMutation({
    mutationFn: (on: boolean) => api.updateSettings({ memory_enabled: on }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['settings'] }),
  })

  const all = memory.data?.memories ?? []
  // A project's memories are listed under the project, after the person's own (#1136).
  const items = all.filter((m) => !m.project_id)
  // What Admins saved for everyone; it isn't among the person's own (#1364).
  const everyone = memory.data?.everyone ?? []
  const projectIDs = [...new Set(all.map((m) => m.project_id).filter((id): id is string => !!id))]
  const projects = useQuery({
    queryKey: ['projects'],
    queryFn: () => api.listProjects(),
    enabled: projectIDs.length > 0,
    retry: false,
  })
  const categories = memory.data?.categories ?? CATEGORIES
  const on = settings.data?.memory_enabled !== false
  const empty = !memory.isLoading && !memory.isError && all.length === 0 && everyone.length === 0
  const [showIntro, setShowIntro] = useState(false)
  // Text an example puts in the Add box, for the person to adjust and add.
  const [example, setExample] = useState<{ text: string } | null>(null)

  return (
    <div className="page-fill gap-5 overflow-y-auto p-4 sm:p-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 max-w-2xl">
          <RealmKicker />
          <h1 className="page-title">{t('page.title')}</h1>
          <p className="page-subtitle mt-1">{t('page.description')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {all.length > 0 ? (
            <button
              type="button"
              className="btn-secondary"
              aria-expanded={showIntro}
              aria-controls="memory-intro"
              onClick={() => setShowIntro((open) => !open)}
            >
              {showIntro ? t('page.hideHowItWorks') : t('page.howItWorks')}
            </button>
          ) : null}
          <LearnToggle admin={admin} />
          {admin ? (
            <div className="flex items-center gap-2.5" title={t('page.useInChatsHint')}>
              <Toggle checked={on} disabled={toggleAll.isPending || !settings.data} label={t('page.useInChats')} onChange={() => toggleAll.mutate(!on)} />
              <span className="text-sm font-medium text-ink" aria-hidden>
                {t('page.useInChats')}
              </span>
            </div>
          ) : null}
        </div>
      </div>
      {!on && (
        <p role="status" className="rounded-lg bg-warning/10 p-3 text-sm text-warning">
          {t('page.off')}
        </p>
      )}
      {empty || showIntro ? (
        <div className="space-y-2">
          <HowItWorks
            id="memory-intro"
            title={t('intro.title')}
            tone="bg-muninn/15 text-muninn"
            mascot={empty}
            steps={[
              { icon: stepIcons.chat, title: t('intro.steps.tell.title'), body: t('intro.steps.tell.body') },
              { icon: stepIcons.spark, title: t('intro.steps.fit.title'), body: t('intro.steps.fit.body') },
              { icon: stepIcons.person, title: t('intro.steps.control.title'), body: t('intro.steps.control.body') },
            ]}
          />
          <p className="px-1 text-sm text-ink-muted">
            <Trans
              t={t}
              i18nKey="intro.knowledge"
              components={{ go: <Link to="/knowledge" className="font-medium text-primary-active underline-offset-2 hover:underline" /> }}
            />
          </p>
        </div>
      ) : null}
      <AddMemory
        categories={categories}
        example={example}
        admin={admin}
        showExamples={empty || showIntro}
        onExample={(text) => setExample({ text })}
        onAdded={refresh}
      />
      <LearnedChanges onChanged={refresh} />
      <ServicesUsed />
      {memory.isLoading && <Skeleton label={t('page.loading')} />}
      {memory.isError && !memory.data && (
        <LoadError error={memory.error} onRetry={() => void memory.refetch()} retrying={memory.isFetching} />
      )}
      {categories.map((cat) => {
        const list = items.filter((m) => m.category === cat)
        if (list.length === 0) return null
        return (
          <section key={cat} className="space-y-2">
            <h2 className="label-caps">{categoryLabel(cat)}</h2>
            <ul className="space-y-2">
              {list.map((m) => (
                <MemoryRow key={m.id} memory={m} categories={categories} admin={admin} onChanged={refresh} />
              ))}
            </ul>
          </section>
        )
      })}
      {everyone.length > 0 ? (
        <section className="space-y-2" aria-labelledby="memory-everyone">
          <div>
            <h2 id="memory-everyone" className="label-caps">
              {t('everyone.heading')}
            </h2>
            <p className="mt-0.5 text-xs text-ink-faint">{admin ? t('everyone.hintAdmin') : t('everyone.hint')}</p>
          </div>
          <ul className="space-y-2">
            {everyone.map((m) => (
              <MemoryRow key={m.id} memory={m} categories={categories} admin={admin} onChanged={refresh} />
            ))}
          </ul>
        </section>
      ) : null}
      {projectIDs.map((id) => (
        <ProjectMemories
          key={id}
          project={projects.data?.find((p) => p.id === id)}
          projectID={id}
          memories={all.filter((m) => m.project_id === id)}
          categories={categories}
          admin={admin}
          onChanged={refresh}
        />
      ))}
    </div>
  )
}

function ProjectMemories({
  project,
  projectID,
  memories,
  categories,
  admin,
  onChanged,
}: {
  project?: Project
  projectID: string
  memories: MemoryItem[]
  categories: MemoryCategory[]
  admin: boolean
  onChanged: () => void
}) {
  const { t } = useTranslation('memory')
  const name = project?.name || t('project.unknown')
  return (
    <section className="space-y-2" aria-labelledby={`memory-project-${projectID}`}>
      <div>
        <h2 id={`memory-project-${projectID}`} className="label-caps">
          {project ? (
            <Link to={`/projects/${projectID}`} className="hover:underline">
              {t('project.heading', { name })}
            </Link>
          ) : (
            t('project.heading', { name })
          )}
        </h2>
        <p className="mt-0.5 text-xs text-ink-faint">{t('project.hint')}</p>
      </div>
      <ul className="space-y-2">
        {memories.map((m) => (
          <MemoryRow key={m.id} memory={m} categories={categories} admin={admin} onChanged={onChanged} />
        ))}
      </ul>
    </section>
  )
}

const EXAMPLES = ['metric', 'short', 'language', 'shop'] as const

function AddMemory({
  categories,
  example,
  admin,
  showExamples,
  onExample,
  onAdded,
}: {
  categories: MemoryCategory[]
  /** Text from an example; a new object each time, so choosing one again refills the box. */
  example: { text: string } | null
  /** An Admin may add one for everyone. */
  admin: boolean
  showExamples: boolean
  onExample: (text: string) => void
  onAdded: () => void
}) {
  const { t } = useTranslation('memory')
  const categoryLabel = useCategoryLabel()
  const [content, setContent] = useState('')
  const [category, setCategory] = useState<MemoryCategory | ''>('')
  const [forEveryone, setForEveryone] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (!example) return
    setContent(example.text)
    inputRef.current?.focus()
  }, [example])
  const add = useMutation({
    mutationFn: () => api.addMemory(content, category || undefined, admin && forEveryone),
    onSuccess: () => {
      setContent('')
      setCategory('')
      setForEveryone(false)
      onAdded()
    },
  })
  return (
    <form
      className="card space-y-3 !p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (content.trim()) add.mutate()
      }}
    >
      <div className="flex flex-wrap items-end gap-2">
        <label className="min-w-[14rem] flex-1 space-y-1">
          <span className="text-sm text-ink">{t('add.label')}</span>
          <input ref={inputRef} className="field w-full" value={content} onChange={(e) => setContent(e.target.value)} placeholder={t('add.placeholder')} />
        </label>
        <select className="field" value={category} onChange={(e) => setCategory(e.target.value as MemoryCategory)} aria-label={t('add.category')}>
          <option value="">{t('add.chooseForMe')}</option>
          {categories.map((c) => (
            <option key={c} value={c}>
              {categoryLabel(c)}
            </option>
          ))}
        </select>
        <button type="submit" className="btn-primary" disabled={!content.trim() || add.isPending}>
          {t('add.button')}
        </button>
      </div>
      {admin ? (
        <label className="flex w-fit items-center gap-2 text-sm text-ink">
          <input type="checkbox" checked={forEveryone} onChange={(e) => setForEveryone(e.target.checked)} />
          {t('everyone.add')}
        </label>
      ) : null}
      {showExamples ? (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-xs text-ink-faint">{t('examples.title')}</span>
          {EXAMPLES.map((id) => (
            <button key={id} type="button" className="chat-suggestion" onClick={() => onExample(t(`examples.${id}`))}>
              {t(`examples.${id}`)}
            </button>
          ))}
        </div>
      ) : null}
      {add.error && <ShownError {...shownError(add.error)} className="text-sm text-danger" />}
    </form>
  )
}

function MemoryRow({ memory, categories, admin, onChanged }: { memory: MemoryItem; categories: MemoryCategory[]; admin: boolean; onChanged: () => void }) {
  const { t, i18n } = useTranslation('memory')
  // A memory in another language says which: it is still found in any language.
  const otherLanguage =
    memory.language && memory.language.split('-')[0] !== i18n.language.split('-')[0] ? nameInItself(memory.language) : ''
  const categoryLabel = useCategoryLabel()
  const [draft, setDraft] = useState<string | null>(null)
  const update = useMutation({
    mutationFn: (body: Parameters<typeof api.updateMemory>[1]) => api.updateMemory(memory.id, body),
    onSuccess: () => {
      setDraft(null)
      onChanged()
    },
  })
  const remove = useMutation({ mutationFn: () => api.deleteMemory(memory.id), onSuccess: onChanged })
  const [menuOpen, setMenuOpen] = useState(false)
  const menuRef = useMenu(menuOpen, () => setMenuOpen(false))
  const [draftCategory, setDraftCategory] = useState<MemoryCategory>(memory.category)
  useEffect(() => {
    if (!menuOpen) return
    const close = () => setMenuOpen(false)
    window.addEventListener('click', close)
    return () => window.removeEventListener('click', close)
  }, [menuOpen])
  return (
    <li className="card !p-3.5">
      {draft != null ? (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            update.mutate({ content: draft, category: draftCategory })
          }}
        >
          <input className="field min-w-[12rem] flex-1" value={draft} onChange={(e) => setDraft(e.target.value)} aria-label={t('row.text')} autoFocus />
          <select
            className="field"
            value={draftCategory}
            aria-label={t('row.category')}
            onChange={(e) => setDraftCategory(e.target.value as MemoryCategory)}
          >
            {categories.map((c) => (
              <option key={c} value={c}>
                {categoryLabel(c)}
              </option>
            ))}
          </select>
          <button type="submit" className="btn-primary btn-sm" disabled={update.isPending}>
            {t('row.save')}
          </button>
          <button type="button" className="btn-secondary btn-sm" onClick={() => setDraft(null)}>
            {t('row.cancel')}
          </button>
        </form>
      ) : (
        <div className="flex items-start gap-3">
          <div className={['min-w-0 flex-1', memory.enabled ? '' : 'opacity-60'].join(' ')}>
            <p dir="auto" className="text-[15px] text-ink">
              {memory.content}
            </p>
            <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-ink-faint">
              <span>
                {memory.source_type === 'explicit' ? t('row.fromChat') : memory.source_type === 'learned' ? t('row.learned') : t('row.addedHere')} · {formatDate(memory.updated_at)}
                {otherLanguage ? (
                  <span lang={memory.language} title={t('row.languageHint')}>
                    {' · '}
                    {otherLanguage}
                  </span>
                ) : null}
              </span>
              {!memory.enabled ? <span className="status-chip bg-raised text-ink-muted">{t('row.paused')}</span> : null}
              {memory.local_only ? (
                <span className="status-chip bg-raised text-ink-muted" title={t('row.localOnlyHint')}>
                  {t('row.localOnly')}
                </span>
              ) : null}
            </p>
          </div>
          {memory.everyone && !admin ? null : (
            <div className="flex shrink-0 items-center gap-1">
              <button
                type="button"
                className="btn-secondary btn-sm"
                onClick={() => {
                  setDraftCategory(memory.category)
                  setDraft(memory.content)
                }}
              >
                {t('row.edit')}
              </button>
              <div className="relative">
                <button
                  type="button"
                  className="icon-button"
                  aria-label={t('row.more')}
                  aria-haspopup="menu"
                  aria-expanded={menuOpen}
                  onClick={(e) => {
                    e.stopPropagation()
                    setMenuOpen((open) => !open)
                  }}
                >
                  <svg viewBox="0 0 16 16" className="h-4 w-4" fill="currentColor" aria-hidden>
                    <circle cx="3.5" cy="8" r="1.2" />
                    <circle cx="8" cy="8" r="1.2" />
                    <circle cx="12.5" cy="8" r="1.2" />
                  </svg>
                </button>
                {menuOpen ? (
                  <div className="menu min-w-[12rem]" ref={menuRef} role="menu" onKeyDown={rovingKeyDown} onClick={(e) => e.stopPropagation()}>
                    <button
                      type="button"
                      role="menuitem"
                      className="menu-item"
                      disabled={update.isPending}
                      onClick={() => {
                        setMenuOpen(false)
                        update.mutate({ enabled: !memory.enabled })
                      }}
                    >
                      {memory.enabled ? t('row.pause') : t('row.useAgain')}
                    </button>
                    <button
                      type="button"
                      role="menuitemcheckbox"
                      aria-checked={!!memory.local_only}
                      className="menu-item"
                      title={t('row.localOnlyHint')}
                      disabled={update.isPending}
                      onClick={() => {
                        setMenuOpen(false)
                        update.mutate({ local_only: !memory.local_only })
                      }}
                    >
                      {memory.local_only ? t('row.localOnlyOn') : t('row.localOnly')}
                    </button>
                    {admin ? (
                      <button
                        type="button"
                        role="menuitem"
                        className="menu-item"
                        title={memory.everyone ? t('everyone.unshareHint') : t('everyone.shareHint')}
                        disabled={update.isPending}
                        onClick={() => {
                          setMenuOpen(false)
                          update.mutate({ everyone: !memory.everyone })
                        }}
                      >
                        {memory.everyone ? t('everyone.unshare') : t('everyone.share')}
                      </button>
                    ) : null}
                    {memory.project_id ? (
                      <button
                        type="button"
                        role="menuitem"
                        className="menu-item"
                        title={t('project.toPersonalHint')}
                        disabled={update.isPending}
                        onClick={() => {
                          setMenuOpen(false)
                          update.mutate({ project_id: '' })
                        }}
                      >
                        {t('project.toPersonal')}
                      </button>
                    ) : null}
                    <button
                      type="button"
                      role="menuitem"
                      className="menu-item menu-item-danger"
                      disabled={remove.isPending}
                      aria-label={t('row.deleteLabel', { content: memory.content })}
                      onClick={() => {
                        setMenuOpen(false)
                        remove.mutate()
                      }}
                    >
                      {t('row.delete')}
                    </button>
                  </div>
                ) : null}
              </div>
            </div>
          )}
        </div>
      )}
      {(update.error || remove.error) && <ShownError {...shownError(update.error ?? remove.error)} className="mt-1 text-xs text-danger" />}
    </li>
  )
}

// "Learn from conversations" is each person's own switch (#1371).
function LearnToggle({ admin }: { admin: boolean }) {
  const { t } = useTranslation('memory')
  const queryClient = useQueryClient()
  const learning = useQuery({ queryKey: ['memory', 'learning'], queryFn: () => api.getMemoryLearning(), retry: false })
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings(), enabled: admin })
  const set = useMutation({
    mutationFn: (on: boolean) => api.setMemoryLearning(on),
    onSuccess: (data) => queryClient.setQueryData(['memory', 'learning'], data),
  })
  // An Admin's default for people who haven't chosen (#1589).
  const setDefault = useMutation({
    mutationFn: (on: boolean) => api.updateSettings({ memory_learn_default: on }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['settings'] }),
  })
  if (!learning.data) return null
  const on = learning.data.enabled === true
  const everyone = settings.data?.memory_learn_default !== false
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
      <div className="flex items-center gap-2.5" title={t('learn.hint')}>
        <Toggle checked={on} disabled={set.isPending} label={t('learn.toggle')} onChange={() => set.mutate(!on)} />
        <span className="text-sm font-medium text-ink" aria-hidden>
          {t('learn.toggle')}
        </span>
      </div>
      {admin && settings.data ? (
        <div className="flex items-center gap-2.5" title={t('learn.defaultHint')}>
          <Toggle
            checked={everyone}
            disabled={setDefault.isPending}
            label={t('learn.default')}
            onChange={() => setDefault.mutate(!everyone)}
          />
          <span className="text-sm text-ink-muted" aria-hidden>
            {t('learn.default')}
          </span>
        </div>
      ) : null}
    </div>
  )
}

const DAY_MS = 24 * 60 * 60 * 1000

// What Toskar learned on its own, newest first, each with Undo, and a way
// back to yesterday's memory (#1371).
function LearnedChanges({ onChanged }: { onChanged: () => void }) {
  const { t } = useTranslation('memory')
  const queryClient = useQueryClient()
  const learning = useQuery({ queryKey: ['memory', 'learning'], queryFn: () => api.getMemoryLearning(), retry: false })
  const [showAll, setShowAll] = useState(false)
  const [restored, setRestored] = useState<number | null>(null)
  const done = () => {
    void queryClient.invalidateQueries({ queryKey: ['memory'] })
    onChanged()
  }
  const undo = useMutation({ mutationFn: (id: string) => api.undoMemoryChange(id), onSuccess: done })
  const accept = useMutation({ mutationFn: (id: string) => api.acceptMemoryChange(id), onSuccess: done })
  const dismiss = useMutation({ mutationFn: (id: string) => api.dismissMemoryChange(id), onSuccess: done })
  const restore = useMutation({
    mutationFn: () => api.restoreMemory(new Date(Date.now() - DAY_MS).toISOString()),
    onSuccess: (r) => {
      setRestored(r?.undone ?? 0)
      done()
    },
  })
  const all = learning.data?.changes ?? []
  // Changes to memories the person saved wait for them (#1589).
  const suggested = all.filter((c) => c.status === 'suggested')
  const changes = all.filter((c) => c.status !== 'suggested' && c.status !== 'dismissed')
  if (changes.length === 0 && suggested.length === 0) return null
  const recent = changes.some((c) => c.status === 'kept' && Date.now() - new Date(c.created_at).getTime() < DAY_MS)
  const shown = showAll ? changes : changes.slice(0, 5)
  return (
    <section className="space-y-2" aria-labelledby="memory-learned">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <div>
          <h2 id="memory-learned" className="label-caps">
            {t('learned.title')}
          </h2>
          <p className="mt-0.5 text-xs text-ink-faint">{t('learned.hint')}</p>
        </div>
        {recent ? (
          <button type="button" className="btn-secondary btn-sm" disabled={restore.isPending} onClick={() => restore.mutate()}>
            {t('learned.yesterday')}
          </button>
        ) : null}
      </div>
      {restored != null ? (
        <p role="status" className="text-sm text-ink-muted">
          {t('learned.restored', { count: restored })}
        </p>
      ) : null}
      {suggested.length > 0 ? (
        <div className="space-y-2">
          <p className="text-sm font-medium text-ink">{t('learned.suggested.title')}</p>
          <p className="text-xs text-ink-faint">{t('learned.suggested.hint')}</p>
          <ul className="space-y-2">
            {suggested.map((c) => (
              <LearnedRow
                key={c.id}
                change={c}
                pending={accept.isPending || dismiss.isPending}
                onUndo={() => undefined}
                onAccept={() => accept.mutate(c.id)}
                onDismiss={() => dismiss.mutate(c.id)}
              />
            ))}
          </ul>
        </div>
      ) : null}
      <ul className="space-y-2">
        {shown.map((c) => (
          <LearnedRow key={c.id} change={c} pending={undo.isPending} onUndo={() => undo.mutate(c.id)} />
        ))}
      </ul>
      {changes.length > 5 ? (
        <button type="button" className="btn-ghost btn-sm" onClick={() => setShowAll((v) => !v)}>
          {showAll ? t('learned.fewer') : t('learned.all', { count: changes.length })}
        </button>
      ) : null}
      {(undo.error || restore.error || accept.error || dismiss.error) && (
        <ShownError {...shownError(undo.error ?? restore.error ?? accept.error ?? dismiss.error)} className="text-sm text-danger" />
      )}
    </section>
  )
}

function LearnedRow({
  change,
  pending,
  onUndo,
  onAccept,
  onDismiss,
}: {
  change: MemoryChange
  pending: boolean
  onUndo: () => void
  onAccept?: () => void
  onDismiss?: () => void
}) {
  const { t } = useTranslation('memory')
  const text = change.action === 'retire' ? change.before : change.after
  return (
    <li className="card flex items-start gap-3 !p-3.5">
      <div className={['min-w-0 flex-1', change.status === 'undone' ? 'opacity-60' : ''].join(' ')}>
        <p className="text-xs font-medium text-ink-muted">{t(`learned.action.${change.action}`)}</p>
        <p dir="auto" className={['text-[15px] text-ink', change.action === 'retire' ? 'line-through' : ''].join(' ')}>
          {text}
        </p>
        {change.action === 'edit' && change.before ? (
          <p dir="auto" className="mt-0.5 text-xs text-ink-faint">
            {t('learned.was', { text: change.before })}
          </p>
        ) : null}
        <p className="mt-1 flex flex-wrap gap-x-2 text-xs text-ink-faint">
          {change.evidence ? <span dir="auto">{t('learned.because', { words: change.evidence })}</span> : null}
          <span>{formatDate(change.created_at)}</span>
          {change.conversation_id ? (
            <Link to={`/chat?c=${encodeURIComponent(change.conversation_id)}`} className="text-primary-active hover:underline">
              {t('learned.openChat')}
            </Link>
          ) : null}
        </p>
      </div>
      {change.status === 'suggested' ? (
        <div className="flex shrink-0 gap-2">
          <button type="button" className="btn-primary btn-sm" disabled={pending} onClick={onAccept}>
            {t('learned.suggested.accept')}
          </button>
          <button type="button" className="btn-secondary btn-sm" disabled={pending} onClick={onDismiss}>
            {t('learned.suggested.dismiss')}
          </button>
        </div>
      ) : change.status === 'kept' ? (
        <button type="button" className="btn-secondary btn-sm shrink-0" disabled={pending} onClick={onUndo}>
          {t('learned.undo')}
        </button>
      ) : (
        <span className="status-chip shrink-0 bg-raised text-ink-muted">{t('learned.undone')}</span>
      )}
    </li>
  )
}
