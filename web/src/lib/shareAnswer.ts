import type { Message } from '@/types/api'

/**
 * Share one answer (#964): as text to paste, a Markdown file, or a picture.
 * All of it is made in the browser from the chat on the page, so nothing is
 * sent anywhere until the person sends it.
 */
export interface SharedAnswer {
  /** The person's question, when they chose to include it. */
  question?: string
  answer: string
  /** Toskar's note under the answer. */
  notice?: string
  sources: { title: string; url?: string }[]
  /** Which model wrote it, such as "Written by Qwen 3.5 4B with Toskar". */
  credit: string
}

export function answerSources(message: Message): SharedAnswer['sources'] {
  return (message.meta?.sources ?? []).map((s) => ({ title: s.title || s.source || s.url || '', url: s.url })).filter((s) => s.title)
}

export function answerMarkdown(a: SharedAnswer, sourcesLabel: string): string {
  const parts: string[] = []
  if (a.question) parts.push(a.question.trim().replace(/^/gm, '> '))
  parts.push(a.answer.trim())
  if (a.notice) parts.push(`_${a.notice.trim()}_`)
  if (a.sources.length > 0) {
    parts.push(`**${sourcesLabel}**`, a.sources.map((s, i) => (s.url ? `${i + 1}. [${s.title}](${s.url})` : `${i + 1}. ${s.title}`)).join('\n'))
  }
  parts.push(a.credit)
  return parts.join('\n\n') + '\n'
}

/** Copy text, also on a page opened over plain HTTP, where browsers have no clipboard API. */
export async function copyText(text: string): Promise<void> {
  if (navigator.clipboard) return navigator.clipboard.writeText(text)
  const field = document.createElement('textarea')
  field.value = text
  field.style.position = 'fixed'
  field.style.opacity = '0'
  document.body.appendChild(field)
  const before = document.activeElement
  field.select()
  const copied = document.execCommand('copy')
  field.remove()
  if (before instanceof HTMLElement) before.focus()
  if (!copied) throw new Error('copy refused')
}

export interface Block {
  kind: 'text' | 'heading' | 'item' | 'code' | 'quote'
  text: string
  /** An item's mark, such as • or 2. */
  mark?: string
  depth?: number
}

