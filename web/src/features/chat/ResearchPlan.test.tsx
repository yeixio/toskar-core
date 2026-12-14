import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { ChatMarkdown } from './ChatMarkdown'
import { parseResearchPlan } from './researchPlanSpec'

const answer = '```research-plan\nWhere did cold brew start?\n- How is it made?\n```'

describe('research plan (#1583)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
  })

  it('reads one question per line', () => {
    expect(parseResearchPlan('1. A?\n\n- B?\n')).toEqual(['A?', 'B?'])
    expect(parseResearchPlan('  \n')).toBeNull()
    expect(parseResearchPlan(Array.from({ length: 12 }, (_, i) => `q${i}`).join('\n'))).toHaveLength(8)
  })

  it('edits the questions and starts the research with them', () => {
    const onStart = vi.fn()
    render(<ChatMarkdown text={answer} onStartResearch={onStart} />)
    fireEvent.change(screen.getByLabelText('Question 1'), { target: { value: 'Where was cold brew first made?' } })
    fireEvent.click(screen.getByRole('button', { name: 'Remove question 2' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add a question' }))
    fireEvent.change(screen.getByLabelText('Question 2'), { target: { value: 'Is it less acidic?' } })
    fireEvent.click(screen.getByRole('button', { name: 'Start research' }))
    expect(onStart).toHaveBeenCalledWith(['Where was cold brew first made?', 'Is it less acidic?'])
    expect(screen.queryByRole('button', { name: 'Start research' })).not.toBeInTheDocument()
  })

  it('shows an older plan as a list', () => {
    render(<ChatMarkdown text={answer} />)
    expect(screen.getByText('How is it made?')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start research' })).not.toBeInTheDocument()
  })
})
