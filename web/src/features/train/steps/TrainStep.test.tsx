import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SpecializedAIView, TrainingJob } from '@/types/api'
import { TrainStep } from './TrainStep'

function show(progress: TrainingJob['progress']) {
  const job = {
    id: 'j', ai_id: 'a', revision: 2, node_id: 'n', node_name: 'Studio', backend: 'peft', state: 'training', progress,
    hyper: { method: 'lora', epochs: 3 }, created_at: '2026-12-23T10:00:00Z',
  } as TrainingJob
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TrainStep view={{ jobs: [job] } as unknown as SpecializedAIView} onNext={vi.fn()} />
    </QueryClientProvider>,
  )
}

describe('TrainStep', () => {
  it('shows the current step', () => {
    show({ iter: 5, iters: 10, detail: 'Training step' })
    expect(screen.getByText('Training step')).toBeInTheDocument()
  })

  it('says when a run waits for another program', () => {
    show({ iter: 5, iters: 10, detail: 'Paused by the daemon', paused: true })
    expect(screen.getByText('Paused while another program uses the graphics card')).toBeInTheDocument()
    expect(screen.queryByText('Paused by the daemon')).not.toBeInTheDocument()
    expect(screen.getByText('step 5 of 10')).toBeInTheDocument()
  })
})
