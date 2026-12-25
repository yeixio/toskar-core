import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { LoadError } from '@/components/ui/LoadError'
import { RealmKicker } from '@/components/ui/Realm'
import { Skeleton } from '@/components/ui/Skeleton'
import { formatDateTime, formatMilliseconds, formatNumber, formatPercent, formatTokensPerSecond } from '@/i18n/format'
import { api } from '@/lib/api'
import { errorText } from '@/lib/errorText'
import { useDialog } from '@/lib/useDialog'
import type { Dashboard, DashboardAutomation, DashboardDay, DashboardRange } from '@/types/api'
import { ComputersCard } from './ComputersCard'
import { answered, comparison, formatWords, privateShare, succeeded, waitComparison } from './dashboardFormat'
import { DayBars } from './DayBars'
import { Card, Headline, ShareRing } from './parts'

const ranges: DashboardRange[] = ['today', '7d', '30d', '90d']

/**
 * The Dashboard (#344): what Toskar did over a range of days, what the
 * computers do now, and what needs a look. It shows counts and speeds,
 * never what was asked, so Present can put it on a screen on the wall.
 */
export function DashboardPage() {
  const { t } = useTranslation('dashboard')
  const [params, setParams] = useSearchParams()
  const asked = params.get('range') as DashboardRange
  const range = ranges.includes(asked) ? asked : '30d'
  const present = usePresent()
  const query = useQuery({
    queryKey: ['dashboard', range],
    queryFn: () => api.getDashboard(range),
    retry: false,
    refetchInterval: 60_000,
    refetchIntervalInBackground: present.on,
    placeholderData: keepPreviousData,
  })

  return (
    <div
      ref={present.ref}
      role={present.on ? 'dialog' : undefined}
      aria-modal={present.on || undefined}
      aria-label={present.on ? t('page.title') : undefined}
      className={present.on ? 'fixed inset-0 z-50 overflow-y-auto bg-canvas p-5 sm:p-8' : ''}
    >
      <header className="mb-5 flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <RealmKicker path="/dashboard" />
          <h1 className="page-title">{t('page.title')}</h1>
          {present.on ? null : <p className="page-subtitle mt-1">{t('page.subtitle')}</p>}
        </div>
        <div className="flex max-w-full flex-wrap items-center gap-3">
          <div className="segmented" role="group" aria-label={t('range.label')}>
            {ranges.map((r) => (
              <button
                key={r}
                type="button"
                className="segmented-item"
                aria-pressed={r === range}
                onClick={() => setParams({ range: r }, { replace: true })}
              >
                {r === 'today' ? t('range.today') : t('range.days', { count: Number.parseInt(r) })}
              </button>
            ))}
          </div>
          <button type="button" className="btn-secondary btn-sm" title={present.on ? undefined : t('present.hint')} onClick={present.toggle}>
            {present.on ? t('present.stop') : t('present.start')}
          </button>
        </div>
      </header>

      {query.data ? (
        <Figures data={query.data} range={query.data.range} />
      ) : query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />
      ) : (
        <Skeleton label={t('page.loading')} shape="cards" count={4} />
      )}
    </div>
  )
}

