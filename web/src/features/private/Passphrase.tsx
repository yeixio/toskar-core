import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { api } from '@/lib/api'
import type { PrivateStatus } from '@/types/api'
import { Dialog } from './Dialog'

const shortest = 10

function useStatus() {
  const queryClient = useQueryClient()
  return (now: PrivateStatus | null) => {
    if (now) queryClient.setQueryData(['private-status'], now)
  }
}

/** What the page shows while the items are locked. */
export function UnlockCard() {
  const { t } = useTranslation('private')
  const setStatus = useStatus()
  const [secret, setSecret] = useState('')
  const [lost, setLost] = useState(false)
  const unlock = useMutation({ mutationFn: () => api.unlockPrivate(secret), onSuccess: setStatus })
  const startOver = useMutation({ mutationFn: () => api.startPrivateOver(), onSuccess: setStatus })
  return (
    <section className="card max-w-md space-y-4">
      <h2 className="font-display text-lg font-semibold text-ink">{t('locked.title')}</h2>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault()
          if (secret) unlock.mutate()
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm text-ink">{t('locked.secret')}</span>
          <input type="password" autoComplete="off" className="field w-full" value={secret} onChange={(event) => setSecret(event.target.value)} />
        </label>
        {unlock.error ? <ShownError {...shownError(unlock.error)} role="alert" /> : null}
        <div className="flex flex-wrap items-center gap-3">
          <button type="submit" className="btn-primary" disabled={!secret || unlock.isPending}>
            {t('locked.unlock')}
          </button>
          <button type="button" className="text-sm font-medium text-primary hover:underline" onClick={() => setLost(true)}>
            {t('locked.lost')}
          </button>
        </div>
      </form>
      {lost ? (
        <Dialog title={t('startOver.title')} onClose={() => setLost(false)}>
          <p className="text-sm text-ink">{t('startOver.code')}</p>
          <p className="text-sm text-ink-muted">{t('startOver.explain')}</p>
          {startOver.error ? <ShownError {...shownError(startOver.error)} role="alert" /> : null}
          <div className="flex flex-wrap justify-end gap-2">
            <button type="button" className="btn-secondary" data-autofocus onClick={() => setLost(false)}>
              {t('cancel')}
            </button>
            <button type="button" className="btn-danger" disabled={startOver.isPending} onClick={() => startOver.mutate()}>
              {t('startOver.confirm')}
            </button>
          </div>
        </Dialog>
      ) : null}
    </section>
  )
}

/** Sets, changes, or removes the passphrase, and shows the recovery code once. */
export function PassphraseDialog({ has, onClose }: { has: boolean; onClose: () => void }) {
  const { t } = useTranslation('private')
  const setStatus = useStatus()
  const [first, setFirst] = useState('')
  const [second, setSecond] = useState('')
  const [saved, setSaved] = useState(false)
  const set = useMutation({ mutationFn: () => api.setPrivatePassphrase(first) })
  const remove = useMutation({
    mutationFn: () => api.removePrivatePassphrase(),
    onSuccess: (now) => {
      setStatus(now)
      onClose()
    },
  })
  const code = set.data?.recovery_code
  const done = () => {
    setStatus({ passphrase: true, locked: false })
    onClose()
  }
  if (code) {
    // Escape doesn't close this one: the code is never shown again.
    return (
      <Dialog title={t('recovery.title')} onClose={() => saved && done()}>
        <p className="text-sm text-ink">{t('recovery.explain')}</p>
        <p className="select-all break-words rounded-lg bg-raised p-3 text-center font-mono text-base text-ink">{code}</p>
        <label className="flex items-start gap-3 text-sm text-ink">
          <input type="checkbox" className="mt-0.5" checked={saved} onChange={(event) => setSaved(event.target.checked)} />
          {t('recovery.kept')}
        </label>
        <div className="flex justify-end">
          <button type="button" className="btn-primary" disabled={!saved} onClick={done}>
            {t('recovery.done')}
          </button>
        </div>
      </Dialog>
    )
  }
  const differ = second !== '' && first !== second
  const error = set.error ?? remove.error
  return (
    <Dialog title={has ? t('passphrase.change') : t('passphrase.add')} onClose={onClose}>
      <p className="text-sm text-ink-muted">{t('passphrase.explain')}</p>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault()
          if ([...first].length >= shortest && first === second) set.mutate()
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm text-ink">{t('passphrase.new', { count: shortest })}</span>
          <input type="password" autoComplete="new-password" className="field w-full" value={first} data-autofocus onChange={(event) => setFirst(event.target.value)} />
        </label>
        <label className="block space-y-1">
          <span className="text-sm text-ink">{t('passphrase.again')}</span>
          <input type="password" autoComplete="new-password" className="field w-full" value={second} aria-invalid={differ} onChange={(event) => setSecond(event.target.value)} />
        </label>
        {differ ? <p className="text-sm text-danger">{t('passphrase.differ')}</p> : null}
        {error ? <ShownError {...shownError(error)} role="alert" /> : null}
        <div className="flex flex-wrap justify-end gap-2">
          {has ? (
            <button type="button" className="btn-secondary me-auto" disabled={remove.isPending} onClick={() => remove.mutate()}>
              {t('passphrase.remove')}
            </button>
          ) : null}
          <button type="button" className="btn-secondary" onClick={onClose}>
            {t('cancel')}
          </button>
          <button type="submit" className="btn-primary" disabled={[...first].length < shortest || first !== second || set.isPending}>
            {t('save')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
