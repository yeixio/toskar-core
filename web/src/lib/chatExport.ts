import type { Conversation, Message } from '@/types/api'

/**
 * Export a chat (#1365): Markdown to read anywhere, or JSON with every
 * message as stored. Built here from the chat's messages, so nothing new
 * leaves the computer Toskar runs on.
 */
export type ExportFormat = 'markdown' | 'json'

export function chatMarkdown(chat: Pick<Conversation, 'title' | 'created_at'>, messages: Message[], labels: { you: string; toskar: string }): string {
  const lines = [`# ${chat.title || 'Chat'}`, '', `_${new Date(chat.created_at).toISOString().slice(0, 10)}_`, '']
  for (const m of messages) {
    if (m.role !== 'user' && m.role !== 'assistant') continue
    lines.push(`## ${m.role === 'user' ? labels.you : labels.toskar}`, '', m.content.trim(), '')
    if (m.meta?.notice) lines.push(`_${m.meta.notice.trim()}_`, '')
    const sources = m.meta?.sources ?? []
    if (sources.length > 0) {
      lines.push(...sources.map((s, i) => (s.url ? `${i + 1}. [${s.title || s.url}](${s.url})` : `${i + 1}. ${s.title}`)), '')
    }
  }
  return lines.join('\n')
}

export function chatJSON(chat: Conversation, messages: Message[]): string {
  return JSON.stringify({ conversation: chat, messages }, null, 2) + '\n'
}

/** A file name from the chat's title. */
export function exportName(title: string, format: ExportFormat): string {
  const base =
    (title || 'chat')
      .replace(/[\\/:*?"<>|]+/g, ' ')
      .replace(/\s+/g, ' ')
      .trim()
      .slice(0, 80) || 'chat'
  return `${base}.${format === 'markdown' ? 'md' : 'json'}`
}

export function downloadText(name: string, text: string, type: string): void {
  downloadBlob(name, new Blob([text], { type }))
}

export function downloadBlob(name: string, blob: Blob): void {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
