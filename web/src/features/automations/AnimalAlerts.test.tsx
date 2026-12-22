import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { AnimalAlerts as Alerts } from '@/types/api'
import { AnimalAlerts } from './AnimalAlerts'
import { animalNames } from './display'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return { ...actual, api: { ...actual.api, getAnimalAlerts: vi.fn(), setAnimalAlert: vi.fn() } }
})

const alerts: Alerts = {
  cameras: [{ connector: 'reolink', device: 'camera@4', name: 'Driveway 360', enabled: false, animals: ['bear', 'moose', 'deer'] }],
  animals: ['bear', 'moose', 'deer', 'dog'],
  default: ['bear', 'moose', 'deer'],
  model: { id: 'see', name: 'Seer 4B', size_bytes: 3_000_000_000, state: 'missing' },
}

function show(onOpen = vi.fn()) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AnimalAlerts onOpen={onOpen} />
    </QueryClientProvider>,
  )
  return onOpen
}

describe('AnimalAlerts (#1508)', () => {
  beforeEach(() => {
    vi.mocked(api.getAnimalAlerts).mockResolvedValue(alerts)
  })

  it('turns a camera on, saying what it downloads, then sets its animals', async () => {
    const on: Alerts = { ...alerts, cameras: [{ ...alerts.cameras[0], enabled: true, automation_id: 'a1' }], model: { ...alerts.model, state: 'downloading' } }
    vi.mocked(api.setAnimalAlert).mockResolvedValue(on)
    const onOpen = show()
    expect(await screen.findByText(/downloads Seer 4B/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Bear' })).toBeNull()
    fireEvent.click(screen.getByRole('switch', { name: 'Tell me about animals: Driveway 360' }))
    await waitFor(() => expect(vi.mocked(api.setAnimalAlert).mock.calls[0][0]).toEqual({ connector: 'reolink', device: 'camera@4', enabled: true }))
    expect(await screen.findByText(/Alerts start when it's ready/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Dog' }))
    await waitFor(() => expect(vi.mocked(api.setAnimalAlert).mock.calls[1][0]).toMatchObject({ enabled: true, animals: ['bear', 'moose', 'deer', 'dog'] }))
    fireEvent.click(screen.getByRole('button', { name: 'See what it saw' }))
    expect(onOpen).toHaveBeenCalledWith('a1')
  })

  it('shows nothing without a camera that notices motion', async () => {
    vi.mocked(api.getAnimalAlerts).mockResolvedValue({ ...alerts, cameras: [], model: undefined })
    show()
    await waitFor(() => expect(api.getAnimalAlerts).toHaveBeenCalled())
    expect(screen.queryByText('Animal alerts')).toBeNull()
  })

  it('names the animals', () => {
    expect(animalNames(['any'])).toBe('Any animal')
    expect(animalNames(['bear', 'mountain_lion'])).toBe('Bear, Mountain lion')
  })
})
