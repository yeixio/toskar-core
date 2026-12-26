import { useState, type FormEvent, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { LoadError } from '@/components/ui/LoadError'
import { Skeleton } from '@/components/ui/Skeleton'
import { formatNumber, formatRelativeTime } from '@/i18n/format'
import { api } from '@/lib/api'
import { useRole } from '@/lib/role'
import { useUIStore } from '@/stores/uiStore'
import { arrangeModules, moveModule, type HomeModuleId } from './homeLayout'

type Need = 'visitor' | 'member' | 'admin'

// Each module, in its usual order, and who sees it: the same roles as the
// pages the modules open (#203).
const modules: { id: HomeModuleId; need: Need; wide?: boolean }[] = [
  { id: 'ask', need: 'visitor', wide: true },
  { id: 'continue', need: 'visitor' },
  { id: 'automations', need: 'member' },
  { id: 'model', need: 'admin' },
  { id: 'knowledge', need: 'admin' },
  { id: 'privacy', need: 'admin' },
]

/**
 * Home, in the experimental layout: a board of modules, each a glance at
 * one part of Toskar and a way into it. Edit layout reorders and hides
 * them, with buttons, so it works from the keyboard and on a phone. The
 * order is kept on this device.
 */
export function HomePage() {
  const { t } = useTranslation()
  const { role, atLeast } = useRole()
  const order = useUIStore((s) => s.homeOrder)
  const hidden = useUIStore((s) => s.homeHidden)
  const setHomeLayout = useUIStore((s) => s.setHomeLayout)
  const [editing, setEditing] = useState(false)

  const allowed = modules.filter((m) => m.need === 'visitor' || role === undefined || atLeast(m.need))
  const { shown, hiddenIds } = arrangeModules(
    allowed.map((m) => m.id),
    order,
    hidden,
  )
  const name = (id: HomeModuleId) => t(`home.modules.${id}`)
  const save = (nextShown: HomeModuleId[], nextHidden: HomeModuleId[]) => setHomeLayout(nextShown, nextHidden)

  return (
    <div className="mx-auto w-full max-w-6xl">
      <header className="mb-5 flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="page-title">{t('nav.home')}</h1>
          <p className="page-subtitle mt-1">{t('home.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {role === undefined || atLeast('admin') ? (
            <Link to="/dashboard" className="btn-secondary btn-sm">
              {t('nav.dashboard')}
            </Link>
          ) : null}
          <button type="button" className="btn-secondary btn-sm" aria-pressed={editing} onClick={() => setEditing((v) => !v)}>
            {editing ? t('home.doneEditing') : t('home.editLayout')}
          </button>
        </div>
      </header>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
        {shown.map((id, index) => (
          <section
            key={id}
            aria-labelledby={`home-${id}`}
            className={['card flex min-w-0 flex-col gap-3', modules.find((m) => m.id === id)?.wide ? 'md:col-span-2 xl:col-span-3' : ''].join(' ')}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 id={`home-${id}`} className="section-title">
                {name(id)}
              </h2>
              {editing ? (
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    className="btn-secondary btn-sm"
                    disabled={index === 0}
                    aria-label={t('home.moveUp', { name: name(id) })}
                    onClick={() => save(moveModule(shown, id, -1), hiddenIds)}
                  >
                    <Arrow up />
                  </button>
                  <button
                    type="button"
                    className="btn-secondary btn-sm"
                    disabled={index === shown.length - 1}
                    aria-label={t('home.moveDown', { name: name(id) })}
                    onClick={() => save(moveModule(shown, id, 1), hiddenIds)}
                  >
                    <Arrow />
                  </button>
                  <button
                    type="button"
                    className="btn-secondary btn-sm"
                    aria-label={t('home.hide', { name: name(id) })}
                    onClick={() =>
                      save(
                        shown.filter((m) => m !== id),
                        [...hiddenIds, id],
                      )
                    }
                  >
                    {t('home.hideShort')}
                  </button>
                </div>
              ) : null}
            </div>
            <ModuleBody id={id} />
          </section>
        ))}
      </div>

      {editing && hiddenIds.length > 0 ? (
        <section className="card-outline mt-4" aria-labelledby="home-hidden">
          <h2 id="home-hidden" className="label-caps text-ink-faint">
            {t('home.hidden')}
          </h2>
          <div className="mt-2 flex flex-wrap gap-2">
            {hiddenIds.map((id) => (
              <button
                key={id}
                type="button"
                className="btn-secondary btn-sm"
                aria-label={t('home.show', { name: name(id) })}
                onClick={() =>
                  save(
                    [...shown, id],
                    hiddenIds.filter((m) => m !== id),
                  )
                }
              >
                + {name(id)}
              </button>
            ))}
          </div>
        </section>
      ) : null}
    </div>
  )
}

function Arrow({ up = false }: { up?: boolean }) {
  return (
    <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.6} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d={up ? 'M8 13V3M4 7l4-4 4 4' : 'M8 3v10M4 9l4 4 4-4'} />
    </svg>
  )
}

