import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, artifactObjectUrl } from '@/lib/api'
import { formatBytes } from '@/lib/format'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Toggle } from '@/components/ui/Toggle'
import { AnimalPicker } from './AnimalPicker'

/**
 * A switch for each camera that notices motion, to be told about the animals
 * it sees (#1508). Shown only with such a camera, to those who may use it.
 */
export function AnimalAlerts({ onOpen }: { onOpen: (automationId: string) => void }) {
  const { t } = useTranslation('automations')
  const queryClient = useQueryClient()
  const alerts = useQuery({
    queryKey: ['animal-alerts'],
    queryFn: () => api.getAnimalAlerts(),
    retry: false,
    refetchInterval: (query) => (query.state.data?.model?.state === 'downloading' ? 5000 : false),
  })
  const set = useMutation({
    mutationFn: api.setAnimalAlert,
    onSuccess: (data) => {
      queryClient.setQueryData(['animal-alerts'], data)
      void queryClient.invalidateQueries({ queryKey: ['automations'] })
      void queryClient.invalidateQueries({ queryKey: ['automation'] })
    },
  })
  const cameras = alerts.data?.cameras ?? []
  if (cameras.length === 0) return null
  const model = alerts.data?.model
  const on = cameras.some((camera) => camera.enabled)
  return (
    <section className="card space-y-3" aria-labelledby="animal-alerts-title">
      <div>
        <h2 id="animal-alerts-title" className="section-title">{t('animals.title')}</h2>
        <p className="mt-1 text-sm text-ink-muted">{t('animals.body')}</p>
      </div>
      {model?.state === 'missing' ? <p className="text-sm text-ink">{t('animals.needs', { name: model.name, size: formatBytes(model.size_bytes) })}</p> : null}
      {model?.state === 'downloading' ? <p className="text-sm text-ink" role="status">{t('animals.downloading', { name: model.name })}</p> : null}
      {model?.state === 'none' ? <p className="text-sm text-danger">{t('animals.noModel')}</p> : null}
      <ul className="space-y-3">
        {cameras.map((camera) => (
          <li key={`${camera.connector}:${camera.device}`} className="space-y-2 rounded-lg bg-raised/50 p-3">
            <div className="flex items-center justify-between gap-3">
              <p className="text-sm font-medium text-ink">{camera.name}</p>
              <Toggle
                checked={camera.enabled}
                disabled={set.isPending || (!camera.enabled && model?.state === 'none')}
                label={`${t('animals.switch')}: ${camera.name}`}
                onChange={() => set.mutate({ connector: camera.connector, device: camera.device, enabled: !camera.enabled })}
              />
            </div>
            {camera.enabled ? (
              <AnimalPicker
                value={camera.animals}
                animals={alerts.data?.animals}
                disabled={set.isPending}
                onChange={(animals) => set.mutate({ connector: camera.connector, device: camera.device, enabled: true, animals })}
              />
            ) : null}
            {camera.automation_id ? (
              <button type="button" className="text-xs font-medium text-primary underline-offset-2 hover:underline" onClick={() => onOpen(camera.automation_id ?? '')}>
                {t('animals.history')}
              </button>
            ) : null}
          </li>
        ))}
      </ul>
      {on ? <p className="text-xs text-ink-faint">{t('animals.visit')}</p> : null}
      {set.isError ? <ShownError {...shownError(set.error)} className="text-sm text-danger" /> : null}
    </section>
  )
}

/** The picture a run's result is about. One deleted since shows nothing. */
export function SeenPicture({ id }: { id: string }) {
  const { t } = useTranslation('automations')
  const [url, setUrl] = useState<string | null>(null)
  useEffect(() => {
    let made: string | null = null
    let gone = false
    artifactObjectUrl(id).then(
      (next) => {
        if (gone) URL.revokeObjectURL(next)
        else setUrl((made = next))
      },
      () => {},
    )
    return () => {
      gone = true
      if (made) URL.revokeObjectURL(made)
    }
  }, [id])
  return url ? <img src={url} alt={t('animals.picture')} className="mt-2 max-h-72 w-full rounded-lg object-contain" /> : null
}
