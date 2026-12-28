import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { ReadOnlyMessages } from './ReadOnlyMessages'
import i18n, { resolveLanguage, systemLanguages } from '@/i18n'
import { api } from '@/lib/api'

/**
 * A shared chat at /s/<token> (#1585): read only, for anyone on the home
 * network with the link. Like a portal it's its own small page, without
 * the app around it, which would ask for things the reader may not see.
 */
export function SharedChatPage({ token }: { token: string }) {
  const { t } = useTranslation('chat')
  useEffect(() => {
    void i18n.changeLanguage(resolveLanguage('', systemLanguages()))
  }, [])
  const chat = useQuery({ queryKey: ['shared', token], queryFn: () => api.getSharedChat(token), retry: false })
  useEffect(() => {
    if (chat.data?.title) document.title = chat.data.title
  }, [chat.data?.title])
  // api.ts answers null for a 404: the link was switched off, or its time is up.
  const gone = chat.data === null
  return (
    <main className="mx-auto min-h-screen max-w-3xl space-y-6 bg-canvas px-4 py-8 text-ink">
      {chat.isLoading ? <p className="text-sm text-ink-muted">{t('share.loading')}</p> : null}
      {chat.error || gone ? <p className="text-sm text-ink-muted">{gone ? t('share.gone') : t('share.failed')}</p> : null}
      {chat.data ? (
        <>
          <header className="space-y-1 border-b border-line pb-3">
            <h1 className="font-display text-xl font-semibold" dir="auto">
              {chat.data.title}
            </h1>
            <p className="text-xs text-ink-faint">{t('share.readOnly')}</p>
          </header>
          <ReadOnlyMessages messages={chat.data.messages} asker="" />
        </>
      ) : null}
    </main>
  )
}
