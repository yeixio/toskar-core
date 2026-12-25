import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '@/lib/api'
import { AccessRecord } from './AccessRecord'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getAccessRecord: vi.fn(), setAccessRecord: vi.fn(), downloadAccessRecord: vi.fn() } }
})

function show() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AccessRecord />
    </QueryClientProvider>,
  )
}

const opened = { id: 9, at: '2026-12-25T18:00:00Z', person: 'Leo', via: 'session', address: '192.168.1.24', action: 'chat_opened' as const, target: 'c-1' }

describe('AccessRecord', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getAccessRecord).mockResolvedValue({ on: false, keep_days: 2190, entries: [] })
    vi.mocked(api.setAccessRecord).mockResolvedValue({ on: true, keep_days: 2190 })
    vi.mocked(api.downloadAccessRecord).mockResolvedValue(undefined)
  })

  it('turns on, and keeps entries as long as chosen', async () => {
    show()
    fireEvent.click(await screen.findByRole('switch', { name: 'Access record' }))
    await waitFor(() => expect(api.setAccessRecord).toHaveBeenCalledWith(true, 2190))
    expect(screen.getByText('Nothing recorded yet.')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByLabelText('Keep entries for')).toBeEnabled())
    fireEvent.change(screen.getByLabelText('Keep entries for'), { target: { value: '365' } })
    await waitFor(() => expect(api.setAccessRecord).toHaveBeenLastCalledWith(false, 365))
  })

  it('lists who did what, shows older entries, and narrows the list', async () => {
    vi.mocked(api.getAccessRecord).mockImplementation((_action, before) =>
      Promise.resolve(before ? { on: true, keep_days: 0, entries: [{ ...opened, id: 8, person: '', action: 'sign_in_failed' }] } : { on: true, keep_days: 0, entries: [opened], next: 9 }),
    )
    show()
    expect(await screen.findByText('Leo')).toBeInTheDocument()
    expect(screen.getByText('c-1')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show older' }))
    expect(await screen.findByText('Unknown person')).toBeInTheDocument()
    expect(api.getAccessRecord).toHaveBeenLastCalledWith('', 9)
    expect(screen.queryByRole('button', { name: 'Show older' })).toBeNull()

    fireEvent.change(screen.getByLabelText('Show'), { target: { value: 'chat_opened' } })
    await waitFor(() => expect(api.getAccessRecord).toHaveBeenLastCalledWith('chat_opened', 0))
    fireEvent.click(screen.getByRole('button', { name: 'Download as CSV' }))
    await waitFor(() => expect(api.downloadAccessRecord).toHaveBeenCalledWith('chat_opened'))
  })

  it('shows nothing on an older Toskar', async () => {
    vi.mocked(api.getAccessRecord).mockRejectedValue(new ApiError(404, 'no'))
    const { container } = show()
    await waitFor(() => expect(api.getAccessRecord).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })
})
