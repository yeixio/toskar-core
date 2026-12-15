import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import { ChatMarkdown } from './ChatMarkdown'
import { parseReport, reportNote } from './reportSpec'

vi.mock('@/lib/api', async (orig) => {
  const real = await orig<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, getReport: vi.fn(), getSettings: vi.fn(), sendReport: vi.fn() } }
})

const answer =
  'Here is a draft. Review it and press Send if it looks right.\n\n```report\nImage generation fails with "out of memory" every time\nI asked for a picture of a fox twice in this chat. Both times it said: out of memory. Model: FLUX.2 klein 4B.\n```'

describe('reports drafted in a chat (#1429)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.getReport).mockResolvedValue({ version: '1.17.0', contract: '1.159', os: 'linux', arch: 'amd64', log: [] } as never)
    vi.mocked(api.getSettings).mockResolvedValue({ problem_reports: true } as never)
  })

  it('reads the first line as the problem and the rest as the note', () => {
    expect(parseReport('\n# Voice stops after a minute\nIt happens in the car.')).toEqual({ problem: 'Voice stops after a minute', note: 'It happens in the car.' })
    expect(parseReport('  \n ')).toBeNull()
    expect(reportNote({ problem: 'A', note: '' })).toBe('A')
  })

  it('shows a card that opens the review, filled in, and sends nothing itself', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={['/chat']}>
          <ChatMarkdown text={answer} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const card = screen.getByTestId('chat-report')
    expect(card).toHaveTextContent('Image generation fails with "out of memory" every time')
    expect(card).toHaveTextContent('Nothing is sent until you press Send.')
    expect(api.sendReport).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Review and send' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.querySelector('textarea')?.value).toMatch(/^Image generation fails with "out of memory" every time\n\nI asked for a picture/)
    expect(api.sendReport).not.toHaveBeenCalled()
  })
})
