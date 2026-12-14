import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import { ChatImport } from './ChatImport'

vi.mock('@/lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api')>()
  return {
    ...actual,
    api: {
      getChatImports: vi.fn().mockResolvedValue({ imported: 0 }),
      previewChatImport: vi.fn(),
      importChats: vi.fn(),
      listProjects: vi.fn().mockResolvedValue([]),
      getImportSuggestions: vi.fn().mockResolvedValue({ state: 'idle', suggestions: [] }),
    },
  }
})

describe('importing an export with projects (#1578)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
    vi.mocked(api.previewChatImport).mockResolvedValue({
      source: 'chatgpt',
      messages: 2,
      chats: [{ index: 0, title: 'Seeds', messages: 2, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', project: 'ChatGPT project 1' }],
      projects: [{ name: 'ChatGPT project 1', chats: 1 }],
    })
    vi.mocked(api.importChats).mockResolvedValue({ source: 'chatgpt', imported: 1, messages: 2, projects: 1 })
  })

  it('offers to make the projects, and says it did', async () => {
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ChatImport />
      </QueryClientProvider>,
    )
    const file = new File(['[]'], 'export.zip')
    fireEvent.change(screen.getByLabelText('Choose an export file'), { target: { files: [file] } })
    expect(await screen.findByText('Projects in this export: ChatGPT project 1.')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Make them projects in Toskar too' })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Import 1 chat' }))
    await waitFor(() => expect(api.importChats).toHaveBeenCalledWith(file, [0], undefined, true))
    expect(await screen.findByText(/Made 1 project\./)).toBeInTheDocument()
  })

  it('puts the chats in a project already in Toskar', async () => {
    vi.mocked(api.listProjects).mockResolvedValue([{ id: 'p1', name: 'Garden' }] as Awaited<ReturnType<typeof api.listProjects>>)
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ChatImport />
      </QueryClientProvider>,
    )
    const file = new File(['[]'], 'export.zip')
    fireEvent.change(screen.getByLabelText('Choose an export file'), { target: { files: [file] } })
    fireEvent.change(await screen.findByRole('combobox', { name: 'Put them in a project' }), { target: { value: 'p1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Import 1 chat' }))
    await waitFor(() => expect(api.importChats).toHaveBeenCalledWith(file, [0], 'p1', true))
  })
})
