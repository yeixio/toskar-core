import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { formatDate } from '@/i18n/format'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Toggle } from '@/components/ui/Toggle'

const EFFECTS = ['web', 'downloads', 'devices', 'notifications'] as const

/**
 * The switch that keeps everything on this computer (#232): Toskar then
 * refuses every connection to another one but the addresses listed here.
 */
export function NothingLeaves() {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  // The same query as What left this computer, so it's asked once.
  const overview = useQuery({ queryKey: ['privacy'], queryFn: () => api.getPrivacy(), retry: false })
  const state = overview.data?.nothing_leaves
  const kept = (state?.allowed ?? []).join('\n')
  const [text, setText] = useState(kept)
  useEffect(() => setText(kept), [kept])
  const save = useMutation({
    mutationFn: ({ on, allowed }: { on: boolean; allowed: string[]; list?: boolean }) => api.setNothingLeaves(on, allowed),
    onSuccess: (next, { list }) => {
      if (!next) return
      queryClient.setQueryData(['privacy'], (old: typeof overview.data) => (old ? { ...old, nothing_leaves: next } : old))
      if (list) setText(next.allowed.join('\n'))
      void queryClient.invalidateQueries({ queryKey: ['settings'] })
      void queryClient.invalidateQueries({ queryKey: ['egress'] })
    },
  })
  // An older Toskar has no such switch.
  if (!state) return null
  return (
    <section className="card space-y-4" aria-labelledby="nothing-leaves-title">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0">
          <h2 id="nothing-leaves-title" className="section-title">
            {t('nothingLeaves.title')}
          </h2>
          <p className="mt-1 text-sm text-ink-muted">{t('nothingLeaves.description')}</p>
        </div>
        <Toggle
          checked={state.on}
          disabled={state.fixed || save.isPending}
          label={t('nothingLeaves.title')}
          onChange={() => save.mutate({ on: !state.on, allowed: state.allowed })}
        />
      </div>
      <div className="text-sm text-ink">
        <p>{t('nothingLeaves.while')}</p>
        <ul className="mt-1.5 list-disc space-y-1.5 ps-5">
          {EFFECTS.map((e) => (
            <li key={e}>{t(`nothingLeaves.effects.${e}`)}</li>
          ))}
        </ul>
      </div>
      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ on: state.on, allowed: text.split('\n').filter((l) => l.trim()), list: true })
        }}
      >
        <label className="block text-sm">
          <span className="text-ink-muted">{t('nothingLeaves.allowed')}</span>
          <textarea
            className="field mt-1 w-full font-mono text-sm"
            rows={Math.min(8, Math.max(2, text.split('\n').length))}
            value={text}
            readOnly={state.fixed}
            spellCheck={false}
            autoCapitalize="none"
            aria-describedby="nothing-leaves-hint"
            onChange={(e) => {
              setText(e.target.value)
              save.reset()
            }}
          />
        </label>
        <p id="nothing-leaves-hint" className="text-xs text-ink-faint">
          {t('nothingLeaves.hint')}
        </p>
        {state.fixed ? null : (
          <button type="submit" className="btn-secondary px-3 py-1.5 text-xs" disabled={save.isPending || text === kept}>
            {t('nothingLeaves.save')}
          </button>
        )}
      </form>
      <p className="text-xs text-ink-faint">{t('nothingLeaves.limits')}</p>
      {state.fixed ? (
        <p className="text-xs text-ink-muted">{t('nothingLeaves.fixed')}</p>
      ) : state.at ? (
        <p className="text-xs text-ink-muted">
          {t('nothingLeaves.changed', {
            who: state.by,
            when: formatDate(state.at, { year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }),
          })}
        </p>
      ) : null}
      <div role="status" className="text-xs text-ink-muted">
        {save.isSuccess && save.variables.list ? t('nothingLeaves.saved') : ''}
      </div>
      {save.error ? <ShownError {...shownError(save.error)} className="text-xs text-danger" /> : null}
    </section>
  )
}
