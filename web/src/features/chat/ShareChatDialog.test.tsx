import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import { SharedChatPage } from '@/features/shared/SharedChatPage'
import type { Conversation } from '@/types/api'
import { ShareChatDialog } from './ShareChatDialog'

vi.mock('@/lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api')>()
  return {
    ...actual,
    api: { getChatShare: vi.fn(), shareChat: vi.fn(), stopSharingChat: vi.fn(), getSharedChat: vi.fn() },
  }
})

const wrap = (ui: React.ReactNode) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>)

const chat = { id: 'c1', title: 'Trip plan' } as Conversation

describe('sharing a chat on the network (#1585)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.getChatShare).mockResolvedValue({ reachable: false })
    vi.mocked(api.shareChat).mockResolvedValue({
      token: 'abcdefghijklmnopqrstuvwx',
      path: '/s/abcdefghijklmnopqrstuvwx',
      url: 'http://192.168.1.20:7331/s/abcdefghijklmnopqrstuvwx',
      reachable: false,
    })
    vi.mocked(api.stopSharingChat).mockResolvedValue(null)
  })

  it('makes a link, says when the network can not reach it, and switches it off', async () => {
    wrap(<ShareChatDialog conversation={chat} onClose={() => {}} />)
    const share = await screen.findByRole('button', { name: 'Share' })
    await waitFor(() => expect(share).toBeEnabled())
    expect(screen.getByLabelText('How long the link works')).toHaveValue('7')
    fireEvent.change(screen.getByLabelText('How long the link works'), { target: { value: '1' } })
    fireEvent.click(share)
    expect(await screen.findByDisplayValue('http://192.168.1.20:7331/s/abcdefghijklmnopqrstuvwx')).toBeInTheDocument()
    expect(screen.getByText(/answers only itself/)).toBeInTheDocument()
    expect(api.shareChat).toHaveBeenLastCalledWith('c1', 1)
    // A link that's open says until when, and a choice changes it.
    const lasts = screen.getByLabelText('How long the link works')
    expect(lasts).toHaveDisplayValue('Until you stop sharing')
    fireEvent.change(lasts, { target: { value: '30' } })
    await waitFor(() => expect(api.shareChat).toHaveBeenLastCalledWith('c1', 30))
    await waitFor(() => expect(lasts).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Stop sharing' }))
    await waitFor(() => expect(api.stopSharingChat).toHaveBeenCalledWith('c1'))
    expect(await screen.findByRole('button', { name: 'Share' })).toBeInTheDocument()
  })

  it('shows the shared chat read only, and says when its link is off', async () => {
    vi.mocked(api.getSharedChat).mockResolvedValueOnce({
      title: 'Trip plan',
      messages: [
        { role: 'user', content: 'Where should we stay?', created_at: '' },
        { role: 'assistant', content: 'Near the **old town**.', created_at: '' },
      ],
    })
    const { unmount } = wrap(<SharedChatPage token="abcdefghijklmnopqrstuvwx" />)
    expect(await screen.findByRole('heading', { name: 'Trip plan' })).toBeInTheDocument()
    expect(screen.getByText('old town')).toBeInTheDocument()
    expect(screen.queryByRole('textbox')).toBeNull()
    unmount()
    const { ApiError } = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
    vi.mocked(api.getSharedChat).mockRejectedValueOnce(new ApiError(404, 'shared chat not found', 'NOT_FOUND'))
    wrap(<SharedChatPage token="abcdefghijklmnopqrstuvwx" />)
    expect(await screen.findByText("This chat isn't shared any more.")).toBeInTheDocument()
  })
})
