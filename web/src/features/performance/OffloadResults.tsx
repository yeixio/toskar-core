import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'
import { formatBytes } from '@/lib/format'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkOffload, Model } from '@/types/api'
import { formatMs, formatRate, modelDisplayName } from './performanceFormat'
import { SpeedBar } from './SpeedBar'

function ModelOffload({ results, name }: { results: BenchmarkOffload[]; name: string }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const max = Math.max(...results.map((o) => o.tok_per_sec), 0.001)
  // Without the number of layers, the model wasn't measured at all.
  const why = results.find((o) => o.reason && !o.layers_total)
  const detail = (o: BenchmarkOffload) => {
    if (o.reason) return advanced ? o.error : undefined
    const speeds = t('offload.detail', { speed: formatRate(o.prompt_tok_per_sec), wait: formatMs(o.wait_ms) })
    return o.gpu_memory_bytes ? `${speeds} · ${t('offload.memory', { size: formatBytes(o.gpu_memory_bytes) })}` : speeds
  }
  return (
    <div className="space-y-3">
      <h4 className="font-medium text-ink">{name}</h4>
      {why ? (
        <p className="text-sm text-ink-muted">
          {t(`sweep.reasons.${why.reason}`, { defaultValue: t('sweep.reasons.failed') })}
          {advanced && why.error ? <span className="block text-xs text-ink-faint">{why.error}</span> : null}
        </p>
      ) : (
        <ul className="max-w-xl space-y-3">
          {results.map((o) => (
            <SpeedBar
              key={o.layers}
              label={
                o.layers > 0
                  ? t('sweep.layers', { on: formatNumber(o.layers), total: formatNumber(o.layers_total ?? 0) })
                  : t('offload.none')
              }
              result={o}
              max={max}
              detail={detail(o)}
            />
          ))}
        </ul>
      )}
    </div>
  )
}

/** OffloadResults shows what running partly on the processor costs (#1337). */
export function OffloadResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const all = job.offloads ?? []
  const ids = [...new Set(all.map((o) => o.model_id))]
  if (ids.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('offload.title')}</h3>
      {ids.map((id) => (
        <ModelOffload key={id} results={all.filter((o) => o.model_id === id)} name={modelDisplayName(models, id)} />
      ))}
    </div>
  )
}
