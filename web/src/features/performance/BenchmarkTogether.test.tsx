import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkTogether, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { TogetherResults } from './TogetherResults'
import { estimateBenchmarkMinutes } from './performanceFormat'

const result = (computers: Record<string, number>, speed: number, extra: Partial<BenchmarkTogether> = {}): BenchmarkTogether => ({
  model_id: 'small',
  computers: Object.entries(computers).map(([name, answers]) => ({ node_id: name, node_name: name, answers })),
  answers: Object.values(computers).reduce((a, b) => a + b, 0),
  seconds: 20,
  tok_per_sec: speed,
  ...extra,
})

const job = (together: BenchmarkTogether[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], together: true },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  together,
  created_at: '2026-12-23T00:00:00Z',
})

const on = (...ids: string[]) =>
  [{ id: 'small', display_name: 'Small', installed: true, installed_on: ids.map((id) => ({ node_id: id, node_name: id })) }] as Model[]

const panel = (models: Model[]) => {
  vi.spyOn(api, 'getModels').mockResolvedValue(models)
  vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
  vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
  vi.spyOn(api, 'getBenchmark').mockResolvedValue(job([]))
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BenchmarkPanel />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('TogetherResults', () => {
  it('compares all together with the fastest one alone', () => {
    render(<TogetherResults job={job([result({ Mac: 4 }, 40), result({ Rig: 4 }, 100), result({ Mac: 2, Rig: 6 }, 130)])} models={on('Mac', 'Rig')} />)
    expect(screen.getByText('30% faster than the fastest one alone')).toBeInTheDocument()
    expect(screen.getByText('All together')).toBeInTheDocument()
    expect(screen.getByText(/^8 answers? in .* · Mac: 2 and Rig: 6$/)).toBeInTheDocument()
  })

  it('says when it is no faster, and why a computer is missing', () => {
    render(
      <TogetherResults
        job={job([result({ Mac: 4 }, 40), result({ Old: 0 }, 0, { reason: 'failed', error: 'offline' }), result({ Rig: 4 }, 100), result({ Mac: 3, Rig: 5 }, 101)])}
        models={on('Mac', 'Rig')}
      />,
    )
    expect(screen.getByText('No faster than the fastest one alone')).toBeInTheDocument()
    expect(screen.getByText('A request failed')).toBeInTheDocument()
    expect(screen.queryByText('offline')).not.toBeInTheDocument()
  })

  it('says when no other computer has the model', () => {
    render(<TogetherResults job={job([{ model_id: 'small', answers: 0, seconds: 0, tok_per_sec: 0, reason: 'no_others' }])} models={on('Mac')} />)
    expect(screen.getByText(/No other computer that is on has this model/)).toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('offers it once two computers have a model', async () => {
    panel(on('Mac', 'Rig'))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    fireEvent.click(await screen.findByRole('button', { name: /Several computers together/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['small'], workload_ids: [], runs: 2, together: true }))
  })

  it('leaves it out with one computer', async () => {
    panel(on('Mac'))
    await screen.findByRole('button', { name: /Tools and pictures/ })
    expect(screen.queryByRole('button', { name: /Several computers together/ })).not.toBeInTheDocument()
  })

  it('counts it in the estimate', () => {
    expect(estimateBenchmarkMinutes(1, 0, 2, [], 0, false, false, false, true)).toBe(2)
  })
})
