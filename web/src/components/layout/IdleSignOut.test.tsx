import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { IdleSignOut } from './IdleSignOut'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getMe: vi.fn(), getSettings: vi.fn(), signOut: vi.fn() } }
})

const pass = (minutes: number) => act(() => vi.advanceTimersByTimeAsync(minutes * 60_000))

async function show(via: string, minutes: number) {
  vi.mocked(api.getMe).mockResolvedValue({ via, person: { id: 'p', name: 'Leo', role: 'member' } } as never)
  vi.mocked(api.getSettings).mockResolvedValue({ sign_out_minutes: minutes } as never)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <IdleSignOut />
    </QueryClientProvider>,
  )
  await pass(0.1)
}

describe('IdleSignOut', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    localStorage.clear()
    vi.mocked(api.signOut).mockReturnValue(new Promise(() => {}))
  })
  afterEach(() => vi.useRealTimers())

  it('signs out once nobody used it for that long', async () => {
    await show('session', 10)
    await pass(9)
    fireEvent.keyDown(window, { key: 'a' })
    await pass(9)
    expect(api.signOut).not.toHaveBeenCalled()
    await pass(2)
    expect(api.signOut).toHaveBeenCalledExactlyOnceWith(true)
  })

  it('stays signed in while another tab is used', async () => {
    await show('session', 10)
    await pass(9)
    localStorage.setItem('toskar-last-used', String(Date.now()))
    await pass(9)
    expect(api.signOut).not.toHaveBeenCalled()
  })

  it('signs out a computer that slept past the limit, though it is moved again', async () => {
    await show('session', 10)
    vi.setSystemTime(Date.now() + 3_600_000)
    fireEvent.pointerMove(window)
    expect(api.signOut).toHaveBeenCalledOnce()
  })

  it('leaves a key, this computer, and no limit alone', async () => {
    await show('this_computer', 10)
    await show('session', 0)
    await pass(120)
    expect(api.signOut).not.toHaveBeenCalled()
  })
})
