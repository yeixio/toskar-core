import { memo, useId, type ClipboardEvent, type Dispatch, type KeyboardEvent, type SetStateAction } from 'react'
import { useTranslation } from 'react-i18next'
import { MAX_COLUMNS, MAX_ROWS, fromCells, withCells } from './privateItems'

type SetRows = Dispatch<SetStateAction<string[][]>>

/** One row's cells. Typing in a row draws only that row again. */
const Row = memo(function Row({ cells, at, names, only, setRows }: { cells: string[]; at: number; names: string; only: boolean; setRows: SetRows }) {
  const { t } = useTranslation('private')
  const columns = names.split('\n')
  const paste = (event: ClipboardEvent, column: number) => {
    const copied = fromCells(event.clipboardData.getData('text/plain'))
    if (!copied) return
    event.preventDefault()
    setRows((rows) => withCells(rows, at, column, copied))
  }
  // Enter goes to the cell below, as in a spreadsheet, and never saves.
  const down = (event: KeyboardEvent<HTMLInputElement>, column: number) => {
    if (event.key !== 'Enter' || event.nativeEvent.isComposing) return
    event.preventDefault()
    const next = event.currentTarget.closest('tr')?.nextElementSibling?.querySelectorAll('input')[column]
    next?.focus()
  }
  return (
    <tr>
      {cells.map((cell, column) => {
        const Cell = at === 0 ? 'th' : 'td'
        return (
          <Cell key={column} className="p-0.5">
            <input
              dir="auto"
              className={['field w-full min-w-[7rem] !px-2 !py-1.5 text-sm', at === 0 ? 'font-medium' : ''].join(' ')}
              value={cell}
              maxLength={200}
              placeholder={at === 0 ? t('table.column', { number: column + 1 }) : undefined}
              aria-label={at === 0 ? t('table.column', { number: column + 1 }) : t('table.cell', { column: columns[column], number: at })}
              data-autofocus={at === 0 && column === 0 ? true : undefined}
              onChange={(event) => {
                const { value } = event.target
                setRows((rows) => rows.map((row, r) => (r === at ? row.map((old, c) => (c === column ? value : old)) : row)))
              }}
              onPaste={(event) => paste(event, column)}
              onKeyDown={(event) => down(event, column)}
            />
          </Cell>
        )
      })}
      <td className="p-0.5">
        {at > 0 ? (
          <button
            type="button"
            className="btn-secondary btn-sm"
            aria-label={t('table.removeRow', { number: at })}
            title={t('table.removeRow', { number: at })}
            disabled={only}
            onClick={() => setRows((rows) => rows.filter((_, r) => r !== at))}
          >
            <span aria-hidden="true">×</span>
          </button>
        ) : null}
      </td>
    </tr>
  )
})

/** Writes a private table, its first row naming the columns. */
export function TableEditor({ rows, setRows }: { rows: string[][]; setRows: SetRows }) {
  const { t } = useTranslation('private')
  const hint = useId()
  const names = rows[0].map((name, column) => name.trim() || t('table.column', { number: column + 1 }))
  return (
    <div className="space-y-2">
      <div className="max-h-[50vh] overflow-auto">
        <table className="w-full border-collapse" aria-describedby={hint}>
          <tbody>
            {rows.map((cells, at) => (
              <Row key={at} cells={cells} at={at} names={names.join('\n')} only={rows.length <= 2} setRows={setRows} />
            ))}
            <tr>
              {names.map((name, column) => (
                <td key={column} className="p-0.5 text-center">
                  <button
                    type="button"
                    className="btn-secondary btn-sm"
                    aria-label={t('table.removeColumn', { column: name })}
                    title={t('table.removeColumn', { column: name })}
                    disabled={names.length <= 1}
                    onClick={() => setRows((now) => now.map((row) => row.filter((_, c) => c !== column)))}
                  >
                    <span aria-hidden="true">×</span>
                  </button>
                </td>
              ))}
              <td />
            </tr>
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={rows.length >= MAX_ROWS}
          onClick={() => setRows((now) => [...now, now[0].map(() => '')])}
        >
          {t('table.addRow')}
        </button>
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={names.length >= MAX_COLUMNS}
          onClick={() => setRows((now) => now.map((row) => [...row, '']))}
        >
          {t('table.addColumn')}
        </button>
      </div>
      <p id={hint} className="text-xs text-ink-muted">
        {t('table.hint')}
      </p>
    </div>
  )
}
