import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { MCPGalleryEntry, MCPServer } from '@/types/api'
import { ToolSources } from './ToolSources'

vi.mock('@/lib/api', () => ({
  api: {
    listMCPServers: vi.fn(),
    addMCPServer: vi.fn(),
    readMCPBundle: vi.fn(),
    pluginDirectory: vi.fn(),
    readListedPlugin: vi.fn(),
    getPluginRules: vi.fn(),
    setPluginRules: vi.fn(),
    updateMCPServer: vi.fn(),
    checkMCPServer: vi.fn(),
    removeMCPServer: vi.fn(),
    signInMCPServer: vi.fn(),
    finishMCPSignIn: vi.fn(),
    signOutMCPServer: vi.fn(),
    setToolEnabled: vi.fn(),
    mcpGallery: vi.fn(),
    mcpImportCandidates: vi.fn(),
    parseMCP: vi.fn(),
    mcpServerLogs: vi.fn(),
    mcpServerPrompts: vi.fn(),
    getMCPPrompt: vi.fn(),
  },
}))

const folders: MCPGalleryEntry = {
  id: 'folders',
  name: 'Folders',
  description: 'Let the AI read, search, and organize files in folders you choose.',
  category: 'Files & data',
  remote: false,
  fields: [{ key: 'folders', label: 'Folders to share', kind: 'folders', default: '~/Documents' }],
}

const linearGallery: MCPGalleryEntry = {
  id: 'linear',
  name: 'Linear',
  description: 'Find, create, and update Linear issues.',
  category: 'Work apps',
  remote: true,
  sign_in: true,
  fields: [],
}

const drive: MCPGalleryEntry = {
  id: 'google-drive',
  name: 'Google Drive',
  description: 'Search and read your files.',
  category: 'Work apps',
  remote: true,
  sign_in: true,
  setup: 'Google needs an app of your own.',
  links: [{ label: 'Google Auth Platform', url: 'https://console.cloud.google.com/auth/clients' }],
  redirect_uri: 'http://127.0.0.1:7331/mcp/oauth/callback',
  shares_app: 'Gmail',
  fields: [{ key: 'client_id', label: 'Client ID', optional: true }],
}

function server(over: Partial<MCPServer>): MCPServer {
  return {
    id: 'folders',
    name: 'Folders',
    where: 'local',
    env: [],
    headers: [],
    enabled: true,
    allow_sampling: false,
    always_offer: false,
    share_paired: false,
    keywords: [],
    status: 'ready',
    running: false,
    has_resources: false,
    has_prompts: false,
    tools: [
      { id: 'folders.read_file', name: 'Read file', remote_name: 'read_file', description: '', risk: 'read', policy: 'allow', changed: false, enabled: true },
      { id: 'folders.write_file', name: 'Write file', remote_name: 'write_file', description: '', risk: 'write', policy: 'ask', changed: false, enabled: true },
    ],
    added_at: '2026-10-01T00:00:00Z',
    ...over,
  }
}

function renderIt() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ToolSources />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

// A failed list is an error with Try again, never "No tool sources yet".
describe('ToolSources when the list fails to load', () => {
  it('says it could not load, offers Try again, and loads on retry', async () => {
    vi.mocked(api.listMCPServers).mockRejectedValueOnce(new Error('database is locked')).mockResolvedValue([])
    renderIt()
    expect(await screen.findByRole('alert')).toHaveTextContent("Toskar couldn't load this")
    expect(screen.queryByText(/No tool sources yet/)).toBeNull()
    expect(screen.getByText('database is locked')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText(/No tool sources yet/)).toBeInTheDocument()
  })
})

