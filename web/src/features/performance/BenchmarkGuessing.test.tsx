import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkGuess, BenchmarkJob, Model } from '@/types/api'
import { BenchmarkPanel } from './BenchmarkPanel'
import { compareGuesses, GuessingResults } from './GuessingResults'
import { estimateBenchmarkMinutes } from './performanceFormat'

const both = (task: string, on: number, off: number): BenchmarkGuess[] => [
  { model_id: 'small', task, guessing: true, with: 'chat', tok_per_sec: on, draft_tokens: 200, draft_accepted: 150 },
  { model_id: 'small', task, guessing: false, tok_per_sec: off },
]

const job = (guesses: BenchmarkGuess[]): BenchmarkJob => ({
  id: 'j',
  status: 'completed',
  request: { model_ids: ['small'], workload_ids: [], guessing: true },
  progress: { percent: 100, phase: 'completed', completed_steps: 1, total_steps: 1 },
  samples: [],
  summaries: [],
  winners: {},
  guesses,
  created_at: '2026-12-23T00:00:00Z',
})

const models = [{ id: 'small', display_name: 'Small', installed: true }] as Model[]

beforeEach(() => {
  vi.restoreAllMocks()
  useUIStore.setState({ advancedMode: false })
})

describe('compareGuesses', () => {
  it('pairs the two ways, and compares only what has both', () => {
    const rows = compareGuesses([
      ...both('new_text', 50, 40),
      both('edit_text', 60, 40)[0],
      ...both('edit_code', 60, 40).map((g) => (g.guessing ? g : { ...g, tok_per_sec: 0, reason: 'failed' })),
    ])
    expect(rows.map((r) => [r.task, r.gain])).toEqual([
      ['new_text', 0.25],
      ['edit_text', null],
      ['edit_code', null],
    ])
  })
})

describe('GuessingResults', () => {
  it('says how much faster each kind of writing is', () => {
    render(<GuessingResults job={job([...both('new_text', 40.5, 40), ...both('edit_text', 80, 40), ...both('edit_code', 36, 40)])} models={models} />)
    expect(screen.getByText('It guesses from text already in the chat.')).toBeInTheDocument()
    expect(screen.getByText('About the same')).toBeInTheDocument()
    expect(screen.getByText('100% faster with guessing')).toBeInTheDocument()
    expect(screen.getByText('10% slower with guessing')).toBeInTheDocument()
    expect(screen.getAllByText('It kept 75% of its guesses.')).toHaveLength(3)
    expect(screen.queryByText(/turn off Guess ahead/)).not.toBeInTheDocument()
  })

  it('says how to turn it off when it is mostly slower', () => {
    render(<GuessingResults job={job([...both('new_text', 30, 40), ...both('edit_text', 30, 40), ...both('edit_code', 60, 40)])} models={models} />)
    expect(screen.getByText(/turn off Guess ahead/)).toBeInTheDocument()
  })

  it('says when a model has nothing to compare', () => {
    render(<GuessingResults job={job([{ model_id: 'small', guessing: true, tok_per_sec: 0, reason: 'no_guessing' }])} models={models} />)
    expect(screen.getByText(/doesn't guess ahead on this computer/)).toBeInTheDocument()
    expect(screen.queryByText('Guessing on')).not.toBeInTheDocument()
  })
})

describe('BenchmarkPanel', () => {
  it('starts the comparison without any workload', async () => {
    vi.spyOn(api, 'getModels').mockResolvedValue(models)
    vi.spyOn(api, 'listBenchmarkWorkloads').mockResolvedValue([{ id: 'chat', name: 'Chat', description: '', prompts: [] }])
    vi.spyOn(api, 'listBenchmarks').mockResolvedValue([])
    vi.spyOn(api, 'getBenchmark').mockResolvedValue(job(both('new_text', 50, 40)))
    const start = vi.spyOn(api, 'startBenchmark').mockResolvedValue(job([]))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BenchmarkPanel />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Small' }))
    fireEvent.click(await screen.findByRole('button', { name: /Guessing ahead, on and off/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Run benchmark' }))
    await waitFor(() => expect(start).toHaveBeenCalledWith({ model_ids: ['small'], workload_ids: [], runs: 2, guessing: true }))
  })

  it('counts both ways in the estimate', () => {
    expect(estimateBenchmarkMinutes(1, 0, 2)).toBe(0)
    expect(estimateBenchmarkMinutes(1, 0, 2, [], 0, true)).toBe(3)
  })
})
