import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { ChatMarkdown } from '@/features/chat/ChatMarkdown'
import { displayChatText } from '@/features/chat/displayChatText'
import i18n, { resolveLanguage, systemLanguages } from '@/i18n'
import { api, ApiError } from '@/lib/api'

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
  const gone = chat.error instanceof ApiError && chat.error.status === 404
  return (
    <main className="mx-auto min-h-screen max-w-3xl space-y-6 bg-canvas px-4 py-8 text-ink">
      {chat.isLoading ? <p className="text-sm text-ink-muted">{t('share.loading')}</p> : null}
      {chat.error ? <p className="text-sm text-ink-muted">{gone ? t('share.gone') : t('share.failed')}</p> : null}
      {chat.data ? (
        <>
          <header className="space-y-1 border-b border-line pb-3">
            <h1 className="font-display text-xl font-semibold" dir="auto">
              {chat.data.title}
            </h1>
            <p className="text-xs text-ink-faint">{t('share.readOnly')}</p>
          </header>
          {chat.data.messages.map((m, i) => {
            const text = displayChatText(m.content)
            if (!text) return null
            return m.role === 'user' ? (
              <div key={i} className="ms-auto w-fit max-w-[85%] whitespace-pre-wrap rounded-2xl bg-raised px-4 py-2 text-sm" dir="auto">
                <span className="sr-only">{t('history.exportYou')}: </span>
                {text}
              </div>
            ) : (
              <div key={i} className="chat-reply text-sm">
                <ChatMarkdown text={text} />
              </div>
            )
          })}
        </>
      ) : null}
    </main>
  )
}
