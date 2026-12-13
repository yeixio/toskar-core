import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { WebAPIs } from './WebAPIs'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return { ...actual, api: { ...actual.api, listWebAPIs: vi.fn(), previewWebAPI: vi.fn(), addWebAPI: vi.fn(), deleteWebAPI: vi.fn() } }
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
    expect(screen.getByText('asks first')).toBeInTheDocument()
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
})
