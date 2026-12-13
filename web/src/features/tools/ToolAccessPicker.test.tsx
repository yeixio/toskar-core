import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { AIProfile, Person } from '@/types/api'
import { ToolAccessPicker } from './ToolAccessPicker'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return { ...actual, api: { ...actual.api, getToolAccess: vi.fn(), setToolAccess: vi.fn(), listPeople: vi.fn(), getProfiles: vi.fn() } }
})

describe('ToolAccessPicker', () => {
  it('gives a company tool to chosen people (#1593)', async () => {
    vi.mocked(api.getToolAccess).mockResolvedValue({})
    vi.mocked(api.listPeople).mockResolvedValue([
      { id: 'sam', name: 'Sam', role: 'member', created_at: '', sign_in: true },
      { id: 'boss', name: 'Boss', role: 'admin', created_at: '', sign_in: true },
    ] as Person[])
    vi.mocked(api.getProfiles).mockResolvedValue([{ id: 'sales', name: 'Sales' }] as AIProfile[])
    vi.mocked(api.setToolAccess).mockResolvedValue({ sources: { 'webapi:a1': { who: 'chosen', people: ['sam'] } } })
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ToolAccessPicker source="webapi:a1" name="CRM" />
      </QueryClientProvider>,
    )
    const who = await screen.findByRole('combobox', { name: 'Who can use CRM' })
    expect(who).toHaveValue('everyone')
    fireEvent.change(who, { target: { value: 'chosen' } })
    // Admins always get it, so only Members are listed.
    expect(screen.queryByRole('checkbox', { name: 'Boss' })).not.toBeInTheDocument()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Sam' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save who can use it' }))
    await waitFor(() => expect(api.setToolAccess).toHaveBeenCalledWith('webapi:a1', { who: 'chosen', people: ['sam'] }))
  })
})
