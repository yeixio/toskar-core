import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { StopNotice } from './StopNotice'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return {
    ...real,
    api: { ...real.api, getLastStop: vi.fn(), dismissLastStop: vi.fn(), getReport: vi.fn(), getSettings: vi.fn(), sendReport: vi.fn() },
  }
})

function show() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <StopNotice />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const stop = { at: new Date(Date.now() - 5 * 60_000).toISOString(), kind: 'crashed' as const, reason: 'panic: boom' }

describe('StopNotice', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.dismissLastStop).mockResolvedValue(undefined)
    vi.mocked(api.getSettings).mockResolvedValue({ problem_reports: true } as never)
    vi.mocked(api.getReport).mockResolvedValue({ version: '1.19.0', contract: '1.171', os: 'linux', arch: 'amd64', log: ['main.boom()'] } as never)
    vi.mocked(api.sendReport).mockResolvedValue({ status: 'created', number: 4 })
  })

  it('shows nothing after an ordinary stop, or to someone who may not ask', async () => {
    vi.mocked(api.getLastStop).mockResolvedValue({})
    show()
    await waitFor(() => expect(api.getLastStop).toHaveBeenCalled())
    expect(screen.queryByRole('status')).toBeNull()
    vi.mocked(api.getLastStop).mockRejectedValue(new Error('forbidden'))
    show()
    await waitFor(() => expect(api.getLastStop).toHaveBeenCalledTimes(2))
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('sends only when the person presses Send, with the log from then, and goes away after', async () => {
    vi.mocked(api.getLastStop).mockResolvedValue({ stop })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Report this' }))
    expect(await screen.findByText(/main\.boom\(\)/)).toBeTruthy()
    expect(api.getReport).toHaveBeenCalledWith(true)
    expect(api.sendReport).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Done' }))
    expect(api.sendReport).toHaveBeenCalledWith(
      expect.objectContaining({ error: 'Toskar stopped unexpectedly: panic: boom', code: 'UNEXPECTED_STOP', details: true, last_stop: true }),
    )
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(api.dismissLastStop).toHaveBeenCalledTimes(1)
  })

  it('stays when the report is closed unsent, and Dismiss puts it away', async () => {
    vi.mocked(api.getLastStop).mockResolvedValue({ stop })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Report this' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(api.dismissLastStop).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull())
    expect(api.sendReport).not.toHaveBeenCalled()
  })
})
