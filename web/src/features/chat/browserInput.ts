import type { BrowserInput } from '@/types/api'

/** Turns clicks, keys, and text on the picture of a page into input for the page (#1370). */

/** Where on the page a spot on its picture is. */
export function pagePoint(
  spot: { clientX: number; clientY: number },
  picture: { left: number; top: number; width: number; height: number },
  page: { width?: number; height?: number },
): { x: number; y: number } {
  const across = picture.width > 0 ? (spot.clientX - picture.left) / picture.width : 0
  const down = picture.height > 0 ? (spot.clientY - picture.top) / picture.height : 0
  const within = (n: number) => Math.min(1, Math.max(0, n))
  return { x: Math.round(within(across) * (page.width || 1280)), y: Math.round(within(down) * (page.height || 900)) }
}

interface KeyPress {
  key: string
  code: string
  keyCode: number
  altKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
  altGraph?: boolean
}

export function modifiersOf(e: { altKey: boolean; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }): number {
  return (e.altKey ? 1 : 0) + (e.ctrlKey ? 2 : 0) + (e.metaKey ? 4 : 0) + (e.shiftKey ? 8 : 0)
}

/** Shortcuts the page gets; the others stay the person's own browser's. */
const PAGE_SHORTCUTS = new Set(['a', 'z', 'Backspace', 'Delete', 'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'])

/**
 * What a key does on the page, or null to leave it to the person's browser:
 * a paste, a shortcut such as a new tab, or a key a phone's keyboard or an
 * input method doesn't name, whose text arrives by itself.
 */
export function keyInput(type: 'keydown' | 'keyup', e: KeyPress): BrowserInput | null {
  if (e.key === 'Unidentified' || e.key === 'Process' || e.key === 'Dead' || e.keyCode === 229) return null
  const printable = [...e.key].length === 1
  const command = (e.ctrlKey || e.metaKey) && !e.altGraph
  if (command && !PAGE_SHORTCUTS.has(printable ? e.key.toLowerCase() : e.key)) return null
  if (/^F\d+$/.test(e.key)) return null
  const out: BrowserInput = { type, key: e.key, code: e.code, key_code: e.keyCode, modifiers: e.altGraph ? 0 : modifiersOf(e) }
  if (type === 'keydown' && !command) {
    if (printable) out.text = e.key
    else if (e.key === 'Enter') out.text = '\r'
  }
  return out
}

/**
 * Sends input in order, one request at a time, with what gathered meanwhile
 * in the next. Of several moves in a row only the last matters.
 */
export function inputQueue(send: (events: BrowserInput[]) => Promise<unknown>, onError: (error: unknown) => void) {
  let waiting: BrowserInput[] = []
  let sending = false
  const flush = async () => {
    if (sending) return
    sending = true
    while (waiting.length > 0) {
      const events = waiting.splice(0, 200)
      try {
        await send(events)
      } catch (error) {
        waiting = []
        onError(error)
      }
    }
    sending = false
  }
  return (...events: BrowserInput[]) => {
    for (const event of events) {
      const last = waiting[waiting.length - 1]
      if (event.type === 'move' && last?.type === 'move') waiting[waiting.length - 1] = event
      else if (event.type === 'wheel' && last?.type === 'wheel') {
        waiting[waiting.length - 1] = { ...event, dx: (last.dx ?? 0) + (event.dx ?? 0), dy: (last.dy ?? 0) + (event.dy ?? 0) }
      } else waiting.push(event)
    }
    void flush()
  }
}