function Figures({ data, range }: { data: Dashboard; range: DashboardRange }) {
  const { t } = useTranslation('dashboard')
  const { totals, before, days } = data
  const line = (value: (d: DashboardDay) => number | undefined) => days.map(value).filter((v): v is number => v != null)
  const perDay = (label: string) => t('days.line', { figure: label })
  const quiet = days.every((d) => d.chat + d.automations + d.apps + d.portals === 0)

  return (
    <div className="space-y-4">
      <Status failing={data.automations.failing} />
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Headline
          label={t('headline.answered')}
          value={formatNumber(answered(totals))}
          change={comparison(range, answered(totals), before && answered(before), formatNumber)}
          line={line((d) => d.chat + d.automations + d.apps + d.portals)}
          lineLabel={perDay(t('headline.answered'))}
        />
        <Headline
          label={t('headline.words')}
          value={formatWords(totals.completion_tokens)}
          change={comparison(range, totals.completion_tokens, before?.completion_tokens, formatWords)}
          line={line((d) => d.completion_tokens)}
          lineLabel={perDay(t('headline.words'))}
        />
        <Headline
          label={t('headline.speed')}
          value={totals.tok_per_sec ? formatTokensPerSecond(totals.tok_per_sec) : '—'}
          change={comparison(range, totals.tok_per_sec, before?.tok_per_sec, formatTokensPerSecond)}
          line={line((d) => d.tok_per_sec)}
          lineLabel={perDay(t('headline.speed'))}
        />
        <Headline
          label={t('headline.firstWord')}
          value={totals.first_token_ms ? formatMilliseconds(totals.first_token_ms) : '—'}
          change={waitComparison(range, totals.first_token_ms, before?.first_token_ms)}
          line={line((d) => d.first_token_ms)}
          lineLabel={perDay(t('headline.firstWord'))}
        />
      </div>

      <div className="grid gap-4 lg:grid-cols-12">
        <Card title={t('days.title')} className="lg:col-span-8">
          {quiet ? <p className="text-sm text-ink-muted">{t('days.none')}</p> : <DayBars days={days} />}
        </Card>
        <Private data={data} />
        <ComputersCard className="lg:col-span-7" />
        <Models data={data} />
        <Automations data={data} />
        <Apps data={data} />
      </div>
    </div>
  )
}

