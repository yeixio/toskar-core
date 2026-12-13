import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { formatDateTime } from '@/i18n/format'
import { ShownError, shownError } from '@/components/ui/ShownError'
import type { BackupFile } from '@/types/api'

/** How often to look for Toskar again while it starts over. */
const BACK_EVERY = 2000

/**
 * Restore a backup (#1581): one from the backup folder, or a file from this
 * browser. Toskar unpacks and checks it while it runs, then starts again
 * into it; what it replaces is kept in a pre-restore folder. Used in
 * Settings › History › Backup and on the first run.
 */
export function RestoreBackup({ backups = [] }: { backups?: BackupFile[] }) {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const staged = useQuery({ queryKey: ['backup-restore'], queryFn: () => api.getRestoreStatus(), retry: false })
  const [choice, setChoice] = useState(backups[0]?.path ?? '')
  const [file, setFile] = useState<File | null>(null)
  const [passphrase, setPassphrase] = useState('')
  const [restarting, setRestarting] = useState(false)
  const restore = useMutation({
    mutationFn: async () => {
      let path = choice
      if (file) {
        const uploaded = await api.uploadBackup(file)
        path = uploaded?.path ?? ''
      }
      return api.restoreBackup({ path, passphrase, restart_now: true })
    },
    onSuccess: (s) => {
      setPassphrase('')
      queryClient.setQueryData(['backup-restore'], s)
      if (s?.restarting) setRestarting(true)
    },
  })
  const cancel = useMutation({
    mutationFn: () => api.cancelRestore(),
    onSuccess: (s) => queryClient.setQueryData(['backup-restore'], s),
  })

  // While Toskar starts again, wait for it to answer, then load the
  // restored Toskar.
  useEffect(() => {
    if (!restarting) return
    let gone = false
    const timer = window.setInterval(async () => {
      try {
        const s = await api.getRestoreStatus()
        if (gone && s && !s.staged) window.location.reload()
      } catch {
        gone = true
      }
    }, BACK_EVERY)
    return () => window.clearInterval(timer)
  }, [restarting])

  if (restarting) return <p className="text-sm text-ink-muted">{t('restore.restarting')}</p>
  const waiting = staged.data?.staged ? staged.data : null
  const ready = !restore.isPending && passphrase !== '' && (file !== null || choice !== '')

  return (
    <div className="space-y-3">
      <div>
        <p className="text-sm font-medium text-ink">{t('restore.title')}</p>
        <p className="mt-1 text-xs text-ink-muted">{t('restore.hint')}</p>
      </div>
      {waiting ? (
        <div className="flex flex-wrap items-center gap-3 rounded-lg bg-raised p-3 text-sm">
          <span className="text-ink">{t('restore.waiting', { date: formatDateTime(waiting.created_at ?? '') })}</span>
          <button type="button" className="btn-secondary btn-sm" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
            {t('restore.cancel')}
          </button>
        </div>
      ) : null}
      {backups.length > 0 ? (
        <label className="block text-sm">
          <span className="font-medium text-ink">{t('restore.which')}</span>
          <select
            className="field mt-1 w-full"
            value={file ? '' : choice}
            onChange={(e) => {
              setChoice(e.target.value)
              setFile(null)
            }}
          >
            {backups.map((b) => (
              <option key={b.path} value={b.path}>
                {formatDateTime(b.created_at)}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      <label className="block text-sm">
        <span className="font-medium text-ink">{backups.length > 0 ? t('restore.orFile') : t('restore.file')}</span>
        <input
          type="file"
          accept=".toskarbackup"
          className="mt-1 block text-xs"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
      </label>
      <label className="block text-sm">
        <span className="font-medium text-ink">{t('restore.passphrase')}</span>
        <input
          type="password"
          autoComplete="off"
          className="field mt-1 w-full"
          value={passphrase}
          onChange={(e) => setPassphrase(e.target.value)}
        />
      </label>
      <p className="text-xs text-ink-faint">{t('restore.replaces')}</p>
      <button
        type="button"
        className="btn-primary"
        disabled={!ready}
        onClick={() => {
          if (window.confirm(t('restore.confirm'))) restore.mutate()
        }}
      >
        {restore.isPending ? t('restore.checking') : t('restore.restore')}
      </button>
      {restore.error || cancel.error ? (
        <ShownError {...shownError(restore.error ?? cancel.error)} className="text-xs text-danger" />
      ) : null}
    </div>
  )
}
