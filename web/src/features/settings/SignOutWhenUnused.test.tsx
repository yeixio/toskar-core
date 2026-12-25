import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { SignOutWhenUnused } from './SignOutWhenUnused'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getSettings: vi.fn(), updateSettings: vi.fn() } }
})

function show() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <SignOutWhenUnused />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.updateSettings).mockResolvedValue({} as never)
})

it('saves the time chosen, and shows one set through the API', async () => {
  vi.mocked(api.getSettings).mockResolvedValue({ sign_out_minutes: 45 } as never)
  show()
  const pick = await screen.findByLabelText('Sign out after')
  expect(pick).toHaveDisplayValue('45 minutes')
  fireEvent.change(pick, { target: { value: '15' } })
  await waitFor(() => expect(api.updateSettings).toHaveBeenCalledWith({ sign_out_minutes: 15 }))
})

it('shows nothing on an older Toskar', async () => {
  vi.mocked(api.getSettings).mockResolvedValue({} as never)
  const { container } = show()
  await waitFor(() => expect(api.getSettings).toHaveBeenCalled())
  expect(container).toBeEmptyDOMElement()
})
