import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatDate, formatNumber } from '@/i18n/format'
import type { DashboardDay } from '@/types/api'
import { axisSteps, dayDate } from './dashboardFormat'

type Source = 'chat' | 'automations' | 'apps' | 'portals'

// Each source keeps its color whichever others are shown.
const sources: { id: Source; color: string }[] = [
  { id: 'chat', color: 'var(--chart-1)' },
  { id: 'automations', color: 'var(--chart-2)' },
  { id: 'apps', color: 'var(--chart-3)' },
  { id: 'portals', color: 'var(--chart-4)' },
]

const total = (d: DashboardDay) => d.chat + d.automations + d.apps + d.portals

/**
 * Questions each day, stacked by where they came from (#344). The legend
 * carries the numbers: the whole range's, or those of the day under the
 * pointer. Screen readers get the same as a table.
 */
export function DayBars({ days }: { days: DashboardDay[] }) {
  const { t } = useTranslation('dashboard')
  const [at, setAt] = useState<number | null>(null)
  const day = at === null ? undefined : days[at]
  const shown = sources.filter((s) => s.id === 'chat' || days.some((d) => d[s.id] > 0))
  const count = (s: Source) => (day ? day[s] : days.reduce((sum, d) => sum + d[s], 0))
  const steps = axisSteps(Math.max(...days.map(total)))
  const top = steps[steps.length - 1]
  const label = (d: DashboardDay) => formatDate(dayDate(d.day), { month: 'short', day: 'numeric' })
  // The first, middle, and last days are named under the bars.
  const named = [days[0], days[Math.floor((days.length - 1) / 2)], days[days.length - 1]]

  return (
    <div className="flex flex-1 flex-col">
      <ul className="mb-3 flex flex-wrap gap-x-5 gap-y-1 text-xs text-ink-muted" aria-hidden>
        {shown.map((s) => (
          <li key={s.id} className="flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-sm" style={{ background: s.color }} />
            {t(`sources.${s.id}`)}
            <span className="font-medium tabular-nums text-ink">{formatNumber(count(s.id))}</span>
          </li>
        ))}
        <li className="ms-auto">{day ? label(day) : t('days.all')}</li>
      </ul>
      <div className="flex min-h-44 flex-1 gap-2" aria-hidden onPointerLeave={() => setAt(null)}>
        <div className="flex flex-col-reverse justify-between text-end text-[11px] leading-none tabular-nums text-ink-faint">
          {steps.map((v) => (
            <span key={v}>{formatNumber(v)}</span>
          ))}
        </div>
        <div className="relative my-[5px] min-w-0 flex-1">
          <div className="absolute inset-0 flex flex-col-reverse justify-between">
            {steps.map((v) => (
              <span key={v} className="block h-px bg-line/60" />
            ))}
          </div>
          <div className="absolute inset-0 flex">
            {days.map((d, i) => (
              <div
                key={d.day}
                className={['flex min-w-0 flex-1 flex-col-reverse items-center', at === i ? 'bg-raised/70' : ''].join(' ')}
                onPointerEnter={() => setAt(i)}
                onPointerDown={() => setAt(i)}
              >
                <div
                  className="flex w-3/4 max-w-10 flex-col-reverse gap-px overflow-hidden rounded-t"
                  style={{ height: `${(total(d) / top) * 100}%` }}
                >
                  {shown.map((s) =>
                    d[s.id] > 0 ? <span key={s.id} className="block min-h-px" style={{ background: s.color, flexGrow: d[s.id], flexBasis: 0 }} /> : null,
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
      <div className="mt-1 flex justify-between ps-8 text-[11px] text-ink-faint" aria-hidden>
        {named.map((d) => (
          <span key={d.day}>{label(d)}</span>
        ))}
      </div>
      <div className="sr-only">
        <table>
          <caption>{t('days.title')}</caption>
          <thead>
            <tr>
              <th scope="col">{t('days.day')}</th>
              {shown.map((s) => (
                <th key={s.id} scope="col">
                  {t(`sources.${s.id}`)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d.day}>
                <th scope="row">{label(d)}</th>
                {shown.map((s) => (
                  <td key={s.id}>{formatNumber(d[s.id])}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
