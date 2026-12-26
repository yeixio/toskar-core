import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'
import { formatBytes } from '@/lib/format'
import { niceTicks } from '@/lib/chartTicks'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkFingerprint, BenchmarkJob, BenchmarkPoint, Model } from '@/types/api'
import { formatMs, formatRate, modelDisplayName } from './performanceFormat'

// Small enough that the labels stay readable on a phone.
const W = 420
const H = 260
const PAD = { top: 20, right: 20, bottom: 46, left: 58 }

/** Points that may share a line: one model, prompt length, and setup. */
type Line = { key: string; promptTokens: number; points: BenchmarkPoint[] }

/** linesOf groups points into lines, never two setups on one. */
export function linesOf(points: BenchmarkPoint[]): Line[] {
  const lines = new Map<string, Line>()
  for (const p of points) {
    const key = `${p.prompt_tokens}:${p.fingerprint ?? ''}`
    const line = lines.get(key) ?? { key, promptTokens: p.prompt_tokens, points: [] }
    line.points.push(p)
    lines.set(key, line)
  }
  return [...lines.values()]
    .map((l) => ({ ...l, points: [...l.points].sort((a, b) => a.concurrency - b.concurrency) }))
    .sort((a, b) => a.promptTokens - b.promptTokens)
}

const measured = (p: BenchmarkPoint) => !p.reason && p.tok_per_sec > 0

/** The chart leaves out requests that waited their turn: they are answered as
 * fast as the ones before them, so their points would sit on those. */
const drawable = (p: BenchmarkPoint) => measured(p) && !(p.slots && p.concurrency > p.slots)

function SweepChart({ lines, label }: { lines: Line[]; label: string }) {
  const { t } = useTranslation('performance')
  const all = lines.flatMap((l) => l.points.filter(drawable))
  if (all.length === 0) return null
  const xs = niceTicks(0, Math.max(...all.map((p) => p.user_tok_per_sec)))
  const ys = niceTicks(0, Math.max(...all.map((p) => p.tok_per_sec)))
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
        {t('sweep.each')}
      </text>
      <text transform={`translate(13 ${PAD.top + plotH / 2}) rotate(-90)`} textAnchor="middle" fontSize="12" fill="var(--color-ink-muted)">
        {t('sweep.together')}
      </text>
      {lines.map((l, k) => (
        <polyline
          key={l.key}
          points={l.points.filter(drawable).map((p) => `${x(p.user_tok_per_sec)},${y(p.tok_per_sec)}`).join(' ')}
          fill="none"
          stroke={color(k)}
          strokeWidth={2}
          strokeLinejoin="round"
          strokeLinecap="round"
        />
      ))}
      {lines.map((l, k) =>
        l.points.filter(drawable).map((p) => (
          <g key={`${l.key}-${p.concurrency}`}>
            <circle cx={x(p.user_tok_per_sec)} cy={y(p.tok_per_sec)} r={4.5} fill={color(k)} stroke="var(--color-surface)" strokeWidth={2} />
            <text x={x(p.user_tok_per_sec) + 8} y={y(p.tok_per_sec) - 7} fontSize="12" fill="var(--color-ink-muted)">
              {formatNumber(p.concurrency)}
            </text>
            {/* A hit target bigger than the mark. */}
            <circle cx={x(p.user_tok_per_sec)} cy={y(p.tok_per_sec)} r={12} fill="transparent">
              <title>
                {t('sweep.point', {
                  length: t('sweep.length', { tokens: formatNumber(p.prompt_tokens) }),
                  n: formatNumber(p.concurrency),
                  total: formatRate(p.tok_per_sec),
                  each: formatRate(p.user_tok_per_sec),
                })}
              </title>
            </circle>
          </g>
        )),
      )}
    </svg>
  )
}

/** The palette has four; a sweep the page starts has at most three lines. */
const color = (k: number) => (k < 4 ? `var(--chart-${k + 1})` : 'var(--color-ink-faint)')

/** Joules for a token as watt hours for a thousand, as on a power bill. */
const wattHours = (joules: number) => (joules * 1000) / 3600

/** What a point was measured with, for people who compare runs. */
function Setup({ f }: { f: BenchmarkFingerprint }) {
  const { t } = useTranslation('performance')
  const parts = [
    f.quantization,
    f.model_sha256 ? `sha256 ${f.model_sha256.slice(0, 12)}` : '',
    [f.runtime === 'llamacpp' ? 'llama.cpp' : f.runtime, f.runtime_version].filter(Boolean).join(' '),
    [f.backend, ...(f.devices ?? [])].filter(Boolean).join(' '),
    f.layers_total ? t('sweep.layers', { on: formatNumber(f.layers_offloaded ?? 0), total: formatNumber(f.layers_total) }) : '',
    f.window ? t('sweep.window', { tokens: formatNumber(f.window), slots: formatNumber(f.slots ?? 1) }) : '',
    f.speculation === 'off' ? t('sweep.noGuessing') : '',
    f.processor,
    f.toskar_version ? `Toskar ${f.toskar_version}` : '',
  ].filter(Boolean)
  return (
    <li>
      <span className="font-mono text-ink">{f.id}</span> {parts.join(' · ')}
    </li>
  )
}

