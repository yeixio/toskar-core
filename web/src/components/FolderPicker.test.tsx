import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import { FolderPicker } from './FolderPicker'

vi.mock('@/lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api')>()
  return { ...actual, api: { listFolders: vi.fn() } }
})

describe('choosing a folder (#1581)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.listFolders).mockImplementation(async (path: string) =>
      path === '/home/mike/Backups'
        ? { path, parent: '/home/mike', home: '/home/mike', folders: [] }
        : { path: '/home/mike', parent: '/home', home: '/home/mike', folders: [{ name: 'Backups', path: '/home/mike/Backups' }] },
    )
  })

  it('opens folders and uses the one chosen', async () => {
    const onChoose = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <FolderPicker onChoose={onChoose} onClose={() => {}} />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Backups' }))
    expect(await screen.findByText('No folders here.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Use this folder' }))
    await waitFor(() => expect(onChoose).toHaveBeenCalledWith('/home/mike/Backups'))
  })
})
