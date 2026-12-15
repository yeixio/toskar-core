import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ReportDialog } from '@/components/ui/ReportProblem'
import { reportNote, type DraftReport } from './reportSpec'

/** ChatReport is a report the assistant drafted (#1429), to review and send. */
export function ChatReport({ report }: { report: DraftReport }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <div className="my-2 rounded-lg border border-line bg-canvas p-3 text-sm" data-testid="chat-report">
      <p className="label-caps text-ink-faint">{t('report.draftHeading')}</p>
      <p className="mt-1 font-medium text-ink">{report.problem}</p>
      {report.note ? <p className="mt-1 line-clamp-4 whitespace-pre-wrap text-ink-muted">{report.note}</p> : null}
      <div className="mt-2 flex flex-wrap items-center gap-3">
        <button type="button" className="btn-primary px-3 py-1.5 text-xs" onClick={() => setOpen(true)}>
          {t('report.draftReview')}
        </button>
        <span className="text-xs text-ink-faint">{t('report.draftNotSent')}</span>
      </div>
      {open ? <ReportDialog error="" initialNote={reportNote(report)} onClose={() => setOpen(false)} /> : null}
    </div>
  )
}
