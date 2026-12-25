import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useRole } from '@/lib/role'
import { NothingLeavesNotice } from './NothingLeavesNotice'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getSettings: vi.fn() } }
})
vi.mock('@/lib/role', () => ({ useRole: vi.fn() }))

function show() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <NothingLeavesNotice />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('NothingLeavesNotice', () => {
  beforeEach(() => vi.clearAllMocks())

  it('tells a Member that nothing leaves, without a link they cannot use', async () => {
    vi.mocked(useRole).mockReturnValue({ role: 'member', atLeast: () => false })
    vi.mocked(api.getSettings).mockResolvedValue({ nothing_leaves: true } as never)
    show()
    expect(await screen.findByText('Nothing leaves this computer')).toBeInTheDocument()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('takes an Admin to the switch, and is gone while it is off', async () => {
    vi.mocked(useRole).mockReturnValue({ role: 'admin', atLeast: () => true })
    vi.mocked(api.getSettings).mockResolvedValue({ nothing_leaves: true } as never)
    show()
    expect(await screen.findByRole('link', { name: 'Privacy settings' })).toHaveAttribute('href', '/settings/privacy')
    vi.mocked(api.getSettings).mockResolvedValue({} as never)
    document.body.innerHTML = ''
    show()
    await waitFor(() => expect(api.getSettings).toHaveBeenCalledTimes(2))
    expect(screen.queryByRole('status')).toBeNull()
  })
})
