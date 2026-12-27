import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { PrivateItem } from '@/types/api'
import { PrivatePage } from './PrivatePage'
import { fromCells, fromLines, matches, toLines, withCells } from './privateItems'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      getPrivateStatus: vi.fn(),
      startPrivateOver: vi.fn(),
      setPrivatePassphrase: vi.fn(),
      removePrivatePassphrase: vi.fn(),
      unlockPrivate: vi.fn(),
      lockPrivate: vi.fn(),
      listPrivateItems: vi.fn(),
      createPrivateItem: vi.fn(),
      updatePrivateItem: vi.fn(),
      deletePrivateItems: vi.fn(),
    },
  }
})

const now = new Date().toISOString()
const packing: PrivateItem = {
  id: 'p1', kind: 'checklist', title: 'Packing', entries: [{ text: 'tent', done: false }, { text: 'stove', done: true }], pinned: false, tags: [], created_at: now, updated_at: now,
}
const garage: PrivateItem = { id: 'p2', kind: 'note', title: 'Garage', text: 'The code is 4417', entries: [], pinned: false, tags: [], created_at: now, updated_at: now }
const open = { passphrase: false, locked: false }
const locked = { passphrase: true, locked: true }

function show() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <PrivatePage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const button = (name: string) => screen.getByRole('button', { name })

describe('PrivatePage (#453)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getPrivateStatus).mockResolvedValue(open)
    vi.mocked(api.listPrivateItems).mockResolvedValue([packing, garage])
    vi.mocked(api.updatePrivateItem).mockResolvedValue(packing)
    vi.mocked(api.createPrivateItem).mockResolvedValue(garage)
  })

  it('checks off an entry where it is shown, keeping the rest', async () => {
    show()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'tent' }))
    await waitFor(() =>
      expect(api.updatePrivateItem).toHaveBeenCalledWith('p1', {
        kind: 'checklist', title: 'Packing', text: undefined, pinned: false, tags: [], entries: [{ text: 'tent', done: true }, { text: 'stove', done: true }],
      }),
    )
  })

  it('writes a checklist, one entry a line', async () => {
    show()
    await screen.findByText('Packing')
    fireEvent.click(button('New checklist'))
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Shop' } })
    fireEvent.change(screen.getByLabelText('Entries'), { target: { value: 'milk\n\nx eggs' } })
    fireEvent.click(button('Save'))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(api.createPrivateItem).toHaveBeenCalledWith({
      kind: 'checklist', title: 'Shop', text: undefined, pinned: false, tags: [], entries: [{ text: 'milk', done: false }, { text: 'eggs', done: true }],
    })
  })

  it('adds tags, and shows only the items with one', async () => {
    vi.mocked(api.listPrivateItems).mockResolvedValue([{ ...packing, tags: ['Travel', 'summer'] }, { ...garage, tags: ['house'] }])
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Travel' }))
    expect(button('Travel')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText('Garage')).not.toBeInTheDocument()
    fireEvent.click(button('Travel'))
    fireEvent.click(button('Edit Garage'))
    const tags = screen.getByLabelText('Tags', { selector: 'input' })
    expect(tags).toHaveValue('house')
    fireEvent.change(tags, { target: { value: '#house, code， House,, ' } })
    fireEvent.click(button('Save'))
    await waitFor(() => expect(api.updatePrivateItem).toHaveBeenCalledWith('p2', expect.objectContaining({ title: 'Garage', tags: ['house', 'code'] })))
  })

  it('does not throw away an unsaved note at the first Escape', async () => {
    show()
    await screen.findByText('Garage')
    fireEvent.click(button('New note'))
    const text = screen.getByLabelText('Text')
    fireEvent.change(text, { target: { value: 'Half a thought' } })
    fireEvent.keyDown(text, { key: 'Escape' })
    expect(await screen.findByRole('alert')).toHaveTextContent("This isn't saved yet.")
    fireEvent.click(button('Discard changes'))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(api.createPrivateItem).not.toHaveBeenCalled()
  })

  it('finds items in the browser, and deletes only the chosen after asking', async () => {
    vi.mocked(api.deletePrivateItems).mockResolvedValue({ deleted: 1 })
    show()
    await screen.findByText('Packing')
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '4417' } })
    expect(screen.queryByText('Packing')).not.toBeInTheDocument()
    fireEvent.click(button('Select'))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select Garage' }))
    fireEvent.click(button('Delete'))
    const ask = screen.getByRole('dialog', { name: 'Delete 1 item?' })
    expect(api.deletePrivateItems).not.toHaveBeenCalled()
    fireEvent.click(within(ask).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(api.deletePrivateItems).toHaveBeenCalledWith(['p2']))
  })

  it('never fetches a picture from the web', async () => {
    vi.mocked(api.listPrivateItems).mockResolvedValue([{ ...garage, text: 'Look ![the door](https://example.com/a.png)' }])
    show()
    expect(await screen.findByText('the door')).toBeInTheDocument()
    expect(document.querySelector('.chat-markdown img')).toBeNull()
  })

  it('shows nothing while locked, and unlocks', async () => {
    vi.mocked(api.getPrivateStatus).mockResolvedValue(locked)
    vi.mocked(api.unlockPrivate).mockResolvedValue({ passphrase: true, locked: false })
    show()
    fireEvent.change(await screen.findByLabelText('Passphrase or recovery code'), { target: { value: 'a long passphrase' } })
    expect(api.listPrivateItems).not.toHaveBeenCalled()
    fireEvent.click(button('Unlock'))
    expect(await screen.findByText('Garage')).toBeInTheDocument()
    vi.mocked(api.lockPrivate).mockResolvedValue(locked)
    fireEvent.click(button('Lock now'))
    expect(await screen.findByRole('heading', { name: 'Your private notes are locked' })).toBeInTheDocument()
    expect(screen.queryByText('Garage')).not.toBeInTheDocument()
  })

  it('starts over only after saying what is lost', async () => {
    vi.mocked(api.getPrivateStatus).mockResolvedValue(locked)
    vi.mocked(api.startPrivateOver).mockResolvedValue(open)
    show()
    fireEvent.click(await screen.findByRole('button', { name: "I've lost it" }))
    expect(api.startPrivateOver).not.toHaveBeenCalled()
    fireEvent.click(button('Delete all my private notes'))
    await waitFor(() => expect(api.startPrivateOver).toHaveBeenCalled())
  })

  it('keeps the recovery code on screen until it is kept', async () => {
    vi.mocked(api.setPrivatePassphrase).mockResolvedValue({ recovery_code: 'ABCD-EFGH' })
    show()
    await screen.findByText('Garage')
    fireEvent.click(button('Lock with a passphrase'))
    fireEvent.change(screen.getByLabelText('Passphrase, at least 10 characters'), { target: { value: 'a long passphrase' } })
    fireEvent.change(screen.getByLabelText('Passphrase again'), { target: { value: 'a long passphrasE' } })
    expect(button('Save')).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Passphrase again'), { target: { value: 'a long passphrase' } })
    fireEvent.click(button('Save'))
    const code = await screen.findByText('ABCD-EFGH')
    fireEvent.keyDown(code, { key: 'Escape' })
    expect(screen.getByText('ABCD-EFGH')).toBeInTheDocument()
    expect(button('Done')).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: "I've kept the code somewhere safe" }))
    fireEvent.click(button('Done'))
    expect(await screen.findByRole('button', { name: 'Lock now' })).toBeInTheDocument()
  })
})

