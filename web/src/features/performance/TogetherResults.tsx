import { useTranslation } from 'react-i18next'
import { formatList, formatNumber, formatPercent } from '@/i18n/format'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkTogether, Model } from '@/types/api'
import { formatMs, modelDisplayName } from './performanceFormat'
import { SpeedBar } from './SpeedBar'

function ModelTogether({ results, name }: { results: BenchmarkTogether[]; name: string }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const max = Math.max(...results.map((r) => r.tok_per_sec), 0.001)
  // Without computers, the model wasn't measured at all.
  const why = results.find((r) => !r.computers?.length)
  const measured = results.filter((r) => r.computers?.length)
  const all = measured.find((r) => (r.computers?.length ?? 0) > 1 && !r.reason)
  const best = Math.max(...measured.filter((r) => r.computers?.length === 1).map((r) => r.tok_per_sec), 0)
  const gain = all && best > 0 ? all.tok_per_sec / best - 1 : 0
  const detail = (r: BenchmarkTogether) => {
    if (r.reason) return advanced ? r.error : undefined
    const took = t('together.took', { n: formatNumber(r.answers), time: formatMs(r.seconds * 1000) })
    if (r.computers?.length === 1) return took
    const shares = (r.computers ?? []).map((c) => t('together.share', { computer: c.node_name, n: formatNumber(c.answers) }))
    return `${took} · ${formatList(shares)}`
  }
  return (
    <div className="space-y-3">
      <h4 className="font-medium text-ink">{name}</h4>
      {why ? (
        <p className="text-sm text-ink-muted">
          {t(`sweep.reasons.${why.reason}`, { defaultValue: t('sweep.reasons.failed') })}
          {advanced && why.error ? <span className="block text-xs text-ink-faint">{why.error}</span> : null}
        </p>
      ) : null}
      {all && best > 0 ? (
        <p className="text-sm text-ink">{gain >= 0.05 ? t('together.faster', { percent: formatPercent(gain) }) : t('together.same')}</p>
      ) : null}
      {measured.length > 0 ? (
        <ul className="max-w-xl space-y-3">
          {measured.map((r) => (
            <SpeedBar
              key={(r.computers ?? []).map((c) => c.node_id).join()}
              label={r.computers?.length === 1 ? r.computers[0].node_name : t('together.all')}
              result={r}
              max={max}
              detail={detail(r)}
              faint={r.computers?.length === 1}
            />
          ))}
        </ul>
      ) : null}
    </div>
  )
}

/** TogetherResults shows what several computers with a model are worth (#1337). */
export function TogetherResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const results = job.together ?? []
  const ids = [...new Set(results.map((r) => r.model_id))]
  if (ids.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('together.title')}</h3>
      {ids.map((id) => (
        <ModelTogether key={id} results={results.filter((r) => r.model_id === id)} name={modelDisplayName(models, id)} />
      ))}
      <p className="text-sm text-ink-muted">{t('together.hint')}</p>
    </div>
  )
}
