import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import type { Dependency } from '@/types/api'
import { DependencyList } from './Dependencies'

vi.mock('@/lib/api', () => ({ api: { getDependencies: vi.fn(), updateDependency: vi.fn(), setDependencyUpdates: vi.fn() } }))

const dep = (id: string, updates: Dependency['updates']): Dependency => ({ id, name: id, installed: true, version: '1', updates, state: 'current', can_update: false })

function list(checked = true) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DependencyList checked={checked} onToggle={vi.fn()} />
    </QueryClientProvider>,
  )
}

describe('DependencyList (#1574)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.getDependencies).mockResolvedValue({
      automatic_updates: true,
      dependencies: [dep('llamacpp', 'automatic'), dep('reolink-cli', 'off'), dep('kitten', 'with_toskar')],
    })
    vi.mocked(api.setDependencyUpdates).mockReset().mockResolvedValue(dep('llamacpp', 'off'))
  })

  it('keeps one program at its version, or puts it back on automatic', async () => {
    list()
    fireEvent.click(await screen.findByRole('button', { name: 'Keep this version' }))
    await waitFor(() => expect(api.setDependencyUpdates).toHaveBeenCalledWith('llamacpp', 'off'))
    expect(screen.getByText(/Kept at this version/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Update automatically' }))
    await waitFor(() => expect(api.setDependencyUpdates).toHaveBeenCalledWith('reolink-cli', 'automatic'))
    expect(screen.getAllByRole('button', { name: /Keep this version|Update automatically/ })).toHaveLength(2)
  })

  it('offers no choice per program while automatic updates are off for all', async () => {
    list(false)
    await screen.findByText('llamacpp')
    expect(screen.queryByRole('button', { name: 'Keep this version' })).toBeNull()
  })
})
