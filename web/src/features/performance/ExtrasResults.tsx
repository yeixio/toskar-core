import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkExtra, BenchmarkJob, Model } from '@/types/api'
import { formatMs, formatRate, modelDisplayName } from './performanceFormat'

function ModelExtras({ results, name }: { results: BenchmarkExtra[]; name: string }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const reason = (e: BenchmarkExtra) => (
    <>
      {t(`sweep.reasons.${e.reason}`, { defaultValue: t('sweep.reasons.failed') })}
      {advanced && e.error ? <span className="block text-xs text-ink-faint">{e.error}</span> : null}
    </>
  )
  // A result of no kind is why the model wasn't measured at all.
  const why = results.find((e) => !e.with)
  const kinds = results.filter((e) => e.with)
  return (
    <div className="space-y-3">
      <h4 className="font-medium text-ink">{name}</h4>
      {why ? <p className="text-sm text-ink-muted">{reason(why)}</p> : null}
      {kinds.length > 0 ? (
        <div className="table-scroll rounded-xl border border-line">
          <table className="min-w-full text-start text-sm">
            <thead>
              <tr className="border-b border-line text-ink-muted">
                <th className="px-3 py-2 text-start font-medium">{t('extras.asked')}</th>
                <th className="px-3 py-2 text-end font-medium">{t('extras.read')}</th>
                <th className="px-3 py-2 text-end font-medium">{t('extras.first')}</th>
                <th className="px-3 py-2 text-end font-medium">{t('extras.next')}</th>
                <th className="px-3 py-2 text-end font-medium">{t('session.speed')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {kinds.map((e) => (
                <tr key={e.with}>
                  <td className="px-3 py-2 text-ink">{t(`extras.kinds.${e.with}`, { defaultValue: e.with })}</td>
                  {e.reason ? (
                    <td colSpan={4} className="px-3 py-2 text-ink-muted">
                      {reason(e)}
                    </td>
                  ) : (
                    <>
                      <td className="px-3 py-2 text-end tabular-nums">{formatNumber(e.prompt_tokens ?? 0)}</td>
                      <td className="whitespace-nowrap px-3 py-2 text-end tabular-nums">{formatMs(e.wait_ms)}</td>
                      <td className="whitespace-nowrap px-3 py-2 text-end tabular-nums">{formatMs(e.next_wait_ms)}</td>
                      <td className="px-3 py-2 text-end tabular-nums">{formatRate(e.tok_per_sec)}</td>
                    </>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </div>
  )
}

/** ExtrasResults shows what tools and a picture add to a question (#1337). */
export function ExtrasResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const all = job.extras ?? []
  const ids = [...new Set(all.map((e) => e.model_id))]
  if (ids.length === 0) return null
  // Only where it's so: a model that reads the chat again has the same wait.
  const remembers = all.some((e) => !e.reason && e.next_wait_ms < e.wait_ms / 2)
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('extras.title')}</h3>
      {ids.map((id) => (
        <ModelExtras key={id} results={all.filter((e) => e.model_id === id)} name={modelDisplayName(models, id)} />
      ))}
      {remembers ? <p className="text-sm text-ink-muted">{t('extras.hint')}</p> : null}
    </div>
  )
}
