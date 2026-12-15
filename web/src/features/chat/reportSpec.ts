/**
 * A report drafted in a chat (#1429): when the person asks to report a
 * problem with Toskar, the assistant writes a ```report block. Its first
 * line says what went wrong; the rest is what they were doing, the error
 * shown and the model. The chat shows it as a card that opens the same
 * review as Report a problem, so the person reads it and sends it; the
 * assistant never sends one.
 */
const MAX_PROBLEM = 200
const MAX_NOTE = 4000

export interface DraftReport {
  problem: string
  note: string
}

/** parseReport reads a report block, or null when it says nothing. */
export function parseReport(source: string): DraftReport | null {
  const lines = source.replace(/\r/g, '').split('\n')
  const first = lines.findIndex((l) => l.trim() !== '')
  if (first < 0) return null
  const problem = lines[first].replace(/^\s*(?:#+|[-*+])\s*/, '').trim().slice(0, MAX_PROBLEM)
  if (!problem) return null
  const note = lines
    .slice(first + 1)
    .join('\n')
    .trim()
    .slice(0, MAX_NOTE)
  return { problem, note }
}

/** reportNote is what the review starts with: the problem, then the rest. */
export function reportNote(r: DraftReport): string {
  return r.note ? `${r.problem}\n\n${r.note}` : r.problem
}
