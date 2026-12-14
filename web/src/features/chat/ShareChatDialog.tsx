import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useDialog } from '@/lib/useDialog'
import type { Conversation } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'

/**
 * Share a chat as a read-only page on the home network (#1585): a link
 * anyone there can open until it's switched off.
 */
export function ShareChatDialog({ conversation, onClose }: { conversation: Conversation; onClose: () => void }) {
  const { t } = useTranslation('chat')
  const queryClient = useQueryClient()
  const ref = useDialog(true, onClose)
  const key = ['chatShare', conversation.id]
  const share = useQuery({ queryKey: key, queryFn: () => api.getChatShare(conversation.id) })
  const [copied, setCopied] = useState(false)
  const start = useMutation({ mutationFn: () => api.shareChat(conversation.id), onSuccess: (next) => queryClient.setQueryData(key, next) })
  const stop = useMutation({
    mutationFn: () => api.stopSharingChat(conversation.id),
    onSuccess: () => queryClient.setQueryData(key, { reachable: false }),
  })
  const current = share.data
  const link = current?.token ? (current.url ?? `${window.location.origin}${current.path ?? ''}`) : ''
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }
  const error = share.error ?? start.error ?? stop.error
  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center" role="presentation" onClick={onClose}>
      <div
        ref={ref}
        className="card flex w-full max-w-lg flex-col gap-3 shadow-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="share-chat-title"
        onClick={(event) => event.stopPropagation()}
      >
        <h2 id="share-chat-title" className="font-display text-lg font-semibold" dir="auto">
          {t('share.title', { title: conversation.title })}
        </h2>
        <p className="text-sm text-ink-muted">{t('share.hint')}</p>
        {link ? (
          <>
            <div className="flex gap-2">
              <input className="field min-w-0 flex-1 font-mono text-xs" readOnly value={link} aria-label={t('share.link')} onFocus={(e) => e.target.select()} />
              <button type="button" className="btn-secondary btn-sm" onClick={() => void copy()}>
                {copied ? t('share.copied') : t('share.copy')}
              </button>
            </div>
            {!current?.reachable ? <p className="text-xs text-warning">{t('share.notReachable')}</p> : null}
          </>
        ) : null}
        {error ? <ShownError {...shownError(error)} className="text-xs text-danger" /> : null}
        <div className="flex justify-end gap-2">
          {link ? (
            <button type="button" className="btn-secondary btn-sm text-danger" disabled={stop.isPending} onClick={() => stop.mutate()}>
              {t('share.stop')}
            </button>
          ) : (
            <button type="button" className="btn-primary btn-sm" disabled={share.isLoading || start.isPending} onClick={() => start.mutate()}>
              {t('share.start')}
            </button>
          )}
          <button type="button" className="btn-secondary btn-sm" onClick={onClose}>
            {t('share.close')}
          </button>
        </div>
      </div>
    </div>
  )
}
