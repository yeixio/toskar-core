import { useEffect, useState } from 'react'
import { Outlet, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { PageErrorBoundary } from '@/components/layout/PageErrorBoundary'
import { Sidebar } from '@/components/layout/Sidebar'
import { YggdrasilMark } from '@/components/ui/YggdrasilMark'
import { useDialog } from '@/lib/useDialog'
import { ProBanner } from '@/components/layout/ProBanner'
import { IdleSignOut } from '@/components/layout/IdleSignOut'
import { NothingLeavesNotice } from '@/components/layout/NothingLeavesNotice'
import { StopNotice } from '@/components/layout/StopNotice'

// Each page's name in the window title: common:nav.<key>, and for a page of
// Settings, its category (settings:sections.<key>).
const pageTitles: Record<string, string> = {
  '/home': 'nav.home',
  '/dashboard': 'nav.dashboard',
  '/chat': 'nav.chat',
  '/automations': 'nav.automations',
  '/models': 'nav.models',
  '/models/train': 'nav.train',
  '/knowledge': 'nav.knowledge',
  '/notes': 'nav.notes',
  '/news': 'nav.news',
  '/profiles': 'nav.profiles',
  '/settings': 'nav.settings',
}

function pageTitle(pathname: string): string | undefined {
  const settingsPage = /^\/settings\/([a-z-]+)$/.exec(pathname)
  if (settingsPage) return `settings:sections.${settingsPage[1]}`
  if (pathname.startsWith('/notes/')) return pageTitles['/notes']
  return pageTitles[pathname]
}

/**
 * App chrome: sidebar + main page region.
 * Overflow is owned here — pages scroll inside `.page-scroll`, not the OS window.
 * Below md the sidebar is a drawer opened from a top bar (see .app-sidebar).
 */
export function AppLayout() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const titleKey = pageTitle(pathname)
  const [menuOpen, setMenuOpen] = useState(false)
  // The open drawer is modal: focus starts on the current page's link and
  // stays in the drawer, Escape closes it, and focus returns to the button.
  const drawerRef = useDialog<HTMLDivElement>(menuOpen, () => setMenuOpen(false), {
    initialFocus: 'nav a[aria-current="page"]',
  })

  // Each page names itself in the window title, for history, tabs, and screen readers.
  useEffect(() => {
    document.title = titleKey ? `${t(titleKey)} · Toskar` : 'Toskar'
  }, [titleKey, t])

  // Choosing a page closes the drawer.
  useEffect(() => setMenuOpen(false), [pathname])

  return (
    <div className="app-shell">
      {/* First on the page, so keyboard users can go past the sidebar (#1271). */}
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus:z-50 focus:rounded-lg focus:bg-surface focus:px-3 focus:py-2 focus:text-sm focus:text-ink focus:shadow-panel"
      >
        {t('nav.skip')}
      </a>
      <Sidebar ref={drawerRef} open={menuOpen} />
      {menuOpen ? (
        <div className="fixed inset-0 z-30 scrim md:hidden" aria-hidden onClick={() => setMenuOpen(false)} />
      ) : null}
      <main id="main-content" tabIndex={-1} inert={menuOpen} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        <div className="flex items-center gap-2 border-b border-line/60 bg-sidebar px-2 py-1.5 md:hidden">
          <button
            type="button"
            className="inline-flex h-11 w-11 items-center justify-center rounded-lg text-ink hover:bg-raised/60"
            aria-label={t('nav.open')}
            aria-controls="app-sidebar"
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((open) => !open)}
          >
            <svg viewBox="0 0 20 20" className="h-5 w-5" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden>
              <path d="M3 5h14M3 10h14M3 15h14" />
            </svg>
          </button>
          <YggdrasilMark size={24} />
          <span className="truncate font-display text-base font-semibold text-ink">{titleKey ? t(titleKey) : 'Toskar'}</span>
        </div>
        <ProBanner />
        <StopNotice />
        <NothingLeavesNotice />
        <IdleSignOut />
        <div className="page-scroll px-page-x py-5 sm:py-6">
          <PageErrorBoundary key={pathname}>
            <Outlet />
          </PageErrorBoundary>
        </div>
      </main>
    </div>
  )
}
