import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import { HomePage } from './HomePage'
import { arrangeModules, moveModule } from './homeLayout'

vi.mock('@/lib/api', () => ({
  api: {
    getMe: vi.fn(async () => {
      throw new Error('no /me')
    }),
    getConversations: vi.fn(),
    listAutomations: vi.fn(),
    getSettings: vi.fn(),
    getModels: vi.fn(),
    listKnowledge: vi.fn(),
    getPrivacy: vi.fn(),
  },
}))

function Chat() {
  const location = useLocation()
  return <p>chat: {location.search} {(location.state as { draft?: string } | null)?.draft}</p>
}

function open() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/home']}>
        <Routes>
          <Route path="/home" element={<HomePage />} />
          <Route path="/chat" element={<Chat />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const titles = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)
const card = (name: string) => screen.getByRole('heading', { name }).closest('section')!

describe('HomePage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useUIStore.setState({ homeOrder: [], homeHidden: [] })
    vi.mocked(api.getConversations).mockResolvedValue([
      { id: 'c1', title: 'Older chat', created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z' },
      { id: 'c2', title: 'Q3 churn summary', created_at: '2026-12-02T00:00:00Z', updated_at: '2026-12-20T00:00:00Z' },
      { id: 'c3', title: 'An agent', swarm_role: 'agent:1', created_at: '2026-12-21T00:00:00Z', updated_at: '2026-12-21T00:00:00Z' },
    ] as never)
    vi.mocked(api.listAutomations).mockResolvedValue([
      { id: 'a1', name: 'Weekly digest', enabled: true, consecutive_failures: 0, last_run_at: '2026-12-20T06:00:00Z' },
      { id: 'a2', name: 'Invoice check', enabled: true, consecutive_failures: 2, last_run_at: '2026-12-19T06:00:00Z' },
    ] as never)
    vi.mocked(api.getSettings).mockResolvedValue({ main_model: { model_id: 'q', name: 'Qwen4 35B' } } as never)
    vi.mocked(api.getModels).mockResolvedValue([{ id: 'q', display_name: 'Qwen4 35B', installed: true }] as never)
    vi.mocked(api.listKnowledge).mockResolvedValue([{ id: 'k1', name: 'Contracts', status: 'ready' }] as never)
    vi.mocked(api.getPrivacy).mockResolvedValue({ retention_days: 30, last_30_days: { web_search: 2, web_page: 1 } } as never)
  })

  it('shows each module with what it has', async () => {
    open()
    expect(titles()).toEqual(['Ask', 'Continue', 'Automations', 'Model', 'Knowledge', 'Privacy'])
    // The latest chat first, and no agent's chat.
    const chats = within(card('Continue'))
    expect((await chats.findAllByRole('link')).map((a) => a.firstElementChild?.textContent ?? a.textContent)).toEqual(['Q3 churn summary', 'Older chat', 'All chats'])
    expect(chats.getByRole('link', { name: /Q3 churn summary/ })).toHaveAttribute('href', '/chat?c=c2')
    // What is failing comes first.
    const automations = within(card('Automations'))
    expect((await automations.findAllByRole('link'))[0]).toHaveTextContent('Invoice checkFailed')
    expect(await within(card('Model')).findByText('Qwen4 35B')).toBeInTheDocument()
    expect(await within(card('Knowledge')).findByText('Contracts')).toBeInTheDocument()
    expect(await within(card('Privacy')).findByText('Requests that left this computer in the last 30 days: 3')).toBeInTheDocument()
  })

  it('never shows an empty state for a list that failed to load', async () => {
    vi.mocked(api.getConversations).mockRejectedValue(new Error('offline'))
    open()
    expect(await within(card('Continue')).findByRole('button', { name: 'Try again' })).toBeInTheDocument()
    expect(within(card('Continue')).queryByText('No chats yet.')).not.toBeInTheDocument()
  })

  it('says so when nothing left the computer', async () => {
    vi.mocked(api.getPrivacy).mockResolvedValue({ retention_days: 30, last_30_days: {} } as never)
    open()
    expect(await within(card('Privacy')).findByText('Nothing left this computer in the last 30 days')).toBeInTheDocument()
  })

  it('takes a question to a new chat as its draft', async () => {
    open()
    fireEvent.change(screen.getByRole('textbox', { name: 'Ask Toskar anything…' }), { target: { value: ' Summarize Q3 churn ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Start chat' }))
    expect(await screen.findByText('chat: ?new=1 Summarize Q3 churn')).toBeInTheDocument()
  })

  it('reorders and hides modules, and remembers it', () => {
    open()
    expect(screen.queryByRole('button', { name: 'Move Continue up' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Edit layout' }))
    expect(screen.getByRole('button', { name: 'Move Ask up' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Move Privacy down' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Move Model up' }))
    fireEvent.click(screen.getByRole('button', { name: 'Hide Knowledge' }))
    expect(titles()).toEqual(['Ask', 'Continue', 'Model', 'Automations', 'Privacy', 'Hidden'])
    expect(useUIStore.getState().homeOrder).toEqual(['ask', 'continue', 'model', 'automations', 'privacy'])
    expect(useUIStore.getState().homeHidden).toEqual(['knowledge'])
    fireEvent.click(screen.getByRole('button', { name: 'Show Knowledge' }))
    expect(titles()).toEqual(['Ask', 'Continue', 'Model', 'Automations', 'Privacy', 'Knowledge'])
    fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(screen.queryByRole('button', { name: 'Hide Ask' })).not.toBeInTheDocument()
  })
})

describe('homeLayout', () => {
  it('puts a module the device has not placed after the placed ones', () => {
    expect(arrangeModules(['ask', 'continue', 'model'], ['model', 'ask'], [])).toEqual({ shown: ['model', 'ask', 'continue'], hiddenIds: [] })
  })

  it('leaves out a module the person may no longer see', () => {
    expect(arrangeModules(['ask', 'continue'], ['model', 'continue', 'ask'], ['privacy', 'ask'])).toEqual({ shown: ['continue'], hiddenIds: ['ask'] })
  })

  it('moves a module one step and stops at the ends', () => {
    expect(moveModule(['ask', 'continue', 'model'], 'model', -1)).toEqual(['ask', 'model', 'continue'])
    expect(moveModule(['ask', 'continue'], 'ask', -1)).toEqual(['ask', 'continue'])
    expect(moveModule(['ask', 'continue'], 'continue', 1)).toEqual(['ask', 'continue'])
  })
})
