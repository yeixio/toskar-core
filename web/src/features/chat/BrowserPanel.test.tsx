import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import type { BrowserView } from '@/types/api'
import { BrowserPanel } from './BrowserPanel'
import { useBrowserView } from './useBrowserView'

const open: BrowserView = { open: true, version: 3, url: 'https://shop.example/cart?x=1', title: 'Your cart', taken_over: false, frame: 'AAAA', width: 1280, height: 900 }

function Panel({ first, onStop = () => {} }: { first: BrowserView; onStop?: () => void }) {
  const [view, setView] = useState(first)
  return <BrowserPanel conversationId="c1" view={view} onView={setView} onStop={onStop} />
}

describe('BrowserPanel (#1370)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
  })
  afterEach(() => vi.restoreAllMocks())

  it('shows the page, its site, and what Toskar is doing', () => {
    const onStop = vi.fn()
    render(<Panel first={{ ...open, doing: 'clicking', target: 'Add to cart' }} onStop={onStop} />)
    expect(screen.getByRole('img', { name: 'The page Toskar is on: Your cart' })).toHaveAttribute('src', 'data:image/jpeg;base64,AAAA')
    expect(screen.getByText('shop.example')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Clicking “Add to cart”')
    fireEvent.click(screen.getByRole('button', { name: 'Hide page' }))
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    expect(onStop).toHaveBeenCalled()
  })

  it('takes over, types on the page, and hands it back', async () => {
    vi.spyOn(api, 'takeOverBrowser').mockResolvedValue({ ...open, frame: undefined, taken_over: true, asked: 'Sign in' })
    const handBack = vi.spyOn(api, 'handBackBrowser').mockResolvedValue({ ...open, frame: undefined })
    const input = vi.spyOn(api, 'browserInput').mockResolvedValue(null)
    render(<Panel first={{ ...open, asked: 'Sign in' }} />)
    expect(screen.getByRole('status')).toHaveTextContent('Toskar needs you: Sign in')
    fireEvent.click(screen.getByRole('button', { name: 'Take over' }))
    const page = await screen.findByRole('textbox', { name: /^Page: Your cart/ })
    expect(page).toHaveFocus()
    expect(screen.getByText('https://shop.example/cart?x=1')).toBeInTheDocument()
    fireEvent.keyDown(page, { key: 'a', code: 'KeyA', keyCode: 65 })
    await waitFor(() => expect(input).toHaveBeenCalledWith('c1', [expect.objectContaining({ type: 'keydown', text: 'a' })]))
    // A paste, or a phone's keyboard, brings text without keys.
    fireEvent.input(page, { target: { value: 'fern@example.com' } })
    await waitFor(() => expect(input).toHaveBeenCalledWith('c1', [{ type: 'text', text: 'fern@example.com' }]))
    expect(page).toHaveValue('')
    fireEvent.keyDown(page, { key: 'Escape', shiftKey: true })
    expect(screen.getByRole('button', { name: 'Hand back' })).toHaveFocus()
    fireEvent.click(screen.getByRole('button', { name: 'Hand back' }))
    await waitFor(() => expect(handBack).toHaveBeenCalledWith('c1', true))
    expect(await screen.findByRole('button', { name: 'Take over' })).toBeInTheDocument()
  })

  it('can say no to what Toskar asks', async () => {
    const handBack = vi.spyOn(api, 'handBackBrowser').mockResolvedValue({ ...open, frame: undefined })
    render(<Panel first={{ ...open, asked: 'Sign in' }} />)
    fireEvent.click(screen.getByRole('button', { name: 'Not now' }))
    await waitFor(() => expect(handBack).toHaveBeenCalledWith('c1', false))
  })
})

describe('useBrowserView (#1370)', () => {
  afterEach(() => vi.restoreAllMocks())

  it('asks once, follows once a step begins, and keeps the last picture', async () => {
    const answers: (BrowserView | null)[] = [{ open: false, version: 0, taken_over: false }]
    const asked = vi.spyOn(api, 'browserView').mockImplementation(async (_id, _after, signal) => {
      const next = answers.shift()
      if (next !== undefined) return next
      return new Promise((_, reject) => signal?.addEventListener('abort', () => reject(new Error('aborted'))))
    })
    let expectStep = () => {}
    function Probe() {
      const { view, expect: begin } = useBrowserView('c1')
      expectStep = begin
      return <p>{`${view.open} ${view.version} ${view.frame ?? 'none'}`}</p>
    }
    render(<Probe />)
    await waitFor(() => expect(asked).toHaveBeenCalledTimes(1))
    await screen.findByText('false 0 none')
    answers.push(open, { ...open, version: 4, frame: undefined })
    act(() => expectStep())
    expect(await screen.findByText('true 4 AAAA')).toBeInTheDocument()
    expect(asked.mock.calls.map((c) => c[1])).toEqual([0, 0, 3, 4])
  })
})
