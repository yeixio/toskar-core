import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkPoint, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { linesOf, SweepResults } from './SweepResults'

const point = (concurrency: number, extra: Partial<BenchmarkPoint> = {}): BenchmarkPoint => ({
  model_id: 'small',
  fingerprint: 'aaa',
  prompt_tokens: 512,
  concurrency,
  slots: 4,
  tok_per_sec: 50 + concurrency * 10,
  user_tok_per_sec: 60 / concurrency,
  prompt_tok_per_sec: 800,
  wait_ms: 400,
  ...extra,
})

const job = (points: BenchmarkPoint[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], sweep: {} },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  points,
  fingerprints: { aaa: { id: 'aaa', model_id: 'small', runtime: 'llamacpp', runtime_version: 'b9000', window: 1024, slots: 4 } },
  created_at: '2026-12-21T00:00:00Z',
})

const models = [{ id: 'small', display_name: 'Small', installed: true }] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('linesOf', () => {
  it('never puts two setups or two lengths on one line', () => {
    const lines = linesOf([point(4), point(1), point(1, { fingerprint: 'bbb' }), point(1, { prompt_tokens: 4096 })])
    expect(lines.map((l) => l.points.map((p) => p.concurrency))).toEqual([[1, 4], [1], [1]])
  })
})

describe('SweepResults', () => {
  it('shows the best point, the chart, and why a point is missing', () => {
    render(
      <SweepResults
        job={job([point(1), point(8), point(1, { prompt_tokens: 4096, reason: 'load', error: 'not enough memory', tok_per_sec: 0 })])}
        models={models}
      />,
    )
    expect(screen.getByText(/with 8 at once: 130 tokens a second together, 7.5 for each person/)).toBeInTheDocument()
    // Eight at once waited their turn, so only the first is drawn.
    expect(screen.getByRole('img', { name: /Small/ }).querySelectorAll('title')).toHaveLength(1)
    expect(within(screen.getByRole('table')).getByText("The model couldn't start with room for this")).toBeInTheDocument()
    expect(screen.queryByText('not enough memory')).not.toBeInTheDocument()
    expect(screen.getByText(/answers 4 requests at a time here/)).toBeInTheDocument()
    expect(screen.queryByText('What this was measured with')).not.toBeInTheDocument()
  })

  it('shows the energy only when the graphics card says it', () => {
    const { unmount } = render(<SweepResults job={job([point(1)])} models={models} />)
    expect(screen.queryByText(/Energy/)).not.toBeInTheDocument()
    unmount()
    render(<SweepResults job={job([point(1, { card_watts: 180, card_joules_per_token: 3.6 }), point(4)])} models={models} />)
    expect(screen.getByRole('columnheader', { name: 'Energy (Wh per 1,000 tokens)' })).toBeInTheDocument()
    // 3.6 J a token is 1 Wh for a thousand; the point without a reading has a dash.
    const cells = within(screen.getByRole('table')).getAllByRole('row').slice(1).map((r) => r.lastElementChild?.textContent)
    expect(cells).toEqual(['1', '—'])
  })

  it('shows the memory only when the runtime says it (#964)', () => {
    const { unmount } = render(<SweepResults job={job([point(1)])} models={models} />)
    expect(screen.queryByRole('columnheader', { name: 'Memory' })).not.toBeInTheDocument()
    unmount()
    render(<SweepResults job={job([point(1, { memory_bytes: 6 * 1024 ** 3 }), point(4)])} models={models} />)
    expect(screen.getByRole('columnheader', { name: 'Memory' })).toBeInTheDocument()
    const cells = within(screen.getByRole('table')).getAllByRole('row').slice(1).map((r) => r.lastElementChild?.textContent)
    expect(cells).toEqual(['6 GB', '—'])
  })

  it('says what it was measured with in advanced mode', () => {
    useUIStore.setState({ advancedMode: true })
    render(<SweepResults job={job([point(1)])} models={models} />)
    expect(screen.getByText(/llama.cpp b9000 · 1,024-token window × 4/)).toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts a sweep without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job([point(1)]))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    expect(screen.getByRole('button', { name: 'Run benchmark' })).toBeDisabled()
    fireEvent.click(await screen.findByRole('button', { name: /Several people at once/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() =>
      expect(start).toHaveBeenCalledWith({
        model_ids: ['small'],
        workload_ids: [],
        runs: 2,
        sweep: { concurrency: [1, 2, 4, 8], prompt_tokens: [512, 4096, 16384] },
      }),
    )
  })
})
