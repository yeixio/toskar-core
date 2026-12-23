import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkJob, BenchmarkTurn, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { SessionResults, startAndEnd } from './SessionResults'

const turn = (n: number, extra: Partial<BenchmarkTurn> = {}): BenchmarkTurn => ({
  model_id: 'small',
  turn: n,
  prompt_tokens: n * 300,
  cached_tokens: (n - 1) * 300,
  tok_per_sec: 60 - n,
  wait_ms: 200 + n * 10,
  ...extra,
})

const job = (turns: BenchmarkTurn[], asked = turns.length): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], session: { turns: asked } },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  turns,
  created_at: '2026-12-23T00:00:00Z',
})

const many = (n: number) => Array.from({ length: n }, (_, i) => turn(i + 1))
const models = [{ id: 'small', display_name: 'Small', installed: true }] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('startAndEnd', () => {
  it('compares the middle of the first and last three messages', () => {
    const turns = many(10)
    turns[1] = turn(2, { tok_per_sec: 5 })
    expect(startAndEnd(turns)).toEqual({ turn: 10, tokens: 3000, first: 57, last: 51, firstWait: 220, lastWait: 290 })
    expect(startAndEnd(many(3))).toBeNull()
  })
})

describe('SessionResults', () => {
  it('shows how the chat began and ended, the chart, and every message', () => {
    render(<SessionResults job={job(many(10))} models={models} />)
    expect(screen.getByText(/By message 10, with 3,000 tokens in the chat, writing went from 58\.0 to 51\.0 tokens a second/)).toBeInTheDocument()
    expect(screen.getByRole('img', { name: /Small/ }).querySelectorAll('title')).toHaveLength(10)
    expect(within(screen.getByRole('table')).getAllByRole('row')).toHaveLength(11)
    expect(screen.queryByText(/The chat ended at message/)).not.toBeInTheDocument()
  })

  it('says when the chat filled the window, and when a message failed', () => {
    const { rerender } = render(<SessionResults job={job(many(8), 24)} models={models} />)
    expect(screen.getByText(/The chat ended at message 8/)).toBeInTheDocument()
    rerender(
      <SessionResults job={job([...many(5), turn(6, { reason: 'failed', error: 'out of memory', tok_per_sec: 0 })], 24)} models={models} />,
    )
    expect(screen.getByText('A request failed')).toBeInTheDocument()
    expect(screen.queryByText(/The chat ended at message/)).not.toBeInTheDocument()
    expect(screen.queryByText('out of memory')).not.toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts a long chat without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job(many(4)))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    fireEvent.click(await screen.findByRole('button', { name: /A long chat/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['small'], workload_ids: [], runs: 2, session: { turns: 24 } }))
  })
})
