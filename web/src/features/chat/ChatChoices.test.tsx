import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { ChatMarkdown } from './ChatMarkdown'
import { parseChoices } from './choiceSpec'
import { speakableText } from './speakableText'

const answer = 'Which do you mean by active?\n\n```choices\n- Ordered in the last 30 days\n- Has an open subscription\n```'

describe('choices in answers (#1587)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
  })

  it('reads one option per line and refuses a single option', () => {
    expect(parseChoices('1. First\n2) Second\n\n* First')).toEqual(['First', 'Second'])
    expect(parseChoices('- Only one')).toBeNull()
  })

  it('answers with the option chosen, once', () => {
    const onChoose = vi.fn()
    render(<ChatMarkdown text={answer} onChoose={onChoose} />)
    const group = screen.getByRole('group', { name: 'Choose an answer' })
    expect(group).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Has an open subscription' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ordered in the last 30 days' }))
    expect(onChoose).toHaveBeenCalledTimes(1)
    expect(onChoose).toHaveBeenCalledWith('Has an open subscription')
  })

  it('shows a list when it can not answer, and reads the options aloud', () => {
    render(<ChatMarkdown text={answer} />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('Has an open subscription')).toBeInTheDocument()
    expect(speakableText(answer)).toBe('Which do you mean by active?\nOrdered in the last 30 days\nHas an open subscription')
  })
})
