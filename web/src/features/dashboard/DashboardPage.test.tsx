import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { Dashboard, DashboardDay } from '@/types/api'
import { DashboardPage } from './DashboardPage'
import { axisSteps, comparison, dayDate, formatWords, privateShare, waitComparison } from './dashboardFormat'

vi.mock('@/lib/api', () => ({
  api: {
    getDashboard: vi.fn(),
    getNodes: vi.fn(),
    listRunningModels: vi.fn(async () => []),
    getLiveFigures: vi.fn(async () => []),
    getGPUSetup: vi.fn(async () => ({ problems: [] })),
  },
}))

const day = (n: number, chat: number, apps = 0): DashboardDay => ({
  day: `2026-12-0${n}`, chat, apps, automations: 0, portals: 0, completion_tokens: chat * 100, tok_per_sec: 40, first_token_ms: 500,
})

const month: Dashboard = {
  range: '30d', from: '2026-12-01', to: '2026-12-02',
  totals: { requests: 200, failed: 10, online: 21, external: 1, completion_tokens: 40_000, tok_per_sec: 50, first_token_ms: 600 },
  before: { requests: 100, failed: 5, online: 0, external: 0, completion_tokens: 20_000, tok_per_sec: 40, first_token_ms: 800 },
  days: [day(1, 80, 20), day(2, 100)],
  models: [{ id: 'qwen', name: 'Qwen 4', requests: 180, completion_tokens: 40_000, tok_per_sec: 50 }],
  apps: [{ id: 'k1', name: 'VS Code', requests: 15 }, { id: 'k2', requests: 5 }],
  automations: { runs: 40, failed: 1, next: [{ id: 'a1', name: 'Morning news', next_run_at: '2026-12-03T17:00:00Z' }], failing: [] },
}

function open(data: Dashboard = month, path = '/dashboard') {
  vi.mocked(api.getDashboard).mockResolvedValue(data)
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[path]}>
        <DashboardPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const card = async (name: string) => (await screen.findByRole('heading', { name })).closest('section')!

describe('DashboardPage (#344)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getNodes).mockResolvedValue([
      { id: 'n1', name: 'Office', os: 'linux', arch: 'amd64', status: 'online', is_local: true, paired: false },
      { id: 'n2', name: 'Workshop', os: 'windows', arch: 'amd64', status: 'offline', is_local: false, paired: true, wake: { enabled: true, known: true } },
      { id: 'n3', name: 'A stranger', os: 'linux', arch: 'amd64', status: 'online', is_local: false, paired: false },
    ] as never)
  })

  it('shows the last 30 days beside the 30 before them', async () => {
    open()
    const answered = await card('Questions answered')
    expect(api.getDashboard).toHaveBeenCalledWith('30d')
    expect(answered).toHaveTextContent('190')
    expect(answered).toHaveTextContent('+100% from the 30 days before')
    expect(await card('First word after')).toHaveTextContent('−200 ms from the 30 days before')
    expect(await card('Words written (about)')).toHaveTextContent('30K')
    expect(screen.getByText('Everything is working.')).toBeInTheDocument()
  })

  it('says what stayed on the computers and what did not', async () => {
    open()
    const kept = await card('Kept private')
    // 179 of 200 is 89.5%, which never rounds up.
    expect(within(kept).getByRole('img', { name: '89% stayed on your computers' })).toBeInTheDocument()
    expect(kept).toHaveTextContent('20 used the web or a connected service.')
    expect(kept).toHaveTextContent('1 was answered by a server outside Toskar')
  })

  it('gives the chart as a table, with only the sources that asked', async () => {
    open()
    const table = within(await card('Questions each day')).getByRole('table')
    expect(within(table).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Day', 'Chat', 'Other apps'])
    expect(within(table).getAllByRole('row')[1]).toHaveTextContent('Dec 18020')
  })

  it('asks for another range', async () => {
    open()
    await card('Kept private')
    fireEvent.click(screen.getByRole('button', { name: '7 days' }))
    await waitFor(() => expect(api.getDashboard).toHaveBeenCalledWith('7d'))
    expect(screen.getByRole('button', { name: '7 days' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('links a failing automation to where it is fixed', async () => {
    open({ ...month, automations: { ...month.automations, failing: [{ id: 'a3', name: 'Weekly report', error: 'No folder.' }] } })
    expect(await screen.findByText('1 thing needs a look')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Fix it: The automation “Weekly report” didn\'t finish.' })).toHaveAttribute('href', '/automations?id=a3')
    expect(screen.queryByText('Everything is working.')).not.toBeInTheDocument()
    expect(await card('Automations')).toHaveTextContent("Didn't finish: No folder.")
  })

  it('lists this and paired computers, and says a sleeping one wakes', async () => {
    open()
    const computers = await card('Your computers')
    expect(await within(computers).findByText('Office')).toBeInTheDocument()
    expect(computers).toHaveTextContent("Toskar wakes it when it's needed")
    expect(computers).not.toHaveTextContent('A stranger')
  })

  it('reads well before anyone has asked anything', async () => {
    const none = { requests: 0, failed: 0, online: 0, external: 0, completion_tokens: 0 }
    open({ ...month, totals: none, before: undefined, days: [day(1, 0)], models: [], apps: [], automations: { runs: 0, failed: 0, next: [], failing: [] } })
    expect(await card('Questions each day')).toHaveTextContent('No questions yet.')
    expect(await card('Kept private')).not.toHaveTextContent('%')
    expect(await card('Speed')).toHaveTextContent('—')
    expect(screen.getByRole('link', { name: 'Connect an app' })).toHaveAttribute('href', '/settings/apps')
  })

  it('presents over the whole window until Escape', async () => {
    open()
    fireEvent.click(await screen.findByRole('button', { name: 'Present' }))
    const wall = screen.getByRole('dialog', { name: 'Dashboard' })
    expect(within(wall).getByRole('button', { name: 'Stop presenting' })).toBeInTheDocument()
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })
})

describe('dashboard figures', () => {
  it('puts whole numbers on the axis, up to the highest day', () => {
    expect(axisSteps(0)).toEqual([0, 1])
    expect(axisSteps(3)).toEqual([0, 1, 2, 3])
    expect(axisSteps(270)).toEqual([0, 100, 200, 300])
    expect(axisSteps(41)).toEqual([0, 20, 40, 60])
  })

  it('reads a day as that day, whatever the time zone', () => {
    expect(dayDate('2026-12-01').getDate()).toBe(1)
  })

  it('never says 100% private when something went online', () => {
    const totals = { requests: 1000, failed: 0, online: 1, external: 0, completion_tokens: 0 }
    expect(privateShare(totals)).toBe(0.99)
    expect(privateShare({ ...totals, online: 0 })).toBe(1)
  })

  it('stands today beside yesterday, since today is not over', () => {
    expect(comparison('today', 3, 40, String)).toBe('Yesterday: 40')
    expect(comparison('7d', 30, 40, String)).toBe('-25% from the 7 days before')
    expect(comparison('7d', 30, undefined, String)).toBe('')
    expect(waitComparison('7d', 1500, 500)).toBe('+1.0 s from the 7 days before')
  })

  it('counts words from tokens', () => {
    expect(formatWords(1000)).toBe('750')
    expect(formatWords(2_000_000)).toBe('1.5M')
  })
})
