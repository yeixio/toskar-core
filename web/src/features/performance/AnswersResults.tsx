import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/i18n/format'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkAnswers, BenchmarkJob, Model } from '@/types/api'
import { modelDisplayName } from './performanceFormat'

function ModelAnswers({ result, name }: { result: BenchmarkAnswers; name: string }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const [open, setOpen] = useState(false)
  const score = (right: number, of: number) => t('answers.score', { right: formatNumber(right), total: formatNumber(of) })
  if (result.reason) {
    return (
      <li className="space-y-1">
        <h4 className="font-medium text-ink">{name}</h4>
        <p className="text-sm text-ink-muted">
          {t(`sweep.reasons.${result.reason}`, { defaultValue: t('sweep.reasons.failed') })}
          {advanced && result.error ? <span className="block text-xs text-ink-faint">{result.error}</span> : null}
        </p>
      </li>
    )
  }
  const wrong = result.wrong ?? []
  return (
    <li className="space-y-2">
      <div className="flex items-baseline justify-between gap-2">
        <h4 className="font-medium text-ink">{name}</h4>
        <span className="shrink-0 text-sm font-semibold tabular-nums text-ink">{score(result.right, result.of)}</span>
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-raised">
        <div className="h-full rounded-full bg-primary" style={{ width: `${result.of > 0 ? (result.right / result.of) * 100 : 0}%` }} />
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-ink-muted">
        {(result.kinds ?? []).map((k) => (
          <li key={k.kind}>
            {t(`answers.kinds.${k.kind}`, { defaultValue: k.kind })}: <span className="tabular-nums">{score(k.right, k.of)}</span>
          </li>
        ))}
      </ul>
      {wrong.length > 0 ? (
        <button type="button" className="text-sm text-primary hover:underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? t('answers.hideWrong') : t('answers.showWrong')}
        </button>
      ) : null}
      {open ? (
        <ul className="divide-y divide-line rounded-xl border border-line">
          {wrong.map((w) => (
            <li key={w.question} className="space-y-1 px-4 py-3 text-sm">
              {/* The questions are only in English. */}
              <p lang="en" dir="ltr" className="text-ink">
                {w.question}
              </p>
              <p className="text-ink-muted">{w.answer ? t('answers.itsAnswer', { answer: w.answer }) : t('answers.noAnswer')}</p>
              <p className="text-ink-muted">{t('answers.rightAnswer', { answer: w.solution })}</p>
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

/** AnswersResults shows how many questions each model got right, best first (#1819). */
export function AnswersResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const all = [...(job.answers ?? [])].sort((a, b) => b.right - a.right)
  if (all.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('answers.title')}</h3>
      <ul className="space-y-5">
        {all.map((a) => (
          <ModelAnswers key={a.model_id} result={a} name={modelDisplayName(models, a.model_id)} />
        ))}
      </ul>
      {all.some((a) => !a.reason) ? <p className="text-sm text-ink-muted">{t('answers.hint')}</p> : null}
    </div>
  )
}
