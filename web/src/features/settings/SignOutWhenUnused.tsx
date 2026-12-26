import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { ShownError, shownError } from '@/components/ui/ShownError'

const MINUTES = [0, 5, 10, 15, 30, 60]

/** How long a signed-in browser may go unused before it's signed out (#232). */
export function SignOutWhenUnused() {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings(), retry: false })
  const save = useMutation({
    mutationFn: (minutes: number) => api.updateSettings({ sign_out_minutes: minutes }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['settings'] }),
  })
  const minutes = settings.data?.sign_out_minutes
  // An older Toskar has no such setting.
  if (minutes === undefined) return null
  const choices = MINUTES.includes(minutes) ? MINUTES : [...MINUTES, minutes].sort((a, b) => a - b)
  return (
    <section className="card space-y-3" aria-labelledby="sign-out-title">
      <div>
        <h2 id="sign-out-title" className="section-title">
          {t('signOut.title')}
        </h2>
        <p className="mt-1 text-sm text-ink-muted">{t('signOut.description')}</p>
      </div>
      <label className="flex flex-col items-start gap-1 text-sm">
        <span className="text-ink-muted">{t('signOut.after')}</span>
        <select className="field" value={minutes} disabled={save.isPending} onChange={(e) => save.mutate(Number(e.target.value))}>
          {choices.map((m) => (
            <option key={m} value={m}>
              {m === 0 ? t('signOut.never') : t('signOut.minutes', { count: m })}
            </option>
          ))}
        </select>
      </label>
      <p className="text-xs text-ink-faint">{t('signOut.thisComputer')}</p>
      {save.error ? <ShownError {...shownError(save.error)} className="text-xs text-danger" /> : null}
    </section>
  )
}
