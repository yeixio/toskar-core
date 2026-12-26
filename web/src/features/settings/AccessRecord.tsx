import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { AccessAction, AccessEntry } from '@/types/api'
import { formatDate } from '@/i18n/format'
import { LoadError } from '@/components/ui/LoadError'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Toggle } from '@/components/ui/Toggle'

// What a person did, in order; the names are settings:accessRecord.actions.<action>.
const ACTIONS: AccessAction[] = ['signed_in', 'sign_in_failed', 'signed_out', 'password_changed', 'chat_opened', 'chat_deleted', 'chat_shared', 'file_opened', 'file_deleted', 'knowledge_opened', 'knowledge_changed', 'knowledge_deleted', 'memory_changed', 'memory_deleted', 'exported', 'backup', 'settings_changed', 'nothing_leaves', 'people_changed', 'keys_changed', 'services_changed', 'records_deleted', 'record_opened', 'record_changed']

const KEEP = [
  { days: 365, label: 'accessRecord.year1' },
  { days: 2190, label: 'accessRecord.years6' },
  { days: 3650, label: 'accessRecord.years10' },
  { days: 0, label: 'accessRecord.forever' },
] as const

/**
 * Who signed in, opened, changed, or deleted what (#232): the switch, how
 * long it's kept, and the record itself.
 */
export function AccessRecord() {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [action, setAction] = useState('')
  const record = useInfiniteQuery({
    queryKey: ['access-record', action],
    queryFn: ({ pageParam }) => api.getAccessRecord(action, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last) => last?.next || undefined,
    retry: false,
  })
  const save = useMutation({
    mutationFn: ({ on, keep }: { on: boolean; keep: number }) => api.setAccessRecord(on, keep),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['access-record'] }),
  })
  const download = useMutation({ mutationFn: () => api.downloadAccessRecord(action) })
  const first = record.data?.pages[0]
  // Read again after another filter, the switch stays as it was meanwhile.
  const [shown, setShown] = useState(first)
  if (first && first !== shown) setShown(first)
  const settings = first ?? shown
  if (!settings && !record.isError) return null
  // An older Toskar has no record.
  if (!settings && (record.error as { status?: number } | null)?.status === 404) return null

  const entries: AccessEntry[] = record.data?.pages.flatMap((p) => p?.entries ?? []) ?? []
  const via = (e: AccessEntry) => (e.via === 'this_computer' ? t('accessRecord.thisComputer') : e.via === 'api_key' ? t('accessRecord.apiKey') : '')
  return (
    <section className="card space-y-4" aria-labelledby="access-record-title">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0">
          <h2 id="access-record-title" className="section-title">
            {t('accessRecord.title')}
          </h2>
          <p className="mt-1 text-sm text-ink-muted">{t('accessRecord.description')}</p>
        </div>
        {settings ? (
          <Toggle checked={settings.on} disabled={save.isPending} label={t('accessRecord.title')} onChange={() => save.mutate({ on: !settings.on, keep: settings.keep_days })} />
        ) : null}
      </div>
      {settings ? (
        <>
          <div className="flex flex-wrap items-end gap-3">
            <label className="flex flex-col items-start gap-1 text-sm">
              <span className="text-ink-muted">{t('accessRecord.keep')}</span>
              <select className="field" value={settings.keep_days} disabled={save.isPending} onChange={(e) => save.mutate({ on: settings.on, keep: Number(e.target.value) })}>
                {KEEP.map((k) => (
                  <option key={k.days} value={k.days}>
                    {t(k.label)}
                  </option>
                ))}
                {KEEP.some((k) => k.days === settings.keep_days) ? null : <option value={settings.keep_days}>{t('whatLeft.retention.days', { count: settings.keep_days })}</option>}
              </select>
            </label>
            <label className="flex flex-col items-start gap-1 text-sm">
              <span className="text-ink-muted">{t('accessRecord.show')}</span>
              <select className="field" value={action} onChange={(e) => setAction(e.target.value)}>
                <option value="">{t('accessRecord.all')}</option>
                {ACTIONS.map((a) => (
                  <option key={a} value={a}>
                    {t(`accessRecord.actions.${a}`)}
                  </option>
                ))}
              </select>
            </label>
            <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={download.isPending} onClick={() => download.mutate()}>
              {t('accessRecord.download')}
            </button>
          </div>
          {entries.length === 0 && record.isSuccess ? <p className="text-sm text-ink-muted">{t('accessRecord.empty')}</p> : null}
          {entries.length > 0 ? (
            // It scrolls, so a keyboard has to reach it.
            <ul className="max-h-80 divide-y divide-line/50 overflow-y-auto rounded-lg border border-line/60" tabIndex={0} aria-label={t('accessRecord.title')}>
              {entries.map((e) => (
                <li key={e.id} className="flex flex-wrap items-baseline gap-x-2 px-3 py-2 text-xs">
                  <span className="font-medium text-ink">{e.person || t('accessRecord.unknown')}</span>
                  <span className="text-ink">{ACTIONS.includes(e.action) ? t(`accessRecord.actions.${e.action}`) : e.action}</span>
                  {e.target ? (
                    <span className="min-w-0 flex-1 truncate text-ink-muted" title={e.target} dir="ltr">
                      {e.target}
                    </span>
                  ) : null}
                  <span className="ms-auto shrink-0 text-ink-faint">
                    {[via(e), e.address, formatDate(e.at, { year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })].filter(Boolean).join(' · ')}
                  </span>
                </li>
              ))}
            </ul>
          ) : null}
          {record.hasNextPage ? (
            <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={record.isFetchingNextPage} onClick={() => void record.fetchNextPage()}>
              {t('accessRecord.older')}
            </button>
          ) : null}
          {settings.on ? <p className="text-xs text-ink-faint">{t('accessRecord.off')}</p> : null}
        </>
      ) : null}
      {record.isError ? <LoadError compact error={record.error} onRetry={() => void record.refetch()} retrying={record.isFetching} /> : null}
      {save.error || download.error ? <ShownError {...shownError(save.error ?? download.error)} className="text-xs text-danger" /> : null}
    </section>
  )
}
