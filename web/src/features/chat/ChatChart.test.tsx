import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { applyLanguage } from '@/i18n'
import { ChatMarkdown } from './ChatMarkdown'
import { parseChart } from './chartSpec'

const block = (json: string) => '```chart\n' + json + '\n```'

describe('charts in answers (#1587)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
  })

  it('reads a chart block and refuses one that is not', () => {
    expect(parseChart('{"type":"line","labels":["Jan","Feb"],"series":[{"name":"Sales","values":[3,"4"]}]}')).toEqual({
      type: 'line',
      title: undefined,
      labels: ['Jan', 'Feb'],
      series: [{ name: 'Sales', values: [3, 4] }],
    })
    expect(parseChart('not json')).toBeNull()
    expect(parseChart('{"labels":["a"],"series":[{"name":"x","values":["many"]}]}')).toBeNull()
    expect(parseChart('{"labels":["a","b"],"series":[{"name":"x","values":[1]}]}')).toBeNull()
  })

  it('draws a chart with a table view, and shows a broken one as code', () => {
    render(<ChatMarkdown text={block('{"type":"bar","title":"Sales by customer","labels":["Acme","Bolt"],"series":[{"name":"Sales","values":[17,5]}]}')} />)
    expect(screen.getByRole('img', { name: 'Sales by customer' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show as a table' }))
    expect(screen.getByRole('cell', { name: '17' })).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: 'Acme' })).toBeInTheDocument()
  })

  it('leaves a chart block that does not parse as code', () => {
    const { container } = render(<ChatMarkdown text={block('{"labels": [')} />)
    expect(container.querySelector('pre')).not.toBeNull()
    expect(screen.queryByRole('img')).toBeNull()
  })
})
