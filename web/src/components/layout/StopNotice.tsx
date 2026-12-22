import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ReportDialog } from '@/components/ui/ReportProblem'
import { formatRelativeTime } from '@/i18n/format'
import { api } from '@/lib/api'

/**
 * Says that Toskar stopped without being asked to before this start, and
 * offers to report it with the log from then (#1661). Only an Admin's
 * request is answered. It stays until it's reported or dismissed, and
 * nothing is sent until the person presses Send.
 */
export function StopNotice() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const key = ['diagnostics', 'last-stop']
  const { data } = useQuery({ queryKey: key, queryFn: () => api.getLastStop(), retry: false, staleTime: 5 * 60_000 })
  const dismiss = useMutation({
    mutationFn: () => api.dismissLastStop(),
    onSuccess: () => queryClient.setQueryData(key, {}),
  })
  const [sent, setSent] = useState(false)
  const stop = data?.stop
  if (!stop) return null
  return (
    <>
      <div role="status" className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-warning/40 bg-warning/10 px-page-x py-2 text-sm text-ink">
        <p className="min-w-0 flex-1">{t('stopNotice.body', { when: formatRelativeTime(stop.at) })}</p>
        <div className="flex items-center gap-2">
          <button
            type="button"
            className="rounded-lg bg-primary px-3 py-1.5 text-sm font-medium text-primary-fg hover:bg-primary-hover"
            onClick={() => setOpen(true)}
          >
            {t('report.open')}
          </button>
          <button
            type="button"
            className="rounded-lg px-3 py-1.5 text-sm text-ink hover:bg-raised/60 disabled:opacity-60"
            disabled={dismiss.isPending}
            onClick={() => dismiss.mutate()}
          >
            {t('stopNotice.dismiss')}
          </button>
        </div>
      </div>
      {open ? (
        <ReportDialog
          // In English, for the people who read it.
          error={`Toskar stopped unexpectedly${stop.reason ? `: ${stop.reason}` : ''}`}
          code="UNEXPECTED_STOP"
          lastStop
          onSent={() => setSent(true)}
          onClose={() => {
            setOpen(false)
            // Its thanks stay up until the person closes them.
            if (sent) dismiss.mutate()
          }}
        />
      ) : null}
    </>
  )
}
