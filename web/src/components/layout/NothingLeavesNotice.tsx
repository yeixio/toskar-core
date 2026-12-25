import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { useRole } from '@/lib/role'
import { api } from '@/lib/api'

/** Says on every page, to everyone, that nothing leaves this computer now (#232). */
export function NothingLeavesNotice() {
  const { t } = useTranslation()
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.getSettings(), retry: false, staleTime: 30_000 })
  const { atLeast } = useRole()
  if (!settings.data?.nothing_leaves) return null
  return (
    <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line/60 bg-surface px-page-x py-1.5 text-xs text-ink">
      <svg viewBox="0 0 20 20" className="h-4 w-4 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <rect x="4" y="9" width="12" height="8" rx="1.5" />
        <path d="M6.5 9V6.5a3.5 3.5 0 0 1 7 0V9" />
      </svg>
      <span>{t('nothingLeavesNotice.on')}</span>
      {atLeast('admin') ? (
        <Link to="/settings/privacy" className="text-primary underline-offset-2 hover:underline">
          {t('nothingLeavesNotice.open')}
        </Link>
      ) : null}
    </div>
  )
}
