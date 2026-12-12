import { describe, expect, it } from 'vitest'
import { chatMarkdown, exportName } from './chatExport'
import type { Message } from '@/types/api'

describe('chat export', () => {
  it('writes the chat as Markdown with its sources', () => {
    const messages = [
      { id: '1', conversation_id: 'c', role: 'user', content: 'Plan a trip', created_at: '2026-12-12T00:00:00Z' },
      {
        id: '2',
        conversation_id: 'c',
        role: 'assistant',
        content: 'Day one…',
        created_at: '2026-12-12T00:00:01Z',
        meta: { sources: [{ kind: 'web', title: 'Juneau', url: 'https://example.com' }] },
      },
      { id: '3', conversation_id: 'c', role: 'tool', content: 'hidden', created_at: '2026-12-12T00:00:02Z' },
    ] as Message[]
    const md = chatMarkdown({ title: 'Trip', created_at: '2026-12-12T00:00:00Z' }, messages, { you: 'You', toskar: 'Toskar' })
    expect(md).toContain('# Trip')
    expect(md).toContain('## You\n\nPlan a trip')
    expect(md).toContain('1. [Juneau](https://example.com)')
    expect(md).not.toContain('hidden')
  })

  it('makes a safe file name', () => {
    expect(exportName('a/b: c?', 'markdown')).toBe('a b c.md')
    expect(exportName('', 'json')).toBe('chat.json')
  })
})
