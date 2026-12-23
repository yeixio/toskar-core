import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { formatDateTime } from '@/i18n/format'
import { api } from '@/lib/api'
import { formatBytes } from '@/lib/format'
import { useUIStore } from '@/stores/uiStore'
import type { MoveStatus } from '@/types/api'

const KEY = ['move']
const ACTIVE = ['asking', 'models', 'data', 'restarting']

/** Fast while something is moving, slow while waiting to be asked. */
function every(s?: MoveStatus | null) {
  return s?.away || s?.restarting || (s?.here && ACTIVE.includes(s.here.status)) ? 1500 : 10_000
}

function useMove() {
  const queryClient = useQueryClient()
  const status = useQuery({
    queryKey: KEY,
    queryFn: () => api.getMove(),
    retry: false,
    refetchInterval: (q) => every(q.state.data),
  })
  const act = useMutation({
    mutationFn: (f: () => Promise<MoveStatus | null>) => f(),
    onSuccess: (s) => queryClient.setQueryData(KEY, s),
  })
  return { data: status.data, act }
}

/**
 * Follows Toskar starting again at the end of a move, and loads the page
 * anew when it's back. The computer that was moved from is a fresh one then,
 * so it offers setup; the one moved to is set up already.
 */
function useStartsAgain(data?: MoveStatus | null) {
  const [waiting, setWaiting] = useState<'fresh' | 'moved' | null>(null)
  const moving = useRef<'fresh' | 'moved' | null>(null)
  useEffect(() => {
    if (!data) return
    if (data.restarting) {
      setWaiting(data.away ? 'fresh' : 'moved')
      return
    }
    // Started again between two looks: what it knew of the move is gone.
    const ended = waiting ?? (moving.current === 'fresh' ? data.moved && 'fresh' : !data.here && moving.current)
    if (ended) {
      useUIStore.getState().setOnboardingComplete(ended === 'moved')
      window.location.reload()
      return
    }
    if (data.away?.allowed) moving.current = 'fresh'
    else if (data.here && ACTIVE.includes(data.here.status)) moving.current = 'moved'
    else moving.current = null
  }, [data, waiting])
  return waiting
}

/** Says where this computer's Toskar went, and takes it back (#1581). */
export function MovedAway() {
  const { t } = useTranslation('computers')
  const { data, act } = useMove()
  const waiting = useStartsAgain(data)
  if (!data?.moved && !waiting) return null
  return (
    <section className="card space-y-3">
      {data?.moved && !waiting ? (
        <p className="break-words text-sm text-ink-muted">
          {t('move.moved', { name: data.moved.to, date: formatDateTime(data.moved.at), folder: data.moved.folder })}
        </p>
      ) : (
        <p className="text-sm text-ink-muted">{t('move.restarting')}</p>
      )}
      {data?.moved?.models_bytes && !waiting ? (
        <button
          type="button"
          className="btn-secondary btn-sm me-2"
          disabled={act.isPending}
          onClick={() => {
            const params = { name: data.moved?.to, size: formatBytes(data.moved?.models_bytes) }
            if (window.confirm(t('move.confirmDeleteModels', params))) act.mutate(() => api.deleteMovedModels())
          }}
        >
          {t('move.deleteModels', { size: formatBytes(data.moved.models_bytes) })}
        </button>
      ) : null}
      {data?.moved && !waiting ? (
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={act.isPending}
          onClick={() => {
            if (!window.confirm(t('move.confirmTakeBack', { name: data.moved?.to }))) return
            act.mutate(() => api.takeBackMove())
          }}
        >
          {t('move.takeBack')}
        </button>
      ) : null}
      {act.error ? <ShownError {...shownError(act.error)} className="text-xs text-danger" /> : null}
    </section>
  )
}

/**
 * Move Toskar to a new computer (#1581). The new one takes over a paired
 * one, whose Admin allows it here on that computer.
 */