function ModuleBody({ id }: { id: HomeModuleId }) {
  switch (id) {
    case 'ask':
      return <AskModule />
    case 'continue':
      return <ContinueModule />
    case 'automations':
      return <AutomationsModule />
    case 'model':
      return <ModelModule />
    case 'knowledge':
      return <KnowledgeModule />
    case 'privacy':
      return <PrivacyModule />
  }
}

/** A module's rows: a name, and on the end side what there is to say about it. */
function Rows({ children }: { children: ReactNode }) {
  return <ul className="divide-y divide-line/50 text-sm">{children}</ul>
}

function Row({ to, name, note, tone = '' }: { to: string; name: string; note?: string; tone?: string }) {
  return (
    <li>
      <Link to={to} className="flex min-h-11 items-center justify-between gap-3 py-2 text-ink no-underline hover:text-primary">
        <span className="min-w-0 truncate">{name}</span>
        {note ? <span className={['shrink-0 text-xs', tone || 'text-ink-muted'].join(' ')}>{note}</span> : null}
      </Link>
    </li>
  )
}

function More({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="mt-auto text-sm text-primary">
      {children}
    </Link>
  )
}

/** The question goes to a new chat's box, where the model and files are chosen before it is sent. */
function AskModule() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [text, setText] = useState('')
  const start = (event: FormEvent) => {
    event.preventDefault()
    navigate('/chat?new=1', { state: { draft: text.trim() } })
  }
  return (
    <form className="flex flex-wrap items-center gap-2" onSubmit={start}>
      <input
        type="text"
        className="field min-w-0 flex-1 basis-64"
        aria-label={t('home.ask.placeholder')}
        placeholder={t('home.ask.placeholder')}
        value={text}
        onChange={(e) => setText(e.target.value)}
      />
      <button type="submit" className="btn-primary">
        {t('home.ask.start')}
      </button>
    </form>
  )
}

function ContinueModule() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['conversations'], queryFn: () => api.getConversations(), retry: false })
  if (query.isLoading) return <Skeleton label={t('home.loading')} shape="rows" count={3} />
  if (query.isError && !query.data) return <LoadError compact error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />
  const chats = [...(query.data ?? [])]
    // An agent's chat belongs to its swarm's, which is the one to go back to (#1135).
    .filter((c) => !c.swarm_role)
    .sort((a, b) => b.updated_at.localeCompare(a.updated_at))
    .slice(0, 4)
  return (
    <>
      {chats.length === 0 ? (
        <p className="text-sm text-ink-muted">{t('home.continue.empty')}</p>
      ) : (
        <Rows>
          {chats.map((c) => (
            <Row
              key={c.id}
              to={`/chat?c=${encodeURIComponent(c.id)}`}
              name={c.title || t('home.continue.untitled')}
              note={formatRelativeTime(c.updated_at, new Date(), 'narrow')}
            />
          ))}
        </Rows>
      )}
      <More to="/chat">{t('home.continue.all')}</More>
    </>
  )
}

