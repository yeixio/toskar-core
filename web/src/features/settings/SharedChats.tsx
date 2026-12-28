import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { LoadError } from '@/components/ui/LoadError'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { formatDateTime } from '@/i18n/format'
import { api } from '@/lib/api'
import { copyText } from '@/lib/shareAnswer'

/** The person's chats with an open link (#1824), each with a way to copy it or switch it off. */
export function SharedChats() {
  const { t } = useTranslation(['settings', 'chat'])
  const queryClient = useQueryClient()
  const shared = useQuery({ queryKey: ['sharedChats'], queryFn: api.getSharedChats })
  const [copied, setCopied] = useState('')
  const stop = useMutation({
    mutationFn: (id: string) => api.stopSharingChat(id),
    onSuccess: (_, id) => {
      void queryClient.invalidateQueries({ queryKey: ['sharedChats'] })
      void queryClient.invalidateQueries({ queryKey: ['chatShare', id] })
    },
  })
  return (
    <div className="space-y-2 border-t border-line/50 pt-4">
      <div>
        <p className="text-sm font-medium text-ink">{t('history.shared.title')}</p>
        <p className="mt-1 text-xs text-ink-muted">{t('history.shared.hint')}</p>
      </div>
      {shared.error ? <LoadError compact error={shared.error} onRetry={() => void shared.refetch()} /> : null}
      {shared.data?.length === 0 ? <p className="text-sm text-ink-muted">{t('history.shared.none')}</p> : null}
      {shared.data?.length ? (
        <ul className="divide-y divide-line/50">
          {shared.data.map((s) => (
            <li key={s.conversation_id} className="flex flex-wrap items-center gap-2 py-2">
              <div className="min-w-0 flex-1 basis-48">
                <Link className="block truncate text-sm text-ink hover:underline" dir="auto" to={`/chat?c=${encodeURIComponent(s.conversation_id)}`}>
                  {s.title}
                </Link>
                <p className="text-xs text-ink-muted">
                  {s.expires_at ? t('share.until', { ns: 'chat', when: formatDateTime(s.expires_at) }) : t('share.untilStopped', { ns: 'chat' })}
                </p>
              </div>
              <button
                type="button"
                className="btn-secondary btn-sm"
                aria-label={t('history.shared.copyLabel', { title: s.title })}
                onClick={() =>
                  void copyText(s.url ?? `${window.location.origin}${s.path ?? ''}`).then(
                    () => setCopied(s.conversation_id),
                    () => setCopied(''),
                  )
                }
              >
                {copied === s.conversation_id ? t('share.copied', { ns: 'chat' }) : t('share.copy', { ns: 'chat' })}
              </button>
              <button
                type="button"
                className="btn-secondary btn-sm text-danger"
                aria-label={t('history.shared.stopLabel', { title: s.title })}
                disabled={stop.isPending}
                onClick={() => stop.mutate(s.conversation_id)}
              >
                {t('share.stop', { ns: 'chat' })}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {stop.error ? <ShownError {...shownError(stop.error)} role="alert" className="text-xs text-danger" /> : null}
    </div>
  )
}
