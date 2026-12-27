import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { PrivateItem } from '@/types/api'
import { PrivateAnswer } from './PrivateAnswer'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return { ...actual, api: { ...actual.api, getPrivateStatus: vi.fn(), listPrivateItems: vi.fn(), updatePrivateItem: vi.fn(), deletePrivateItems: vi.fn() } }
})

const now = new Date().toISOString()
const packing: PrivateItem = { id: 'p1', kind: 'checklist', title: 'Packing', entries: [{ text: 'tent', done: false }], pinned: false, tags: [], created_at: now, updated_at: now }
const garage: PrivateItem = { id: 'p2', kind: 'note', title: 'Garage', text: 'The code is 4417', entries: [], pinned: false, tags: [], created_at: now, updated_at: now }

function show(ids: string[], askDelete?: boolean) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <PrivateAnswer ids={ids} askDelete={askDelete} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('PrivateAnswer (#453)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getPrivateStatus).mockResolvedValue({ passphrase: false, locked: false })
    vi.mocked(api.listPrivateItems).mockResolvedValue([packing, garage])
    vi.mocked(api.updatePrivateItem).mockResolvedValue(packing)
  })

  it('shows only the items the answer names, to check off in place', async () => {
    show(['p1'])
    fireEvent.click(await screen.findByRole('checkbox', { name: 'tent' }))
    await waitFor(() => expect(api.updatePrivateItem).toHaveBeenCalledWith('p1', expect.objectContaining({ entries: [{ text: 'tent', done: true }] })))
    expect(screen.queryByText('Garage')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
  })

  it('deletes only after the person says so twice', async () => {
    vi.mocked(api.deletePrivateItems).mockResolvedValue({ deleted: 1 })
    show(['p2'], true)
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }))
    expect(api.deletePrivateItems).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(api.deletePrivateItems).toHaveBeenCalledWith(['p2']))
  })

  it('reads nothing while locked', async () => {
    vi.mocked(api.getPrivateStatus).mockResolvedValue({ passphrase: true, locked: true })
    show(['p1'])
    expect(await screen.findByRole('link', { name: 'Open Private notes' })).toHaveAttribute('href', '/private')
    expect(api.listPrivateItems).not.toHaveBeenCalled()
  })

  it('says when the note is gone', async () => {
    show(['deleted'])
    expect(await screen.findByText('This private note was deleted, or belongs to someone else.')).toBeInTheDocument()
  })
})
