import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { parseModelFailure } from './modelFailure'
import { ModelFailureNotice } from './ModelFailureNotice'

describe('parseModelFailure', () => {
  it('reads a structured model failure and ignores other errors', () => {
    const failure = parseModelFailure(
      JSON.stringify({
        kind: 'model_health',
        reason: 'oom',
        message: 'This model likely ran out of safe memory on this computer. Toskar stopped it to keep the system stable.',
        interrupted: true,
      }),
    )
    expect(failure?.reason).toBe('oom')
    expect(parseModelFailure('connection refused')).toBeNull()
  })
})

describe('ModelFailureNotice', () => {
  it('keeps the friendly message and offers retry', () => {
    const onRetry = vi.fn()
    render(
      <ModelFailureNotice
        failure={{
          kind: 'model_health',
          reason: 'generation_stalled',
          message: 'The model stopped responding, so Toskar stopped it and cleaned up the failed process.',
        }}
        advanced={false}
        onRetry={onRetry}
        onChooseModel={() => {}}
      />,
    )
    expect(screen.getByText(/stopped responding/)).toBeInTheDocument()
    expect(screen.queryByText('generation_stalled')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })

  it('offers to keep trying the same model when the chat names one', () => {
    const failure = { kind: 'model_health' as const, reason: 'oom', message: 'Out of memory.' }
    const onKeepTrying = vi.fn()
    const { rerender } = render(<ModelFailureNotice failure={failure} advanced={false} onRetry={() => {}} onChooseModel={() => {}} onKeepTrying={onKeepTrying} />)
    fireEvent.click(screen.getByRole('button', { name: 'Wait and keep trying' }))
    expect(onKeepTrying).toHaveBeenCalledOnce()
    rerender(<ModelFailureNotice failure={failure} advanced={false} onRetry={() => {}} onChooseModel={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Wait and keep trying' })).not.toBeInTheDocument()
  })

  // A model kept running that holds the memory can be stopped for the
  // answer, by an Admin; others only see what holds it (#966).
  it('offers an Admin to stop the model kept running for this answer', () => {
    const failure = {
      kind: 'model_health' as const,
      reason: 'oom',
      message: 'Voice is kept running and holds about 9.0 GB, so there was not enough memory for this model.',
      likely_memory_pressure: true,
      kept_running_model_id: 'voice-model',
      kept_running_name: 'Voice',
    }
    const onMakeRoom = vi.fn()
    const { rerender } = render(<ModelFailureNotice failure={failure} advanced={false} onRetry={() => {}} onChooseModel={() => {}} onMakeRoom={onMakeRoom} />)
    fireEvent.click(screen.getByRole('button', { name: 'Stop Voice for this answer' }))
    expect(onMakeRoom).toHaveBeenCalledOnce()
    rerender(<ModelFailureNotice failure={failure} advanced={false} onRetry={() => {}} onChooseModel={() => {}} />)
    expect(screen.queryByRole('button', { name: /Stop Voice/ })).not.toBeInTheDocument()
    rerender(<ModelFailureNotice failure={{ ...failure, kept_running_model_id: undefined }} advanced={false} onRetry={() => {}} onChooseModel={() => {}} onMakeRoom={onMakeRoom} />)
    expect(screen.queryByRole('button', { name: /Stop Voice/ })).not.toBeInTheDocument()
  })
})
