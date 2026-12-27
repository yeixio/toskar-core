import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { EventArguments } from './EventArguments'

const schema = {
  type: 'object',
  properties: {
    city: { type: 'string', title: 'City', description: 'Whose weather.' },
    above: { type: 'integer', title: 'Above' },
    severity: { enum: ['P1', 'P2'], title: 'Severity' },
    redact: { type: 'boolean', title: 'Redact', default: true },
    tags: { type: 'array', items: { type: 'string' }, title: 'Tags' },
    shape: { type: 'object', title: 'Shape' },
    other: { type: 'object', title: 'Other' },
  },
  required: ['city', 'shape'],
}

describe('EventArguments', () => {
  it('asks for what an event takes, and sends nothing for what is left empty (#587)', () => {
    let last: Record<string, unknown> = {}
    function Form() {
      const [values, setValues] = useState<Record<string, unknown>>({})
      last = values
      return <EventArguments schema={schema} values={values} onChange={setValues} />
    }
    render(<Form />)
    expect(screen.getByRole('textbox', { name: /City/ })).toBeRequired()
    fireEvent.change(screen.getByRole('textbox', { name: /City/ }), { target: { value: 'Oslo' } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Above' }), { target: { value: '3' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Severity' }), { target: { value: '"P2"' } })
    expect(screen.getByRole('checkbox', { name: 'Redact' })).toBeChecked()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Redact' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Tags' }), { target: { value: 'a\n\n b ' } })
    expect(last).toEqual({ city: 'Oslo', above: 3, severity: 'P2', redact: false, tags: ['a', 'b'] })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Above' }), { target: { value: '' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Severity' }), { target: { value: '' } })
    expect(last).toEqual({ city: 'Oslo', redact: false, tags: ['a', 'b'] })
    // One it can't ask for is said only when the event needs it.
    expect(screen.getByText(/“Shape”/)).toBeInTheDocument()
    expect(screen.queryByText(/Other/)).not.toBeInTheDocument()
  })
})
