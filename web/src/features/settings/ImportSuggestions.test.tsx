import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import type { MemorySuggestions } from '@/types/api'
import { ImportSuggestions } from './ImportSuggestions'

vi.mock('@/lib/api', () => ({ api: { getImportSuggestions: vi.fn(), startImportSuggestions: vi.fn(), addMemory: vi.fn() } }))

const done: MemorySuggestions = {
  state: 'done',
  read: 2,
  total: 2,
  suggestions: [
    { content: 'Leads the Berlin sales team', category: 'identity', evidence: 'I lead the Berlin sales team', conversation_id: 'c1', title: 'Quarterly plan' },
    { content: 'Prefers short answers', category: 'preferences', evidence: 'keep it short please', conversation_id: 'c2' },
  ],
}

const show = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ImportSuggestions />
    </QueryClientProvider>,
  )

describe('ImportSuggestions (#1578)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.getImportSuggestions).mockReset().mockResolvedValue({ state: 'idle', read: 0, total: 0, suggestions: [] })
    vi.mocked(api.startImportSuggestions).mockReset().mockResolvedValue({ state: 'running', read: 0, total: 2, suggestions: [] })
    vi.mocked(api.addMemory)
      .mockReset()
      .mockResolvedValue({} as never)
  })

  it('starts a look and shows how far it got', async () => {
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Find things to remember' }))
    expect(await screen.findByText('Reading chat 0 of 2…')).toBeInTheDocument()
    expect(api.startImportSuggestions).toHaveBeenCalled()
  })

  it('saves only the ticked suggestions', async () => {
    vi.mocked(api.getImportSuggestions).mockResolvedValue(done)
    show()
    expect(await screen.findByText('You said: “I lead the Berlin sales team”')).toBeInTheDocument()
    expect(screen.getByText('From “Quarterly plan”')).toBeInTheDocument()
    expect(api.addMemory).not.toHaveBeenCalled()
    fireEvent.click(screen.getAllByRole('checkbox')[1])
    fireEvent.click(screen.getByRole('button', { name: 'Remember 1 thing' }))
    expect(await screen.findByText('Remembered 1 thing. You can change it on the Memory page.')).toBeInTheDocument()
    expect(api.addMemory).toHaveBeenCalledWith('Prefers short answers', 'preferences')
    expect(screen.queryByText('Prefers short answers')).not.toBeInTheDocument()
    expect(screen.getByText('Leads the Berlin sales team')).toBeInTheDocument()
  })
})
