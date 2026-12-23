import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type TouchEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError, type Shown } from '@/components/ui/ShownError'
import { api } from '@/lib/api'
import type { BrowserInput, BrowserView } from '@/types/api'
import { inputQueue, keyInput, modifiersOf, pagePoint } from './browserInput'

interface Props {
  conversationId: string
  view: BrowserView
  onView: (view: BrowserView) => void
  /** Ends the reply and closes the browser. */
  onStop: () => void
}

const BUTTONS = ['left', 'middle', 'right'] as const

/** The page Toskar is on, live, to watch and to take over (#1370). */
export function BrowserPanel({ conversationId, view, onView, onStop }: Props) {
  const { t } = useTranslation('chat')
  const [shown, setShown] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Shown | null>(null)
  const mine = view.taken_over

  // Something Toskar needs is never hidden.
  useEffect(() => {
    if (view.asked) setShown(true)
  }, [view.asked])

  const act = async (action: () => Promise<BrowserView | null>) => {
    setBusy(true)
    setError(null)
    try {
      const next = await action()
      if (next) onView({ ...next, frame: view.frame })
    } catch (err) {
      setError(shownError(err))
    } finally {
      setBusy(false)
    }
  }
  const takeOver = () => {
    setShown(true)
    void act(() => api.takeOverBrowser(conversationId))
  }
  const handBack = (done: boolean) => void act(() => api.handBackBrowser(conversationId, done))

  const site = siteOf(view.url)
  let doing = t('browser.idle')
  if (mine) doing = view.asked ? t('browser.askedYours', { what: view.asked }) : t('browser.yours')
  else if (view.asked) doing = t('browser.asked', { what: view.asked })
  else if (view.doing === 'opening') doing = t('browser.opening', { site: view.target || site })
  else if (view.doing === 'clicking') doing = view.target ? t('browser.clickingOn', { target: view.target }) : t('browser.clicking')
  else if (view.doing === 'typing') doing = t('browser.typing')
  else if (view.doing === 'reading') doing = t('browser.reading')

  return (
    <section
      aria-label={t('browser.title')}
      data-testid="browser-panel"
      className={[
        'flex min-h-0 flex-col gap-3 rounded-xl border bg-surface p-3 shadow-panel',
        mine ? 'fixed inset-2 z-40 border-primary sm:inset-6' : 'mb-3 border-line/70',
      ].join(' ')}
    >
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-0 flex-1 basis-48">
          <p className="truncate text-sm font-medium text-ink" title={view.url} dir="auto">
            {view.title || site || t('browser.title')}
          </p>
          {/* The whole address while signing in, to see whose page it is. */}
          <p className="truncate text-xs text-ink-muted" dir="ltr" title={view.url}>
            {mine ? view.url : site}
          </p>
        </div>
        {mine ? (
          <>
            <button type="button" className="btn-secondary btn-sm" onClick={() => void sendQuietly(conversationId, { type: 'back' }, setError)}>
              {t('browser.back')}
            </button>
            <button type="button" className="btn-secondary btn-sm" onClick={() => void sendQuietly(conversationId, { type: 'reload' }, setError)}>
              {t('browser.reload')}
            </button>
            <button type="button" id="browser-hand-back" className="btn-primary btn-sm" disabled={busy} onClick={() => handBack(true)}>
              {t('browser.handBack')}
            </button>
          </>
        ) : (
          <>
            <button type="button" className="btn-secondary btn-sm" aria-expanded={shown} onClick={() => setShown((on) => !on)}>
              {shown ? t('browser.hide') : t('browser.show')}
            </button>
            {view.asked ? (
              <button type="button" className="btn-secondary btn-sm" disabled={busy} onClick={() => handBack(false)}>
                {t('browser.decline')}
              </button>
            ) : null}
            <button type="button" className={`${view.asked ? 'btn-primary' : 'btn-secondary'} btn-sm`} disabled={busy} onClick={takeOver}>
              {t('browser.takeOver')}
            </button>
          </>
        )}
        <button type="button" className="btn-danger btn-sm" title={t('browser.stopHint')} onClick={onStop}>
          {t('browser.stop')}
        </button>
      </div>
      <p role="status" className={`text-sm ${view.asked || mine ? 'font-medium text-ink' : 'text-ink-muted'}`} dir="auto">
        {doing}
      </p>
      {error ? <ShownError {...error} role="alert" /> : null}
      {mine ? (
        <PageControl conversationId={conversationId} view={view} onError={setError} />
      ) : shown && view.frame ? (
        <img
          src={`data:image/jpeg;base64,${view.frame}`}
          alt={t('browser.picture', { page: view.title || site })}
          className="mx-auto max-h-[38vh] w-auto max-w-full rounded-lg border border-line/70 object-contain"
        />
      ) : null}
    </section>
  )
}

function siteOf(address?: string): string {
  try {
    return address ? new URL(address).hostname : ''
  } catch {
    return ''
  }
}

