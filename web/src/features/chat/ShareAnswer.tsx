import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Message } from '@/types/api'
import { downloadBlob } from '@/lib/chatExport'
import { rovingKeyDown, useMenu } from '@/lib/roving'
import { answerMarkdown, answerPicture, answerSources, copyText, pictureBlob, type SharedAnswer } from '@/lib/shareAnswer'

const BUTTON = 'rounded px-1.5 py-0.5 text-xs text-ink-muted hover:bg-ink/5 hover:text-ink'
const ITEM = 'block w-full rounded-lg px-3 py-1.5 text-start text-sm text-ink hover:bg-raised'

/** Copy an answer, or share it with its sources, as a file, or as a picture (#964). */
export function ShareAnswer({ message, text, question, modelName }: { message: Message; text: string; question?: string; modelName?: string }) {
  const { t } = useTranslation('chat')
  const [open, setOpen] = useState(false)
  const [withQuestion, setWithQuestion] = useState(false)
  const [said, setSaid] = useState('')
  const menuRef = useMenu(open, () => setOpen(false))

  const shared = (): SharedAnswer => ({
    question: withQuestion ? question : undefined,
    answer: text,
    notice: message.meta?.notice,
    sources: answerSources(message),
    credit: modelName ? t('shareAnswer.credit', { model: modelName }) : t('shareAnswer.creditToskar'),
  })
  const run = async (work: () => Promise<void> | void, done: string) => {
    setOpen(false)
    try {
      await work()
      setSaid(done)
    } catch {
      setSaid(t('shareAnswer.failed'))
    }
    window.setTimeout(() => setSaid(''), 3000)
  }
  const markdown = () => answerMarkdown(shared(), t('history.exportSources'))
  const name = t('shareAnswer.fileName')

  return (
    <span className="inline-flex items-center gap-1">
      <button type="button" className={BUTTON} onClick={() => void run(() => copyText(text.trim()), t('shareAnswer.copied'))}>
        {t('shareAnswer.copy')}
      </button>
      <span
        className="relative"
        onBlur={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false)
        }}
      >
        <button type="button" className={BUTTON} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {t('shareAnswer.share')}
        </button>
        {open ? (
          <div
            ref={menuRef}
            role="menu"
            aria-label={t('shareAnswer.share')}
            className="absolute bottom-full start-0 z-40 mb-1 w-max min-w-[12rem] max-w-[80vw] rounded-xl border border-line/70 bg-surface p-1 shadow-panel"
            onKeyDown={rovingKeyDown}
          >
            <button type="button" role="menuitem" className={ITEM} onClick={() => void run(() => copyText(markdown()), t('shareAnswer.copied'))}>
              {t('shareAnswer.copySources')}
            </button>
            <button
              type="button"
              role="menuitem"
              className={ITEM}
              onClick={() => void run(() => downloadBlob(`${name}.md`, new Blob([markdown()], { type: 'text/markdown' })), t('shareAnswer.saved'))}
            >
              {t('shareAnswer.markdown')}
            </button>
            <button
              type="button"
              role="menuitem"
              className={ITEM}
              onClick={() =>
                void run(
                  async () => downloadBlob(`${name}.png`, await pictureBlob(answerPicture(shared(), { sources: t('history.exportSources'), cut: t('shareAnswer.cut') }))),
                  t('shareAnswer.saved'),
                )
              }
            >
              {t('shareAnswer.picture')}
            </button>
            {question ? (
              <button
                type="button"
                role="menuitemcheckbox"
                aria-checked={withQuestion}
                className={`${ITEM} mt-1 border-t border-line/50`}
                onClick={() => setWithQuestion((w) => !w)}
              >
                <span aria-hidden className="inline-block w-5">
                  {withQuestion ? '✓' : ''}
                </span>
                {t('shareAnswer.withQuestion')}
              </button>
            ) : null}
          </div>
        ) : null}
      </span>
      <span role="status" className="text-xs text-ink-muted">
        {said}
      </span>
    </span>
  )
}