function ModelSweep({ job, modelId, models }: { job: BenchmarkJob; modelId: string; models: Model[] }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const points = (job.points ?? []).filter((p) => p.model_id === modelId)
  const lines = linesOf(points)
  const drawn = lines.filter((l) => l.points.some(drawable))
  const name = modelDisplayName(models, modelId)
  const best = points.filter(measured).sort((a, b) => b.tok_per_sec - a.tok_per_sec)[0]
  const slots = points.find((p) => p.slots && p.concurrency > p.slots)?.slots
  const setups = [...new Set(points.map((p) => p.fingerprint).filter(Boolean))]
    .map((id) => job.fingerprints?.[id as string])
    .filter((f): f is BenchmarkFingerprint => Boolean(f))
  const metered = points.some((p) => p.card_joules_per_token)
  const weighed = points.some((p) => p.memory_bytes)
  const lengthName = (n: number) => t('sweep.length', { tokens: formatNumber(n) })
  return (
    <div className="space-y-3">
      <h4 className="font-medium text-ink">{name}</h4>
      {best ? (
        <p className="text-sm text-ink-muted">
          {t('sweep.best', {
            n: formatNumber(best.concurrency),
            total: formatRate(best.tok_per_sec),
            each: formatRate(best.user_tok_per_sec),
            length: lengthName(best.prompt_tokens),
          })}
        </p>
      ) : null}
      {drawn.length > 0 ? (
        <figure>
          <ul className="mb-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-ink-muted">
            {drawn.map((l, k) => (
              <li key={l.key} className="flex items-center gap-1.5">
                <span className="inline-block size-2.5 rounded-full" style={{ background: color(k) }} aria-hidden />
                {lengthName(l.promptTokens)}
              </li>
            ))}
          </ul>
          <SweepChart lines={drawn} label={t('sweep.chart', { model: name })} />
          <figcaption className="mt-1 text-xs text-ink-faint">{t('sweep.chartHint')}</figcaption>
        </figure>
      ) : null}
      <div className="table-scroll rounded-xl border border-line">
        <table className="min-w-full text-start text-sm">
          <thead>
            <tr className="border-b border-line text-ink-muted">
              <th className="px-3 py-2 text-start font-medium">{t('sweep.prompt')}</th>
              <th className="px-3 py-2 text-end font-medium">{t('sweep.atOnce')}</th>
              <th className="px-3 py-2 text-end font-medium">{t('sweep.together')}</th>
              <th className="px-3 py-2 text-end font-medium">{t('sweep.each')}</th>
              <th className="px-3 py-2 text-end font-medium">{t('sweep.reading')}</th>
              <th className="px-3 py-2 text-end font-medium">{t('sweep.wait')}</th>
              {metered ? <th className="px-3 py-2 text-end font-medium">{t('sweep.energy')}</th> : null}
              {weighed ? <th className="px-3 py-2 text-end font-medium">{t('benchmark.memory')}</th> : null}
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {lines.flatMap((l) =>
              l.points.map((p) => (
                <tr key={`${l.key}-${p.concurrency}`}>
                  <td className="px-3 py-2 tabular-nums text-ink">{formatNumber(p.prompt_tokens)}</td>
                  <td className="px-3 py-2 text-end tabular-nums">{formatNumber(p.concurrency)}</td>
                  {p.reason ? (
                    <td className="px-3 py-2 text-ink-muted" colSpan={4 + (metered ? 1 : 0) + (weighed ? 1 : 0)}>
                      {t(`sweep.reasons.${p.reason}`, { defaultValue: t('sweep.reasons.failed') })}
                      {advanced && p.error ? <span className="block text-xs text-ink-faint">{p.error}</span> : null}
                    </td>
                  ) : (
                    <>
                      <td className="px-3 py-2 text-end tabular-nums">{formatRate(p.tok_per_sec)}</td>
                      <td className="px-3 py-2 text-end tabular-nums">{formatRate(p.user_tok_per_sec)}</td>
                      <td className="px-3 py-2 text-end tabular-nums">{formatRate(p.prompt_tok_per_sec)}</td>
                      <td className="whitespace-nowrap px-3 py-2 text-end tabular-nums">{formatMs(p.wait_ms)}</td>
                      {metered ? (
                        <td className="px-3 py-2 text-end tabular-nums">
                          {p.card_joules_per_token ? formatNumber(wattHours(p.card_joules_per_token), { maximumFractionDigits: 2 }) : '—'}
                        </td>
                      ) : null}
                      {weighed ? (
                        <td className="whitespace-nowrap px-3 py-2 text-end tabular-nums">{p.memory_bytes ? formatBytes(p.memory_bytes) : '—'}</td>
                      ) : null}
                    </>
                  )}
                </tr>
              )),
            )}
          </tbody>
        </table>
      </div>
      {metered ? <p className="text-xs text-ink-muted">{t('sweep.energyHint')}</p> : null}
      {slots ? <p className="text-xs text-ink-muted">{t('sweep.slots', { count: slots })}</p> : null}
      {advanced && setups.length > 0 ? (
        <details className="text-xs text-ink-muted">
          <summary className="cursor-pointer text-primary">{t('sweep.setup')}</summary>
          <p className="mt-1">{t('sweep.setupHint')}</p>
          <ul className="mt-1 space-y-1">
            {setups.map((f) => (
              <Setup key={f.id} f={f} />
            ))}
          </ul>
        </details>
      ) : null}
    </div>
  )
}

/** SweepResults shows how each model does with several requests at once
 * (#837): a chart and a table for each, because two models never share a
 * line. */
export function SweepResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const ids = [...new Set((job.points ?? []).map((p) => p.model_id))]
  if (ids.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('sweep.title')}</h3>
      {ids.map((id) => (
        <ModelSweep key={id} job={job} modelId={id} models={models} />
      ))}
    </div>
  )
}
