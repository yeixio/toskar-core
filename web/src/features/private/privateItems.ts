import type { PrivateEntry, PrivateItem, PrivateItemInput } from '@/types/api'

/** An item as it is saved: everything the person can change. */
export function toInput(item: PrivateItem): PrivateItemInput {
  return { kind: item.kind, title: item.title, text: item.text, entries: item.entries, pinned: item.pinned, tags: item.tags }
}

/** Whether an item has every one of the words. Items are searched here, so the words are sent nowhere. */
export function matches(item: PrivateItem, words: string): boolean {
  const all = [item.title, item.text ?? '', ...item.entries.map((e) => e.text), ...item.tags].join('\n').toLocaleLowerCase()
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
