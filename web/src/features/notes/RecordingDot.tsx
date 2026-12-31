import { useTranslation } from 'react-i18next'
import { useRecorder } from './recorder'

/** Shows, on every page, that a note is being recorded. */
export function RecordingDot() {
  const { t } = useTranslation('notes')
  const { phase } = useRecorder()
  if (phase !== 'recording') return null
  return (
    <span className="ms-auto h-2 w-2 shrink-0 rounded-full bg-danger">
      <span className="sr-only">{t('recording')}</span>
    </span>
  )
}
