import type { QualityResult } from '@/types/api'

/** Names in the reader's language's order. */
export function compareAlphabetical(a: string, b: string): number {
  return a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' })
}

/** The sets a Score averages. */
const SCORE_SETS = ['quality', 'topics', 'files', 'reasoning']

/**
 * A row's Score, from 0 to 100: the plain average of the pass rates of the four
 * sets, or null for a row missing any (docs/quality.md). Worked out when shown,
 * so a new formula rewrites no data, and speed stays out of it.
 */
export function overallScore(scores: Record<string, { passed: number; of: number }>): number | null {
  const rates = SCORE_SETS.map((set) => scores[set])
  if (rates.some((s) => !s || !s.of)) return null
  return Math.round((100 * rates.reduce((sum, s) => sum + s.passed / s.of, 0)) / rates.length)
}

/** What the Quality and Reasoning sets ask for, in the order shown (#1825). */
export const AREAS = ['lookup', 'direct', 'memory', 'making', 'honest', 'math', 'logic', 'multihop', 'trick'] as const

/** One miss can be chance. */
const OFTEN = 2

/**
 * The areas a model missed at least two of in this run and in the one before
 * it with the same method, on any computer. Nothing for its first run: a
 * single bad one says little.
 */
export function oftenMissed(row: QualityResult, results: QualityResult[]): (typeof AREAS)[number][] {
  const before = results
    .filter((r) => r.model === row.model && r.method_version === row.method_version && r.areas && r.date < row.date)
    .sort((a, b) => b.date.localeCompare(a.date))[0]
  const missed = (r: QualityResult | undefined, area: string) => {
    const score = r?.areas?.[area]
    return score ? score.of - score.passed : 0
  }
  return AREAS.filter((area) => missed(row, area) >= OFTEN && missed(before, area) >= OFTEN)
}
