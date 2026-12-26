import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api } from '@/lib/api'

/** When any of this browser's tabs was last used, so one in use keeps the others signed in. */
const KEY = 'toskar-last-used'
/** Sent when a person does something no key or pointer shows, such as talking. */
export const USED_EVENT = 'toskar:used'
const USES = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchstart', USED_EVENT]
const CHECK_MS = 5_000

/**
 * Signs a browser out that nobody used for as long as Settings says (#232).
 * The service does it too, for a closed page; an open one keeps asking for
 * things by itself, so only the page can tell that nobody is there.
 */
export function IdleSignOut() {
  const me = useQuery({ queryKey: ['me'], queryFn: () => api.getMe(), staleTime: 60_000, retry: false })
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings(), retry: false, staleTime: 30_000 })
  const minutes = me.data?.via === 'session' ? (settings.data?.sign_out_minutes ?? 0) : 0
  useEffect(() => {
    if (minutes <= 0) return
    // Kept here too, for a browser that keeps nothing.
    let last = Date.now()
    let leaving = false
    const write = () => {
      last = Date.now()
      try {
        localStorage.setItem(KEY, String(last))
      } catch {
        // This tab alone counts then.
      }
    }
    const read = () => {
      try {
        return Math.max(last, Number(localStorage.getItem(KEY)) || 0)
      } catch {
        return last
      }
    }
    const check = () => {
      if (leaving || Date.now() - read() < minutes * 60_000) return
      leaving = true
      void api
        .signOut(true)
        .catch(() => undefined)
        .finally(() => window.location.reload())
    }
    const used = () => {
      // Waking a computer that slept past the limit isn't use of it.
      check()
      if (!leaving && Date.now() - last > 1_000) write()
    }
    write()
    const timer = window.setInterval(check, CHECK_MS)
    for (const e of USES) window.addEventListener(e, used, { passive: true, capture: true })
    return () => {
      window.clearInterval(timer)
      for (const e of USES) window.removeEventListener(e, used, { capture: true })
    }
  }, [minutes])
  return null
}
