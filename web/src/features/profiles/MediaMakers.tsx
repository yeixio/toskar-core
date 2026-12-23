import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useRole } from '@/lib/role'
import type { OrchestrationPolicy } from '@/types/api'

const MAKERS = [
  { key: 'picture_maker', label: 'pictures' },
  { key: 'clip_maker', label: 'clips' },
] as const

/**
 * What a profile's new pictures and clips are made with (#1308): a saved
 * ComfyUI workflow or the built-in engine. Shown to Admins, who alone see
 * the workflows, once one that takes a description is saved.
 */
export function MediaMakers({
  value,
  onChange,
  disabled,
}: {
  value: OrchestrationPolicy
  onChange: (next: OrchestrationPolicy) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('profiles')
  const { atLeast } = useRole()
  const admin = atLeast('admin')
  const flows = useQuery({ queryKey: ['comfyui', 'workflows'], queryFn: () => api.listComfyWorkflows(), enabled: admin, retry: false })
  const names = (flows.data ?? []).filter((w) => w.inputs.prompt).map((w) => w.name)
  if (!admin || names.length === 0) return null
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {MAKERS.map(({ key, label }) => {
        const chosen = value[key] ?? ''
        // One that was removed makes nothing, so it shows as the default.
        const known = chosen === 'built_in' || names.some((n) => chosen === `comfyui:${n}`)
        return (
          <label key={key} className="block text-sm">
            <span className="text-ink-muted">{t(`controls.media_maker.${label}`)}</span>
            <select
              className="field mt-1 w-full py-1 text-sm"
              value={known ? chosen : ''}
              disabled={disabled}
              onChange={(e) => onChange({ ...value, [key]: e.target.value })}
            >
              <option value="">{t('controls.media_maker.default')}</option>
              <option value="built_in">{t('controls.media_maker.built_in')}</option>
              {names.map((n) => (
                <option key={n} value={`comfyui:${n}`}>
                  {t('controls.media_maker.workflow', { name: n })}
                </option>
              ))}
            </select>
          </label>
        )
      })}
      <p className="text-xs text-ink-faint sm:col-span-2">{t('controls.media_maker.help')}</p>
    </div>
  )
}
