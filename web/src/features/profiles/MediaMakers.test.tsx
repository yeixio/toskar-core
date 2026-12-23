import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { OrchestrationPolicy } from '@/types/api'
import { MediaMakers } from './MediaMakers'

vi.mock('@/lib/api', () => ({ api: { getMe: vi.fn(), listComfyWorkflows: vi.fn() } }))

function renderIt(value: OrchestrationPolicy, onChange = vi.fn()) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MediaMakers value={value} onChange={onChange} />
    </QueryClientProvider>,
  )
  return onChange
}

function role(name: 'admin' | 'member') {
  vi.mocked(api.getMe).mockResolvedValue({ person: { role: name } } as Awaited<ReturnType<typeof api.getMe>>)
}

describe('MediaMakers', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    role('admin')
    vi.mocked(api.listComfyWorkflows).mockResolvedValue([
      { name: 'upscale', inputs: { image: { node: '1', field: 'image' } }, nodes: 4 },
      { name: 'watercolor', inputs: { prompt: { node: '6', field: 'text' } }, nodes: 9 },
    ])
  })

  it('offers the workflows that take a prompt, for pictures and clips', async () => {
    const onChange = renderIt({ effort: 'fast' })
    const pictures = await screen.findByLabelText('New pictures are made with')
    expect(screen.queryByRole('option', { name: 'ComfyUI: upscale' })).not.toBeInTheDocument()
    fireEvent.change(pictures, { target: { value: 'comfyui:watercolor' } })
    expect(onChange).toHaveBeenCalledWith({ effort: 'fast', picture_maker: 'comfyui:watercolor' })
    fireEvent.change(screen.getByLabelText('New clips are made with'), { target: { value: 'built_in' } })
    expect(onChange).toHaveBeenLastCalledWith({ effort: 'fast', clip_maker: 'built_in' })
  })

  it('shows a workflow that was removed as the default', async () => {
    renderIt({ picture_maker: 'comfyui:gone' })
    expect(await screen.findByLabelText('New pictures are made with')).toHaveValue('')
  })

  it('stays out of the way for Members, and without workflows', async () => {
    role('member')
    renderIt({})
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(api.listComfyWorkflows).not.toHaveBeenCalled()
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
  })
})
