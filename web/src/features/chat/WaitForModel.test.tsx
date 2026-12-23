import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { api, streamChat } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { AIProfile, Conversation, YggdrasilEvent } from '@/types/api'
import { stillMascot } from '@/test/stillMascot'
import { ChatPage } from './ChatPage'

// Keeping a chat to its model: the choice in the chat's options, what is
// sent with it, and what the page says while the turn waits.
const listeners: ((event: YggdrasilEvent) => void)[] = []
vi.mock('@/lib/events', () => ({
  KNOWN_EVENT_TYPES: [],
  subscribeEvents: ({ onEvent }: { onEvent: (event: YggdrasilEvent) => void }) => {
    listeners.push(onEvent)
    return () => listeners.splice(listeners.indexOf(onEvent), 1)
  },
}))

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    streamChat: vi.fn(async () => undefined),
    api: {
      ...actual.api,
      getConversations: vi.fn(),
      getProfiles: vi.fn(async () => []),
      listProjects: vi.fn(async () => []),
      getMessages: vi.fn(async () => []),
      getModels: vi.fn(async () => [{ id: 'm1', display_name: 'Model one', installed: true }]),
      getNodes: vi.fn(async () => []),
    },
  }
})

const now = new Date().toISOString()
const chat = (model_id: string): Conversation => ({ id: 'c1', title: 'A chat', profile_id: 'p1', model_id, created_at: now, updated_at: now })

function emit(payload: Record<string, unknown>) {
  act(() => {
    for (const l of [...listeners]) l({ id: 'e', type: 'chat.waiting_for_model', timestamp: now, payload: { conversation_id: 'c1', ...payload } })
  })
}

async function openChat() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/chat?c=c1']}>
        <ChatPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  const box = await screen.findByRole('textbox', { name: 'Message' }, { timeout: 4000 })
  fireEvent.click(screen.getByRole('button', { name: /Chat options/ }))
  return box
}

async function send(box: HTMLElement) {
  fireEvent.change(box, { target: { value: 'Hello' } })
  fireEvent.submit(box.closest('form')!)
  await waitFor(() => expect(streamChat).toHaveBeenCalledTimes(1))
  return vi.mocked(streamChat).mock.calls[0][0].body
}

describe('Wait for this model', () => {
  beforeEach(() => {
    localStorage.clear()
    useUIStore.getState().resetToDefaults()
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 404 })))
    stillMascot()
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    vi.mocked(api.getConversations).mockResolvedValue([chat('m1')])
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('is sent once chosen, remembered, and says what it waits for', async () => {
    vi.mocked(streamChat).mockImplementationOnce(() => new Promise(() => undefined))
    const box = await openChat()
    const wait = await screen.findByRole('checkbox', { name: 'Wait for this model' })
    expect(wait).not.toBeChecked()
    fireEvent.click(wait)
    expect(wait).toBeChecked()
    expect(localStorage.getItem('toskar.chat.wait_for_model')).toBe('on')
    expect(await send(box)).toMatchObject({ model_id: 'm1', wait_for_model: true })
    emit({ state: 'waiting', model_name: 'Model one', behind: ['Model two'] })
    expect((await screen.findAllByText('Waiting for Model two to finish so Model one can answer…')).length).toBeGreaterThan(0)
    emit({ state: 'waiting', model_name: 'Model one', behind: [] })
    expect((await screen.findAllByText('Waiting for room to run Model one…')).length).toBeGreaterThan(0)
  })

  it('is off unless chosen', async () => {
    expect((await send(await openChat())).wait_for_model).toBeUndefined()
  })

  it('has nothing to wait for on Auto', async () => {
    localStorage.setItem('toskar.chat.wait_for_model', 'on')
    vi.mocked(api.getConversations).mockResolvedValue([chat('auto')])
    const box = await openChat()
    expect(screen.queryByRole('checkbox', { name: 'Wait for this model' })).toBeNull()
    expect((await send(box)).wait_for_model).toBeUndefined()
  })

  it('shows a profile that always waits', async () => {
    vi.mocked(api.getProfiles).mockResolvedValue([{ id: 'p1', name: 'Patient', roles: [], orchestration: { fallback: 'wait' } } as unknown as AIProfile])
    await openChat()
    const wait = await screen.findByRole('checkbox', { name: 'Wait for this model' })
    await waitFor(() => expect(wait).toBeChecked())
    expect(wait).toBeDisabled()
  })
})
