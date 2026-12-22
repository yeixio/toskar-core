import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { ToolAccess } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { toolAccessQuery } from './toolAccess'
import { profileName } from '@/features/profiles/profilePresentation'

/**
 * Who gets a connected source's tools (#1593): everyone, Admins only, or
 * Admins and chosen people and profiles. The others' chats don't see them.
 * A knowledge source is one too (#1364), with its own hint.
 */
export function ToolAccessPicker({ source, name, hint }: { source: string; name: string; hint?: string }) {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const rules = useQuery(toolAccessQuery)
  const people = useQuery({ queryKey: ['people'], queryFn: () => api.listPeople(), retry: false })
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: () => api.getProfiles(), retry: false })
  const current: ToolAccess = rules.data?.[source] ?? { who: 'everyone' }
  const [draft, setDraft] = useState<ToolAccess | null>(null)
  const shown = draft ?? current
  const save = useMutation({
    mutationFn: (next: ToolAccess) => api.setToolAccess(source, next),
    onSuccess: (s) => {
      if (s) queryClient.setQueryData(toolAccessQuery.queryKey, s.sources)
      setDraft(null)
    },
  })
  if (rules.isError) return null
  const toggle = (list: string[] | undefined, id: string, on: boolean) => (on ? [...(list ?? []), id] : (list ?? []).filter((x) => x !== id))
  const members = (people.data ?? []).filter((p) => p.role !== 'admin' && p.role !== 'owner' && !p.disabled_at)
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm text-ink">{t('access.title', { name })}</legend>
      <select
        className="field"
        value={shown.who}
        aria-label={t('access.title', { name })}
        onChange={(e) => {
          const who = e.target.value as ToolAccess['who']
          const next = { ...shown, who }
          if (who === 'chosen') setDraft(next)
          else save.mutate(next)
        }}
      >
        <option value="everyone">{t('access.everyone')}</option>
        <option value="admins">{t('access.admins')}</option>
        <option value="chosen">{t('access.chosen')}</option>
      </select>
      {shown.who === 'chosen' ? (
        <div className="space-y-2">
          {members.length > 0 ? (
            <div className="flex flex-wrap gap-x-4 gap-y-1">
              {members.map((p) => (
                <label key={p.id} className="flex items-center gap-2 text-sm text-ink">
                  <input
                    type="checkbox"
                    checked={(shown.people ?? []).includes(p.id)}
                    onChange={(e) => setDraft({ ...shown, people: toggle(shown.people, p.id, e.target.checked) })}
                  />
                  {p.name}
                </label>
              ))}
            </div>
          ) : null}
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {(profiles.data ?? []).map((p) => (
              <label key={p.id} className="flex items-center gap-2 text-sm text-ink">
                <input
                  type="checkbox"
                  checked={(shown.profiles ?? []).includes(p.id)}
                  onChange={(e) => setDraft({ ...shown, profiles: toggle(shown.profiles, p.id, e.target.checked) })}
                />
                {t('access.inProfile', { profile: profileName(p) })}
              </label>
            ))}
          </div>
          {draft ? (
            <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={save.isPending} onClick={() => save.mutate(draft)}>
              {t('access.save')}
            </button>
          ) : null}
        </div>
      ) : null}
      <p className="text-xs text-ink-faint">{hint ?? t('access.hint')}</p>
      {save.error ? <ShownError {...shownError(save.error)} className="text-xs text-danger" /> : null}
    </fieldset>
  )
}
