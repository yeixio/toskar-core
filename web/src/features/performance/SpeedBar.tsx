import { useTranslation } from 'react-i18next'
import { formatRate } from './performanceFormat'

/** SpeedBar is one writing speed as a labelled bar, or why there is none. */
export function SpeedBar({
  label,
  result,
  max,
  detail,
  faint,
}: {
  label: string
  result: { tok_per_sec: number; reason?: string }
  /** The speed of a full bar. */
  max: number
  detail?: string
  faint?: boolean
}) {
  const { t } = useTranslation('performance')
  return (
    <li className="space-y-1">
      <div className="flex items-baseline justify-between gap-3 text-sm">
        <span className="text-ink">{label}</span>
        <span className="text-end tabular-nums text-ink-muted">
          {result.reason ? t(`sweep.reasons.${result.reason}`, { defaultValue: t('sweep.reasons.failed') }) : `${formatRate(result.tok_per_sec)} tok/s`}
        </span>
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-raised">
        <div
          className={`h-full rounded-full ${faint ? 'bg-primary/40' : 'bg-primary'}`}
          style={{ width: result.reason ? 0 : `${Math.max(2, (result.tok_per_sec / max) * 100)}%` }}
        />
      </div>
      {detail ? <p className="text-xs text-ink-muted">{detail}</p> : null}
    </li>
  )
}
