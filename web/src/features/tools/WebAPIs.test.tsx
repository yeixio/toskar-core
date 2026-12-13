import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { WebAPIs } from './WebAPIs'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      listWebAPIs: vi.fn(),
      previewWebAPI: vi.fn(),
      addWebAPI: vi.fn(),
      deleteWebAPI: vi.fn(),
      updateWebAPI: vi.fn(),
      startWebAPISignIn: vi.fn(),
    },
  }
})

describe('WebAPIs', () => {
  it('reads a description, picks operations, and adds the API', async () => {
    vi.mocked(api.listWebAPIs).mockResolvedValue([])
    vi.mocked(api.previewWebAPI).mockResolvedValue({
      title: 'Shop orders',
      base_url: 'https://shop.example/api',
      auth_header: 'X-API-Key',
      operations: [
        { id: 'list_orders', method: 'GET', path: '/orders', summary: 'List recent orders' },
        { id: 'create_order', method: 'POST', path: '/orders', summary: 'Place an order' },
      ],
    })
    vi.mocked(api.addWebAPI).mockResolvedValue(null as never)
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter>
          <WebAPIs />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Add a web API' }))
    fireEvent.change(screen.getByLabelText('OpenAPI description (JSON or YAML)'), { target: { value: 'openapi: 3.0.0' } })
    fireEvent.click(screen.getByRole('button', { name: 'Read it' }))
    await waitFor(() => expect(screen.getByText('Place an order')).toBeInTheDocument())
    expect(screen.getByRole('combobox', { name: 'What List recent orders does' })).toHaveValue('read')
    fireEvent.click(screen.getByRole('checkbox', { name: /Place an order/ }))
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'k-123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add' }))
    await waitFor(() =>
      expect(api.addWebAPI).toHaveBeenCalledWith({
        name: 'Shop orders',
        openapi: 'openapi: 3.0.0',
        operations: ['list_orders'],
        auth_header: 'X-API-Key',
        key: 'k-123',
        local_network: false,
      }),
    )
  })

  const show = () =>
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter>
          <WebAPIs />
        </MemoryRouter>
      </QueryClientProvider>,
    )

  it('reads a description from its address, puts the key in the query, and marks a POST as reading (#1593)', async () => {
    vi.mocked(api.listWebAPIs).mockResolvedValue([])
    vi.mocked(api.previewWebAPI).mockResolvedValue({
      title: 'Search',
      base_url: 'https://search.example/v2',
      auth_query: 'api_key',
      operations: [{ id: 'search', method: 'POST', path: '/search', summary: 'Search the catalog' }],
    })
    vi.mocked(api.addWebAPI).mockResolvedValue(null as never)
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Add a web API' }))
    fireEvent.change(screen.getByLabelText("Or the description's address"), { target: { value: 'https://search.example/openapi.json' } })
    fireEvent.click(screen.getByRole('button', { name: 'Read it' }))
    await waitFor(() => expect(api.previewWebAPI).toHaveBeenCalledWith({ openapi_url: 'https://search.example/openapi.json', local_network: false }))
    fireEvent.change(await screen.findByRole('combobox', { name: 'What Search the catalog does' }), { target: { value: 'read' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add' }))
    await waitFor(() =>
      expect(api.addWebAPI).toHaveBeenCalledWith({
        name: 'Search',
        openapi_url: 'https://search.example/openapi.json',
        operations: ['search'],
        risks: { search: 'read' },
        auth_query: 'api_key',
        local_network: false,
      }),
    )
  })

  it('edits an added API', async () => {
    vi.mocked(api.listWebAPIs).mockResolvedValue([
      {
        id: 'a1',
        name: 'Shop',
        base_url: 'https://shop.example',
        auth_header: 'X-API-Key',
        has_key: true,
        operations: [{ id: 'list', method: 'GET', path: '/orders', summary: 'List orders' }],
        source: 'openapi',
        created_at: '2026-12-13T00:00:00Z',
      },
    ])
    vi.mocked(api.updateWebAPI).mockResolvedValue(null as never)
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit Shop' }))
    fireEvent.change(screen.getByDisplayValue('Shop'), { target: { value: 'Shop orders' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Remove the key' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(api.updateWebAPI).toHaveBeenCalledWith('a1', {
        name: 'Shop orders',
        base_url: 'https://shop.example',
        auth_header: 'X-API-Key',
        auth_query: '',
        key: '-',
        local_network: false,
        risks: { list: 'read' },
      }),
    )
  })

  it('adds an API that signs in with OAuth, and starts the sign-in (#1593)', async () => {
    vi.mocked(api.listWebAPIs).mockResolvedValue([
      {
        id: 'a1',
        name: 'CRM',
        base_url: 'https://crm.example',
        has_key: false,
        operations: [],
        source: 'request',
        created_at: '2026-12-13T00:00:00Z',
        oauth: { grant: 'authorization_code', token_url: 'https://crm.example/token', auth_url: 'https://crm.example/auth', client_id: 'c', connected: false },
      },
    ])
    vi.mocked(api.addWebAPI).mockResolvedValue(null as never)
    vi.mocked(api.startWebAPISignIn).mockResolvedValue({ url: 'https://crm.example/auth?state=s', redirect_uri: 'x' })
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign, origin: 'https://toskar.local' })
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={['/tools?sign_in_error=access_denied']}>
          <WebAPIs />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/not signed in yet/)).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent("Signing in didn't work: access_denied")
    fireEvent.click(screen.getByRole('button', { name: 'Sign in to CRM' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://crm.example/auth?state=s'))

    fireEvent.click(screen.getByRole('button', { name: 'Add a web API' }))
    fireEvent.click(screen.getByRole('radio', { name: 'One request' }))
    fireEvent.change(screen.getByLabelText(/^Address/), { target: { value: 'https://erp.example/me' } })
    fireEvent.change(screen.getByLabelText(/What it does/), { target: { value: 'Who am I' } })
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'ERP' } })
    fireEvent.change(screen.getByLabelText('Sign-in'), { target: { value: 'client_credentials' } })
    expect(screen.queryByLabelText('Key')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Token address'), { target: { value: 'https://erp.example/token' } })
    fireEvent.change(screen.getByLabelText('Client ID'), { target: { value: 'toskar' } })
    fireEvent.change(screen.getByLabelText('Client secret'), { target: { value: 's3cret' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add' }))
    await waitFor(() =>
      expect(api.addWebAPI).toHaveBeenCalledWith({
        name: 'ERP',
        request: { method: 'GET', path: 'https://erp.example/me', summary: 'Who am I' },
        oauth: { grant: 'client_credentials', token_url: 'https://erp.example/token', client_id: 'toskar', client_secret: 's3cret' },
        local_network: false,
      }),
    )
    vi.unstubAllGlobals()
  })
})