describe('private items as text', () => {
  it('reads pasted lists', () => {
    expect(fromLines('- [ ] milk\n* [x] eggs\n• tea\nxylophone\n  ')).toEqual([
      { text: 'milk', done: false },
      { text: 'eggs', done: true },
      { text: 'tea', done: false },
      { text: 'xylophone', done: false },
    ])
    expect(fromLines(toLines(packing.entries))).toEqual(packing.entries)
  })

  it('finds every word anywhere in an item', () => {
    expect(matches(packing, 'STOVE pack')).toBe(true)
    expect(matches(packing, 'stove garage')).toBe(false)
    expect(matches(packing, ' ')).toBe(true)
  })

  it('writes a table, with cells pasted from a spreadsheet', async () => {
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'New table' }))
    const dialog = screen.getByRole('dialog', { name: 'New table' })
    expect(within(dialog).getByRole('button', { name: 'Save' })).toBeDisabled()
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Column 1' }), { target: { value: 'Date' } })
    fireEvent.paste(within(dialog).getByRole('textbox', { name: 'Date, row 1' }), { clipboardData: { getData: () => 'Mar 4\tOil change\nJul 19\tNew tires\n' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove Column 3' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add a row' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove row 3' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(api.createPrivateItem).toHaveBeenCalledWith({
        kind: 'table', title: '', text: undefined, entries: [], pinned: false, tags: [], rows: [['Date', ''], ['Mar 4', 'Oil change'], ['Jul 19', 'New tires']],
      }),
    )
  })

  it('shows a table, and keeps its rows when it is pinned', async () => {
    const rows = [['Date', 'Work'], ['Mar 4', 'Oil change']]
    vi.mocked(api.listPrivateItems).mockResolvedValue([{ ...garage, id: 'p3', kind: 'table', title: 'Truck', text: undefined, rows }])
    show()
    expect(await screen.findByRole('columnheader', { name: 'Work' })).toBeInTheDocument()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'oil mar' } })
    expect(screen.getByRole('cell', { name: 'Oil change' })).toBeInTheDocument()
    fireEvent.click(button('Pin Truck to the top'))
    await waitFor(() => expect(api.updatePrivateItem).toHaveBeenCalledWith('p3', expect.objectContaining({ kind: 'table', pinned: true, rows })))
  })

  it('reads copied cells, and grows a table no further than it can', () => {
    expect(fromCells('one cell, with "quotes"')).toBeUndefined()
    expect(fromCells('\tb\r\n"a\nb ""c"""\t\r\n')).toEqual([['', 'b'], ['a b "c"', '']])
    expect(withCells([['a', 'b'], ['c', 'd']], 1, 1, [['x', 'y'], ['z']])).toEqual([['a', 'b', ''], ['c', 'x', 'y'], ['', 'z', '']])
    const big = withCells([['']], 0, 0, Array.from({ length: 300 }, () => Array<string>(20).fill('x')))
    expect([big.length, big[0].length]).toEqual([200, 12])
  })
})
