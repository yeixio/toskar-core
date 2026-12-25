import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { AIProfile } from '@/types/api'
import { ProfilesPage } from './ProfilesPage'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      getProfiles: vi.fn(),
      getModels: vi.fn(),
      getNodes: vi.fn(),
      listKnowledge: vi.fn(),
      updateProfile: vi.fn(),
      createProfile: vi.fn(),
    },
  }
})

const general: AIProfile = {
  id: 'general-assistant',
  name: 'General',
  purpose: 'general',
  orchestrator_id: 'simple',
  roles: [{ role: 'assistant', model_id: '', required: true }],
  node_policy: { mode: 'automatic' },
  tools: [],
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ProfilesPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('ProfilesPage editor', () => {
  beforeEach(() => {
    useUIStore.setState({ advancedMode: true })
    vi.mocked(api.getProfiles).mockResolvedValue([general])
    vi.mocked(api.getModels).mockResolvedValue([])
    vi.mocked(api.getNodes).mockResolvedValue([])
    vi.mocked(api.listKnowledge).mockResolvedValue([])
    vi.mocked(api.updateProfile).mockImplementation(async (_id, p) => p as AIProfile)
  })

  it('splits the editor into tabs and keeps unused roles behind Show all roles', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(screen.getByRole('tab', { name: 'Models' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel')).toHaveTextContent('Primary')
    expect(screen.queryByText('Reviewer')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Show all roles/ }))
    expect(screen.getByText('Reviewer')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: 'Tools' }))
    expect(screen.getByRole('switch', { name: 'Internet' })).toHaveAttribute('aria-checked', 'false')
  })

  it('saves a profile with no tools without turning any on', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(api.updateProfile).toHaveBeenCalled())
    const saved = vi.mocked(api.updateProfile).mock.calls[0][1]
    expect((saved.tools ?? []).filter((t) => t.policy !== 'deny')).toEqual([])
  })

  it('saves topic controls from the Topics tab (#345)', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Topics' }))
    fireEvent.change(screen.getByLabelText(/^Stays on/), { target: { value: 'Tires and bookings' } })
    fireEvent.change(screen.getByLabelText(/^Never discusses/), { target: { value: 'politics' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(api.updateProfile).toHaveBeenCalled())
    expect(vi.mocked(api.updateProfile).mock.calls[0][1].topics).toEqual({ stays_on: 'Tires and bookings', never_discuss: ['politics'] })
  })

  it('marks a profile as talking with visitors from the Topics tab (#667)', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Topics' }))
    fireEvent.click(screen.getByRole('checkbox', { name: /Talks with visitors/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(api.updateProfile).toHaveBeenCalled())
    expect(vi.mocked(api.updateProfile).mock.calls[0][1].audience).toBe('public')
  })

  it('creates a front door profile from its template (#667)', async () => {
    vi.mocked(api.createProfile).mockImplementation(async (p) => ({ ...p, id: 'door' }) as AIProfile)
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Create profile' }))
    fireEvent.click(screen.getByRole('button', { name: /Front door/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(api.createProfile).toHaveBeenCalled())
    const made = vi.mocked(api.createProfile).mock.calls[0][0]
    expect(made.audience).toBe('public')
    expect(made.tools).toEqual([])
    expect(made.topics?.strictness).toBe('enforce')
  })

  it('creates a legal profile that keeps clients apart (#232)', async () => {
    vi.mocked(api.createProfile).mockImplementation(async (p) => ({ ...p, id: 'legal' }) as AIProfile)
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Create profile' }))
    fireEvent.click(screen.getByRole('button', { name: /Legal work/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(api.createProfile).toHaveBeenCalled())
    const made = vi.mocked(api.createProfile).mock.calls[0][0]
    expect(made.practice).toBe('legal')
    expect(made.orchestration?.memory).toBe('off')
    expect((made.tools ?? []).filter((tool) => tool.tool_id.startsWith('web.') && tool.policy !== 'deny')).toEqual([])
  })

  it('sets the field of work from the Topics tab (#232)', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Topics' }))
    fireEvent.change(screen.getByRole('combobox', { name: /Careful answers for/ }), { target: { value: 'medical' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(api.updateProfile).toHaveBeenCalled())
    expect(vi.mocked(api.updateProfile).mock.calls[0][1].practice).toBe('medical')
  })

  it('says why a save was refused, and keeps the editor open (#897)', async () => {
    const taken = Object.assign(new Error('a profile is already called "General Assistant"; choose another name'), {
      code: 'PROFILE_NAME_TAKEN',
      details: { name: 'General Assistant' },
    })
    vi.mocked(api.updateProfile).mockRejectedValue(taken)
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('A profile is already called General Assistant. Choose another name.')
    expect(screen.getByRole('button', { name: 'Save profile' })).toBeInTheDocument()
  })
})