const inline = (s: string) =>
  s
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/(\*\*|__)(?=\S)(.+?)\1/g, '$2')
    .replace(/(^|[^\w*])\*(?=\S)([^*]+?)\*(?!\w)/g, '$1$2')
    .replace(/(^|\W)_(?=\S)([^_]+?)_(?!\w)/g, '$1$2')
    .replace(/`([^`]+)`/g, '$1')

/** The answer's Markdown as the few kinds of block a picture shows. */
export function answerBlocks(markdown: string): Block[] {
  const blocks: Block[] = []
  let code: string[] | null = null
  let paragraph: string[] = []
  const flush = () => {
    if (paragraph.length > 0) blocks.push({ kind: 'text', text: inline(paragraph.join(' ')) })
    paragraph = []
  }
  for (const line of markdown.trim().split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) {
      flush()
      if (code) blocks.push({ kind: 'code', text: code.join('\n') })
      code = code ? null : []
      continue
    }
    if (code) {
      code.push(line)
      continue
    }
    const heading = /^#{1,6}\s+(.+?)\s*#*$/.exec(line)
    const item = /^(\s*)([-*+]|\d+[.)])\s+(.+)$/.exec(line)
    const quote = /^>\s?(.*)$/.exec(line)
    if (!line.trim() || /^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) flush()
    else if (heading) {
      flush()
      blocks.push({ kind: 'heading', text: inline(heading[1]) })
    } else if (item) {
      flush()
      blocks.push({ kind: 'item', text: inline(item[3]), mark: /\d/.test(item[2]) ? item[2] : '•', depth: Math.min(3, Math.floor(item[1].length / 2)) })
    } else if (quote) {
      flush()
      blocks.push({ kind: 'quote', text: inline(quote[1]) })
    } else if (/^\s*\|.*\|\s*$/.test(line)) {
      // A table's rows keep their columns apart; its rule line goes.
      flush()
      if (!/^[\s|:-]+$/.test(line)) blocks.push({ kind: 'text', text: inline(line.trim().slice(1, -1)).split('|').map((c) => c.trim()).join('  ·  ') })
    } else paragraph.push(line.trim())
  }
  if (code) blocks.push({ kind: 'code', text: code.join('\n') })
  flush()
  return blocks
}

/** Breaks text into lines no wider than width. Languages without spaces break between words too. */
export function wrapText(text: string, width: number, measure: (s: string) => number): string[] {
  const lines: string[] = []
  const pieces = (s: string) =>
    typeof Intl.Segmenter === 'function' ? [...new Intl.Segmenter(undefined, { granularity: 'word' }).segment(s)].map((p) => p.segment) : s.split(/(\s+)/)
  for (const row of text.split('\n')) {
    let line = ''
    for (const piece of pieces(row)) {
      if (measure(line + piece) <= width || (!line && measure(piece) <= width)) {
        line += piece
        continue
      }
      // Closing punctuation stays with its word.
      if (line && /^[\p{Pe}\p{Pf}.,!?;:、。，！？；：]+$/u.test(piece)) {
        line += piece
        continue
      }
      if (line.trim()) lines.push(line.trimEnd())
      line = ''
      if (/^\s+$/.test(piece)) continue
      for (const ch of piece) {
        if (line && measure(line + ch) > width) {
          lines.push(line)
          line = ''
        }
        line += ch
      }
    }
    lines.push(line.trimEnd())
  }
  return lines
}

const WIDTH = 760
const PAD = 40
// Browsers refuse a taller picture at double size, phones first.
const MAX_HEIGHT = 5000
const SANS = 'system-ui, -apple-system, "Segoe UI", Roboto, "Noto Sans", sans-serif'
const MONO = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

/** Draws the answer as a picture. A very long one ends with cutLabel. */
export function answerPicture(a: SharedAnswer, labels: { sources: string; cut: string }): HTMLCanvasElement {
  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('no canvas')
  type Line = { text: string; x: number; y: number; font: string; color: string; rtl: boolean; mark?: string; box?: number }
  const lines: Line[] = []
  let y = PAD
  let cut = false
  const add = (text: string, o: { size?: number; weight?: number; color?: string; mono?: boolean; indent?: number; mark?: string; after?: number }) => {
    const size = o.size ?? 17
    const font = `${o.weight ?? 400} ${size}px ${o.mono ? MONO : SANS}`
    const indent = o.indent ?? 0
    ctx.font = font
    wrapText(text, WIDTH - 2 * PAD - indent, (s) => ctx.measureText(s).width).forEach((row, i) => {
      if (cut || y > MAX_HEIGHT) {
        cut = true
        return
      }
      const height = Math.round(size * 1.5)
      lines.push({ text: row, x: indent, y: y + size, font, color: o.color ?? '#e6ebf2', rtl: /^[^\p{L}]*[\p{Script=Arabic}\p{Script=Hebrew}]/u.test(row), mark: i === 0 ? o.mark : undefined, box: o.mono ? height : undefined })
      y += height
    })
    y += o.after ?? 12
  }
  if (a.question) add(a.question.trim(), { weight: 600, size: 19, color: '#6ee0d2', after: 20 })
  for (const b of answerBlocks(a.answer)) {
    if (b.kind === 'heading') add(b.text, { weight: 700, size: 20, after: 8 })
    else if (b.kind === 'code') add(b.text, { mono: true, size: 14, indent: 12, after: 14 })
    else if (b.kind === 'item') add(b.text, { indent: 26 + (b.depth ?? 0) * 22, mark: b.mark, after: 5 })
    else if (b.kind === 'quote') add(b.text, { indent: 18, color: '#9aa7b8', after: 8 })
    else add(b.text, {})
  }
  // What comes after a long answer still fits: its note, sources, and credit.
  const wasCut = cut
  cut = false
  if (wasCut) {
    y = MAX_HEIGHT - 400
    while (lines.length > 0 && lines[lines.length - 1].y > y) lines.pop()
    add(labels.cut, { color: '#9aa7b8' })
  }
  const small = { size: 14, color: '#9aa7b8', after: 4 }
  y += 8
  if (a.notice) add(a.notice, { ...small, color: '#e0b56a', after: 12 })
  if (a.sources.length > 0) {
    add(labels.sources, { ...small, weight: 600 })
    a.sources.slice(0, 8).forEach((s, i) => add(s.url ? `${s.title} (${hostOf(s.url)})` : s.title, { ...small, indent: 26, mark: `${i + 1}.` }))
    y += 8
  }
  add(a.credit, { ...small, after: 0 })
  const height = y + PAD
  const scale = 2
  canvas.width = WIDTH * scale
  canvas.height = height * scale
  ctx.scale(scale, scale)
  ctx.fillStyle = '#0d1219'
  ctx.fillRect(0, 0, WIDTH, height)
  ctx.fillStyle = '#4fd1c5'
  ctx.fillRect(0, 0, WIDTH, 4)
  for (const l of lines) {
    if (l.box) {
      ctx.fillStyle = '#161d27'
      ctx.fillRect(PAD, l.y - 14 - 4, WIDTH - 2 * PAD, l.box + 1)
    }
    ctx.font = l.font
    ctx.fillStyle = l.color
    ctx.direction = l.rtl ? 'rtl' : 'ltr'
    ctx.textAlign = 'start'
    ctx.fillText(l.text, l.rtl ? WIDTH - PAD - l.x : PAD + l.x, l.y)
    if (l.mark) ctx.fillText(l.mark, l.rtl ? WIDTH - PAD - l.x + 24 : PAD + l.x - 24, l.y)
  }
  return canvas
}

function hostOf(url: string): string {
  try {
    return new URL(url).host.replace(/^www\./, '')
  } catch {
    return url
  }
}

export function pictureBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('no picture'))), 'image/png'))
}
