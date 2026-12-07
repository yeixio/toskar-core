import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'

/** Upload, replace and remove a person's own voice chat avatar (#1477), with the template to start from. */
export function OwnAvatarUpload({ has }: { has: boolean }) {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const [error, setError] = useState('')

  const refresh = async () => {
    await queryClient.invalidateQueries({ queryKey: ['settings'] })
    await queryClient.invalidateQueries({ queryKey: ['own-avatar'] })
  }

  const upload = async (file: File) => {
    setBusy(true)
    setError('')
    setNote('')
    try {
      const { removed } = await api.setOwnAvatar(file)
      if (removed > 0) setNote(t('voice.ownAvatar.cleaned', { count: removed }))
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    setBusy(true)
    setError('')
    setNote('')
    try {
      await api.forgetOwnAvatar()
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-2">
      <p className="text-sm text-ink-muted">
        {t('voice.ownAvatar.hint')}{' '}
        <a href="/avatar-template.svg" download="toskar-avatar-template.svg" className="text-primary underline-offset-2 hover:underline">
          {t('voice.ownAvatar.template')}
        </a>
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <input
          ref={input}
          type="file"
          accept="image/svg+xml,.svg"
          className="hidden"
          aria-label={t('voice.ownAvatar.upload')}
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (file) void upload(file)
          }}
        />
        <button type="button" className="btn-secondary" disabled={busy} onClick={() => input.current?.click()}>
          {has ? t('voice.ownAvatar.replace') : t('voice.ownAvatar.upload')}
        </button>
        {has ? (
          <button type="button" className="btn-ghost" disabled={busy} onClick={() => void remove()}>
            {t('voice.ownAvatar.remove')}
          </button>
        ) : null}
        {note ? <span className="text-sm text-ink-muted">{note}</span> : null}
        {error ? <span className="text-sm text-danger">{error}</span> : null}
      </div>
    </div>
  )
}
