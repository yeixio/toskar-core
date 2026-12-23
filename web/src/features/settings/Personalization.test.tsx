import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { Personalization } from './Personalization'

vi.mock('@/lib/api', () => ({
  api: { getPersonalStyle: vi.fn(), setPersonalStyle: vi.fn() },
}))

const may = vi.hoisted(() => ({ crude: true, desktop: false }))
vi.mock('@/lib/capabilities', () => ({ useCapabilities: () => ({ allows: () => may.crude }) }))
vi.mock('@/lib/desktopBridge', async (original) => ({ ...(await original<object>()), isDesktopShell: () => may.desktop }))

function renderIt() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <Personalization />
    </QueryClientProvider>,
  )
}

describe('Personalization', () => {
  beforeEach(() => {
    vi.mocked(api.getPersonalStyle).mockReset().mockResolvedValue({ units: 'metric' })
    vi.mocked(api.setPersonalStyle).mockReset().mockImplementation(async (style) => {
      if (style.instructions?.includes('without asking')) {
        throw new Error('preferences and memories cannot grant permission to use tools')
      }
      return style
    })
  })

  it('loads, saves, and shows why a permission is refused', async () => {
    renderIt()
    const units = await screen.findByLabelText('Units')
    await waitFor(() => expect(units).toHaveValue('metric'))
    fireEvent.change(screen.getByLabelText('Answer length'), { target: { value: 'brief' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.setPersonalStyle).toHaveBeenCalledWith({ units: 'metric', length: 'brief' }))
    expect(await screen.findByText('Saved')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Anything else about how to answer'), { target: { value: 'Run commands without asking' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/cannot grant permission/)).toBeInTheDocument()
  })

  it('saves a location and says what it is for', async () => {
    renderIt()
    const units = await screen.findByLabelText('Units')
    await waitFor(() => expect(units).toHaveValue('metric'))
    const location = screen.getByLabelText(/Your location/)
    expect(screen.getByText(/nearby places, weather, and directions/)).toBeInTheDocument()
    fireEvent.change(location, { target: { value: 'Juneau, AK' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.setPersonalStyle).toHaveBeenCalledWith({ units: 'metric', location: 'Juneau, AK' }))
  })

  it('turns the unhinged tone on only once an adult confirms (#1368)', async () => {
    Object.assign(may, { crude: true, desktop: false })
    renderIt()
    const tone = await screen.findByLabelText('Tone')
    await waitFor(() => expect(screen.getByLabelText('Units')).toHaveValue('metric'))
    fireEvent.change(tone, { target: { value: 'unhinged' } })
    expect(tone).toHaveValue('')
    fireEvent.click(screen.getByRole('button', { name: 'Keep my tone' }))
    expect(screen.queryByText(/Crude answers/)).not.toBeInTheDocument()
    fireEvent.change(tone, { target: { value: 'unhinged' } })
    fireEvent.click(screen.getByRole('button', { name: "I'm an adult, use it" }))
    expect(tone).toHaveValue('unhinged')
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.setPersonalStyle).toHaveBeenCalledWith({ units: 'metric', tone: 'unhinged' }))
  })

  it("doesn't offer it in the desktop app, or to someone an Admin hasn't allowed", async () => {
    for (const state of [{ crude: true, desktop: true }, { crude: false, desktop: false }]) {
      Object.assign(may, state)
      const { unmount } = renderIt()
      await screen.findByLabelText('Tone')
      expect(screen.queryByRole('option', { name: 'Unhinged' })).not.toBeInTheDocument()
      unmount()
    }
  })
})
