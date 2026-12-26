import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { BenchmarkSends, BenchmarkShare } from '@/types/api'
import { ShareBenchmark, SharedBenchmarks } from './ShareBenchmark'

const sends: BenchmarkSends = {
  destination: 'ratings.toskar.ai',
  model: { id: 'qwen3-8b', format: 'gguf', quantization: 'Q4_K_M', runtime: 'llamacpp', backend: 'vulkan' },
  hardware: { platform: 'linux', architecture: 'amd64', vendor: 'amd', family: 'rx-7900-xtx', memory_type: 'dedicated', memory_bucket_gb: '16-32' },
  results: [{ workload: 'coding', prompt_band: '0-8k', speculation: 'none', offload: 'all', tokens_per_second: 62.5, runs: 2 }],
}
const one = (extra: Partial<BenchmarkShare> = {}): BenchmarkShare => ({ model_id: 'q', model_name: 'Qwen3 8B', shareable: true, sends, ...extra })

const show = (ui: ReactNode) => render(<QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>)

beforeEach(() => vi.restoreAllMocks())

describe('ShareBenchmark', () => {
  it('shows what would be sent before it can be shared', async () => {
    vi.spyOn(api, 'getBenchmarkShare').mockResolvedValue([one()])
    const share = vi.spyOn(api, 'shareBenchmark').mockResolvedValue([one({ shared_at: '2026-12-26T03:00:00Z' })])
    show(<ShareBenchmark jobId="j" />)
    const see = await screen.findByRole('button', { name: 'See what would be sent' })
    expect(screen.queryByRole('button', { name: 'Share' })).toBeNull()
    fireEvent.click(see)
    expect(screen.getByText('amd rx-7900-xtx · dedicated memory, 16-32 GB · linux amd64')).toBeInTheDocument()
    expect(screen.getByText(/"tokens_per_second": 62\.5/)).toBeInTheDocument()
    expect(share).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Share' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Shared')
    expect(share).toHaveBeenCalledWith('j')
    expect(screen.queryByRole('button', { name: 'Share' })).toBeNull()
  })

  it('says when nothing can be compared', async () => {
    vi.spyOn(api, 'getBenchmarkShare').mockResolvedValue([one({ shareable: false, sends: undefined })])
    show(<ShareBenchmark jobId="j" />)
    expect(await screen.findByText(/can’t be compared with others’/)).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })
})

describe('SharedBenchmarks', () => {
  it('lists a model once and takes it back', async () => {
    const mine = { model_id: 'q', model_name: 'Qwen3 8B', sent: sends, shared_at: '2026-12-26T03:00:00Z' }
    vi.spyOn(api, 'listSharedBenchmarks').mockResolvedValueOnce([mine, mine]).mockResolvedValue([])
    const back = vi.spyOn(api, 'withdrawBenchmarks').mockResolvedValue(undefined as never)
    show(<SharedBenchmarks />)
    fireEvent.click(await screen.findByRole('button', { name: 'Take back the results of Qwen3 8B' }))
    await waitFor(() => expect(screen.queryByText('Shared with the community')).toBeNull())
    expect(back).toHaveBeenCalledWith('q')
  })
})
