import { describe, expect, it } from 'vitest'
import { answerBlocks, answerMarkdown, wrapText } from './shareAnswer'

describe('sharing an answer (#964)', () => {
  it('writes Markdown with the question, note, sources, and credit', () => {
    const md = answerMarkdown(
      { question: 'How high?\nIn feet', answer: 'It is **20,310** feet.\n', notice: 'Check it.', sources: [{ title: 'Park', url: 'https://nps.gov/dena' }, { title: 'notes.pdf' }], credit: 'By M' },
      'Sources',
    )
    expect(md).toBe('> How high?\n> In feet\n\nIt is **20,310** feet.\n\n_Check it._\n\n**Sources**\n\n1. [Park](https://nps.gov/dena)\n2. notes.pdf\n\nBy M\n')
  })

  it('reads the blocks a picture shows', () => {
    expect(answerBlocks('## Plan\nGo **now**, not `later`,\nto [Denali](https://x.y).\n\n- one\n  1. two\n\n```sh\n# keep *this*\n```\n| a | b |\n|---|---|\n| 1 | 2 |\n> said')).toEqual([
      { kind: 'heading', text: 'Plan' },
      { kind: 'text', text: 'Go now, not later, to Denali.' },
      { kind: 'item', text: 'one', mark: '•', depth: 0 },
      { kind: 'item', text: 'two', mark: '1.', depth: 1 },
      { kind: 'code', text: '# keep *this*' },
      { kind: 'text', text: 'a  ·  b' },
      { kind: 'text', text: '1  ·  2' },
      { kind: 'quote', text: 'said' },
    ])
    expect(answerBlocks('2 * 3 * 4 and snake_case_name')[0].text).toBe('2 * 3 * 4 and snake_case_name')
  })

  it('wraps words, long words, and text without spaces', () => {
    const measure = (s: string) => [...s].length
    expect(wrapText('one two three', 8, measure)).toEqual(['one two', 'three'])
    expect(wrapText('abcdefghij', 4, measure)).toEqual(['abcd', 'efgh', 'ij'])
    expect(wrapText('a\n\nb', 4, measure)).toEqual(['a', '', 'b'])
    expect(wrapText('東京は日本の首都です。', 5, measure).join('')).toBe('東京は日本の首都です。')
  })
})
