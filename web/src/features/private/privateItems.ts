import type { PrivateEntry, PrivateItem, PrivateItemInput } from '@/types/api'

/** An item as it is saved: everything the person can change. */
export function toInput(item: PrivateItem): PrivateItemInput {
  return { kind: item.kind, title: item.title, text: item.text, entries: item.entries, pinned: item.pinned, tags: item.tags, rows: item.rows }
}

/** Whether an item has every one of the words. Items are searched here, so the words are sent nowhere. */
export function matches(item: PrivateItem, words: string): boolean {
  const all = [item.title, item.text ?? '', ...item.entries.map((e) => e.text), ...item.tags, ...(item.rows ?? []).flat()].join('\n').toLocaleLowerCase()
  return words
    .toLocaleLowerCase()
    .split(/\s+/)
    .every((word) => all.includes(word))
}

/** Tags as they're typed, separated by commas, in any script's. */
export function fromTags(text: string): string[] {
  return text
    .split(/[,，、،]/)
    .map((tag) => tag.trim().replace(/^#+/, '').trim())
    .filter((tag, at, all) => tag !== '' && all.findIndex((other) => other.toLocaleLowerCase() === tag.toLocaleLowerCase()) === at)
}

export function hasTag(item: PrivateItem, tag: string): boolean {
  return item.tags.some((other) => other.toLocaleLowerCase() === tag.toLocaleLowerCase())
}

/** Every tag the items have, once each, in order. */
export function allTags(items: PrivateItem[]): string[] {
  const tags = new Map<string, string>()
  for (const tag of items.flatMap((item) => item.tags)) if (!tags.has(tag.toLocaleLowerCase())) tags.set(tag.toLocaleLowerCase(), tag)
  return [...tags.values()].sort((a, b) => a.localeCompare(b))
}

/** A checklist as text to edit, one line each, checked-off lines starting with "x ". */
export function toLines(entries: PrivateEntry[]): string {
  return entries.map((e) => (e.done ? `x ${e.text}` : e.text)).join('\n')
}

/** The reverse of toLines. List marks from pasted text, such as "- [ ] ", are dropped. */
export function fromLines(text: string): PrivateEntry[] {
  return text
    .split('\n')
    .map((line) => {
      const [, box, rest] = /^\s*(?:[-*•]\s+)?(?:\[([ xX])\]\s*)?(.*)$/.exec(line) ?? []
      const marked = /^x\s+(.*)$/.exec(rest ?? '')
      return { text: (marked ? marked[1] : (rest ?? '')).trim(), done: Boolean(marked) || box?.toLowerCase() === 'x' }
    })
    .filter((e) => e.text !== '')
}

/** The most a table holds, its column names counted among the rows. */
export const MAX_ROWS = 200
export const MAX_COLUMNS = 12

/** A table to start with: its column names, and two empty rows. */
export function newRows(): string[][] {
  return [0, 1, 2].map(() => ['', '', ''])
}

/** Cells copied from a spreadsheet, or undefined for text that belongs in one cell. */
export function fromCells(text: string): string[][] | undefined {
  const rows: string[][] = []
  // Spreadsheets quote a cell that has a line break, a tab, or a quote.
  for (const [, before, quoted, plain] of `\n${text.replace(/\r\n?/g, '\n').replace(/\n$/, '')}`.matchAll(/([\t\n])(?:"((?:[^"]|"")*)"(?=[\t\n]|$)|([^\t\n]*))/g)) {
    const cell = quoted === undefined ? plain : quoted.replaceAll('""', '"').replace(/\s*\n\s*/g, ' ')
    if (before === '\n') rows.push([cell])
    else rows[rows.length - 1].push(cell)
  }
  return rows.length > 1 || rows[0].length > 1 ? rows : undefined
}

/** The rows with cells put in from one cell on, growing as far as a table can. */
export function withCells(rows: string[][], row: number, column: number, cells: string[][]): string[][] {
  const height = Math.min(MAX_ROWS, Math.max(rows.length, row + cells.length))
  const width = Math.min(MAX_COLUMNS, Math.max(rows[0].length, column + Math.max(...cells.map((r) => r.length))))
  return Array.from({ length: height }, (_, r) => Array.from({ length: width }, (_, c) => cells[r - row]?.[c - column] ?? rows[r]?.[c] ?? ''))
}
