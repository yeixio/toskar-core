import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { api } from '@/lib/api'
import type { SharedList, SharedListItem } from '@/types/api'
import { ListsPage } from './ListsPage'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      listSharedLists: vi.fn(),
      createSharedList: vi.fn(),
      deleteSharedList: vi.fn(),
      addToSharedList: vi.fn(),
      updateSharedListItem: vi.fn(),
      removeFromSharedList: vi.fn(),
      removeDoneFromSharedList: vi.fn(),
    },
  }
})

const now = new Date().toISOString()
const item = (id: string, text: string, done = false): SharedListItem => ({
  id,
  text,
  done,
  added_by: 'Maya',
  done_by: done ? 'Sam' : '',
  created_at: now,
  updated_at: now,
})
const shopping: SharedList = {
  id: 'shop',
  name: 'Shopping',
  shopping: true,
  can_delete: false,
  items: [item('milk', 'Milk'), item('soap', 'Dish soap', true)],
  created_at: now,
}
const cabin: SharedList = { id: 'cabin', name: 'Cabin trip', shopping: false, can_delete: true, items: [], created_at: now }

function open() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/lists']}>
        <ListsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('ListsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.listSharedLists).mockResolvedValue([shopping, cabin])
  })

  it('shows who added and checked off each item', async () => {
    open()
    const card = await screen.findByRole('region', { name: 'Shopping' })
    expect(within(card).getByRole('checkbox', { name: /Milk/ })).not.toBeChecked()
    expect(within(card).getByRole('checkbox', { name: /Dish soap/ })).toBeChecked()
    expect(within(card).getByText('Added by Maya')).toBeInTheDocument()
    expect(within(card).getByText('Checked off by Sam')).toBeInTheDocument()
    expect(within(card).queryByRole('button', { name: 'Delete list' })).toBeNull()
  })

  it('adds, checks off, and puts back', async () => {
    vi.mocked(api.addToSharedList).mockResolvedValue(item('eggs', 'Eggs'))
    vi.mocked(api.updateSharedListItem).mockResolvedValue(item('milk', 'Milk', true))
    open()
    const box = await screen.findByLabelText('Add to Shopping')
    fireEvent.change(box, { target: { value: ' Eggs ' } })
    fireEvent.submit(box.closest('form')!)
    await waitFor(() => expect(api.addToSharedList).toHaveBeenCalledWith('shop', 'Eggs'))
    await waitFor(() => expect(box).toHaveValue(''))
    fireEvent.click(screen.getByRole('checkbox', { name: /Milk/ }))
    await waitFor(() => expect(api.updateSharedListItem).toHaveBeenCalledWith('shop', 'milk', { done: true }))
    fireEvent.click(screen.getByRole('checkbox', { name: /Dish soap/ }))
    await waitFor(() => expect(api.updateSharedListItem).toHaveBeenCalledWith('shop', 'soap', { done: false }))
  })

  it('asks before deleting a list', async () => {
    vi.mocked(api.deleteSharedList).mockResolvedValue(null)
    open()
    const card = await screen.findByRole('region', { name: 'Cabin trip' })
    fireEvent.click(within(card).getByRole('button', { name: 'Delete list' }))
    expect(api.deleteSharedList).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete list' }))
    await waitFor(() => expect(api.deleteSharedList).toHaveBeenCalledWith('cabin'))
  })
})
