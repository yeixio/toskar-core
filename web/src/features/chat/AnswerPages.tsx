import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { api, ApiError, getApiBase } from '@/lib/api'
import type { AnswerPage, ToolPage } from '@/types/api'
import { NotAllowed, PageBridge, pageStyles } from './pageBridge'

const FIRST_HEIGHT = 240
const MAX_HEIGHT = 640

// A browser keeps about six connections to one address, and a call can wait
// long for a person's yes. So all pages together get two.
const MAX_CALLS = 2
let calling = 0
const waiting: (() => void)[] = []

async function oneOfFew<T>(signal: AbortSignal, call: () => Promise<T>): Promise<T> {
  if (calling >= MAX_CALLS) await new Promise<void>((go) => waiting.push(go))
  else calling++
  try {
    signal.throwIfAborted()
    return await call()
  } catch (err) {
    throw err instanceof ApiError && err.code === 'TOOL_DENIED' ? new NotAllowed(err.message) : err
  } finally {
    // The place goes to the next in line.
    const next = waiting.shift()
    if (next) next()
    else calling--
  }
}

/**
 * The pages plugins and tool sources show for an answer (#587). The newest
 * answer's load by themselves; an older one's loads when asked for.
 */
export function AnswerPages({
  conversationId,
  pages,
  newest,
  onMessage,
}: {
  conversationId: string
  pages: AnswerPage[]
  newest: boolean
  onMessage: (text: string) => boolean
}) {
  return (
    <div className="mt-3 space-y-3">
      {pages.map((page) => (
        <OnePage key={page.id} conversationId={conversationId} page={page} newest={newest} onMessage={onMessage} />
      ))}
    </div>
  )
}

function OnePage({ conversationId, page, newest, onMessage }: { conversationId: string; page: AnswerPage; newest: boolean; onMessage: (text: string) => boolean }) {
  const { t } = useTranslation('chat')
  // A page that's open stays open once a newer answer comes.
  const [open, setOpen] = useState(newest)
  const query = useQuery({
    queryKey: ['tool-page', conversationId, page.id],
    queryFn: () => api.toolPage(conversationId, page.id),
    enabled: open,
    retry: false,
    // Its frame's address is good once, for a while.
    staleTime: Infinity,
    gcTime: 0,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
  })
  const name = t('pages.name', { title: page.title, source: page.source })
  return (
    <section aria-label={name} className="text-sm">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs text-ink-muted">{name}</span>
        <button type="button" className="text-xs font-medium text-primary hover:underline" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? t('pages.hide') : t('pages.show')}
        </button>
      </div>
      {open && query.data ? <PageFrame conversationId={conversationId} page={query.data} name={name} onMessage={onMessage} /> : null}
      {open && query.isLoading ? <p className="text-ink-muted" role="status">{t('pages.loading')}</p> : null}
      {open && query.isError ? <ShownError {...shownError(query.error)} /> : null}
      {open && query.isSuccess && !query.data ? <p className="text-ink-muted">{t('pages.gone')}</p> : null}
    </section>
  )
}

function PageFrame({ conversationId, page, name, onMessage }: { conversationId: string; page: ToolPage; name: string; onMessage: (text: string) => boolean }) {
  const { t, i18n } = useTranslation('chat')
  const frame = useRef<HTMLIFrameElement | null>(null)
  const [height, setHeight] = useState(FIRST_HEIGHT)
  const [link, setLink] = useState<{ url: string; done: (yes: boolean) => void } | null>(null)
  const latest = useRef({ onMessage, language: i18n.language })
  latest.current = { onMessage, language: i18n.language }

  useEffect(() => {
    const root = document.documentElement
    const look = () => ({ theme: root.dataset.theme === 'light' ? 'light' : 'dark', styles: { variables: pageStyles(root) } })
    let asking: ((yes: boolean) => void) | null = null
    const calls = new AbortController()
    const bridge = new PageBridge(page, {
      // The page has an origin of its own that has no name, so "*"; only
      // this frame gets it.
      post: (message) => frame.current?.contentWindow?.postMessage(message, '*'),
      context: () => ({
        ...look(),
        displayMode: 'inline',
        availableDisplayModes: ['inline'],
        containerDimensions: { width: frame.current?.clientWidth ?? 0, maxHeight: MAX_HEIGHT },
        locale: latest.current.language,
        timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        platform: 'web',
      }),
      callTool: (tool, args) => oneOfFew(calls.signal, () => api.callPageTool(conversationId, page.id, tool, args, calls.signal)),
      readResource: (uri) => oneOfFew(calls.signal, () => api.readPageResource(conversationId, page.id, uri, calls.signal)),
      openLink: (url) =>
        new Promise((resolve) => {
          asking?.(false)
          asking = (yes) => {
            asking = null
            setLink(null)
            resolve(yes)
          }
          setLink({ url, done: asking })
        }),
      message: (text) => latest.current.onMessage(text),
      resize: (h) => setHeight(Math.min(MAX_HEIGHT, Math.max(40, Math.ceil(h)))),
    })
    const onMessage = (event: MessageEvent) => {
      if (event.source && event.source === frame.current?.contentWindow) void bridge.receive(event.data)
    }
    window.addEventListener('message', onMessage)
    const themes = new MutationObserver(() => bridge.contextChanged(look()))
    themes.observe(root, { attributes: true, attributeFilter: ['data-theme'] })
    return () => {
      bridge.close()
      // What the page was still waiting for, such as a permission, is off.
      calls.abort()
      asking?.(false)
      themes.disconnect()
      window.removeEventListener('message', onMessage)
    }
  }, [conversationId, page])

  return (
    <div className="space-y-2">
      <iframe
        ref={frame}
        title={name}
        src={`${getApiBase()}${page.frame}`}
        // Never allow-same-origin: the page is the source's code.
        sandbox="allow-scripts allow-forms"
        referrerPolicy="no-referrer"
        className={`block w-full rounded-lg ${page.border === false ? '' : 'border border-line'}`}
        style={{ height, colorScheme: 'normal' }}
      />
      {link ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-line bg-raised p-2" role="alertdialog" aria-label={t('pages.linkAsk')}>
          <span className="min-w-0 flex-1 break-all">
            {t('pages.linkAsk')} <bdi className="font-mono text-xs">{link.url}</bdi>
          </span>
          <button type="button" className="btn-secondary btn-sm" onClick={() => link.done(false)}>
            {t('pages.linkNo')}
          </button>
          <button
            type="button"
            className="btn-primary btn-sm"
            onClick={() => {
              window.open(link.url, '_blank', 'noopener,noreferrer')
              link.done(true)
            }}
          >
            {t('pages.linkOpen')}
          </button>
        </div>
      ) : null}
    </div>
  )
}