function AutomationsModule() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['automations'], queryFn: () => api.listAutomations(), retry: false })
  if (query.isLoading) return <Skeleton label={t('home.loading')} shape="rows" count={3} />
  if (query.isError && !query.data) return <LoadError compact error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />
  // What needs a look comes first, then the latest to run.
  const list = [...(query.data ?? [])]
    .sort((a, b) => Number(b.consecutive_failures > 0) - Number(a.consecutive_failures > 0) || (b.last_run_at ?? '').localeCompare(a.last_run_at ?? ''))
    .slice(0, 4)
  return (
    <>
      {list.length === 0 ? (
        <p className="text-sm text-ink-muted">{t('home.automations.empty')}</p>
      ) : (
        <Rows>
          {list.map((a) => {
            const failing = a.consecutive_failures > 0
            const note = !a.enabled
              ? t('home.automations.off')
              : failing
                ? t('home.automations.failed')
                : a.last_run_at
                  ? formatRelativeTime(a.last_run_at, new Date(), 'narrow')
                  : t('home.automations.notYet')
            return <Row key={a.id} to="/automations" name={a.name} note={note} tone={failing && a.enabled ? 'text-warning' : ''} />
          })}
        </Rows>
      )}
      <More to="/automations">{t('home.automations.all')}</More>
    </>
  )
}

function ModelModule() {
  const { t } = useTranslation()
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings(), retry: false, staleTime: 30_000 })
  const models = useQuery({ queryKey: ['models'], queryFn: () => api.getModels(), retry: false })
  if (models.isLoading || settings.isLoading) return <Skeleton label={t('home.loading')} shape="rows" count={2} />
  if (models.isError && !models.data) return <LoadError compact error={models.error} onRetry={() => void models.refetch()} retrying={models.isFetching} />
  const installed = (models.data ?? []).filter((m) => m.installed || (m.installed_on?.length ?? 0) > 0)
  const main = settings.data?.main_model
  return (
    <>
      {installed.length === 0 ? (
        <p className="text-sm text-warning">{t('status.noModel')}</p>
      ) : (
        <div className="space-y-1">
          <p className="flex items-center gap-2 font-display text-lg font-semibold text-ink">
            <span className="h-2 w-2 shrink-0 rounded-full bg-success" aria-hidden />
            <span className="min-w-0 truncate">{main?.name || t('home.model.automatic')}</span>
          </p>
          <p className="text-sm text-ink-muted">{t('home.model.installed', { n: formatNumber(installed.length) })}</p>
        </div>
      )}
      <More to="/models">{t('home.model.all')}</More>
    </>
  )
}

function KnowledgeModule() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['knowledge'], queryFn: () => api.listKnowledge(), retry: false })
  if (query.isLoading) return <Skeleton label={t('home.loading')} shape="rows" count={3} />
  if (query.isError && !query.data) return <LoadError compact error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />
  const sources = (query.data ?? []).slice(0, 4)
  return (
    <>
      {sources.length === 0 ? (
        <p className="text-sm text-ink-muted">{t('home.knowledge.empty')}</p>
      ) : (
        <Rows>
          {sources.map((s) => (
            <Row
              key={s.id}
              to="/knowledge"
              name={s.name}
              note={t(`home.knowledge.${s.status}`)}
              tone={s.status === 'failed' ? 'text-warning' : s.status === 'ready' ? 'text-success' : ''}
            />
          ))}
        </Rows>
      )}
      <More to="/knowledge">{t('home.knowledge.all')}</More>
    </>
  )
}

function PrivacyModule() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['privacy'], queryFn: () => api.getPrivacy(), retry: false })
  if (query.isLoading) return <Skeleton label={t('home.loading')} shape="rows" count={2} />
  if (query.isError && !query.data) return <LoadError compact error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />
  const count = Object.values(query.data?.last_30_days ?? {}).reduce((sum, n) => sum + (n ?? 0), 0)
  return (
    <>
      <p className="font-display text-lg font-semibold text-ink">
        {count === 0 ? t('home.privacy.nothing') : t('home.privacy.count', { n: formatNumber(count) })}
      </p>
      <p className="text-sm text-ink-muted">{t('home.privacy.hint')}</p>
      <More to="/settings/privacy">{t('home.privacy.see')}</More>
    </>
  )
}
