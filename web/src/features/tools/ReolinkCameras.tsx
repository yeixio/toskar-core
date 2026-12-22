import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { Connector } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { ServiceForm } from './ServiceForm'

/**
 * Reolink cameras with an address of their own, beside the camera or hub
 * already connected (#1476). A hub's own cameras aren't here: Toskar finds
 * them by itself.
 */
export function ReolinkCameras({ service }: { service: Connector }) {
  const { t } = useTranslation('services')
  const queryClient = useQueryClient()
  // The camera whose form is open: its ID, or new.
  const [open, setOpen] = useState<string | null>(null)
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['connectors'] })
    void queryClient.invalidateQueries({ queryKey: ['camera-motions'] })
  }
  const remove = useMutation({ mutationFn: (id: string) => api.removeReolinkCamera(id), onSuccess: refresh })
  const form = (id: string | undefined, stored?: Record<string, string>) => (
    <ServiceForm
      id={`reolink-${id ?? 'new'}`}
      fields={service.fields}
      stored={stored}
      submitLabel={id ? t('save') : t('connect')}
      submit={(values) => api.saveReolinkCamera(id, values)}
      onDone={() => {
        setOpen(null)
        refresh()
      }}
      onCancel={() => setOpen(null)}
    />
  )
  return (
    <div className="mt-3 space-y-2">
      {(service.cameras ?? []).map((camera) => (
        <div key={camera.id} className="rounded-lg bg-raised/50 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="text-sm text-ink">{camera.account}</p>
              <p className={camera.error ? 'text-xs text-danger' : 'text-xs text-ink-faint'}>
                {camera.error ? t('needsAttention', { error: camera.error }) : camera.values.url}
              </p>
            </div>
            {open !== camera.id && (
              <div className="flex shrink-0 gap-2">
                <button type="button" className="btn-secondary px-3 py-1.5 text-xs" aria-label={`${t('change')}: ${camera.account}`} onClick={() => setOpen(camera.id)}>
                  {t('change')}
                </button>
                <button
                  type="button"
                  className="btn-secondary px-3 py-1.5 text-xs"
                  aria-label={`${t('removeCamera')}: ${camera.account}`}
                  disabled={remove.isPending}
                  onClick={() => {
                    if (window.confirm(t('confirmRemoveCamera', { name: camera.account }))) remove.mutate(camera.id)
                  }}
                >
                  {t('removeCamera')}
                </button>
              </div>
            )}
          </div>
          {open === camera.id && form(camera.id, camera.values)}
        </div>
      ))}
      {open === 'new' ? (
        <div className="rounded-lg bg-raised/50 p-3">
          <p className="text-sm font-medium text-ink">{t('addCamera')}</p>
          <p className="mt-1 text-xs text-ink-muted">{t('addCameraHint')}</p>
          {form(undefined)}
        </div>
      ) : (
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={() => setOpen('new')}>
          {t('addCamera')}
        </button>
      )}
      {remove.isError && <ShownError {...shownError(remove.error)} className="text-xs text-danger" />}
    </div>
  )
}
