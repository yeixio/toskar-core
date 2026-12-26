import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Message } from '@/types/api'
import { downloadBlob } from '@/lib/chatExport'
import { ShareAnswer } from './ShareAnswer'

vi.mock('@/lib/chatExport', () => ({ downloadBlob: vi.fn() }))

const message: Message = {
  id: 'a',
  conversation_id: 'c',
  role: 'assistant',
  content: 'Juneau.',
  created_at: '2026-12-26T00:00:00Z',
  meta: { sources: [{ kind: 'web', title: 'Alaska', url: 'https://alaska.gov' }], computer: 'Sam’s Mac' },
}
const writeText = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  writeText.mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
})

it('copies the answer alone', async () => {
  render(<ShareAnswer message={message} text="Juneau." question="Capital of Alaska?" modelName="Qwen" />)
  fireEvent.click(screen.getByRole('button', { name: 'Copy' }))
  expect(await screen.findByText('Copied')).toBeInTheDocument()
  expect(writeText).toHaveBeenCalledWith('Juneau.')
})

it('leaves the question out until it is chosen, and never names the computer', async () => {
  render(<ShareAnswer message={message} text="Juneau." question="Capital of Alaska?" modelName="Qwen" />)
  const copy = async () => {
    if (!screen.queryByRole('menu')) fireEvent.click(screen.getByRole('button', { name: 'Share' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Copy with sources' }))
    await waitFor(() => expect(writeText).toHaveBeenCalled())
    return writeText.mock.calls.pop()![0] as string
  }
  const plain = await copy()
  expect(plain).toContain('1. [Alaska](https://alaska.gov)')
  expect(plain).toContain('Written by Qwen with Toskar')
  expect(plain).not.toMatch(/Capital|Mac/)
  fireEvent.click(screen.getByRole('button', { name: 'Share' }))
  fireEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Include my question' }))
  expect(await copy()).toContain('> Capital of Alaska?')
})

it('saves Markdown, and says when something fails', async () => {
  render(<ShareAnswer message={message} text="Juneau." />)
  fireEvent.click(screen.getByRole('button', { name: 'Share' }))
  fireEvent.click(screen.getByRole('menuitem', { name: 'Save as Markdown' }))
  expect(await screen.findByText('Saved')).toBeInTheDocument()
  expect(vi.mocked(downloadBlob).mock.calls[0][0]).toBe('Toskar answer.md')
  writeText.mockRejectedValue(new Error('no'))
  fireEvent.click(screen.getByRole('button', { name: 'Copy' }))
  expect(await screen.findByText(/didn't work/)).toBeInTheDocument()
})
