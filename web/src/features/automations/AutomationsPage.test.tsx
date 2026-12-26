import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { api } from '@/lib/api'
import type { Automation, AutomationDetail } from '@/types/api'
import { AutomationsPage } from './AutomationsPage'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      listAutomations: vi.fn(),
      getAutomation: vi.fn(),
      getProfiles: vi.fn(),
      listTools: vi.fn(),
      getModels: vi.fn(),
      createAutomation: vi.fn(),
      updateAutomation: vi.fn(),
      pauseAutomation: vi.fn(),
      resumeAutomation: vi.fn(),
      deleteAutomation: vi.fn(),
      runAutomation: vi.fn(),
      listAutomationRuns: vi.fn(),
      clearAutomationRuns: vi.fn(),
      deleteAutomationRun: vi.fn(),
      parseAutomation: vi.fn(),
      continueAutomationRun: vi.fn(),
      listDevices: vi.fn(),
      getAnimalAlerts: vi.fn(async () => ({ cameras: [], animals: [], default: [] })),
    },
  }
})

const saved: Automation = {
  id: 'auto-1',
  name: 'Price below $500',
  enabled: true,
  schedule: { kind: 'daily', time_zone: 'UTC', hour: 8, minute: 0 },
  prompt: 'Check the price',
  profile_id: 'general-assistant',
  tools: [],
  notification: { mode: 'condition', condition: { kind: 'threshold', op: 'below', value: 500 } },
  created_at: '2026-09-28T15:00:00Z',
  updated_at: '2026-09-28T15:00:00Z',
  next_run_at: '2026-09-29T08:00:00Z',
  last_run_at: '2026-09-28T08:05:00Z',
  consecutive_failures: 0,
  last_status: 'succeeded',
  last_result: 'price is $420',
}