describe('ToolSources', () => {
  let current: MCPServer[]
  beforeEach(() => {
    current = []
    vi.mocked(api.listMCPServers).mockReset().mockImplementation(async () => current)
    vi.mocked(api.getPluginRules).mockReset().mockResolvedValue({ mode: 'any', allowed: [] })
    vi.mocked(api.mcpGallery).mockReset().mockResolvedValue([folders, linearGallery])
    vi.mocked(api.mcpImportCandidates).mockReset().mockResolvedValue([])
    vi.mocked(api.addMCPServer).mockReset()
    vi.mocked(api.parseMCP).mockReset()
    vi.mocked(api.updateMCPServer).mockReset()
    vi.mocked(api.signInMCPServer).mockReset()
  })

  it('adds a gallery entry with one answer', async () => {
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({})]
      return { server: current[0] }
    })
    renderIt()
    fireEvent.click(await screen.findByText(/No tool sources yet/))
    fireEvent.click(await screen.findByText('Folders'))
    expect(screen.getByLabelText('Folders to share')).toHaveValue('~/Documents')
    fireEvent.change(screen.getByLabelText('Folders to share'), { target: { value: '~/Projects' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add Folders' }))
    await screen.findByText(/is ready with 2 tools/)
    expect(screen.getByText(/1 that read, and 1 that change things and ask you first/)).toBeInTheDocument()
    expect(api.addMCPServer).toHaveBeenCalledWith({ preset: 'folders', values: { folders: '~/Projects' } })
    expect(await screen.findByText(/Ready · 2 tools · starts when needed/)).toBeInTheDocument()
  })

  it('adds a plugin from its file, once its settings are filled in', async () => {
    const bundle = {
      id: 'abc', name: 'Weather station', version: '1.0.0', author: 'Ana', tools: [{ name: 'get_weather' }], sandbox: 'missing' as const, signature: 'none' as const, folders: [],
      fields: [
        { key: 'pin', label: 'PIN', secret: true },
        { key: 'round', label: 'Round', kind: 'switch' as const, optional: true, default: 'false' },
      ],
    }
    vi.mocked(api.readMCPBundle).mockResolvedValue(bundle)
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({ name: 'Weather station', plugin: { version: '1.0.0', sandboxed: false, network: [] } })]
      return { server: current[0] }
    })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    const file = new File(['zip'], 'weather.mcpb')
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [file] } })
    expect(await screen.findByText('Version 1.0.0, by Ana')).toBeInTheDocument()
    expect(screen.getByText(/runs with your own access.*Install bubblewrap/)).toBeInTheDocument()
    const add = screen.getByRole('button', { name: 'Add Weather station' })
    expect(add).toBeDisabled()
    fireEvent.change(screen.getByLabelText('PIN'), { target: { value: '1234' } })
    fireEvent.click(screen.getByLabelText('Round'))
    fireEvent.click(add)
    await screen.findByText(/is ready with 2 tools/)
    expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: { pin: '1234', round: 'true' } })
    expect(await screen.findByText('plugin, version 1.0.0')).toBeInTheDocument()
  })

  it('finds a plugin in the directory, and downloads it only when asked', async () => {
    const notes = { name: 'io.github.bo/notes', title: 'Notes', description: 'Reads notes', version: '1.0.0' }
    const weather = { name: 'io.github.ana/weather', title: 'Weather station', description: 'Your own', version: '1.0.0', downloads: 1200, repository: 'https://github.com/ana/weather' }
    vi.mocked(api.pluginDirectory).mockImplementation(async (q, offset) =>
      q ? { plugins: [weather], total: 1 } : offset ? { plugins: [weather], total: 31 } : { plugins: [notes], total: 31, stale: true },
    )
    vi.mocked(api.readListedPlugin).mockRejectedValueOnce(new Error('GitHub is away')).mockResolvedValue({
      id: 'abc', name: 'Weather station', version: '1.0.0', author: 'Ana', tools: [], sandbox: 'off', signature: 'none', folders: [], fields: [],
    })
    vi.mocked(api.addMCPServer).mockImplementation(async () => ({ server: server({ name: 'Weather station' }) }))
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Directory' }))
    expect(await screen.findByText('Notes')).toBeInTheDocument()
    expect(screen.getByText(/^Found: 31 toskar.ai couldn't be reached/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }))
    expect(await screen.findByText('Weather station')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
    fireEvent.change(screen.getByLabelText('Search plugins'), { target: { value: 'weather ' } })
    await waitFor(() => expect(screen.queryByText('Notes')).toBeNull())
    expect(api.pluginDirectory).toHaveBeenLastCalledWith('weather', 0)

    fireEvent.click(screen.getByText('Weather station'))
    expect(screen.getByRole('link', { name: 'Its code' })).toHaveAttribute('href', 'https://github.com/ana/weather')
    expect(api.readListedPlugin).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Download and look at it' }))
    expect(await screen.findByText(/GitHub is away/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Download and look at it' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Add Weather station' }))
    await screen.findByText(/is ready with 2 tools/)
    expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: {} })
  })

  it('offers a newer version of a plugin, and shows what it asks for before updating', async () => {
    const plugin = { version: '1.0.0', sandboxed: false, network: [], listed: 'io.github.ana/weather' }
    current = [server({ name: 'Weather station', plugin: { ...plugin, newer: '1.1.0' } })]
    vi.mocked(api.readListedPlugin).mockResolvedValue({
      id: 'def', name: 'Weather station', version: '1.1.0', installed: '1.0.0', author: 'Ana', tools: [], sandbox: 'off', signature: 'none', folders: [], fields: [],
    })
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({ name: 'Weather station', plugin: { ...plugin, version: '1.1.0' } })]
      return { server: current[0] }
    })
    renderIt()
    expect(await screen.findByText('Version 1.1.0 is out.')).toBeInTheDocument()
    expect(api.readListedPlugin).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Download and look at it' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Update Weather station' }))
    await waitFor(() => expect(screen.queryByText('Version 1.1.0 is out.')).toBeNull())
    expect(api.readListedPlugin).toHaveBeenCalledWith('io.github.ana/weather', 'en')
    expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'def', values: {}, update: true })
    expect(screen.getByText('plugin, version 1.1.0')).toBeInTheDocument()
  })

  it('shows what a plugin in a sandbox may do, and changes it later', async () => {
    vi.mocked(api.readMCPBundle).mockResolvedValue({
      id: 'abc', name: 'Weather station', version: '1.0.0', tools: [], sandbox: 'on', signature: 'none' as const,
      fields: [{ key: 'out', label: 'Reports', kind: 'folder', optional: true }],
      folders: [{ label: 'Reports', write: true }], network: ['{Station address}', 'api.weather.example'],
    })
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({ name: 'Weather station', plugin: { version: '1.0.0', sandboxed: true, network: ['api.weather.example'] } })]
      return { server: current[0] }
    })
    vi.mocked(api.updateMCPServer).mockImplementation(async () => current[0])
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'weather.mcpb')] } })
    expect(await screen.findByText('Reports: it reads and changes them')).toBeInTheDocument()
    expect(screen.getByText('The address in “Station address”')).toBeInTheDocument()
    expect(screen.getByText('api.weather.example')).toBeInTheDocument()
    expect(screen.queryByText(/runs with your own access/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Add Weather station' }))
    await screen.findByText(/is ready with/)
    expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: { out: '' } })
    fireEvent.click(await screen.findByText('plugin, version 1.0.0, in a sandbox'))
    const list = await screen.findByLabelText(/Addresses it may reach/)
    expect(list).toHaveValue('api.weather.example')
    fireEvent.change(list, { target: { value: 'api.weather.example\n nas.local \n' } })
    fireEvent.click(within(list.closest('form')!).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.updateMCPServer).toHaveBeenCalledWith(expect.anything(), { network: ['api.weather.example', 'nas.local'] }))
  })

  it('asks what a plugin may reach when its file does not say', async () => {
    vi.mocked(api.readMCPBundle).mockResolvedValue({ id: 'abc', name: 'Adder', version: '1', tools: [], sandbox: 'on', signature: 'none' as const, fields: [], folders: [] })
    vi.mocked(api.addMCPServer).mockResolvedValue({ server: server({}) })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'adder.mcpb')] } })
    const add = await screen.findByRole('button', { name: 'Add Adder' })
    expect(add).toBeDisabled()
    fireEvent.click(screen.getByLabelText('Only these addresses'))
    expect(add).toBeDisabled()
    fireEvent.change(screen.getByLabelText(/One per line, such as/), { target: { value: 'api.example.com' } })
    fireEvent.click(add)
    await waitFor(() => expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: {}, network: ['api.example.com'] }))
  })

  it('updates an installed plugin, marking what is new', async () => {
    vi.mocked(api.readMCPBundle).mockResolvedValue({
      id: 'abc', name: 'Weather station', version: '1.1.0', author: 'Bo', installed: '1.0.0', installed_author: 'Ana', tools: [], sandbox: 'on', signature: 'none' as const,
      fields: [
        { key: 'pin', label: 'PIN', help: 'On the back', secret: true, kept: true },
        { key: 'count', label: 'Readings', default: '7' },
      ],
      network: ['a.example', 'b.example'], new_network: ['b.example'], folders: [],
    })
    vi.mocked(api.addMCPServer).mockResolvedValue({ server: server({ id: 'weather-station', name: 'Weather station' }) })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'weather.mcpb')] } })
    expect(await screen.findByText(/Version 1.0.0 is installed/)).toBeInTheDocument()
    expect(screen.getByText(/made by Ana. This file names Bo/)).toBeInTheDocument()
    expect(screen.getByText('On the back. Leave it blank to keep the one you have.')).toBeInTheDocument()
    expect(screen.getByText('b.example').closest('li')).toHaveTextContent('new')
    expect(screen.getByText('a.example').closest('li')).not.toHaveTextContent('new')
    fireEvent.click(screen.getByRole('button', { name: 'Update Weather station' }))
    await waitFor(() => expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: { pin: '', count: '7' }, update: true }))
  })

  it('says who signed a plugin, and when the publisher changes', async () => {
    const file = { id: 'abc', name: 'Adder', version: '2', author: 'Ana', installed: '1', tools: [], sandbox: 'on' as const, fields: [], folders: [], network: [] }
    vi.mocked(api.readMCPBundle)
      .mockResolvedValueOnce({ ...file, signature: 'signed', publisher: 'Bo Ltd', issuer: 'Test Authority', installed_publisher: 'Ana Ltd' })
      .mockResolvedValueOnce({ ...file, id: 'abd', signature: 'unknown', installed_publisher: 'Ana Ltd' })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    const choose = () => fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'adder.mcpb')] } })
    choose()
    expect(await screen.findByText('Signed by Bo Ltd. Test Authority checked the name.')).toBeInTheDocument()
    expect(screen.getByText(/was signed by Ana Ltd. This file is signed by Bo Ltd/)).toBeInTheDocument()
    choose()
    expect(await screen.findByText(/was signed by Ana Ltd. This file isn't/)).toBeInTheDocument()
    expect(screen.getByText(/signed by someone this computer can't check/)).toBeInTheDocument()
  })

  it('allows only listed plugins', async () => {
    current = [server({ name: 'Adder', plugin: { version: '1', sandboxed: true, network: [], blocked: 'listed' } })]
    vi.mocked(api.getPluginRules).mockResolvedValue({ mode: 'any', allowed: [] })
    vi.mocked(api.setPluginRules).mockResolvedValue({ mode: 'listed', allowed: ['Ana Ltd'], by: 'Ada', at: '2026-12-26T10:00:00Z' })
    vi.mocked(api.readMCPBundle).mockResolvedValue({ id: 'abc123', name: 'Tank', version: '2', blocked: 'listed', signature: 'none', tools: [], sandbox: 'on', fields: [], folders: [], network: [] })
    renderIt()
    expect(await screen.findByText('Not on the list of plugins allowed on this computer')).toBeInTheDocument()
    const rules = await screen.findByRole('combobox', { name: 'Which plugins may run' })
    expect(screen.queryByLabelText(/Plugins on the list/)).not.toBeInTheDocument()
    fireEvent.change(rules, { target: { value: 'listed' } })
    fireEvent.change(screen.getByLabelText(/Plugins on the list/), { target: { value: 'Ana Ltd\n\n' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.setPluginRules).toHaveBeenCalledWith('listed', ['Ana Ltd']))
    expect(await screen.findByText(/Last changed by Ada/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'tank.mcpb')] } })
    expect(await screen.findByText('abc123')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add Tank' })).toBeDisabled()
  })

  it('shows rules set where Toskar is deployed, and leaves them', async () => {
    vi.mocked(api.getPluginRules).mockResolvedValue({ mode: 'off', allowed: [], fixed: true })
    renderIt()
    expect(await screen.findByRole('combobox', { name: 'Which plugins may run' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })

  it('starts an update from what the plugin may reach', async () => {
    vi.mocked(api.readMCPBundle).mockResolvedValue({ id: 'abc', name: 'Adder', version: '2', installed: '1', tools: [], sandbox: 'on', signature: 'none' as const, fields: [], folders: [], reaches: ['nas.local:8123'] })
    vi.mocked(api.addMCPServer).mockResolvedValue({ server: server({ id: 'adder', name: 'Adder' }) })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'From a file' }))
    fireEvent.change(screen.getByLabelText(/A plugin's file/), { target: { files: [new File(['zip'], 'adder.mcpb')] } })
    fireEvent.click(await screen.findByRole('button', { name: 'Update Adder' }))
    await waitFor(() => expect(api.addMCPServer).toHaveBeenCalledWith({ bundle: 'abc', values: {}, network: ['nas.local:8123'], update: true }))
  })

  it('opens the sign-in for a service that needs one', async () => {
    const popup = { closed: false, close: vi.fn(), location: { href: '' } }
    const open = vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window)
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({ id: 'linear', name: 'Linear', where: 'remote', status: 'sign_in', tools: [] })]
      return { server: current[0], sign_in_url: 'https://linear.example/authorize?x=1' }
    })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(await screen.findByText('Linear'))
    fireEvent.click(screen.getByRole('button', { name: 'Sign in and add Linear' }))
    await screen.findByText(/needs you to sign in/)
    // The window opened during the click is sent to the sign-in.
    expect(open).toHaveBeenCalledWith('about:blank', 'toskar-sign-in', expect.any(String))
    expect(popup.location.href).toBe('https://linear.example/authorize?x=1')
    expect(await screen.findByRole('button', { name: 'Sign in to Linear' })).toBeInTheDocument()
    open.mockRestore()
  })

  it('helps register an app, and takes the address of a page that did not open', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(api.mcpGallery).mockResolvedValue([drive])
    vi.mocked(api.addMCPServer).mockResolvedValue({
      server: server({ id: 'google-drive', name: 'Google Drive', where: 'remote', status: 'sign_in', tools: [] }),
      sign_in_url: 'https://accounts.example/auth',
      paste_back: true,
    })
    vi.mocked(api.finishMCPSignIn).mockResolvedValue({ name: 'Google Drive' })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(await screen.findByText('Google Drive'))
    expect(screen.getByRole('link', { name: 'Google Auth Platform' })).toHaveAttribute('href', drive.links![0].url)
    expect(screen.getByText(drive.redirect_uri!)).toBeInTheDocument()
    expect(screen.getByText(/You already have an app for Gmail/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Sign in and add Google Drive' }))
    const address = 'http://127.0.0.1:7331/mcp/oauth/callback?state=s&code=c'
    fireEvent.change(await screen.findByLabelText("Address of the page that didn't open"), { target: { value: address } })
    fireEvent.click(screen.getByRole('button', { name: 'Finish signing in' }))
    expect(await screen.findByText('Signed in to Google Drive.')).toBeInTheDocument()
    expect(api.finishMCPSignIn).toHaveBeenCalledWith(address)
    open.mockRestore()
  })

  it('asks for the address when signing in again from another computer', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    current = [server({ id: 'gmail', name: 'Gmail', where: 'remote', status: 'sign_in', tools: [] })]
    vi.mocked(api.signInMCPServer).mockResolvedValue({ url: 'https://accounts.example/auth', paste_back: true })
    renderIt()
    expect(await screen.findByText('Gmail')).toBeInTheDocument()
    expect(screen.queryByLabelText("Address of the page that didn't open")).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Sign in to Gmail' }))
    expect(await screen.findByLabelText("Address of the page that didn't open")).toBeInTheDocument()
    open.mockRestore()
  })

  it('reads pasted settings and asks for the placeholder', async () => {
    vi.mocked(api.parseMCP).mockResolvedValue([
      {
        spec: { name: 'Brave Search', command: 'npx', args: ['-y', '@brave/brave-search-mcp-server'], env: { BRAVE_API_KEY: 'YOUR_KEY_HERE' } },
        needs: [{ key: 'env:BRAVE_API_KEY', label: 'BRAVE_API_KEY', secret: true }],
      },
    ])
    vi.mocked(api.addMCPServer).mockImplementation(async () => {
      current = [server({ id: 'brave-search', name: 'Brave Search' })]
      return { server: current[0] }
    })
    renderIt()
    fireEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Paste' }))
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '{"mcpServers": {}}' } })
    fireEvent.click(screen.getByRole('button', { name: 'Read it' }))
    const add = await screen.findByRole('button', { name: 'Add Brave Search' })
    expect(add).toBeDisabled()
    fireEvent.change(screen.getByLabelText('BRAVE_API_KEY'), { target: { value: 'BSA123' } })
    fireEvent.click(add)
    await screen.findByText(/is ready with/)
    expect(api.addMCPServer).toHaveBeenCalledWith({
      spec: expect.objectContaining({ name: 'Brave Search', command: 'npx' }),
      values: { 'env:BRAVE_API_KEY': 'BSA123' },
    })
  })

  it('shows what is wrong and how to fix it', async () => {
    current = [
      server({ status: 'error', error: 'the server stopped (exit code 1): EACCES' }),
      server({ id: 'notion', name: 'Notion', where: 'remote', status: 'sign_in', tools: [] }),
      server({ id: 'time', name: 'Time zones', missing: 'uv' }),
    ]
    renderIt()
    expect(await screen.findByText(/Needs attention: the server stopped/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign in to Notion' })).toBeInTheDocument()
    expect(screen.getByText('Needs uv on this computer')).toBeInTheDocument()
  })

  it('changes a tool to ask first and turns a source off', async () => {
    current = [server({})]
    vi.mocked(api.updateMCPServer).mockImplementation(async (_id, u) => {
      current = [server({ enabled: u.enabled ?? true, status: u.enabled === false ? 'off' : 'ready' })]
      return current[0]
    })
    renderIt()
    fireEvent.click(await screen.findByText('Folders'))
    const askFirst = screen.getAllByLabelText('Ask first')
    expect(askFirst[0]).not.toBeChecked()
    expect(askFirst[1]).toBeChecked()
    fireEvent.click(askFirst[0])
    await waitFor(() => expect(api.updateMCPServer).toHaveBeenCalledWith('folders', { policies: { read_file: 'ask' } }))
    fireEvent.click(screen.getByRole('switch', { name: 'Turn off Folders' }))
    await waitFor(() => expect(api.updateMCPServer).toHaveBeenCalledWith('folders', { enabled: false }))
    expect(await screen.findByText('Off')).toBeInTheDocument()
  })
})
