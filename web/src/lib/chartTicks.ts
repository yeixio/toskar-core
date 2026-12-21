/** niceTicks are about four round steps from lo to hi. */
export function niceTicks(lo: number, hi: number): number[] {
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
