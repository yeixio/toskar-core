import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { formatDate } from '@/i18n/format'
import { ShownError, shownError } from '@/components/ui/ShownError'
import type { PluginRules as Rules } from '@/types/api'
import { lines, SOURCES_KEY } from './mcpShared'

const MODES = ['any', 'listed', 'off'] as const

/** Which plugins may run on this computer, for organizations (#587). */
export function PluginRules() {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  // An older Toskar has no such rules.
  const rules = useQuery({ queryKey: ['plugin-rules'], queryFn: () => api.getPluginRules(), retry: false }).data
  const kept = (rules?.allowed ?? []).join('\n')
  const [mode, setMode] = useState<Rules['mode']>('any')
  const [text, setText] = useState('')
  useEffect(() => {
    if (rules) setMode(rules.mode)
    setText(kept)
  }, [rules, kept])
  const save = useMutation({
    mutationFn: () => api.setPluginRules(mode, lines(text)),
    onSuccess: (next) => {
      queryClient.setQueryData(['plugin-rules'], next)
      void queryClient.invalidateQueries({ queryKey: SOURCES_KEY })
      void queryClient.invalidateQueries({ queryKey: ['tools'] })
    },
  })
  if (!rules) return null
  return (
    <form
      className="card space-y-3"
      aria-labelledby="plugin-rules-title"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div>
        <h3 id="plugin-rules-title" className="font-medium text-ink">
          {t('pluginRules.title')}
        </h3>
        <p className="mt-1 text-sm text-ink-muted">{t('pluginRules.description')}</p>
      </div>
      <select
        className="field w-full max-w-md text-sm"
        aria-labelledby="plugin-rules-title"
        value={mode}
        disabled={rules.fixed}
        onChange={(e) => {
          setMode(e.target.value as Rules['mode'])
          save.reset()
        }}
      >
        {MODES.map((m) => (
          <option key={m} value={m}>
            {t(`pluginRules.${m}`)}
          </option>
        ))}
      </select>
      {mode === 'listed' && (
        <label className="block text-sm">
          <span className="text-ink-muted">{t('pluginRules.allowed')}</span>
          <textarea
            className="field mt-1 w-full font-mono text-sm"
            rows={Math.min(8, Math.max(2, text.split('\n').length))}
            value={text}
            readOnly={rules.fixed}
            spellCheck={false}
            autoCapitalize="none"
            aria-describedby="plugin-rules-hint"
            onChange={(e) => {
              setText(e.target.value)
              save.reset()
            }}
          />
          <span id="plugin-rules-hint" className="mt-1 block text-xs text-ink-faint">
            {t('pluginRules.hint')}
          </span>
        </label>
      )}
      {rules.fixed ? (
        <p className="text-xs text-ink-muted">{t('pluginRules.fixed')}</p>
      ) : (
        <>
          <button
            type="submit"
            className="btn-secondary px-3 py-1.5 text-xs"
            disabled={save.isPending || (mode === rules.mode && text === kept)}
          >
            {t('pluginRules.save')}
          </button>
          {rules.at && rules.by && (
            <p className="text-xs text-ink-muted">
              {t('pluginRules.changed', {
                who: rules.by,
                when: formatDate(rules.at, { year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }),
              })}
            </p>
          )}
        </>
      )}
      <div role="status" className="text-xs text-ink-muted">
        {save.isSuccess ? t('pluginRules.saved') : ''}
      </div>
      {save.error ? <ShownError {...shownError(save.error)} className="text-xs text-danger" /> : null}
    </form>
  )
}
