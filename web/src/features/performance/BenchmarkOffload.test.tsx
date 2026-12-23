import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkOffload, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { OffloadResults } from './OffloadResults'
import { estimateBenchmarkMinutes } from './performanceFormat'

const split = (layers: number, speed: number, extra: Partial<BenchmarkOffload> = {}): BenchmarkOffload => ({
  model_id: 'big',
  layers,
  layers_total: 48,
  tok_per_sec: speed,
  prompt_tok_per_sec: speed * 10,
  wait_ms: 1500,
  gpu_memory_bytes: layers * 2 ** 28,
  ...extra,
})

const job = (offloads: BenchmarkOffload[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['big'], workload_ids: [], offload: true },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  offloads,
  created_at: '2026-12-23T00:00:00Z',
})

const models = [{ id: 'big', display_name: 'Big', installed: true }] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('OffloadResults', () => {
  it('shows each split, and the one that did not fit', () => {
    render(
      <OffloadResults
        job={job([split(48, 60), split(24, 0, { reason: 'load', error: 'out of memory' }), split(0, 5, { gpu_memory_bytes: 0 })])}
        models={models}
      />,
    )
    expect(screen.getByText('48 of 48 layers on the graphics card')).toBeInTheDocument()
    expect(screen.getByText('60.0 tok/s')).toBeInTheDocument()
    expect(screen.getByText(/first word after .* · 12.* on the card/)).toBeInTheDocument()
    expect(screen.getByText("The model couldn't start with room for this")).toBeInTheDocument()
    expect(screen.queryByText('out of memory')).not.toBeInTheDocument()
    expect(screen.getByText('All on the processor')).toBeInTheDocument()
  })

  it('says when there is no card to compare with', () => {
    render(
      <OffloadResults
        job={job([{ model_id: 'big', layers: 0, tok_per_sec: 0, prompt_tok_per_sec: 0, wait_ms: 0, reason: 'no_card' }])}
        models={models}
      />,
    )
    expect(screen.getByText(/doesn't run on a graphics card here/)).toBeInTheDocument()
    expect(screen.queryByText('All on the processor')).not.toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts it without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job([split(48, 60)]))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Big' }))
    fireEvent.click(await screen.findByRole('button', { name: /Partly on the graphics card/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['big'], workload_ids: [], runs: 2, offload: true }))
  })

  it('counts every split in the estimate', () => {
    expect(estimateBenchmarkMinutes(1, 0, 2, [], 0, false, true)).toBe(5)
  })
})
