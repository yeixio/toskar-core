import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { formatTokensPerSecond } from '@/i18n/format'
import { api } from '@/lib/api'
import { formatBytes } from '@/lib/format'
import type { BenchmarkSends } from '@/types/api'
import { formatWhen } from './performanceFormat'

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex min-w-0 justify-between gap-3">
      <dt className="shrink-0">{label}</dt>
      <dd className="min-w-0 break-anywhere text-end text-ink">{value}</dd>
    </div>
  )
}

/** What one model's results send, in words, and then to the letter. */
function Sends({ sends }: { sends: BenchmarkSends }) {
  const { t } = useTranslation(['performance', 'models'])
  const { model, hardware } = sends
  return (
    <>
      <dl className="space-y-0.5">
        <Row label={t('models:ratings.sent.destination')} value={sends.destination} />
        <Row label={t('models:ratings.sent.model')} value={`${model.id} · ${model.quantization} · ${model.format} · ${model.runtime} (${model.backend})`} />
        <Row
          label={t('models:ratings.sent.hardware')}
          value={`${hardware.vendor} ${hardware.family} · ${t('models:ratings.sent.memory', { type: hardware.memory_type, gb: hardware.memory_bucket_gb })} · ${hardware.platform} ${hardware.architecture}`}
        />
        <Row label={t('models:ratings.sent.id')} value={t('share.idValue')} />
      </dl>
      <p className="mt-2 font-medium text-ink">{t('share.speeds')}</p>
      <dl className="space-y-0.5">
        {sends.results.map((r) => (
          <Row key={JSON.stringify(r)} label={`${t(`share.workloads.${r.workload}`)} · ${r.prompt_band}`} value={[formatTokensPerSecond(r.tokens_per_second), r.memory_mb ? formatBytes(r.memory_mb * 1024 * 1024) : ''].filter(Boolean).join(' · ')} />
        ))}
      </dl>
      <details className="mt-2">
        <summary className="cursor-pointer">{t('share.exact')}</summary>
        <pre dir="ltr" tabIndex={0} aria-label={t('share.exact')} className="mt-2 max-h-64 overflow-auto rounded-lg bg-raised/60 p-3 text-start text-xs text-ink">
          {JSON.stringify(sends, null, 2)}
        </pre>
      </details>
    </>
  )
}

/**
 * Shares a finished benchmark's speeds with the community (#964). What would
 * leave is shown before the Share button, and nothing is sent until then.
 */
export function ShareBenchmark({ jobId }: { jobId: string }) {
  const { t } = useTranslation('performance')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const preview = useQuery({ queryKey: ['benchmark-share', jobId], queryFn: () => api.getBenchmarkShare(jobId), retry: false })
  const share = useMutation({
    mutationFn: () => api.shareBenchmark(jobId),
    onSuccess: (list) => {
      queryClient.setQueryData(['benchmark-share', jobId], list)
      void queryClient.invalidateQueries({ queryKey: ['shared-benchmarks'] })
    },
  })
  const list = preview.data
  if (!list?.length) return null
  const canShare = list.some((m) => m.shareable)
  const done = canShare && list.every((m) => !m.shareable || m.shared_at)
  return (
    <section className="rounded-xl border border-line p-4" aria-labelledby={`share-${jobId}`}>
      <h3 id={`share-${jobId}`} className="font-display text-base font-semibold text-ink">
        {t('share.title')}
      </h3>
      <p className="mt-1 text-sm text-ink-muted">{canShare ? t('share.description') : t('share.cant')}</p>
      {canShare ? (
        <button type="button" className="mt-3 text-sm text-primary hover:underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? t('share.hide') : t('share.see')}
        </button>
      ) : null}
      {canShare && open ? (
        <div className="mt-3 space-y-4 text-xs text-ink-muted">
          {list.map((m) => (
            <div key={m.model_id}>
              <p className="mb-1 text-sm font-medium text-ink">{m.model_name}</p>
              {m.sends ? <Sends sends={m.sends} /> : <p>{t('share.cant')}</p>}
            </div>
          ))}
          <p>{t('share.never')}</p>
        </div>
      ) : null}
      {/* Share comes only once what would be sent has been opened. */}
      {canShare && (open || done) ? (
        <div className="mt-4">
          {done ? (
            <p role="status" className="text-sm text-success">
              {t('share.shared', { when: formatWhen(list.find((m) => m.shared_at)?.shared_at ?? '') })}
            </p>
          ) : (
            <button type="button" className="btn-primary" disabled={share.isPending} onClick={() => share.mutate()}>
              {share.isPending ? t('share.sharing') : t('share.share')}
            </button>
          )}
        </div>
      ) : null}
      {share.isError ? <ShownError {...shownError(share.error)} role="alert" className="mt-3 text-sm text-danger" /> : null}
    </section>
  )
}

/** The benchmarks the community has from this computer, each with a way to take it back. */
export function SharedBenchmarks() {
  const { t } = useTranslation('performance')
  const queryClient = useQueryClient()
  const shared = useQuery({ queryKey: ['shared-benchmarks'], queryFn: () => api.listSharedBenchmarks(), retry: false })
  const takeBack = useMutation({
    mutationFn: (modelId: string) => api.withdrawBenchmarks(modelId),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['shared-benchmarks'] })
      void queryClient.invalidateQueries({ queryKey: ['benchmark-share'] })
    },
  })
  const list = shared.data ?? []
  if (!list.length && !takeBack.isError) return null
  // One row for a model, whatever setups it was shared with: they go together.
  const byModel = [...new Map([...list].reverse().map((b) => [b.model_id, b])).values()].reverse()
  return (
    <section className="card space-y-3" aria-labelledby="shared-benchmarks-title">
      <div>
        <h2 id="shared-benchmarks-title" className="section-title">
          {t('share.mine')}
        </h2>
        <p className="mt-1 text-sm text-ink-muted">{t('share.mineHint')}</p>
      </div>
      <ul className="divide-y divide-line rounded-xl border border-line">
        {byModel.map((b) => (
          <li key={b.model_id} className="flex items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <p className="break-anywhere font-medium text-ink">{b.model_name}</p>
              <p className="mt-0.5 text-xs text-ink-muted">{t('share.shared', { when: formatWhen(b.shared_at) })}</p>
            </div>
            <button
              type="button"
              className="btn-secondary btn-sm shrink-0"
              aria-label={t('share.takeBackLabel', { model: b.model_name })}
              disabled={takeBack.isPending}
              onClick={() => takeBack.mutate(b.model_id)}
            >
              {t('share.takeBack')}
            </button>
          </li>
        ))}
      </ul>
      {takeBack.isError ? <ShownError {...shownError(takeBack.error)} role="alert" /> : null}
    </section>
  )
}
