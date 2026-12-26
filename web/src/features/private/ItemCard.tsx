import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { ChatMarkdown } from '@/features/chat/ChatMarkdown'
import { formatRelativeTime } from '@/i18n/format'
import { api } from '@/lib/api'
import type { PrivateItem, PrivateItemInput } from '@/types/api'
import { Dialog } from './Dialog'
import { toInput } from './privateItems'

/** Asks before deleting private items for good. */
export function DeleteDialog({ ids, onClose, onDeleted }: { ids: string[]; onClose: () => void; onDeleted: () => void }) {
  const { t } = useTranslation('private')
  const queryClient = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.deletePrivateItems(ids),
    onSuccess: () => {
      onDeleted()
      return queryClient.invalidateQueries({ queryKey: ['private-items'] })
    },
  })
  return (
    <Dialog title={t('deleteAsk', { count: ids.length })} onClose={onClose}>
      <p className="text-sm text-ink-muted">{t('deleteForGood')}</p>
      {remove.error ? <ShownError {...shownError(remove.error)} role="alert" /> : null}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" className="btn-secondary" data-autofocus onClick={onClose}>
          {t('cancel')}
        </button>
        <button type="button" className="btn-danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
          {t('delete')}
        </button>
      </div>
    </Dialog>
  )
}

/** One item, readable in place. A checklist is checked off here, without opening it. */
export function ItemCard({
  item,
  chosen,
  onChoose,
  onEdit,
  onDelete,
}: {
  item: PrivateItem
  chosen?: boolean
  onChoose?: () => void
  onEdit: () => void
  /** Shows a Delete button too; the caller asks first. */
  onDelete?: () => void
}) {
  const { t } = useTranslation('private')
  const queryClient = useQueryClient()
  const name = item.title || t('untitled')
  const save = useMutation({
    mutationFn: (input: PrivateItemInput) => api.updatePrivateItem(item.id, input),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['private-items'] }),
  })
  // Two quick taps would each send the list as it was before the other.
  const busy = save.isPending || chosen !== undefined
  return (
    <li className={['card space-y-3', chosen ? 'ring-2 ring-primary' : ''].join(' ')}>
      <div className="flex items-start gap-2">
        {chosen !== undefined ? (
          <input type="checkbox" className="mt-1.5" checked={chosen} aria-label={t('chooseItem', { item: name })} onChange={onChoose} />
        ) : null}
        <h2 dir="auto" className="min-w-0 flex-1 break-words font-display text-base font-semibold text-ink">
          {name}
        </h2>
        {chosen === undefined ? (
          <>
            <button
              type="button"
              className="btn-secondary btn-sm shrink-0"
              aria-pressed={item.pinned}
              aria-label={item.pinned ? `${t('pinned')}: ${name}` : t('pinItem', { item: name })}
              disabled={busy}
              onClick={() => save.mutate({ ...toInput(item), pinned: !item.pinned })}
            >
              {item.pinned ? t('pinned') : t('pin')}
            </button>
            <button type="button" className="btn-secondary btn-sm shrink-0" aria-label={t('editItem', { item: name })} onClick={onEdit}>
              {t('edit')}
            </button>
            {onDelete ? (
              <button type="button" className="btn-danger btn-sm shrink-0" onClick={onDelete}>
                {t('delete')}
              </button>
            ) : null}
          </>
        ) : null}
      </div>
      {item.text ? (
        <div dir="auto" className="max-h-60 overflow-y-auto break-words text-sm text-ink">
          <ChatMarkdown text={item.text} pictures={false} />
        </div>
      ) : null}
      {item.entries.length > 0 ? (
        <ul className="max-h-72 space-y-1 overflow-y-auto">
          {item.entries.map((entry, at) => (
            <li key={at}>
              <label className="flex cursor-pointer items-start gap-3 py-0.5">
                <input
                  type="checkbox"
                  className="mt-1"
                  checked={entry.done}
                  disabled={busy}
                  onChange={() =>
                    save.mutate({ ...toInput(item), entries: item.entries.map((e, i) => (i === at ? { ...e, done: !e.done } : e)) })
                  }
                />
                <span dir="auto" className={['min-w-0 break-words text-[15px]', entry.done ? 'text-ink-muted line-through' : 'text-ink'].join(' ')}>
                  {entry.text}
                </span>
              </label>
            </li>
          ))}
        </ul>
      ) : null}
      {item.rows?.length ? (
        <div className="max-h-72 overflow-auto" tabIndex={0} role="region" aria-label={name}>
          <table className="w-full border-collapse text-sm text-ink">
            <thead>
              <tr>
                {item.rows[0].map((cell, column) => (
                  <th key={column} scope="col" dir="auto" className="border-b border-line px-2 py-1 text-start font-medium">
                    {cell}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {item.rows.slice(1).map((row, at) => (
                <tr key={at}>
                  {row.map((cell, column) => (
                    <td key={column} dir="auto" className="border-b border-line/60 px-2 py-1 align-top">
                      {cell}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
      {item.tags.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5" aria-label={t('fields.tags')}>
          {item.tags.map((tag) => (
            <li key={tag} dir="auto" className="max-w-full break-words rounded-full border border-line px-2 py-0.5 text-xs text-ink-muted">
              {tag}
            </li>
          ))}
        </ul>
      ) : null}
      {save.error ? <ShownError {...shownError(save.error)} role="alert" /> : null}
      <p className="text-xs text-ink-muted">{t('changed', { when: formatRelativeTime(item.updated_at) })}</p>
    </li>
  )
}
