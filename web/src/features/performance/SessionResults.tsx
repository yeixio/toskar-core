import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'
import { niceTicks } from '@/lib/chartTicks'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkTurn, Model } from '@/types/api'
import { formatMs, formatRate, modelDisplayName } from './performanceFormat'

const W = 420
const H = 220
const PAD = { top: 16, right: 20, bottom: 46, left: 58 }

const measured = (p: BenchmarkTurn) => !p.reason && p.tok_per_sec > 0

/** The middle of up to three messages, so one odd answer doesn't decide. */
function middle(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b)
  const n = sorted.length
  return n % 2 ? sorted[(n - 1) / 2] : (sorted[n / 2 - 1] + sorted[n / 2]) / 2
}

/** How a long chat began and ended, or null with too few messages to say. */
export function startAndEnd(turns: BenchmarkTurn[]) {
  const all = turns.filter(measured)
  if (all.length < 4) return null
  const k = Math.min(3, Math.floor(all.length / 2))
  const first = all.slice(0, k)
  const last = all.slice(-k)
  const end = all[all.length - 1]
  return {
    turn: end.turn,
    tokens: end.prompt_tokens,
    first: middle(first.map((p) => p.tok_per_sec)),
    last: middle(last.map((p) => p.tok_per_sec)),
    firstWait: middle(first.map((p) => p.wait_ms)),
    lastWait: middle(last.map((p) => p.wait_ms)),
  }
}

function SessionChart({ turns, label }: { turns: BenchmarkTurn[]; label: string }) {
  const { t } = useTranslation('performance')
  const drawn = turns.filter(measured)
  if (drawn.length < 2) return null
  const xs = niceTicks(0, Math.max(...drawn.map((p) => p.prompt_tokens)))
  const ys = niceTicks(0, Math.max(...drawn.map((p) => p.tok_per_sec)))
  const plotW = W - PAD.left - PAD.right
  const plotH = H - PAD.top - PAD.bottom
  const x = (v: number) => PAD.left + (v / xs[xs.length - 1]) * plotW
  const y = (v: number) => PAD.top + plotH - (v / ys[ys.length - 1]) * plotH
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full max-w-xl" role="img" aria-label={label}>
      {ys.map((v) => (
        <g key={v}>
          <line x1={PAD.left} x2={W - PAD.right} y1={y(v)} y2={y(v)} stroke="var(--color-line)" strokeWidth={v === 0 ? 1 : 0.5} />
          <text x={PAD.left - 6} y={y(v)} dy="0.32em" textAnchor="end" fontSize="12" fill="var(--color-ink-faint)">
            {formatNumber(v)}
          </text>
        </g>
      ))}
      {xs.map((v) => (
        <text key={v} x={x(v)} y={H - PAD.bottom + 16} textAnchor="middle" fontSize="12" fill="var(--color-ink-faint)">
          {formatNumber(v)}
        </text>
      ))}
      <text x={PAD.left + plotW / 2} y={H - 8} textAnchor="middle" fontSize="12" fill="var(--color-ink-muted)">
        {t('session.size')}
      </text>
      <text transform={`translate(13 ${PAD.top + plotH / 2}) rotate(-90)`} textAnchor="middle" fontSize="12" fill="var(--color-ink-muted)">
        {t('session.speed')}
      </text>
      <polyline
        points={drawn.map((p) => `${x(p.prompt_tokens)},${y(p.tok_per_sec)}`).join(' ')}
        fill="none"
        stroke="var(--chart-1)"
        strokeWidth={2}
        strokeLinejoin="round"
        strokeLinecap="round"
      />
      {drawn.map((p) => (
        <circle key={p.turn} cx={x(p.prompt_tokens)} cy={y(p.tok_per_sec)} r={4} fill="var(--chart-1)" stroke="var(--color-surface)" strokeWidth={2}>
          <title>
            {t('session.point', {
              n: formatNumber(p.turn),
              tokens: formatNumber(p.prompt_tokens),
              speed: formatRate(p.tok_per_sec),
              wait: formatMs(p.wait_ms),
            })}
          </title>
        </circle>
      ))}
    </svg>
  )
}

function ModelSession({ job, modelId, models }: { job: BenchmarkJob; modelId: string; models: Model[] }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const turns = (job.turns ?? []).filter((p) => p.model_id === modelId)
  const name = modelDisplayName(models, modelId)
  const sum = startAndEnd(turns)
  const failed = turns.find((p) => p.reason && p.reason !== 'short')
  const remembers = turns.some((p) => p.cached_tokens)
  const asked = job.request.session?.turns ?? 0
  const cutShort = job.status === 'completed' && !failed && turns.length < asked
  return (
    <div className="space-y-3">
      <h4 className="font-medium text-ink">{name}</h4>
      {sum ? (
        <p className="text-sm text-ink-muted">
          {t('session.summary', {
            n: formatNumber(sum.turn),
            tokens: formatNumber(sum.tokens),
            first: formatRate(sum.first),
            last: formatRate(sum.last),
            firstWait: formatMs(sum.firstWait),
            lastWait: formatMs(sum.lastWait),
          })}
        </p>
      ) : null}
      {failed ? (
        <p className="text-sm text-ink-muted">
          {t(`sweep.reasons.${failed.reason}`, { defaultValue: t('sweep.reasons.failed') })}
          {advanced && failed.error ? <span className="block text-xs text-ink-faint">{failed.error}</span> : null}
        </p>
      ) : null}
      {cutShort ? <p className="text-sm text-ink-muted">{t('session.full', { n: formatNumber(turns.length) })}</p> : null}
      <SessionChart turns={turns} label={t('session.chart', { model: name })} />
      {turns.some(measured) ? (
        <details className="text-sm">
          <summary className="cursor-pointer text-primary">{t('session.every')}</summary>
          <div className="table-scroll mt-2 rounded-xl border border-line">
            <table className="min-w-full text-start text-sm">
              <thead>
                <tr className="border-b border-line text-ink-muted">
                  <th className="px-3 py-2 text-start font-medium">{t('session.message')}</th>
                  <th className="px-3 py-2 text-end font-medium">{t('session.size')}</th>
                  {remembers ? <th className="px-3 py-2 text-end font-medium">{t('session.remembered')}</th> : null}
                  <th className="px-3 py-2 text-end font-medium">{t('session.speed')}</th>
                  <th className="px-3 py-2 text-end font-medium">{t('sweep.wait')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {turns.filter(measured).map((p) => (
                  <tr key={p.turn}>
                    <td className="px-3 py-2 tabular-nums text-ink">{formatNumber(p.turn)}</td>
                    <td className="px-3 py-2 text-end tabular-nums">{formatNumber(p.prompt_tokens)}</td>
                    {remembers ? <td className="px-3 py-2 text-end tabular-nums">{formatNumber(p.cached_tokens ?? 0)}</td> : null}
                    <td className="px-3 py-2 text-end tabular-nums">{formatRate(p.tok_per_sec)}</td>
                    <td className="whitespace-nowrap px-3 py-2 text-end tabular-nums">{formatMs(p.wait_ms)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      ) : null}
    </div>
  )
}

/** SessionResults shows how each model does as one chat grows (#1337). */
export function SessionResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const ids = [...new Set((job.turns ?? []).map((p) => p.model_id))]
  if (ids.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('session.title')}</h3>
      {ids.map((id) => (
        <ModelSession key={id} job={job} modelId={id} models={models} />
      ))}
    </div>
  )
}
