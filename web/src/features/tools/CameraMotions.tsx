import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, cameraPictureUrl } from '@/lib/api'
import type { CameraMotion, CameraMoveInput, CameraStep } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Toggle } from '@/components/ui/Toggle'

/** How long a camera takes to turn before a new picture shows where it points. */
const SETTLE = { step: 700, position: 4000 }

/** The cameras that turn (#1476): nothing for those that don't. */
export function CameraMotions() {
  const motions = useQuery({ queryKey: ['camera-motions'], queryFn: () => api.listCameraMotions(), retry: false, staleTime: 30_000 })
  return (motions.data ?? []).map((camera) => <MotionPanel key={camera.device} camera={camera} />)
}

/**
 * Turns one camera, and saves where it points, so an automation can look
 * from there. The picture is taken again after each turn, only while this is
 * open.
 */
function MotionPanel({ camera }: { camera: CameraMotion }) {
  const { t } = useTranslation('services')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [look, setLook] = useState(0)
  const [name, setName] = useState('')
  const move = useMutation({
    mutationFn: (input: Omit<CameraMoveInput, 'device'>) => api.moveCamera({ device: camera.device, ...input }),
    onSuccess: async (_, input) => {
      if (input.step || input.position !== undefined) {
        await new Promise((done) => setTimeout(done, input.step ? SETTLE.step : SETTLE.position))
        setLook((n) => n + 1)
        return
      }
      if (input.save) setName('')
      await queryClient.invalidateQueries({ queryKey: ['camera-motions'] })
    },
  })
  const step = (direction: CameraStep, mark: string, place = '') => (
    <button
      type="button"
      className={`btn-secondary h-10 w-10 justify-center p-0 ${place}`}
      aria-label={t(`turn.${direction}`)}
      title={t(`turn.${direction}`)}
      disabled={move.isPending}
      onClick={() => move.mutate({ step: direction })}
    >
      <span aria-hidden="true">{mark}</span>
    </button>
  )
  return (
    <details className="mt-3 rounded-lg bg-raised/50 p-3" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="cursor-pointer text-sm text-ink">{t('turn.title', { name: camera.name })}</summary>
      {open ? (
        <div className="mt-3 space-y-3">
          <Picture device={camera.device} name={camera.name} look={look} turning={move.isPending} />
          {camera.pan || camera.tilt || camera.zoom ? (
            <div className="flex flex-wrap items-center gap-6">
              {camera.pan || camera.tilt ? (
                // Laid out as on the camera, whatever way the language reads.
                <div className="grid w-fit grid-cols-3 gap-1" dir="ltr">
                  {camera.tilt ? step('up', '↑', 'col-start-2 row-start-1') : null}
                  {camera.pan ? step('left', '←', 'col-start-1 row-start-2') : null}
                  {camera.pan ? step('right', '→', 'col-start-3 row-start-2') : null}
                  {camera.tilt ? step('down', '↓', 'col-start-2 row-start-3') : null}
                </div>
              ) : null}
              {camera.zoom ? (
                <div className="flex gap-1">
                  {step('closer', '+')}
                  {step('wider', '−')}
                </div>
              ) : null}
            </div>
          ) : null}
          {camera.can_save ? (
            <div className="space-y-2">
              <p className="text-xs text-ink-muted">{t('turn.positionsHint')}</p>
              {camera.positions.length > 0 ? (
                <ul className="flex flex-wrap gap-2">
                  {camera.positions.map((p) => (
                    <li key={p.id} className="inline-flex">
                      <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={move.isPending} onClick={() => move.mutate({ position: p.id })}>
                        {p.name}
                      </button>
                      <button
                        type="button"
                        className="btn-secondary ms-1 px-2 py-1.5 text-xs"
                        aria-label={t('turn.forget', { name: p.name })}
                        title={t('turn.forget', { name: p.name })}
                        disabled={move.isPending}
                        onClick={() => {
                          if (window.confirm(t('turn.confirmForget', { name: p.name }))) move.mutate({ forget: p.id })
                        }}
                      >
                        <span aria-hidden="true">×</span>
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null}
              <form
                className="flex flex-wrap gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (name.trim()) move.mutate({ save: name.trim() })
                }}
              >
                <input className="field min-w-0 flex-1" maxLength={31} value={name} aria-label={t('turn.name')} placeholder={t('turn.name')} onChange={(e) => setName(e.target.value)} />
                <button type="submit" className="btn-secondary px-3 py-1.5 text-xs" disabled={move.isPending || !name.trim()}>
                  {t('turn.save')}
                </button>
              </form>
            </div>
          ) : null}
          {camera.follows !== undefined ? (
            <div className="flex items-center justify-between gap-3">
              <div>
                <p className="text-sm text-ink">{t('turn.follow')}</p>
                <p className="text-xs text-ink-muted">{t('turn.followHint')}</p>
              </div>
              <Toggle checked={camera.follows} disabled={move.isPending} label={`${t('turn.follow')}: ${camera.name}`} onChange={() => move.mutate({ follow: !camera.follows })} />
            </div>
          ) : null}
          {move.isError ? <ShownError {...shownError(move.error)} className="text-xs text-danger" /> : null}
        </div>
      ) : null}
    </details>
  )
}

function Picture({ device, name, look, turning }: { device: string; name: string; look: number; turning: boolean }) {
  const { t } = useTranslation('services')
  const [src, setSrc] = useState('')
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    let live = true
    cameraPictureUrl(device).then(
      (url) => {
        if (!live) return URL.revokeObjectURL(url)
        setError(null)
        setSrc(url)
      },
      (err) => live && setError(err),
    )
    return () => {
      live = false
    }
  }, [device, look])
  useEffect(() => () => URL.revokeObjectURL(src), [src])
  if (error) return <ShownError {...shownError(error)} className="text-xs text-danger" />
  if (!src) return <div className="aspect-video w-full max-w-md rounded-lg bg-raised" role="status" aria-label={t('turn.looking')} />
  return <img src={src} alt={t('turn.picture', { name })} className={`w-full max-w-md rounded-lg ${turning ? 'opacity-60' : ''}`} />
}
