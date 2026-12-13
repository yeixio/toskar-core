import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { RestoreBackup } from './RestoreBackup'

vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    api: { ...actual.api, getRestoreStatus: vi.fn(), restoreBackup: vi.fn(), cancelRestore: vi.fn(), uploadBackup: vi.fn() },
  }
})

function show(backups = [{ name: 'b', path: '/backups/toskar-1.toskarbackup', size: 10, created_at: '2026-12-12T09:00:00Z' }]) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <RestoreBackup backups={backups} />
    </QueryClientProvider>,
  )
}

describe('RestoreBackup', () => {
  beforeEach(() => {
    vi.mocked(api.getRestoreStatus).mockResolvedValue({ staged: false })
    vi.mocked(api.restoreBackup).mockResolvedValue({ staged: true, created_at: '2026-12-12T09:00:00Z', restarting: true })
    vi.mocked(api.uploadBackup).mockResolvedValue({ path: '/data/restore-uploads/upload.toskarbackup' })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
  })

  it('restores a backup from the folder and starts again', async () => {
    show()
    fireEvent.change(screen.getByLabelText('Its passphrase'), { target: { value: 'correct horse' } })
    fireEvent.click(screen.getByRole('button', { name: 'Restore and start again' }))
    await waitFor(() =>
      expect(api.restoreBackup).toHaveBeenCalledWith({ path: '/backups/toskar-1.toskarbackup', passphrase: 'correct horse', restart_now: true }),
    )
    expect(await screen.findByText(/starting again with the restored backup/)).toBeInTheDocument()
  })

  it('sends a file from this browser first, as on a new computer', async () => {
    show([])
    const file = new File(['x'], 'old.toskarbackup')
    fireEvent.change(screen.getByLabelText('Backup file'), { target: { files: [file] } })
    fireEvent.change(screen.getByLabelText('Its passphrase'), { target: { value: 'pw' } })
    fireEvent.click(screen.getByRole('button', { name: 'Restore and start again' }))
    await waitFor(() => expect(api.uploadBackup).toHaveBeenCalledWith(file))
    expect(api.restoreBackup).toHaveBeenCalledWith({ path: '/data/restore-uploads/upload.toskarbackup', passphrase: 'pw', restart_now: true })
  })

  it('says when a backup is waiting, and can drop it', async () => {
    vi.mocked(api.getRestoreStatus).mockResolvedValue({ staged: true, created_at: '2026-12-12T09:00:00Z' })
    vi.mocked(api.cancelRestore).mockResolvedValue({ staged: false })
    show()
    fireEvent.click(await screen.findByRole('button', { name: "Don't restore" }))
    await waitFor(() => expect(api.cancelRestore).toHaveBeenCalled())
  })
})
