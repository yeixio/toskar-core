import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { LoadError } from '@/components/ui/LoadError'
import { Skeleton } from '@/components/ui/Skeleton'
import { ReadOnlyMessages } from '@/features/shared/ReadOnlyMessages'

/** Someone else's chat in a shared project, to read (#1364). */
export function ProjectChatPage() {
  const { t } = useTranslation('projects')
  const { id = '', chat: chatId = '' } = useParams()
  const chat = useQuery({ queryKey: ['project', id, 'chat', chatId], queryFn: () => api.getProjectChat(id, chatId), retry: false })
  return (
    <div className="page-fill overflow-y-auto p-4 sm:p-6">
      <div className="mx-auto w-full max-w-3xl space-y-6">
        <header className="space-y-1 border-b border-line pb-3">
          <Link to={`/projects/${encodeURIComponent(id)}`} className="text-xs font-medium text-ink-muted hover:text-ink hover:underline">
            {t('shared.back')}
          </Link>
          <h1 className="page-title" dir="auto">
            {chat.data ? chat.data.title || t('chats.untitled') : t('chats.title')}
          </h1>
          {chat.data ? <p className="text-sm text-ink-muted">{t('shared.readOnly', { name: chat.data.person_name })}</p> : null}
        </header>
        {chat.isLoading ? <Skeleton label={t('chats.loading')} /> : null}
        {chat.isError ? <LoadError error={chat.error} onRetry={() => void chat.refetch()} retrying={chat.isFetching} /> : null}
        {chat.data ? <ReadOnlyMessages messages={chat.data.messages} asker={chat.data.person_name} /> : null}
      </div>
    </div>
  )
}