/** What needs a look, each with a link to where it is fixed, or that everything works. */
function Status({ failing }: { failing: DashboardAutomation[] }) {
  const { t } = useTranslation('dashboard')
  const gpu = useQuery({ queryKey: ['gpu-setup'], queryFn: () => api.getGPUSetup(), retry: false, staleTime: 60_000 })
  const problems = [
    ...failing.map((a) => ({ key: a.id, to: `/automations?id=${encodeURIComponent(a.id)}`, text: t('status.automation', { name: a.name }) })),
    ...((gpu.data?.problems ?? []).length > 0 ? [{ key: 'gpu', to: '/settings/diagnostics', text: t('status.gpu') }] : []),
  ]
  if (problems.length === 0) {
    return (
      <p className="rounded-xl bg-success/10 px-4 py-2.5 text-sm text-ink">
        <span aria-hidden className="me-2 font-semibold text-success">
          ✓
        </span>
        {t('status.fine')}
      </p>
    )
  }
  return (
    <section className="gap-x-4 rounded-xl bg-warning/15 px-4 py-2.5 text-sm lg:flex">
      <h2 className="shrink-0 font-medium text-warning">
        <span aria-hidden className="me-2 font-semibold">
          !
        </span>
        {t('status.problems', { count: problems.length })}
      </h2>
      <ul className="mt-1 min-w-0 flex-1 space-y-1 lg:mt-0">
        {problems.slice(0, 3).map((p) => (
          <li key={p.key} className="flex flex-wrap items-baseline justify-between gap-x-4">
            <span className="min-w-0 break-words text-ink">{p.text}</span>
            <Link to={p.to} className="shrink-0 font-medium text-ink underline underline-offset-2" aria-label={t('status.fixWhat', { what: p.text })}>
              {t('status.fix')}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Private({ data }: { data: Dashboard }) {
  const { t } = useTranslation('dashboard')
  const { requests, online, external } = data.totals
  const share = privateShare(data.totals)
  return (
    <Card title={t('private.title')} className="lg:col-span-4">
      {requests === 0 ? (
        <p className="text-sm text-ink-muted">{t('private.none')}</p>
      ) : (
        <div className="flex flex-1 items-center gap-5">
          <ShareRing share={share} words={t('private.ring', { percent: formatPercent(share) })} className="h-32 w-32 shrink-0" />
          <div className="min-w-0 space-y-2.5 text-sm">
            <p className="font-medium text-ink">{t('private.answered')}</p>
            {online > external ? <p className="text-ink-muted">{t('private.online', { count: online - external })}</p> : null}
            <p className="text-ink-muted">{external > 0 ? t('private.external', { count: external }) : t('private.noExternal')}</p>
          </div>
        </div>
      )}
    </Card>
  )
}

function Models({ data }: { data: Dashboard }) {
  const { t } = useTranslation('dashboard')
  const most = Math.max(1, ...data.models.map((m) => m.requests))
  return (
    <Card title={t('models.title')} note={data.models.length > 0 ? t('models.note') : undefined} className="lg:col-span-5">
      {data.models.length === 0 ? <p className="text-sm text-ink-muted">{t('models.none')}</p> : null}
      <ul className="space-y-3.5">
        {data.models.map((m) => (
          <li key={m.id}>
            <div className="mb-1 flex justify-between gap-3 text-sm">
              <span className="truncate text-ink">{m.name}</span>
              <span className="shrink-0 tabular-nums text-ink-muted">
                {[formatNumber(m.requests), m.tok_per_sec ? formatTokensPerSecond(m.tok_per_sec) : ''].filter(Boolean).join(' · ')}
              </span>
            </div>
            <div className="h-2 overflow-hidden rounded-full bg-raised" aria-hidden>
              <div className="h-full rounded-full bg-primary" style={{ width: `${(m.requests / most) * 100}%` }} />
            </div>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Automations({ data }: { data: Dashboard }) {
  const { t } = useTranslation('dashboard')
  const { runs, failed, next, failing } = data.automations
  const name = (a: DashboardAutomation) => (
    <Link to={`/automations?id=${encodeURIComponent(a.id)}`} className="min-w-0 truncate text-ink hover:underline">
      {a.name}
    </Link>
  )
  return (
    <Card title={t('automations.title')} note={succeeded(runs, failed)} className="lg:col-span-7">
      {next.length + failing.length === 0 ? <p className="text-sm text-ink-muted">{t('automations.none')}</p> : null}
      <ul className="divide-y divide-line/50 text-sm">
        {failing.slice(0, 3).map((a) => (
          <li key={a.id} className="flex flex-wrap justify-between gap-x-4 py-2">
            {name(a)}
            <span className="min-w-0 text-warning">
              {a.error ? t('automations.failedWhy', { why: errorText(a.error_code, a.error, a.error_details) }) : t('automations.failed')}
            </span>
          </li>
        ))}
        {next.map((a) => (
          <li key={a.id} className="flex flex-wrap justify-between gap-x-4 py-2">
            {name(a)}
            <span className="shrink-0 text-ink-muted">{a.next_run_at ? formatDateTime(a.next_run_at) : ''}</span>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Apps({ data }: { data: Dashboard }) {
  const { t } = useTranslation('dashboard')
  return (
    <Card title={t('apps.title')} note={data.apps.length > 0 ? t('apps.note') : undefined} className="lg:col-span-5">
      {data.apps.length === 0 ? (
        <p className="text-sm text-ink-muted">
          {t('apps.none')}{' '}
          <Link to="/settings/apps" className="text-primary hover:underline">
            {t('apps.connect')}
          </Link>
        </p>
      ) : null}
      <ul className="divide-y divide-line/50 text-sm">
        {data.apps.map((a) => (
          <li key={a.id} className="flex justify-between gap-4 py-2">
            <span className="min-w-0 truncate text-ink">{a.name || t('apps.removed')}</span>
            <span className="tabular-nums text-ink-muted">{formatNumber(a.requests)}</span>
          </li>
        ))}
      </ul>
    </Card>
  )
}

/**
 * Present: the dashboard alone over the whole screen, for a display on the
 * wall. The browser goes full screen and the display stays awake where it
 * allows; Escape, or leaving full screen, ends it.
 */
function usePresent() {
  const [on, setOn] = useState(false)
  const ref = useDialog<HTMLDivElement>(on, () => setOn(false))

  useEffect(() => {
    if (!on) return
    let ended = false
    let awake: WakeLockSentinel | undefined
    // The browser drops the lock whenever the page is hidden.
    const stayAwake = () => {
      if (document.visibilityState !== 'visible') return
      void navigator.wakeLock?.request('screen').then(
        (lock) => {
          if (ended) void lock.release()
          else awake = lock
        },
        () => {},
      )
    }
    const left = () => {
      if (!document.fullscreenElement) setOn(false)
    }
    stayAwake()
    document.documentElement.requestFullscreen?.().catch(() => {})
    document.addEventListener('visibilitychange', stayAwake)
    document.addEventListener('fullscreenchange', left)
    return () => {
      ended = true
      document.removeEventListener('visibilitychange', stayAwake)
      document.removeEventListener('fullscreenchange', left)
      void awake?.release()
      if (document.fullscreenElement) void document.exitFullscreen().catch(() => {})
    }
  }, [on])

  return { on, ref, toggle: () => setOn((v) => !v) }
}
