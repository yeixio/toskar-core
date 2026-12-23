import { useTranslation } from 'react-i18next'
import { formatPercent } from '@/i18n/format'
import { useUIStore } from '@/stores/uiStore'
import type { BenchmarkGuess, BenchmarkJob, Model } from '@/types/api'
import { formatRate, modelDisplayName } from './performanceFormat'

/** Less than this much apart is the same: two plain runs differ as much. */
const SAME = 0.03

/** One kind of writing, with its results both ways as they come in. */
interface Compared {
  task: string
  on?: BenchmarkGuess
  off?: BenchmarkGuess
  /** How much faster guessing made it: 0.4 for 40%, or null without both. */
  gain: number | null
}

export function compareGuesses(guesses: BenchmarkGuess[]): Compared[] {
  const tasks = [...new Set(guesses.flatMap((g) => (g.task ? [g.task] : [])))]
  return tasks.map((task) => {
    const on = guesses.find((g) => g.task === task && g.guessing)
    const off = guesses.find((g) => g.task === task && !g.guessing)
    const both = on && off && !on.reason && !off.reason && off.tok_per_sec > 0
    return { task, on, off, gain: both ? on.tok_per_sec / off.tok_per_sec - 1 : null }
  })
}

function Way({ label, guess, max, strong }: { label: string; guess?: BenchmarkGuess; max: number; strong?: boolean }) {
  const { t } = useTranslation('performance')
  if (!guess) return null
  return (
    <li className="space-y-1">
      <div className="flex items-baseline justify-between gap-2 text-sm">
        <span className="text-ink">{label}</span>
        <span className="tabular-nums text-ink-muted">
          {guess.reason ? t(`sweep.reasons.${guess.reason}`, { defaultValue: t('sweep.reasons.failed') }) : `${formatRate(guess.tok_per_sec)} tok/s`}
        </span>
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-raised">
        <div
          className={`h-full rounded-full ${strong ? 'bg-primary' : 'bg-primary/40'}`}
          style={{ width: guess.reason ? 0 : `${Math.max(2, (guess.tok_per_sec / max) * 100)}%` }}
        />
      </div>
    </li>
  )
}

function ModelGuessing({ job, modelId, models }: { job: BenchmarkJob; modelId: string; models: Model[] }) {
  const { t } = useTranslation('performance')
  const advanced = useUIStore((s) => s.advancedMode)
  const guesses = (job.guesses ?? []).filter((g) => g.model_id === modelId)
  const compared = compareGuesses(guesses)
  // A result without a task is why this way wasn't measured at all.
  const why = guesses.find((g) => !g.task)
  const how = guesses.find((g) => g.with)?.with
  const max = Math.max(...guesses.map((g) => g.tok_per_sec), 0.001)
  const slower = compared.filter((c) => c.gain !== null && c.gain < -SAME).length
  const verdict = (gain: number) => {
    if (Math.abs(gain) < SAME) return t('guessing.same')
    return t(gain > 0 ? 'guessing.faster' : 'guessing.slower', { percent: formatPercent(Math.abs(gain)) })
  }
  return (
    <div className="space-y-3">
      <div>
        <h4 className="font-medium text-ink">{modelDisplayName(models, modelId)}</h4>
        {how ? <p className="text-sm text-ink-muted">{t(`guessing.with.${how}`, { defaultValue: '' })}</p> : null}
      </div>
      {why ? (
        <p className="text-sm text-ink-muted">
          {t(`sweep.reasons.${why.reason}`, { defaultValue: t('sweep.reasons.failed') })}
          {advanced && why.error ? <span className="block text-xs text-ink-faint">{why.error}</span> : null}
        </p>
      ) : null}
      {compared.length > 0 ? (
        <div className="grid gap-5 lg:grid-cols-3">
          {compared.map(({ task, on, off, gain }) => (
            <div key={task} className="space-y-2">
              <h5 className="text-sm font-medium text-ink">{t(`guessing.tasks.${task}`, { defaultValue: task })}</h5>
              <ul className="space-y-2">
                <Way label={t('guessing.on')} guess={on} max={max} strong />
                <Way label={t('guessing.off')} guess={off} max={max} />
              </ul>
              {gain !== null ? <p className="text-sm font-medium text-ink">{verdict(gain)}</p> : null}
              {on?.draft_tokens ? (
                <p className="text-xs text-ink-muted">
                  {t('guessing.kept', { share: formatPercent((on.draft_accepted ?? 0) / on.draft_tokens) })}
                </p>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}
      {slower > compared.length / 2 ? <p className="text-sm text-ink-muted">{t('guessing.tip')}</p> : null}
    </div>
  )
}

/** GuessingResults shows what guessing ahead does for each model (#1337). */
export function GuessingResults({ job, models }: { job: BenchmarkJob; models: Model[] }) {
  const { t } = useTranslation('performance')
  const ids = [...new Set((job.guesses ?? []).map((g) => g.model_id))]
  if (ids.length === 0) return null
  return (
    <div className="space-y-5">
      <h3 className="font-display text-base font-semibold text-ink">{t('guessing.title')}</h3>
      {ids.map((id) => (
        <ModelGuessing key={id} job={job} modelId={id} models={models} />
      ))}
    </div>
  )
}
