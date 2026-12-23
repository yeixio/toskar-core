import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { MoveStatus } from '@/types/api'
import { MoveToskar } from './MoveToskar'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: { ...actual.api, getMove: vi.fn(), startMove: vi.fn(), stopMove: vi.fn(), answerMove: vi.fn(), takeBackMove: vi.fn(), deleteMovedModels: vi.fn() },
  }
})

const old = { node_id: 'old', name: 'Old Mac' }
const idle: MoveStatus = { computers: [old] }

function show(status: MoveStatus) {
  vi.mocked(api.getMove).mockResolvedValue(status)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return {
    client,
    ...render(
      <QueryClientProvider client={client}>
        <MoveToskar />
      </QueryClientProvider>,
    ),
  }
}

describe('MoveToskar', () => {
  const reload = vi.fn()
  beforeEach(() => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    vi.stubGlobal('location', { ...window.location, reload })
    useUIStore.getState().setOnboardingComplete(true)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('is not offered without a paired computer', async () => {
    const { container } = show({ computers: [] })
    await waitFor(() => expect(api.getMove).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('asks the chosen computer, and shows the models arriving', async () => {
    vi.mocked(api.startMove).mockResolvedValue({
      ...idle,
      here: { from: old, status: 'models', bytes_done: 1_000_000_000, bytes_total: 4_000_000_000, current: 'big.gguf' },
    })
    show(idle)
    fireEvent.click(await screen.findByLabelText(/Copy the models too/))
    fireEvent.click(screen.getByRole('button', { name: 'Move here' }))
    await waitFor(() => expect(api.startMove).toHaveBeenCalledWith('old', true))
    expect(await screen.findByText(/Copying models/)).toBeInTheDocument()
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '25')
    expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument()
  })

  it('says why a move stopped and offers it again', async () => {
    show({ ...idle, here: { from: old, status: 'failed', error: 'the disk is full', bytes_done: 0, bytes_total: 0 } })
    expect(await screen.findByText('The move stopped: the disk is full')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Move here' })).toBeEnabled()
  })

  it('asks on the old computer before anything leaves it', async () => {
    const asked = { ...idle, away: { to: { node_id: 'new', name: 'New Mac' }, asked_at: '2026-12-21T20:00:00Z', allowed: false } }
    vi.mocked(api.answerMove).mockResolvedValue({ ...asked, away: { ...asked.away, allowed: true } })
    show(asked)
    fireEvent.click(await screen.findByRole('button', { name: 'Allow the move' }))
    await waitFor(() => expect(api.answerMove).toHaveBeenCalledWith('new', true))
    expect(await screen.findByText(/Moving to New Mac/)).toBeInTheDocument()
  })

  it('deletes the models left behind, once confirmed', async () => {
    const moved = { to: 'New', at: '2026-12-21T20:00:00Z', folder: '/d/moved', models_bytes: 4_000_000_000 }
    vi.mocked(api.deleteMovedModels).mockResolvedValue({ computers: [], moved: { ...moved, models_bytes: 0 } })
    show({ computers: [], moved })
    vi.mocked(window.confirm).mockReturnValueOnce(false)
    const button = await screen.findByRole('button', { name: /Delete the models left here/ })
    fireEvent.click(button)
    expect(api.deleteMovedModels).not.toHaveBeenCalled()
    fireEvent.click(button)
    await waitFor(() => expect(screen.queryByRole('button', { name: /Delete the models left here/ })).toBeNull())
    expect(api.deleteMovedModels).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('button', { name: 'Use this computer again' })).toBeInTheDocument()
  })

  it('says nothing can change while everything is handed over', async () => {
    show({ ...idle, away: { to: { node_id: 'new', name: 'New Mac' }, asked_at: '2026-12-21T20:00:00Z', allowed: true, handing: true } })
    expect(await screen.findByText(/Handing everything to New Mac/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
  })

  it('offers setup on the old computer once it starts fresh, not on the new one', async () => {
    for (const [status, after, complete] of [
      [{ ...idle, restarting: true, away: { to: old, asked_at: '', allowed: true } }, { computers: [], moved: { to: 'New', at: '2026-12-21T20:00:00Z', folder: '/d/moved' } }, false],
      [{ ...idle, restarting: true, here: { from: old, status: 'restarting', bytes_done: 0, bytes_total: 0 } }, { computers: [] }, true],
    ] as [MoveStatus, MoveStatus, boolean][]) {
      useUIStore.getState().setOnboardingComplete(!complete)
      reload.mockClear()
      const { client, unmount } = show(status)
      await screen.findByText(complete ? /Everything is here/ : /Moving to/)
      expect(reload).not.toHaveBeenCalled()
      act(() => {
        client.setQueryData(['move'], after)
      })
      await waitFor(() => expect(reload).toHaveBeenCalled())
      expect(useUIStore.getState().onboardingComplete).toBe(complete)
      unmount()
    }
  })

  it('says where Toskar went and takes it back', async () => {
    vi.mocked(api.takeBackMove).mockResolvedValue({ computers: [], restarting: true })
    show({ computers: [], moved: { to: 'New Mac', at: '2026-12-21T20:00:00Z', folder: '/data/moved-1' } })
    expect(await screen.findByText(/\/data\/moved-1/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Use this computer again' }))
    await waitFor(() => expect(api.takeBackMove).toHaveBeenCalled())
  })
})
