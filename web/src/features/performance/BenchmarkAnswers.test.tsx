import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkAnswers, BenchmarkJob, Model } from '@/types/api'
import { AnswersResults } from './AnswersResults'
import { BenchmarkPanel } from './BenchmarkPanel'
import { estimateBenchmarkMinutes } from './performanceFormat'

const result = (id: string, right: number, more: Partial<BenchmarkAnswers> = {}): BenchmarkAnswers => ({
  model_id: id,
  right,
  of: 39,
  kinds: [{ kind: 'math', right: 7, of: 10 }],
  wrong: [
    { question: 'How many marbles?', answer: '12', solution: '24' },
    { question: 'Who has the fish?', answer: '', solution: 'Ben' },
  ],
  seconds: 90,
  ...more,
})

const job = (answers: BenchmarkAnswers[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], answers: true },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  answers,
  created_at: '2026-12-28T00:00:00Z',
})

const models = [
  { id: 'small', display_name: 'Small', installed: true },
  { id: 'big', display_name: 'Big', installed: true },
] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('AnswersResults', () => {
  it('lists the best model first, and what it got wrong on request', () => {
    render(<AnswersResults job={job([result('small', 20), result('big', 37)])} models={models} />)
    expect(screen.getAllByRole('heading', { level: 4 }).map((h) => h.textContent)).toEqual(['Big', 'Small'])
    expect(screen.getByText('37 of 39 right')).toBeInTheDocument()
    expect(screen.queryByText('How many marbles?')).not.toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: 'Show what it got wrong' })[0])
    expect(screen.getByText('How many marbles?')).toBeInTheDocument()
    expect(screen.getByText('Its answer: 12')).toBeInTheDocument()
    expect(screen.getByText('It gave no final answer')).toBeInTheDocument()
    expect(screen.getByText('Right answer: 24')).toBeInTheDocument()
  })

  it('says why a model has no score', () => {
    render(<AnswersResults job={job([result('small', 0, { of: 0, reason: 'load', error: 'no room' })])} models={models} />)
    expect(screen.getByText("The model couldn't start with room for this")).toBeInTheDocument()
    expect(screen.queryByText(/of 39 right|of 0 right/)).not.toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts it without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job([result('small', 20)]))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    fireEvent.click(await screen.findByRole('button', { name: /Right answers/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['small'], workload_ids: [], runs: 2, answers: true }))
  })

  it('counts it in the estimate', () => {
    expect(estimateBenchmarkMinutes(1, 0, 2, [], 0, false, false, false, false, 39)).toBe(4)
  })
})
