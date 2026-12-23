import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import type { BrowserView } from '@/types/api'

const CLOSED: BrowserView = { open: false, version: 0, taken_over: false }

/** How long after a browser step begins its page may take to show. */
const OPENING_MS = 60_000

const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    if (signal.aborted) return resolve()
    const timer = setTimeout(resolve, ms)
    signal.addEventListener('abort', () => {
      clearTimeout(timer)
      resolve()
    })
  })

/**
 * What the chat's browser shows (#1370), followed while it's open. expect
 * says that Toskar began a step in the browser, so it may open now. Each
 * answer waits for a change, as a stream can't be read in every app.
 */
export function useBrowserView(conversationId: string | null) {
  const [view, setView] = useState<BrowserView>(CLOSED)
  const [round, setRound] = useState(0)
  const expected = useRef(0)
  const following = useRef(false)

  const expect = useCallback(() => {
    expected.current = Date.now() + OPENING_MS
    if (!following.current) setRound((n) => n + 1)
  }, [])

  useEffect(() => {
    setView(CLOSED)
  }, [conversationId])

  useEffect(() => {
    if (!conversationId) return
    const stop = new AbortController()
    following.current = true
    const follow = async () => {
      let after = 0
      let failures = 0
      while (!stop.signal.aborted) {
        let next: BrowserView
        try {
          next = (await api.browserView(conversationId, after, stop.signal)) ?? CLOSED
          failures = 0
        } catch {
          if (stop.signal.aborted) return
          failures += 1
          if (failures > 5) next = CLOSED
          else {
            await pause(1000 * failures, stop.signal)
            continue
          }
        }
        if (stop.signal.aborted) return
        if (!next.open) {
          setView(CLOSED)
          after = 0
          if (Date.now() > expected.current) break
          await pause(700, stop.signal)
          continue
        }
        // A picture comes only when it's new; the last one stays.
        setView((current) => ({ ...next, frame: next.frame || current.frame }))
        if (next.version === after) await pause(200, stop.signal)
        after = next.version
      }
      if (!stop.signal.aborted) following.current = false
    }
    void follow()
    return () => {
      following.current = false
      stop.abort()
    }
  }, [conversationId, round])

  return { view, setView, expect }
}
