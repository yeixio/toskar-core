import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { ChatKeep } from './ChatKeep'

vi.mock('@/lib/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/lib/api')>()
  return { ...real, api: { ...real.api, updateSettings: vi.fn() } }
})

function show(days: number, from?: string) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <ChatKeep days={days} from={from} />
    </QueryClientProvider>,
  )
}

const choose = (value: string) => fireEvent.change(screen.getByRole('combobox'), { target: { value } })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.updateSettings).mockResolvedValue({} as never)
})

it('asks before chats are deleted, and can be canceled', async () => {
  show(0)
  choose('90')
  expect(screen.getByRole('alertdialog')).toHaveTextContent("Delete everyone's chats 90 days after their last use?")
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(screen.getByRole('combobox')).toHaveValue('0')
  expect(api.updateSettings).not.toHaveBeenCalled()
  choose('90')
  fireEvent.click(screen.getByRole('button', { name: 'Delete them automatically' }))
  await waitFor(() => expect(api.updateSettings).toHaveBeenCalledWith({ chat_keep_days: 90 }))
})

it('asks for a shorter time, and not for a longer one or to keep chats', async () => {
  show(90)
  choose('30')
  expect(screen.getByRole('alertdialog')).toBeInTheDocument()
  choose('365')
  expect(screen.queryByRole('alertdialog')).toBeNull()
  await waitFor(() => expect(api.updateSettings).toHaveBeenCalledWith({ chat_keep_days: 365 }))
})

it('says when deleting begins', () => {
  show(90, new Date(Date.now() + 3_600_000).toISOString())
  expect(screen.getByText(/Deleting begins/)).toBeInTheDocument()
})
