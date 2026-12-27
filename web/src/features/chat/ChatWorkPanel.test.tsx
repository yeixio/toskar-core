import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Message } from '@/types/api'
import { ChatWorkPanel } from './ChatWorkPanel'

const message = (id: string, role: 'user' | 'assistant', meta: Message['meta'] = {}): Message =>
  ({ id, conversation_id: 'c1', role, content: id, created_at: '2026-12-01T00:00:00Z', meta }) as Message

const chat: Message[] = [
  message('q1', 'user', { files: [{ id: 'f1', name: 'customers.csv', kind: 'file' }] } as never),
  message('a1', 'assistant', {
    sources: [
      { kind: 'web', title: 'Churn benchmarks', url: 'https://example.com/churn' },
      { kind: 'knowledge', title: 'Q2 notes, page 1', source: 'Q2 board notes', snippet: 'Churn was 29.' },
    ],
    steps: [{ text: 'Searched the web' }],
  } as never),
  message('q2', 'user'),
  message('a2', 'assistant', {
    sources: [
      { kind: 'web', title: 'Churn benchmarks', url: 'https://example.com/churn' },
      { kind: 'knowledge', title: 'Q2 notes, page 4', source: 'Q2 board notes', snippet: 'Annual stayed flat.' },
    ],
    steps: [{ text: 'Read Q2 board notes' }, { text: 'Wrote the summary' }],
    files: [{ id: 'f2', name: 'churn.csv', kind: 'file', producer: 'assistant' }],
  } as never),
]

const tab = (name: RegExp) => screen.getByRole('tab', { name })

describe('ChatWorkPanel', () => {
  it('lists each source once for the whole chat', () => {
    render(<ChatWorkPanel messages={chat} />)
    expect(tab(/Sources/)).toHaveAttribute('aria-selected', 'true')
    expect(tab(/Sources/)).toHaveTextContent('Sources2')
    const panel = within(screen.getByRole('tabpanel'))
    expect(panel.getAllByRole('link', { name: /Churn benchmarks/ })).toHaveLength(1)
    // Both answers' passages are under the one knowledge source.
    expect(panel.getByRole('button', { name: /Q2 board notes/ })).toHaveTextContent('· 2')
  })

  it('lists the files asked with and the files made', () => {
    render(<ChatWorkPanel messages={chat} />)
    fireEvent.click(tab(/Files/))
    const panel = within(screen.getByRole('tabpanel'))
    expect(panel.getByText('customers.csv')).toBeInTheDocument()
    expect(panel.getByText('churn.csv')).toBeInTheDocument()
  })

  it('shows the steps behind the latest answer', () => {
    render(<ChatWorkPanel messages={chat} />)
    fireEvent.click(tab(/Steps/))
    expect(within(screen.getByRole('tabpanel')).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Read Q2 board notes', 'Wrote the summary'])
  })

  it('says what each tab is for while it is empty', () => {
    render(<ChatWorkPanel messages={[message('q1', 'user'), message('a1', 'assistant')]} />)
    expect(screen.getByText(/its sources are listed here/)).toBeInTheDocument()
    fireEvent.click(tab(/Files/))
    expect(screen.getByText(/Files you attach/)).toBeInTheDocument()
    fireEvent.click(tab(/Steps/))
    expect(screen.getByText(/steps behind the latest answer/)).toBeInTheDocument()
  })
})
