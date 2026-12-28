import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import { SharedChats } from './SharedChats'

vi.mock('@/lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api')>()
  return { ...actual, api: { getSharedChats: vi.fn(), stopSharingChat: vi.fn() } }
})

const show = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <SharedChats />
      </MemoryRouter>
    </QueryClientProvider>,
  )

describe('the chats someone is sharing (#1824)', () => {
  beforeEach(() => applyLanguage('en'))

  it('lists each open link with its end, and switches one off', async () => {
    vi.mocked(api.getSharedChats)
      .mockResolvedValueOnce([
        { conversation_id: 'c1', title: 'Trip plan', path: '/s/a', reachable: true, expires_at: '2027-01-04T12:00:00Z' },
        { conversation_id: 'c2', title: 'Recipes', path: '/s/b', reachable: true },
      ])
      .mockResolvedValue([])
    vi.mocked(api.stopSharingChat).mockResolvedValue(null)
    show()
    expect(await screen.findByRole('link', { name: 'Trip plan' })).toHaveAttribute('href', '/chat?c=c1')
    expect(screen.getByText(/^Until Jan 4, 2027/)).toBeInTheDocument()
    expect(screen.getByText('Until you stop sharing')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Stop sharing “Trip plan”' }))
    await waitFor(() => expect(api.stopSharingChat).toHaveBeenCalledWith('c1'))
    expect(await screen.findByText("You aren't sharing any chats.")).toBeInTheDocument()
  })
})
