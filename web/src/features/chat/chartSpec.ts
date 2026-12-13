/**
 * A chart in an answer (#1587): a ```chart block holding
 * {"type":"bar"|"line","title":"…","labels":[…],"series":[{"name":"…","values":[…]}]}.
 * Drawn here as SVG, with a table view, so a chart of query rows needs no
 * other library. A block that doesn't parse shows as code.
 */
export type ChartSpec = {
  type: 'bar' | 'line'
  title?: string
  labels: string[]
  series: { name: string; values: number[] }[]
}

const MAX_SERIES = 4
const MAX_POINTS = 60

/** parseChart reads a chart block, or null when it isn't one. */
export function parseChart(source: string): ChartSpec | null {
  let raw: unknown
  try {
    raw = JSON.parse(source)
  } catch {
    return null
  }
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const type = r.type === 'line' ? 'line' : r.type === 'bar' || r.type === undefined ? 'bar' : null
  if (!type || !Array.isArray(r.labels) || !Array.isArray(r.series)) return null
  const labels = r.labels.slice(0, MAX_POINTS).map((l) => String(l))
  if (labels.length === 0) return null
  const series: ChartSpec['series'] = []
  for (const s of r.series.slice(0, MAX_SERIES)) {
    if (!s || typeof s !== 'object' || !Array.isArray((s as { values?: unknown }).values)) return null
    const values = (s as { values: unknown[] }).values.slice(0, labels.length).map((v) => Number(v))
    if (values.length !== labels.length || values.some((v) => !Number.isFinite(v))) return null
    series.push({ name: String((s as { name?: unknown }).name ?? ''), values })
  }
  if (series.length === 0) return null
  return { type, title: typeof r.title === 'string' ? r.title : undefined, labels, series }
}
