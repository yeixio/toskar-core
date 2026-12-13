import { describe, expect, it } from 'vitest'
import { chatPrintHTML } from './chatPrint'

describe('chatPrintHTML (#1585)', () => {
  it('prints the chat with its Markdown, speakers, and sources, escaping the title', () => {
    const html = chatPrintHTML(
      { title: 'Trip <Juneau>', created_at: '2026-05-01T12:00:00Z' },
      [
        { id: 'm1', conversation_id: 'c', role: 'user', content: 'When is the **ferry**?', created_at: '2026-05-01T12:00:00Z' },
        {
          id: 'm2',
          conversation_id: 'c',
          role: 'assistant',
          content: '| Day | Time |\n|---|---|\n| Mon | 7:00 |',
          created_at: '2026-05-01T12:00:00Z',
          meta: { sources: [{ kind: 'web', title: 'Ferry', url: 'https://example.com/ferry' }] },
        },
      ],
      { you: 'You', toskar: 'Toskar', sources: 'Sources' },
    )
    expect(html).toContain('<title>Trip &lt;Juneau&gt;</title>')
    expect(html).toContain('<strong>ferry</strong>')
    expect(html).toContain('<table>')
    expect(html).toContain('<a href="https://example.com/ferry">Ferry</a>')
    expect(html).toContain('<h2>You</h2>')
  })
})
