import i18n from '@/i18n'
import { formatMilliseconds, formatNumber, formatPercent } from '@/i18n/format'
import type { DashboardRange, DashboardTotals } from '@/types/api'

/** A YYYY-MM-DD day as this browser's date, not midnight UTC, which is the day before in America. */
export function dayDate(day: string): Date {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, m - 1, d)
}

/** Whole numbers from 0 to at least max, two to five of them, for a chart's axis. */
export function axisSteps(max: number): number[] {
  let step = 1
  for (let unit = 1; step * 4 < max; unit *= 10) {
    step = [1, 2, 5, 10].map((n) => n * unit).find((s) => s * 4 >= max) ?? 10 * unit
  }
  const count = Math.max(1, Math.ceil(max / step))
  return Array.from({ length: count + 1 }, (_, i) => i * step)
}

/** Tokens as English words, about three words to four tokens, such as 1.9M. */
export function formatWords(tokens: number): string {
  const words = Math.round(tokens * 0.75)
  return words < 10_000 ? formatNumber(words) : formatNumber(words, { notation: 'compact', maximumFractionDigits: 1 })
}

/** Answered requests: all but those that failed. */
export const answered = (t: DashboardTotals) => t.requests - t.failed

/**
 * The share of requests that stayed on the person's own computers, rounded
 * down, so 100% means every one of them.
 */
export function privateShare(t: DashboardTotals): number {
  if (t.requests === 0) return 1
  return Math.floor(((t.requests - t.online) / t.requests) * 100) / 100
}

const daysIn: Record<DashboardRange, number> = { today: 1, '7d': 7, '30d': 30, '90d': 90 }

/**
 * How a figure compares with the days before. Today isn't over, so it stands
 * beside yesterday's figure rather than as a change from it. Empty when
 * there is nothing to compare with.
 */
export function comparison(range: DashboardRange, now: number | undefined, before: number | undefined, show: (n: number) => string): string {
  if (!now || !before) return ''
  if (range === 'today') return i18n.t('dashboard:compare.yesterday', { value: show(before) })
  const change = formatNumber(now / before - 1, { style: 'percent', maximumFractionDigits: 0, signDisplay: 'exceptZero' })
  return i18n.t('dashboard:compare.days', { change, count: daysIn[range] })
}

/** The first word's wait compares in time rather than percent: -200 ms. */
export function waitComparison(range: DashboardRange, now: number | undefined, before: number | undefined): string {
  if (!now || !before) return ''
  if (range === 'today') return i18n.t('dashboard:compare.yesterday', { value: formatMilliseconds(before) })
  const ms = Math.round(now - before)
  const change = `${ms > 0 ? '+' : ms < 0 ? '−' : ''}${formatMilliseconds(Math.abs(ms))}`
  return i18n.t('dashboard:compare.days', { change, count: daysIn[range] })
}

/** The share of automation runs that worked, rounded down; empty without runs. */
export function succeeded(runs: number, failed: number): string {
  if (runs === 0) return ''
  return i18n.t('dashboard:automations.succeeded', { percent: formatPercent(Math.floor(((runs - failed) / runs) * 100) / 100) })
}
