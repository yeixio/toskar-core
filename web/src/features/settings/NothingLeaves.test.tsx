import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { NothingLeaves } from './NothingLeaves'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getPrivacy: vi.fn(), setNothingLeaves: vi.fn() } }
})

function show() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <NothingLeaves />
    </QueryClientProvider>,
  )
}

const overview = { retention_days: 30, last_30_days: {} }

describe('NothingLeaves', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.setNothingLeaves).mockImplementation((on, allowed) => Promise.resolve({ on, allowed, by: 'Dana', at: '2026-12-25T18:00:00Z' }))
  })

  it('turns on with the addresses kept, and says who did it', async () => {
    vi.mocked(api.getPrivacy).mockResolvedValue({ ...overview, nothing_leaves: { on: false, allowed: ['nas.local'] } })
    show()
    fireEvent.click(await screen.findByRole('switch', { name: 'Nothing leaves this computer' }))
    await waitFor(() => expect(api.setNothingLeaves).toHaveBeenCalledWith(true, ['nas.local']))
    await waitFor(() => expect(screen.getByRole('switch')).toBeChecked())
    expect(screen.getByText(/Last changed by Dana/)).toBeInTheDocument()
  })

  it('saves the addresses, one on each line, without changing the switch', async () => {
    vi.mocked(api.getPrivacy).mockResolvedValue({ ...overview, nothing_leaves: { on: true, allowed: [] } })
    show()
    const button = await screen.findByRole('button', { name: 'Save addresses' })
    expect(button).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Addresses still allowed'), { target: { value: 'nas.local\n\n192.168.1.0/24' } })
    fireEvent.click(button)
    await waitFor(() => expect(api.setNothingLeaves).toHaveBeenCalledWith(true, ['nas.local', '192.168.1.0/24']))
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
  })

  it("can't be changed when the deployment set it", async () => {
    vi.mocked(api.getPrivacy).mockResolvedValue({ ...overview, nothing_leaves: { on: true, allowed: [], fixed: true } })
    show()
    expect(await screen.findByRole('switch')).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Save addresses' })).toBeNull()
    expect(screen.getByText(/set where Toskar is deployed/)).toBeInTheDocument()
  })

  it('shows nothing on an older Toskar', async () => {
    vi.mocked(api.getPrivacy).mockResolvedValue(overview)
    show()
    await waitFor(() => expect(api.getPrivacy).toHaveBeenCalled())
    expect(screen.queryByRole('switch')).toBeNull()
  })
})
