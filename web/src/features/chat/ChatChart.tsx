import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'

import type { ChartSpec } from './chartSpec'

const W = 560
const H = 240
const PAD = { top: 12, right: 12, bottom: 36, left: 48 }

/** niceTicks are about four round steps from lo to hi. */
function niceTicks(lo: number, hi: number): number[] {
  if (hi === lo) hi = lo + 1
  const raw = (hi - lo) / 4
  const mag = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw
  const start = Math.floor(lo / step) * step
  const out: number[] = []
  for (let v = start; v <= hi + step * 0.001; v += step) out.push(Number(v.toPrecision(12)))
  if (out[out.length - 1] < hi) out.push(out[out.length - 1] + step)
  return out
}

const compact = (v: number) => formatNumber(v, { notation: 'compact', maximumFractionDigits: 1 })

/** A bar whose data end is rounded and whose base sits on the baseline. */
function barPath(x: number, w: number, y0: number, y1: number): string {
  const up = y1 < y0
  const r = Math.min(4, w / 2, Math.abs(y0 - y1))
  const top = up ? y1 : y0
  const bottom = up ? y0 : y1
  if (up) {
    return `M${x},${bottom} V${top + r} Q${x},${top} ${x + r},${top} H${x + w - r} Q${x + w},${top} ${x + w},${top + r} V${bottom} Z`
  }
  return `M${x},${top} V${bottom - r} Q${x},${bottom} ${x + r},${bottom} H${x + w - r} Q${x + w},${bottom} ${x + w},${bottom - r} V${top} Z`
}

export function ChatChart({ spec }: { spec: ChartSpec }) {
  const { t } = useTranslation('chat')
  const [table, setTable] = useState(false)
  const all = spec.series.flatMap((s) => s.values)
  const ticks = niceTicks(Math.min(0, ...all), Math.max(0, ...all))
  const lo = ticks[0]
  const hi = ticks[ticks.length - 1]
  const plotW = W - PAD.left - PAD.right
  const plotH = H - PAD.top - PAD.bottom
  const y = (v: number) => PAD.top + plotH - ((v - lo) / (hi - lo)) * plotH
  const n = spec.labels.length
  const band = plotW / n
  const cx = (i: number) => PAD.left + band * (i + 0.5)
  // Label every point when they fit, else about eight.
  const every = Math.max(1, Math.ceil(n / 8))
  const groupW = Math.min(band * 0.7, 48 * spec.series.length)
  const barW = Math.max(2, (groupW - 2 * (spec.series.length - 1)) / spec.series.length)

  return (
    <figure className="chat-chart my-2" aria-label={spec.title || t('chart.label')}>
      {spec.title ? <figcaption className="mb-1 text-sm font-medium text-ink">{spec.title}</figcaption> : null}
      {spec.series.length > 1 ? (
        <ul className="mb-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-ink-muted">
          {spec.series.map((s, k) => (
            <li key={k} className="flex items-center gap-1.5">
              <span className="inline-block size-2.5 rounded-sm" style={{ background: `var(--chart-${k + 1})` }} aria-hidden />
              {s.name}
            </li>
          ))}
        </ul>
      ) : null}
      {table ? (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-sm">
            <thead>
              <tr>
                <th className="border-b border-line px-2 py-1 text-start font-medium" />
                {spec.series.map((s, k) => (
                  <th key={k} className="border-b border-line px-2 py-1 text-end font-medium">
                    {s.name}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {spec.labels.map((label, i) => (
                <tr key={i}>
                  <td dir="auto" className="border-b border-line/60 px-2 py-1">
                    {label}
                  </td>
                  {spec.series.map((s, k) => (
                    <td key={k} className="border-b border-line/60 px-2 py-1 text-end tabular-nums">
                      {formatNumber(s.values[i])}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full max-w-xl" role="img" aria-label={spec.title || t('chart.label')}>
          {ticks.map((v) => (
            <g key={v}>
              <line x1={PAD.left} x2={W - PAD.right} y1={y(v)} y2={y(v)} stroke="var(--color-line)" strokeWidth={v === 0 ? 1 : 0.5} />
              <text x={PAD.left - 6} y={y(v)} dy="0.32em" textAnchor="end" fontSize="11" fill="var(--color-ink-faint)">
                {compact(v)}
              </text>
            </g>
          ))}
          {spec.labels.map((label, i) =>
            i % every === 0 ? (
              <text key={i} x={cx(i)} y={H - PAD.bottom + 16} textAnchor="middle" fontSize="11" fill="var(--color-ink-muted)">
                {label.length > 12 ? `${label.slice(0, 11)}…` : label}
              </text>
            ) : null,
          )}
          {spec.type === 'bar'
            ? spec.series.map((s, k) =>
                s.values.map((v, i) => {
                  const x = cx(i) - groupW / 2 + k * (barW + 2)
                  return (
                    <path key={`${k}-${i}`} d={barPath(x, barW, y(0), y(v))} fill={`var(--chart-${k + 1})`}>
                      <title>{`${spec.labels[i]} · ${s.name ? `${s.name}: ` : ''}${formatNumber(v)}`}</title>
                    </path>
                  )
                }),
              )
            : spec.series.map((s, k) => (
                <g key={k}>
                  <polyline
                    points={s.values.map((v, i) => `${cx(i)},${y(v)}`).join(' ')}
                    fill="none"
                    stroke={`var(--chart-${k + 1})`}
                    strokeWidth={2}
                    strokeLinejoin="round"
                    strokeLinecap="round"
                  />
                  {s.values.map((v, i) => (
                    <g key={i}>
                      <circle cx={cx(i)} cy={y(v)} r={n > 24 ? 0 : 4} fill={`var(--chart-${k + 1})`} stroke="var(--color-surface)" strokeWidth={2} />
                      {/* A hit target bigger than the mark. */}
                      <circle cx={cx(i)} cy={y(v)} r={Math.max(6, Math.min(12, band / 2))} fill="transparent">
                        <title>{`${spec.labels[i]} · ${s.name ? `${s.name}: ` : ''}${formatNumber(v)}`}</title>
                      </circle>
                    </g>
                  ))}
                </g>
              ))}
        </svg>
      )}
      <button type="button" className="mt-1 text-xs text-primary hover:underline" onClick={() => setTable((v) => !v)}>
        {table ? t('chart.showChart') : t('chart.showTable')}
      </button>
    </figure>
  )
}
