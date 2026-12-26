import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { rovingKeyDown } from '@/lib/roving'
import type { Message } from '@/types/api'
import { groupSources, SourceChip } from './AnswerDetails'
import { FileChip } from './FileChips'

/** The width from which the panel has room beside the chats and the chat. */
const PANEL_MIN_WIDTH = 1280

/** Whether the window is wide enough for the work panel. */
export function useCanShowWorkPanel(): boolean {
  const [wide, setWide] = useState(() => (typeof window !== 'undefined' ? window.innerWidth >= PANEL_MIN_WIDTH : false))
  useEffect(() => {
    const mq = window.matchMedia(`(min-width: ${PANEL_MIN_WIDTH}px)`)
    const sync = () => setWide(mq.matches)
    sync()
    mq.addEventListener('change', sync)
    return () => mq.removeEventListener('change', sync)
  }, [])
  return wide
}

const tabs = ['sources', 'files', 'steps'] as const
type Tab = (typeof tabs)[number]

/**
 * The workspace's panel beside a chat, in the experimental layout: the
 * whole chat's sources and files in one place, and the steps behind its
 * latest answer. Each answer still lists its own under it; this gathers
 * them, so a long chat's material is found without scrolling back.
 */
export function ChatWorkPanel({ messages }: { messages: Message[] }) {
  const { t } = useTranslation('chat')
  const [tab, setTab] = useState<Tab>('sources')
  const id = useId()
  const answers = messages.filter((m) => m.role === 'assistant')
  // One chip per page, file or knowledge source, however many answers used it.
  const sources = groupSources(answers.flatMap((m) => m.meta?.sources ?? []))
  const seen = new Set<string>()
  const unique = sources.filter((s) => {
    const key = `${s.kind}:${s.url ?? s.artifactId ?? s.label}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
  const files = messages.flatMap((m) => m.meta?.files ?? []).filter((f, i, all) => all.findIndex((o) => o.id === f.id) === i)
  const steps = [...answers].reverse().find((m) => (m.meta?.steps?.length ?? 0) > 0)?.meta?.steps ?? []
  const counts: Record<Tab, number> = { sources: unique.length, files: files.length, steps: steps.length }

  return (
    <aside
      className="flex h-full min-h-0 w-[21rem] shrink-0 flex-col border-s border-line/60 bg-surface"
      aria-label={t('workPanel.title')}
      data-testid="chat-work-panel"
    >
      <div className="border-b border-line/60 p-3">
        <div className="segmented w-full" role="tablist" aria-label={t('workPanel.title')} onKeyDown={rovingKeyDown}>
          {tabs.map((name) => (
            <button
              key={name}
              type="button"
              role="tab"
              id={`${id}-${name}`}
              aria-selected={tab === name}
              aria-controls={`${id}-panel`}
              tabIndex={tab === name ? 0 : -1}
              className="segmented-item flex-1"
              onClick={() => setTab(name)}
            >
              {t(`workPanel.${name}`)}
              {counts[name] > 0 ? <span className="ms-1.5 tabular-nums text-ink-faint">{counts[name]}</span> : null}
            </button>
          ))}
        </div>
      </div>
      <div id={`${id}-panel`} role="tabpanel" aria-labelledby={`${id}-${tab}`} tabIndex={0} className="min-h-0 flex-1 overflow-y-auto p-4">
        {tab === 'sources' ? (
          unique.length === 0 ? (
            <p className="text-sm text-ink-muted">{t('workPanel.noSources')}</p>
          ) : (
            <div className="flex flex-col items-start gap-2">
              {unique.map((item, i) => (
                <SourceChip key={`${item.kind}-${item.url ?? item.label}`} item={item} index={i} />
              ))}
            </div>
          )
        ) : null}
        {tab === 'files' ? (
          files.length === 0 ? (
            <p className="text-sm text-ink-muted">{t('workPanel.noFiles')}</p>
          ) : (
            <div className="flex flex-col items-start gap-2">
              {files.map((file) => (
                <FileChip key={file.id} file={file} />
              ))}
            </div>
          )
        ) : null}
        {tab === 'steps' ? (
          steps.length === 0 ? (
            <p className="text-sm text-ink-muted">{t('workPanel.noSteps')}</p>
          ) : (
            <ol className="space-y-2 ps-5 text-sm text-ink-muted">
              {steps.map((s, i) => (
                <li key={i} className="list-decimal">
                  {s.text}
                </li>
              ))}
            </ol>
          )
        ) : null}
      </div>
    </aside>
  )
}
