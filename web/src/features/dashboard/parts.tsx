import type { ReactNode } from 'react'
import { Sparkline } from '@/components/ui/Sparkline'
import { formatPercent } from '@/i18n/format'

/** One box of the dashboard. */
export function Card({ title, note, className = '', children }: { title: string; note?: string; className?: string; children: ReactNode }) {
  return (
    <section className={['card flex flex-col', className].join(' ')}>
      <div className="mb-3 flex items-baseline justify-between gap-3">
        <h2 className="font-display text-base font-semibold text-ink">{title}</h2>
        {note ? <span className="text-xs text-ink-muted">{note}</span> : null}
      </div>
      {children}
    </section>
  )
}

/** A headline number, how it compares with before, and its days as a line. */
export function Headline({ label, value, change, line, lineLabel }: { label: string; value: string; change: string; line: number[]; lineLabel: string }) {
  return (
    <section className="card flex flex-col gap-1 !p-4 sm:!p-5">
      <h2 className="text-sm text-ink-muted">{label}</h2>
      <p className="font-display text-2xl font-semibold leading-tight text-ink sm:text-[2rem]">{value}</p>
      <p className="min-h-4 text-xs text-ink-muted">{change}</p>
      <div className="mt-auto pt-1">
        <Sparkline values={line} label={lineLabel} className="h-7 w-full" />
      </div>
    </section>
  )
}

/** A share as a ring with its percent inside; words says it to screen readers. */
export function ShareRing({ share, words, className }: { share: number; words: string; className: string }) {
  const r = 42
  const around = 2 * Math.PI * r
  const filled = Math.max(0, Math.min(1, share)) * around
  return (
    <svg viewBox="0 0 100 100" className={className} role="img" aria-label={words}>
      <circle cx="50" cy="50" r={r} fill="none" className="stroke-line" strokeWidth="9" />
      {filled > 0 ? (
        <circle
          cx="50"
          cy="50"
          r={r}
          fill="none"
          className="stroke-primary transition-[stroke-dasharray] duration-300"
          strokeWidth="9"
          strokeLinecap="round"
          strokeDasharray={`${filled} ${around}`}
          transform="rotate(-90 50 50)"
        />
      ) : null}
      <text x="50" y="51" textAnchor="middle" dominantBaseline="middle" className="fill-ink font-display text-[22px] font-semibold">
        {formatPercent(share)}
      </text>
    </svg>
  )
}

/** A live figure of a computer, such as its memory. */
export function Ring({ percent, label }: { percent: number; label: string }) {
  const share = Math.max(0, Math.min(100, percent)) / 100
  return (
    <div className="flex flex-col items-center gap-1">
      <ShareRing share={share} words={`${label}: ${formatPercent(share)}`} className="h-14 w-14" />
      <span className="text-xs text-ink-muted" aria-hidden>
        {label}
      </span>
    </div>
  )
}
