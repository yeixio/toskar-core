import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { api } from '@/lib/api'
import { useDialog } from '@/lib/useDialog'

/**
 * Choose a folder on the computer Toskar runs on (#1581), by opening
 * folders instead of typing a path. The folders come from Toskar, so this
 * works the same in a browser on another computer as in the app.
 */
export function FolderPicker({ start, onChoose, onClose }: { start?: string; onChoose: (path: string) => void; onClose: () => void }) {
  const { t } = useTranslation('common')
  const ref = useDialog(true, onClose)
  const [path, setPath] = useState(start ?? '')
  const list = useQuery({ queryKey: ['folders', path], queryFn: () => api.listFolders(path), retry: false })
  const data = list.data
  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center" role="presentation" onClick={onClose}>
      <div
        ref={ref}
        className="card flex max-h-[80vh] w-full max-w-lg flex-col gap-3 shadow-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="folder-picker-title"
        onClick={(event) => event.stopPropagation()}
      >
        <h2 id="folder-picker-title" className="font-display text-lg font-semibold">
          {t('folderPicker.title')}
        </h2>
        <p className="break-all font-mono text-xs text-ink-muted" dir="ltr">
          {data?.path ?? path}
        </p>
        <div className="flex gap-2">
          <button type="button" className="btn-secondary btn-sm" disabled={!data?.parent} onClick={() => data?.parent && setPath(data.parent)}>
            {t('folderPicker.up')}
          </button>
          <button
            type="button"
            className="btn-secondary btn-sm"
            disabled={!data?.home || data.home === data.path}
            onClick={() => data?.home && setPath(data.home)}
          >
            {t('folderPicker.home')}
          </button>
        </div>
        {list.error ? (
          <>
            <ShownError {...shownError(list.error)} className="text-xs text-danger" />
            {path && (
              <button type="button" className="btn-secondary btn-sm self-start" onClick={() => setPath('')}>
                {t('folderPicker.home')}
              </button>
            )}
          </>
        ) : null}
        <ul className="min-h-24 flex-1 overflow-y-auto rounded-lg border border-line/60" aria-label={t('folderPicker.folders')}>
          {data?.folders.map((f) => (
            <li key={f.path}>
              <button type="button" className="block w-full px-3 py-1.5 text-start text-sm hover:bg-raised" dir="auto" onClick={() => setPath(f.path)}>
                {f.name}
              </button>
            </li>
          ))}
          {data && data.folders.length === 0 ? <li className="px-3 py-1.5 text-xs text-ink-faint">{t('folderPicker.empty')}</li> : null}
          {data?.more ? <li className="px-3 py-1.5 text-xs text-ink-faint">{t('folderPicker.more')}</li> : null}
        </ul>
        <div className="flex justify-end gap-2">
          <button type="button" className="btn-secondary btn-sm" onClick={onClose}>
            {t('folderPicker.cancel')}
          </button>
          <button
            type="button"
            className="btn-primary btn-sm"
            disabled={!data}
            onClick={() => {
              if (data) onChoose(data.path)
            }}
          >
            {t('folderPicker.use')}
          </button>
        </div>
      </div>
    </div>
  )
}