export function MoveToskar() {
  const { t } = useTranslation('computers')
  const { data, act } = useMove()
  const [from, setFrom] = useState('')
  const [withModels, setWithModels] = useState(true)
  const here = data?.here
  const away = data?.away
  const waiting = useStartsAgain(data)

  if (waiting) {
    return (
      <section className="card">
        <p className="text-sm text-ink-muted">{waiting === 'fresh' ? t('move.allowed', { name: away?.to.name }) : t('move.restarting')}</p>
      </section>
    )
  }
  if (!data) return null
  const error = act.error ? <ShownError {...shownError(act.error)} className="text-xs text-danger" /> : null
  const stop = (
    <button type="button" className="btn-secondary btn-sm" disabled={act.isPending} onClick={() => act.mutate(() => api.stopMove())}>
      {t('move.stop')}
    </button>
  )

  if (away) {
    const { name, node_id: id } = away.to
    return (
      <section className="card space-y-3 ring-1 ring-accent/40 animate-fade">
        {away.allowed ? (
          <>
            <p className="text-sm text-ink" role="status">
              {t(away.handing ? 'move.handing' : 'move.allowed', { name })}
            </p>
            {stop}
          </>
        ) : (
          <>
            <h2 className="font-display text-lg font-semibold text-ink">{t('move.askTitle', { name })}</h2>
            <p className="text-sm text-ink-muted">{t('move.askBody', { name })}</p>
            <div className="flex flex-wrap gap-2">
              <button type="button" className="btn-primary" disabled={act.isPending} onClick={() => act.mutate(() => api.answerMove(id, true))}>
                {t('move.allow')}
              </button>
              <button type="button" className="btn-secondary" disabled={act.isPending} onClick={() => act.mutate(() => api.answerMove(id, false))}>
                {t('move.deny')}
              </button>
            </div>
          </>
        )}
        {error}
      </section>
    )
  }

  if (here && ACTIVE.includes(here.status)) {
    const params = { name: here.from.name, done: formatBytes(here.bytes_done), total: formatBytes(here.bytes_total) }
    return (
      <section className="card space-y-3 ring-1 ring-accent/40">
        <h2 className="font-display text-lg font-semibold text-ink">{t('move.title')}</h2>
        <p className="text-sm text-ink-muted" role="status">
          {t(`move.${here.status}`, params)}
        </p>
        {here.status === 'models' && here.bytes_total > 0 ? (
          <>
            <div
              role="progressbar"
              aria-label={t('move.title')}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round((100 * here.bytes_done) / (here.bytes_total || 1))}
              className="h-1.5 w-full overflow-hidden rounded-full bg-accent-soft"
            >
              <div className="h-full rounded-full bg-accent" style={{ width: `${(100 * here.bytes_done) / (here.bytes_total || 1)}%` }} />
            </div>
            {here.current ? <p className="truncate text-xs text-ink-faint">{here.current}</p> : null}
          </>
        ) : null}
        {here.status !== 'restarting' ? stop : null}
        {error}
      </section>
    )
  }

  const chosen = data.computers.find((c) => c.node_id === from) ?? data.computers[0]
  return (
    <>
      <MovedAway />
      {chosen ? (
        <details className="card" open={!!here}>
          <summary className="cursor-pointer text-sm font-medium text-ink">{t('move.title')}</summary>
          <div className="mt-3 space-y-3 text-sm">
            <p className="text-ink-muted">{t('move.hint')}</p>
            {here ? (
              <p className="text-warning" role="status">
                {t(`move.${here.status}`, { name: here.from.name, error: here.error })}
              </p>
            ) : null}
            <label className="block">
              <span className="font-medium text-ink">{t('move.from')}</span>
              <select className="field mt-1 w-full" value={chosen.node_id} onChange={(e) => setFrom(e.target.value)}>
                {data.computers.map((c) => (
                  <option key={c.node_id} value={c.node_id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={withModels} onChange={(e) => setWithModels(e.target.checked)} />
              <span className="text-ink">{t('move.withModels')}</span>
            </label>
            <button
              type="button"
              className="btn-primary"
              disabled={act.isPending}
              onClick={() => {
                if (window.confirm(t('move.confirm', { name: chosen.name }))) act.mutate(() => api.startMove(chosen.node_id, !withModels))
              }}
            >
              {t('move.start')}
            </button>
            {error}
          </div>
        </details>
      ) : null}
    </>
  )
}
