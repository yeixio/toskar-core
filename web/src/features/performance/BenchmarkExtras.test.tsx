import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkExtra, BenchmarkJob, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { ExtrasResults } from './ExtrasResults'
import { estimateBenchmarkMinutes } from './performanceFormat'

const extra = (kind: string, tokens: number, wait: number, next: number, more: Partial<BenchmarkExtra> = {}): BenchmarkExtra => ({
  model_id: 'small',
  with: kind,
  prompt_tokens: tokens,
  wait_ms: wait,
  next_wait_ms: next,
  tok_per_sec: 42,
  ...more,
})

const job = (extras: BenchmarkExtra[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], extras: true },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  extras,
  created_at: '2026-12-23T00:00:00Z',
})

const models = [{ id: 'small', display_name: 'Small', installed: true }] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('ExtrasResults', () => {
  it('shows what each kind adds, and what the model cannot do', () => {
    render(
      <ExtrasResults
        job={job([extra('plain', 60, 200, 150), extra('tools', 6500, 4000, 300), extra('picture', 0, 0, 0, { reason: 'no_pictures' })])}
        models={models}
      />,
    )
    const rows = within(screen.getByRole('table')).getAllByRole('row')
    expect(rows).toHaveLength(4)
    expect(rows[2]).toHaveTextContent(/With Toskar's tools6,500/)
    expect(rows[3]).toHaveTextContent("With a pictureThis model can't see pictures")
    expect(screen.getByText(/The next message is quicker/)).toBeInTheDocument()
  })

  it('does not say it remembers when it does not', () => {
    render(<ExtrasResults job={job([extra('tools', 6500, 4000, 3900)])} models={models} />)
    expect(screen.queryByText(/The next message is quicker/)).not.toBeInTheDocument()
  })

  it('says why a model was not measured', () => {
    render(<ExtrasResults job={job([extra('', 0, 0, 0, { with: undefined, reason: 'load', error: 'no room' })])} models={models} />)
    expect(screen.getByText("The model couldn't start with room for this")).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts it without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job([extra('plain', 60, 200, 150)]))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    fireEvent.click(await screen.findByRole('button', { name: /Tools and pictures/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['small'], workload_ids: [], runs: 2, extras: true }))
  })

  it('counts it in the estimate', () => {
    expect(estimateBenchmarkMinutes(1, 0, 2, [], 0, false, false, true)).toBe(2)
  })
})
