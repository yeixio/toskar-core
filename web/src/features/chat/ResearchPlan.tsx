import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MAX_PLAN_QUESTION, MAX_PLAN_QUESTIONS } from './researchPlanSpec'

/**
 * The questions deep research means to look into, to change, add, or remove
 * before it starts (#1583). Start research sends them back. Without onStart
 * (an older message, or one already started) they show as a plain list.
 */
export function ResearchPlan({ questions, onStart }: { questions: string[]; onStart?: (questions: string[]) => void }) {
  const { t } = useTranslation('chat')
  const [edited, setEdited] = useState(questions)
  const [started, setStarted] = useState(false)
  if (!onStart || started) {
    return (
      <div className="my-2 last:mb-0">
        <p className="font-medium text-ink">{t('researchPlan.title')}</p>
        <ol className="mt-1 list-decimal space-y-1 ps-5">
          {(started ? edited : questions).map((q, i) => (
            <li key={i} dir="auto">
              {q}
            </li>
          ))}
        </ol>
      </div>
    )
  }
  const kept = edited.map((q) => q.trim()).filter((q) => q !== '')
  return (
    <div role="group" aria-label={t('researchPlan.title')} className="my-2 space-y-2 rounded-lg border border-line p-3 last:mb-0">
      <p className="font-medium text-ink">{t('researchPlan.title')}</p>
      <p className="text-xs text-ink-muted">{t('researchPlan.hint')}</p>
      <ol className="space-y-2">
        {edited.map((q, i) => (
          <li key={i} className="flex items-center gap-2">
            <input
              className="field min-w-0 flex-1"
              dir="auto"
              value={q}
              maxLength={MAX_PLAN_QUESTION}
              aria-label={t('researchPlan.question', { number: i + 1 })}
              onChange={(e) => setEdited((all) => all.map((old, j) => (j === i ? e.target.value : old)))}
            />
            <button
              type="button"
              className="btn-secondary text-xs"
              aria-label={t('researchPlan.remove', { number: i + 1 })}
              onClick={() => setEdited((all) => all.filter((_, j) => j !== i))}
            >
              ✕
            </button>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-2">
        {edited.length < MAX_PLAN_QUESTIONS ? (
          <button type="button" className="btn-secondary text-sm" onClick={() => setEdited((all) => [...all, ''])}>
            {t('researchPlan.add')}
          </button>
        ) : null}
        <button
          type="button"
          className="btn-primary text-sm"
          disabled={kept.length === 0}
          onClick={() => {
            setEdited(kept)
            setStarted(true)
            onStart(kept)
          }}
        >
          {t('researchPlan.start')}
        </button>
      </div>
    </div>
  )
}