const detail: AutomationDetail = {
  ...saved,
  history: [
    {
      id: 'run-1',
      automation_id: 'auto-1',
      occurrence_at: '2026-09-28T08:00:00Z',
      status: 'succeeded',
      started_at: '2026-09-28T08:00:05Z',
      finished_at: '2026-09-28T08:05:00Z',
      result: 'price is $420',
      notification_sent: true,
      model_id: 'model-a',
      node_id: 'this-computer',
      attempt: 1,
    },
  ],
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <AutomationsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AutomationsPage', () => {
  beforeEach(() => {
    vi.mocked(api.listAutomations).mockResolvedValue([saved])
    vi.mocked(api.getAutomation).mockResolvedValue(detail)
    vi.mocked(api.getProfiles).mockResolvedValue([
      { id: 'general-assistant', name: 'General', purpose: 'general', orchestrator_id: 'simple', roles: [], node_policy: { mode: 'automatic' } },
    ])
    vi.mocked(api.getModels).mockResolvedValue([
      {
        id: 'gemma-4-e4b',
        display_name: 'Gemma 4 E4B',
        capabilities: { tool_calling: true, vision: false, coding: true },
        installed: true,
      },
    ])
    vi.mocked(api.listTools).mockResolvedValue([
      {
        id: 'internet.search',
        name: 'Web Search',
        description: 'Search the public internet.',
        capability: 'internet',
        source: 'builtin',
        schema: '{}',
        default_policy: 'allow',
        risk: 'read',
        enabled: true,
        profiles: [],
      },
    ])
    vi.mocked(api.pauseAutomation).mockResolvedValue({ ...saved, enabled: false })
    vi.mocked(api.createAutomation).mockResolvedValue({ ...saved, id: 'auto-2' })
    vi.mocked(api.listDevices).mockResolvedValue([])
    // The computer reads requests (#204); its cases are in request_test.go.
    vi.mocked(api.parseAutomation).mockResolvedValue({
      name: 'Price below $500',
      prompt: 'Check this product. Report the current price.',
      schedule: { kind: 'daily', time_zone: 'America/Los_Angeles', hour: 8, minute: 0 },
      notification: { mode: 'condition', condition: { kind: 'threshold', op: 'below', value: 500, currency: 'USD' } },
      notes: [],
    })
  })

  it('continues a run in chat', async () => {
    vi.mocked(api.continueAutomationRun).mockResolvedValue({ conversation_id: 'conv-9' })
    function ChatSpy() {
      return <p>chat {new URLSearchParams(useLocation().search).get('c')}</p>
    }
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={['/automations']}>
          <Routes>
            <Route path="/automations" element={<AutomationsPage />} />
            <Route path="/chat" element={<ChatSpy />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    // The first page a test file renders is cold: on a busy runner it has
    // taken over a second, past findBy's default wait.
    const cold = { timeout: 5000 }
    fireEvent.click(await screen.findByRole('button', { name: /Price below \$500/ }, cold))
    fireEvent.click(await screen.findByRole('button', { name: 'Continue in chat' }, cold))
    expect(await screen.findByText('chat conv-9', {}, cold)).toBeInTheDocument()
    expect(api.continueAutomationRun).toHaveBeenCalledWith('auto-1', 'run-1')
  })

  it('shows the latest result and runs the history actions', async () => {
    renderPage()
    expect(await screen.findByRole('button', { name: /Price below \$500/ })).toBeInTheDocument()
    expect(screen.getByText('price is $420')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Price below \$500/ }))
    expect(await screen.findByText('History')).toBeInTheDocument()
    expect(screen.getByText('Notified')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
    await waitFor(() => expect(api.pauseAutomation).toHaveBeenCalledWith('auto-1'))
  })

  // #1335: history clears without deleting the automation; pictures only when asked.
  it('clears the history, with the camera pictures when asked, and removes one run', async () => {
    vi.mocked(api.getAutomation).mockResolvedValue({ ...detail, cameras: [{ device: 'cam-1' }] } as AutomationDetail)
    vi.mocked(api.clearAutomationRuns).mockResolvedValue({ runs: 1, files: 2 })
    vi.mocked(api.deleteAutomationRun).mockResolvedValue(undefined)
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: /Price below \$500/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Clear history' }))
    const confirm = screen.getByRole('group', { name: 'Clear history' })
    expect(confirm).toHaveTextContent('Runs still going stay')
    fireEvent.click(screen.getByRole('checkbox', { name: 'Also delete the pictures its cameras took' }))
    fireEvent.click(screen.getAllByRole('button', { name: 'Clear history' }).find((b) => confirm.contains(b))!)
    await waitFor(() => expect(api.clearAutomationRuns).toHaveBeenCalledWith('auto-1', true))
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Clear history' })).not.toBeInTheDocument())
    expect(api.deleteAutomation).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Remove this run' }))
    await waitFor(() => expect(api.deleteAutomationRun).toHaveBeenCalledWith('auto-1', 'run-1'))
  })

  it('loads older runs a page at a time', async () => {
    vi.mocked(api.getAutomation).mockResolvedValue({ ...detail, history_more: true })
    vi.mocked(api.listAutomationRuns).mockResolvedValue({
      runs: [{ ...detail.history[0], id: 'run-0', occurrence_at: '2026-09-27T08:00:00Z', result: 'price is $510', notification_sent: false }],
      more: false,
    })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: /Price below \$500/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Show older runs' }))
    await waitFor(() => expect(api.listAutomationRuns).toHaveBeenCalledWith('auto-1', 'run-1'))
    expect(await screen.findByText('price is $510')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show older runs' })).not.toBeInTheDocument()
  })

  it('explains automations and starts one from a template when there are none', async () => {
    vi.mocked(api.listAutomations).mockResolvedValue([])
    renderPage()
    expect(await screen.findByRole('heading', { name: /Put Toskar to work/ })).toBeInTheDocument()
    expect(screen.getByText('Say when')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Price watch/ }))
    // The template asks for its few fields, then fills in the details without reading a request.
    const fill = await screen.findByRole('button', { name: 'Fill in the details' })
    expect(fill).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Link'), { target: { value: 'shop.example.com/laptop' } })
    fireEvent.change(screen.getByLabelText('Notify below'), { target: { value: '1,299.99' } })
    fireEvent.click(fill)
    expect(await screen.findByDisplayValue('Price watch: shop.example.com')).toBeInTheDocument()
    expect(screen.getByDisplayValue('Check the current price of the product at https://shop.example.com/laptop.')).toBeInTheDocument()
    expect(screen.getByText(/Notify when the price is below \$1,299\.99/, { selector: 'dd' })).toBeInTheDocument()
    expect(api.parseAutomation).not.toHaveBeenCalled()
  })

  it('describes a template in words instead, from its example', async () => {
    vi.mocked(api.listAutomations).mockResolvedValue([])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: /Folder summary/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Describe it in your own words instead' }))
    expect(screen.getByRole('textbox', { name: 'Describe what you want' })).toHaveValue(
      'Every day at 6:00 PM, summarize what is in this folder and notify me only when it changes.',
    )
  })

  it('shows how automations work on request when there are some', async () => {
    renderPage()
    const toggle = await screen.findByRole('button', { name: 'How it works' })
    expect(screen.queryByText('Say when')).not.toBeInTheDocument()
    fireEvent.click(toggle)
    expect(screen.getByText('Say when')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Hide how it works' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('runs when a page changes, checked every hour to start', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'page' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Link' }), { target: { value: 'https://example.com/careers' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Name/ }), { target: { value: 'Careers' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Task/ }), { target: { value: "Say what's new." } })
    expect(screen.getByText(/When example\.com changes · checked: Every hour/, { selector: 'dd' })).toBeInTheDocument()
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toEqual({ kind: 'page', url: 'https://example.com/careers' })
    expect(body.schedule).toMatchObject({ kind: 'interval', every_seconds: 3600 })
  })

  it('fills a folder summary from its template, watching the folder', async () => {
    vi.mocked(api.listAutomations).mockResolvedValue([])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: /Folder summary/ }))
    fireEvent.change(await screen.findByLabelText('Folder'), { target: { value: '~/Documents/Invoices' } })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByRole('combobox', { name: 'Runs' })).toHaveValue('folder')
    expect(screen.getByText(/When Invoices changes · checked: Every day at 6:00\sPM/, { selector: 'dd' })).toBeInTheDocument()
  })

  it('runs from a webhook only when called', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'webhook' } })
    expect(screen.queryByRole('combobox', { name: 'Repeats' })).not.toBeInTheDocument()
    fireEvent.change(screen.getByRole('textbox', { name: /Name/ }), { target: { value: 'New order' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Task/ }), { target: { value: 'Say who ordered what.' } })
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toEqual({ kind: 'webhook' })
    expect(body.schedule).toMatchObject({ kind: 'manual' })
  })

  it('runs after another automation, with its name in the summary', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'after' } })
    expect(screen.getByRole('combobox', { name: 'Automation' })).toHaveValue('auto-1')
    fireEvent.change(screen.getByRole('combobox', { name: 'When' }), { target: { value: 'notified' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Name/ }), { target: { value: 'Buy it' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Task/ }), { target: { value: 'Draft a purchase note.' } })
    expect(screen.getByText('After Price below $500 notifies', { selector: 'dd' })).toBeInTheDocument()
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toEqual({ kind: 'after', automation_id: 'auto-1', when: 'notified' })
    expect(body.schedule).toMatchObject({ kind: 'manual' })
  })

  it('also saves results to a folder when asked', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Also save each result as a file' }))
    fireEvent.change(screen.getByRole('textbox', { name: /^Folder/ }), { target: { value: '~/Documents/Toskar/News' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Name/ }), { target: { value: 'News' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Task/ }), { target: { value: 'Summarize the news.' } })
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls[0][0].save_folder).toBe('~/Documents/Toskar/News')
  })

  it('saves a schedule on several days at several times', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Repeats' }), { target: { value: 'weekly' } })
    // Monday is on; add Wednesday and Friday, and an evening time.
    fireEvent.click(screen.getByRole('button', { name: 'Wednesday' }))
    fireEvent.click(screen.getByRole('button', { name: 'Friday' }))
    expect(screen.getByRole('button', { name: 'Friday' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByRole('button', { name: 'Add a time' }))
    const times = screen.getAllByLabelText('Time')
    fireEvent.change(times[1], { target: { value: '17:30' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Name/ }), { target: { value: 'Standup notes' } })
    fireEvent.change(screen.getByRole('textbox', { name: /Task/ }), { target: { value: 'Summarize the team channel.' } })
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.schedule).toMatchObject({ kind: 'weekly', weekdays: [1, 3, 5], times: [{ hour: 8, minute: 0 }, { hour: 17, minute: 30 }] })
  })

  it('fills a structured task from a description and saves it', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    expect(api.parseAutomation).toHaveBeenCalledWith(
      'Every morning at 8:00 AM, check this product and tell me if the price is below $500.',
      expect.any(String),
      'en',
    )
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.schedule).toMatchObject({ kind: 'daily', hour: 8, minute: 0 })
    expect(body.notification).toEqual({ mode: 'condition', condition: { kind: 'threshold', op: 'below', value: 500, currency: 'USD' } })
    // The computer adds the price instruction when it runs; the page sends the task (#204).
    expect(body.prompt).not.toContain('{"price"')
    expect(body.profile_id).toBe('general-assistant')
    expect(body.model_id).toBe('gemma-4-e4b')
    // Results follow the assistant language unless the automation says otherwise (§22).
    expect(body.response_language).toBe('account')
  })

  it('saves the language results are written in', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    expect(await screen.findByRole('option', { name: 'Gemma 4 E4B' })).toBeInTheDocument()
    const language = screen.getByRole('combobox', { name: 'Results in' })
    expect([...language.querySelectorAll('option')].slice(0, 3).map((o) => o.textContent)).toEqual([
      'Same as the assistant language',
      'Same as the App language',
      'The language of the request',
    ])
    fireEvent.change(language, { target: { value: 'de' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls[0][0].response_language).toBe('de')
  })

  it('runs when a device changes, and looks at cameras (#586, #667)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'homeassistant', device: 'camera.porch', name: 'Porch', kind: 'camera', state: 'idle' },
      { connector: 'homeassistant', device: 'binary_sensor.porch_visitor', name: 'Porch Visitor', kind: 'sensor', state: 'off' },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'device' } })
    // The picker shows names, grouped by kind; the camera isn't a trigger.
    const device = screen.getByRole('combobox', { name: 'Device' })
    expect([...device.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['Porch Visitor'])
    fireEvent.change(screen.getByRole('combobox', { name: 'Changes to' }), { target: { value: 'on' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Then wait' }), { target: { value: '300' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Porch' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toEqual({ kind: 'device', connector: 'homeassistant', device: 'binary_sensor.porch_visitor', to: 'on', cooldown_seconds: 300 })
    expect(body.schedule.kind).toBe('manual')
    expect(body.cameras).toEqual([{ connector: 'homeassistant', device: 'camera.porch' }])
  })

  it('starts when something plays in Jellyfin, unless told otherwise (#1309)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'seerr', device: 'seerr/request', name: 'Seerr new request', kind: 'sensor', state: 'off' },
      { connector: 'jellyfin', device: 'jellyfin/playing/tv-1', name: 'Jellyfin on Living Room TV', kind: 'sensor', state: 'off' },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'device' } })
    // A request only happens; what plays has a state.
    expect(screen.queryByRole('combobox', { name: 'Changes to' })).not.toBeInTheDocument()
    const device = screen.getByRole('combobox', { name: 'Device' })
    fireEvent.change(device, { target: { value: 'jellyfin/playing/tv-1' } })
    expect(screen.getByRole('combobox', { name: 'Changes to' })).toHaveValue('on')
    fireEvent.change(device, { target: { value: 'seerr/request' } })
    expect(screen.queryByRole('combobox', { name: 'Changes to' })).not.toBeInTheDocument()
    fireEvent.change(device, { target: { value: 'jellyfin/playing/tv-1' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Changes to' }), { target: { value: 'paused' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls[0][0].trigger).toMatchObject({ kind: 'device', connector: 'jellyfin', device: 'jellyfin/playing/tv-1', to: 'paused' })
  })

  it("starts when a plugin says something happened, with what the event asks for (#587)", async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'plugin', device: 'weather/rain.started', name: 'Weather: rain.started', kind: 'event', state: '', description: 'It starts to rain.', input_schema: { properties: { city: { type: 'string', title: 'City' } }, required: ['city'] } },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'device' } })
    expect(screen.getByText('It starts to rain.')).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Changes to' })).not.toBeInTheDocument()
    fireEvent.change(screen.getByRole('textbox', { name: 'City' }), { target: { value: 'Oslo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls[0][0].trigger).toMatchObject({ kind: 'device', connector: 'plugin', device: 'weather/rain.started', arguments: { city: 'Oslo' } })
  })

  it('greets a person at the door through a Reolink doorbell, with quiet hours (#667)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'reolink', device: 'camera', name: 'Front Door', kind: 'camera', state: 'on' },
      { connector: 'reolink', device: 'person', name: 'Front Door person', kind: 'sensor', state: 'off' },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'device' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Changes to' }), { target: { value: 'on' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Front Door' }))
    expect(screen.queryByRole('checkbox', { name: /quiet hours/i })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Say the answer at the door' }))
    fireEvent.click(screen.getByRole('checkbox', { name: /quiet hours/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toMatchObject({ kind: 'device', connector: 'reolink', device: 'person', to: 'on' })
    expect(body.cameras).toEqual([{ connector: 'reolink', device: 'camera' }])
    expect(body.say).toEqual({ connector: 'reolink', device: 'camera', quiet_from: '22:00', quiet_to: '07:00' })
  })

  it('speaks through the camera it looks at on a hub with two, or the one chosen (#1333)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'reolink', device: 'camera@4', name: 'Driveway 360', kind: 'camera', state: 'on' },
      { connector: 'reolink', device: 'camera', name: 'Front Door', kind: 'camera', state: 'on' },
      { connector: 'reolink', device: 'person@4', name: 'Driveway 360 person', kind: 'sensor', state: 'off' },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Runs' }), { target: { value: 'device' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Driveway 360' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Say the answer at the door' }))
    const through = screen.getByRole('combobox', { name: 'Speak through' })
    expect(through).toHaveValue('camera@4')
    fireEvent.change(through, { target: { value: 'camera' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.cameras).toEqual([{ connector: 'reolink', device: 'camera@4' }])
    expect(body.say).toEqual({ connector: 'reolink', device: 'camera' })
  })

  it('lists tools that change things apart, offers Auto, and saves approvals', async () => {
    vi.mocked(api.listTools).mockResolvedValue([
      ...((await api.listTools()) ?? []),
      {
        id: 'files.write',
        name: 'Write files',
        description: 'Create or change files.',
        capability: 'files',
        source: 'builtin',
        schema: '{}',
        default_policy: 'ask',
        risk: 'write',
        enabled: true,
        profiles: [],
      },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    expect(await screen.findByText('These change things on this computer')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: /Auto/ })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Only when it fails' })).toBeInTheDocument()
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'Every morning at 8:00 AM, check this product and tell me if the price is below $500.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Price below $500')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: /Write files/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls.at(-1)?.[0].tools).toContain('files.write')
  })

  // Regression: toskar-core#1341
  // With a doorbell connected: the Answer the door idea sets up the button,
  // camera and talking; a described doorbell automation fills in the same;
  // its card reads "Never run" and "When someone rings Front Door".
  it('sets up answering the door from an idea or a description (#1341)', async () => {
    const reolink = [
      { connector: 'reolink', device: 'camera', name: 'Front Door', kind: 'camera', state: 'idle' },
      { connector: 'reolink', device: 'doorbell', name: 'Front Door doorbell button', kind: 'sensor', state: 'off' },
    ] as const
    vi.mocked(api.listDevices).mockResolvedValue([...reolink])
    vi.mocked(api.listAutomations).mockResolvedValue([
      {
        ...saved,
        id: 'door-1',
        name: 'Answer Front Door',
        schedule: { kind: 'interval', time_zone: 'UTC', every_seconds: 3600 },
        trigger: { kind: 'device', connector: 'reolink', device: 'doorbell' },
        next_run_at: undefined,
        last_run_at: undefined,
        last_result: '',
      },
    ])
    renderPage()
    expect(await screen.findByText('When someone rings Front Door')).toBeInTheDocument()
    expect(screen.getByText('Never run')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'New automation' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Answer the door' }))
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Answer Front Door')).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Changes to' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    const body = vi.mocked(api.createAutomation).mock.calls[0][0]
    expect(body.trigger).toMatchObject({ kind: 'device', connector: 'reolink', device: 'doorbell' })
    expect(body.cameras).toEqual([{ connector: 'reolink', device: 'camera' }])
    expect(body.say).toMatchObject({ connector: 'reolink', device: 'camera', listen: true })
    // Only the doorbell starts it: an hourly schedule greeted nobody (#1508).
    expect(body.schedule).toEqual({ kind: 'manual', time_zone: expect.any(String) })
  })

  it('fills in the animals of a described alert, and shows what an alert saw (#1508)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'reolink', device: 'camera', name: 'Driveway', kind: 'camera', state: 'on' },
      { connector: 'reolink', device: 'motion', name: 'Driveway motion', kind: 'sensor', state: 'off' },
    ])
    const alert = {
      name: 'Animals: Driveway',
      prompt: 'Tell me about animals.',
      schedule: { kind: 'manual', time_zone: 'UTC' },
      notification: { mode: 'always' },
      trigger: { kind: 'device', connector: 'reolink', device: 'motion', to: 'on', cooldown_seconds: 20 },
      cameras: [{ connector: 'reolink', device: 'camera' }],
      alert: { animals: ['bear'] },
    } as const
    vi.mocked(api.parseAutomation).mockResolvedValue({ ...alert, notes: [], cameras: [...alert.cameras], alert: { animals: ['bear'] } })
    vi.mocked(api.createAutomation).mockResolvedValue({ ...saved, id: 'auto-1' })
    vi.mocked(api.getAutomation).mockResolvedValue({ ...detail, ...alert, cameras: [...alert.cameras], alert: { animals: ['bear'] } })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), { target: { value: 'Tell me when the camera sees a bear' } })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByRole('button', { name: /Bear/ })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByRole('button', { name: 'Fox' }))
    vi.mocked(api.createAutomation).mockClear()
    fireEvent.click(screen.getByRole('button', { name: 'Create automation' }))
    await waitFor(() => expect(api.createAutomation).toHaveBeenCalled())
    expect(vi.mocked(api.createAutomation).mock.calls[0][0]).toMatchObject({ alert: { animals: ['bear', 'fox'] }, trigger: { device: 'motion', to: 'on' } })
    // The saved alert names its animals, and is changed by its switch, not the form.
    expect(await screen.findByText('Tells you about')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })

  it('fills in what starts a described automation (#1341)', async () => {
    vi.mocked(api.listDevices).mockResolvedValue([
      { connector: 'reolink', device: 'camera', name: 'Front Door', kind: 'camera', state: 'idle' },
      { connector: 'reolink', device: 'doorbell', name: 'Front Door doorbell button', kind: 'sensor', state: 'off' },
    ])
    vi.mocked(api.parseAutomation).mockResolvedValue({
      name: 'Answer the door',
      prompt: 'Greet the visitor and tell me who is there.',
      schedule: { kind: 'interval', time_zone: 'UTC', every_seconds: 3600 },
      notification: { mode: 'always' },
      notes: [],
      trigger: { kind: 'device', connector: 'reolink', device: 'doorbell' },
      cameras: [{ connector: 'reolink', device: 'camera' }],
      say: { connector: 'reolink', device: 'camera' },
    })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New automation' }))
    fireEvent.change(screen.getByPlaceholderText(/Every morning at 8:00 AM/), {
      target: { value: 'When someone rings the doorbell, greet them and tell me who is there.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Fill in the details' }))
    expect(await screen.findByDisplayValue('Answer the door')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Runs' })).toHaveValue('device')
    expect(screen.getByRole('checkbox', { name: 'Front Door' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Say the answer at the door' })).toBeChecked()
  })
})
