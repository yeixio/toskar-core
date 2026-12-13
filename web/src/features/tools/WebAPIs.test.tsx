import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { WebAPIs } from './WebAPIs'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return { ...actual, api: { ...actual.api, listWebAPIs: vi.fn(), previewWebAPI: vi.fn(), addWebAPI: vi.fn(), deleteWebAPI: vi.fn(), updateWebAPI: vi.fn() } }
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
        <WebAPIs />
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
        <WebAPIs />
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
})
