import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { api } from '@/lib/api'
import type { AIProfile, KnowledgeSource } from '@/types/api'
import { KnowledgePage } from './KnowledgePage'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      listKnowledge: vi.fn(),
      getProfiles: vi.fn(),
      getSettings: vi.fn(),
      getModels: vi.fn(),
      updateProfile: vi.fn(),
      createKnowledge: vi.fn(),
      getToolAccess: vi.fn(),
      setToolAccess: vi.fn(),
      listPeople: vi.fn(),
      dataMeanings: vi.fn(),
      putDataMeaning: vi.fn(),
      deleteDataMeaning: vi.fn(),
      dataMeaningVersions: vi.fn(),
    },
  }
})

const general: AIProfile = {
  id: 'general-assistant',
  name: 'General',
  purpose: 'general',
  orchestrator_id: 'simple',
  roles: [],
  node_policy: { mode: 'automatic' },
  knowledge_sources: ['ks-used'],
}
const research: AIProfile = { ...general, id: 'research', name: 'Research', knowledge_sources: [] }

const source = (id: string, name: string): KnowledgeSource =>
  ({ id, name, kind: 'path', path: `~/${name}`, status: 'ready', chunk_count: 3 }) as KnowledgeSource

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <KnowledgePage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('KnowledgePage', () => {
  beforeEach(() => {
    vi.mocked(api.listKnowledge).mockResolvedValue([source('ks-used', 'Price list'), source('ks-new', 'Returns policy')])
    vi.mocked(api.getProfiles).mockResolvedValue([general, research])
    vi.mocked(api.getSettings).mockResolvedValue({} as never)
    vi.mocked(api.getModels).mockResolvedValue([])
    vi.mocked(api.updateProfile).mockImplementation(async (_id, p) => p as AIProfile)
    vi.mocked(api.createKnowledge).mockResolvedValue(source('ks-made', 'Notes'))
  })

  it('says which profiles use a source, and offers to use one nothing uses', async () => {
    renderPage()
    expect(await screen.findByText('Used in chats with General')).toBeInTheDocument()
    expect(screen.getByText(/No profile uses this yet/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Use with General' }))
    await waitFor(() =>
      expect(api.updateProfile).toHaveBeenCalledWith('general-assistant', expect.objectContaining({ knowledge_sources: ['ks-used', 'ks-new'] })),
    )
  })

  it('adds a new source to the chosen profiles when it connects', async () => {
    renderPage()
    const general = await screen.findByRole('checkbox', { name: 'General' })
    expect(general).toBeChecked()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Research' }))
    fireEvent.change(screen.getByPlaceholderText('~/Documents/inventory.csv'), { target: { value: '~/Notes' } })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(api.updateProfile).toHaveBeenCalledTimes(2))
    expect(api.updateProfile).toHaveBeenCalledWith('general-assistant', expect.objectContaining({ knowledge_sources: ['ks-used', 'ks-made'] }))
    expect(api.updateProfile).toHaveBeenCalledWith('research', expect.objectContaining({ knowledge_sources: ['ks-made'] }))
  })

  it('explains knowledge and offers examples when nothing is connected', async () => {
    vi.mocked(api.listKnowledge).mockResolvedValue([])
    renderPage()
    expect(await screen.findByRole('heading', { name: 'How knowledge works' })).toBeInTheDocument()
    expect(screen.getByText(/such as General/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /A database/ }))
    expect(screen.getByRole('button', { name: 'Database' })).toHaveAttribute('aria-pressed', 'true')
  })
})

describe('KnowledgePage QA regressions', () => {
  beforeEach(() => {
    vi.mocked(api.listKnowledge).mockResolvedValue([])
    vi.mocked(api.getProfiles).mockResolvedValue([general])
    vi.mocked(api.getSettings).mockResolvedValue({} as never)
    vi.mocked(api.getModels).mockResolvedValue([])
    vi.mocked(api.createKnowledge).mockClear().mockResolvedValue(source('ks-made', 'Notes'))
  })

  // Regression: toskar-core#1270
  it('Enter in the path field connects the folder', async () => {
    renderPage()
    const path = await screen.findByPlaceholderText('~/Documents/inventory.csv')
    fireEvent.change(path, { target: { value: '~/Notes' } })
    // As a browser does: Enter submits the field's form.
    fireEvent.keyDown(path, { key: 'Enter', code: 'Enter' })
    const form = (path as HTMLInputElement).form
    if (form) fireEvent.submit(form)
    await waitFor(() => expect(api.createKnowledge).toHaveBeenCalled())
  })

  it('shows, corrects and forgets the words a spreadsheet source knows', async () => {
    const orders = { ...source('ks-orders', 'orders.csv'), path: '~/orders.csv' }
    vi.mocked(api.listKnowledge).mockResolvedValue([orders, source('ks-used', 'Price list')])
    const active = { id: 'm1', source_id: 'ks-orders', term: 'active', meaning: 'status = 3', created_at: '2026-12-13T00:00:00Z' }
    vi.mocked(api.dataMeanings).mockResolvedValue([active])
    vi.mocked(api.putDataMeaning).mockResolvedValue({ ...active, meaning: 'status IN (3, 4)' })
    vi.mocked(api.deleteDataMeaning).mockResolvedValue(null)
    renderPage()
    // Only the spreadsheet offers its words.
    const buttons = await screen.findAllByRole('button', { name: 'Words it knows' })
    expect(buttons).toHaveLength(1)
    fireEvent.click(buttons[0])
    expect(await screen.findByText('active')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Edit what active means' }))
    fireEvent.change(screen.getByLabelText('What it means'), { target: { value: 'status IN (3, 4)' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.putDataMeaning).toHaveBeenCalledWith('ks-orders', { term: 'active', meaning: 'status IN (3, 4)' }))
    // An earlier meaning can be used again (#1587).
    vi.mocked(api.dataMeaningVersions).mockResolvedValue([{ id: 'v1', term: 'active', meaning: 'status = 2', changed_at: '2026-12-12T00:00:00Z' }])
    fireEvent.click(await screen.findByRole('button', { name: 'Earlier meanings of active' }))
    expect(await screen.findByText('status = 2')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Use this meaning of active again' }))
    await waitFor(() => expect(api.putDataMeaning).toHaveBeenCalledWith('ks-orders', { term: 'active', meaning: 'status = 2' }))
    expect(api.dataMeaningVersions).toHaveBeenCalledWith('ks-orders', 'active')
    fireEvent.click(await screen.findByRole('button', { name: 'Forget what active means' }))
    await waitFor(() => expect(api.deleteDataMeaning).toHaveBeenCalledWith('ks-orders', 'm1'))
  })

  it('limits a source to Admins (#1364)', async () => {
    vi.mocked(api.listKnowledge).mockResolvedValue([source('ks-pay', 'Payroll')])
    vi.mocked(api.getToolAccess).mockResolvedValue({})
    vi.mocked(api.listPeople).mockResolvedValue([])
    vi.mocked(api.setToolAccess).mockResolvedValue({ sources: { 'knowledge:ks-pay': { who: 'admins' } } })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Who can use it' }))
    fireEvent.change(await screen.findByRole('combobox', { name: 'Who can use Payroll' }), { target: { value: 'admins' } })
    await waitFor(() => expect(api.setToolAccess).toHaveBeenCalledWith('knowledge:ks-pay', { who: 'admins' }))
    expect(screen.getByText(/can't see this source/)).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Who can use it ✓' })).toBeInTheDocument()
  })
})