async function sendQuietly(conversationId: string, event: BrowserInput, onError: (error: Shown) => void) {
  try {
    await api.browserInput(conversationId, [event])
  } catch (err) {
    onError(shownError(err))
  }
}

/** The page's picture, taking clicks, keys, text, and scrolling. */
function PageControl({ conversationId, view, onError }: { conversationId: string; view: BrowserView; onError: (error: Shown | null) => void }) {
  const { t } = useTranslation('chat')
  const box = useRef<HTMLTextAreaElement>(null)
  const held = useRef('')
  const touch = useRef<{ x: number; y: number } | null>(null)
  const page = useRef(view)
  page.current = view
  const send = useMemo(
    () => inputQueue((events) => api.browserInput(conversationId, events), (err) => onError(shownError(err))),
    [conversationId, onError],
  )
  const at = (spot: { clientX: number; clientY: number }) => pagePoint(spot, box.current!.getBoundingClientRect(), page.current)

  // Before the next key, so that typing right away goes to the page.
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    el.focus({ preventScroll: true })
    // React's own wheel listener can't keep the chat from scrolling.
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const lines = e.deltaMode === 1 ? 32 : 1
      const { x, y } = pagePoint(e, el.getBoundingClientRect(), page.current)
      send({ type: 'wheel', x, y, dx: e.deltaX * lines, dy: e.deltaY * lines, modifiers: modifiersOf(e) })
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [send])

  const mouse = (type: 'down' | 'up', e: MouseEvent) => {
    const button = BUTTONS[e.button]
    if (!button) return
    held.current = type === 'down' ? button : ''
    send({ type, ...at(e), button, clicks: e.detail || 1, modifiers: modifiersOf(e) })
  }
  const key = (type: 'keydown' | 'keyup', e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
    // The way out for the keyboard, as Tab goes to the page.
    if (e.key === 'Escape' && e.shiftKey) {
      e.preventDefault()
      if (type === 'keydown') document.getElementById('browser-hand-back')?.focus()
      return
    }
    const event = keyInput(type, {
      key: e.key,
      code: e.code,
      keyCode: e.keyCode,
      altKey: e.altKey,
      ctrlKey: e.ctrlKey,
      metaKey: e.metaKey,
      shiftKey: e.shiftKey,
      altGraph: e.getModifierState('AltGraph'),
    })
    if (!event) return
    e.preventDefault()
    send(event)
  }
  /** Text that came without keys: a phone's keyboard, an input method, or a paste. */
  const takeText = () => {
    const el = box.current
    if (!el?.value) return
    send({ type: 'text', text: el.value })
    el.value = ''
  }
  const drag = (e: TouchEvent) => {
    const finger = e.touches[0]
    if (!finger || !touch.current || !box.current) return
    const scale = (page.current.width || 1280) / Math.max(1, box.current.getBoundingClientRect().width)
    send({ type: 'wheel', ...at(finger), dx: (touch.current.x - finger.clientX) * scale, dy: (touch.current.y - finger.clientY) * scale })
    touch.current = { x: finger.clientX, y: finger.clientY }
  }

  return (
    <>
      <div className="flex min-h-0 flex-1 items-center justify-center">
        <div className="relative inline-flex max-h-full max-w-full rounded-lg ring-1 ring-line/70 focus-within:ring-2 focus-within:ring-primary">
          {view.frame ? (
            <img
              src={`data:image/jpeg;base64,${view.frame}`}
              alt=""
              draggable={false}
              className="max-h-[calc(100dvh-14rem)] w-auto max-w-full rounded-lg object-contain"
            />
          ) : (
            <div className="h-64 w-80" />
          )}
          {/* A text box over the picture, so that phone keyboards, input
              methods, and pasting work as in any other. */}
          <textarea
            ref={box}
            aria-label={t('browser.control', { page: view.title || view.url || '' })}
            aria-describedby="browser-control-hint"
            autoComplete="off"
            autoCorrect="off"
            autoCapitalize="off"
            spellCheck={false}
            className="absolute inset-0 h-full w-full touch-none resize-none overflow-hidden rounded-lg bg-transparent text-transparent caret-transparent opacity-0 focus:outline-none"
            onMouseDown={(e) => mouse('down', e)}
            onMouseUp={(e) => mouse('up', e)}
            onMouseMove={(e) => send({ type: 'move', ...at(e), modifiers: modifiersOf(e), ...(held.current ? { button: held.current } : {}) })}
            onContextMenu={(e) => e.preventDefault()}
            onTouchStart={(e) => {
              touch.current = e.touches.length === 1 ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null
            }}
            onTouchMove={drag}
            onKeyDown={(e) => key('keydown', e)}
            onKeyUp={(e) => key('keyup', e)}
            onInput={(e) => {
              if (!(e.nativeEvent as InputEvent).isComposing) takeText()
            }}
            onCompositionEnd={takeText}
          />
        </div>
      </div>
      <p id="browser-control-hint" className="text-xs text-ink-muted">
        {t('browser.controlHint')}
      </p>
    </>
  )
}
