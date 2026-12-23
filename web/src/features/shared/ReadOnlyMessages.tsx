import { useTranslation } from 'react-i18next'
import { ChatMarkdown } from '@/features/chat/ChatMarkdown'
import { displayChatText } from '@/features/chat/displayChatText'
import type { SharedChat } from '@/types/api'

/** What was said in someone's chat, to read: a share link's page, and a shared project's chats. */
export function ReadOnlyMessages({ messages, asker }: { messages: SharedChat['messages']; /** Who asked, for a screen reader. */ asker: string }) {
  const { t } = useTranslation('chat')
  return (
    <>
      {messages.map((m, i) => {
        const text = displayChatText(m.content)
        if (!text) return null
        return m.role === 'user' ? (
          <div key={i} className="ms-auto w-fit max-w-[85%] whitespace-pre-wrap rounded-2xl bg-raised px-4 py-2 text-sm" dir="auto">
            <span className="sr-only">{asker || t('history.exportYou')}: </span>
            {text}
          </div>
        ) : (
          <div key={i} className="chat-reply text-sm">
            <ChatMarkdown text={text} />
          </div>
        )
      })}
    </>
  )
}
