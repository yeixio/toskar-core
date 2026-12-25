import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { formatDate } from '@/i18n/format'
import { ShownError, shownError } from '@/components/ui/ShownError'

const DAYS = [0, 30, 90, 180, 365, 730, 2190]

/**
 * How long everyone's chats are kept after their last use (#232). A choice
 * that deletes more than now is confirmed first, in the page, since
 * window.confirm is unreliable in the desktop app's WebView.
 */
export function ChatKeep({ days, from }: { days: number; from?: string }) {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [asked, setAsked] = useState<number | null>(null)
  const save = useMutation({
    mutationFn: (d: number) => api.updateSettings({ chat_keep_days: d }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['settings'] }),
    onSettled: () => setAsked(null),
  })
  const choices = DAYS.includes(days) ? DAYS : [...DAYS, days].sort((a, b) => a - b)
  const question = asked === null ? '' : t('history.keepConfirm', { count: asked })
  return (
    <div className="space-y-2 border-t border-line/50 pt-4">
      <label className="block text-sm">
        <span className="font-medium text-ink">{t('history.keepTitle')}</span>
        <span className="mt-0.5 block text-ink-muted">{t('history.keepHint')}</span>
        <select
          className="field mt-1 w-full"
          value={asked ?? days}
          disabled={save.isPending}
          onChange={(e) => {
            const next = Number(e.target.value)
            save.reset()
            if (next > 0 && (days === 0 || next < days)) setAsked(next)
            else {
              setAsked(null)
              if (next !== days) save.mutate(next)
            }
          }}
        >
          {choices.map((d) => (
            <option key={d} value={d}>
              {d === 0 ? t('history.keepForever') : t('history.days', { count: d })}
            </option>
          ))}
        </select>
      </label>
      {asked !== null ? (
        <div role="alertdialog" aria-label={question} className="space-y-2 rounded-lg border border-danger/40 bg-danger/5 p-3">
          <p className="text-sm text-ink">{question}</p>
          <p className="text-xs text-ink-muted">{t('history.keepConfirmDetail')}</p>
          <div className="flex flex-wrap justify-end gap-2">
            <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={save.isPending} onClick={() => setAsked(null)}>
              {t('history.cancel')}
            </button>
            <button type="button" className="btn-danger px-3 py-1.5 text-xs" disabled={save.isPending} onClick={() => save.mutate(asked)}>
              {t('history.keepTurnOn')}
            </button>
          </div>
        </div>
      ) : days > 0 && from && new Date(from).getTime() > Date.now() ? (
        <p className="text-xs text-ink-muted">{t('history.keepFrom', { when: formatDate(from, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }) })}</p>
      ) : null}
      {save.error ? <ShownError {...shownError(save.error)} role="alert" className="text-xs text-danger" /> : null}
    </div>
  )
}
