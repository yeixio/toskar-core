import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ShownError, shownError } from '@/components/ui/ShownError'
import type { PrivateItem } from '@/types/api'
import { DeleteDialog, ItemCard } from './ItemCard'
import { ItemDialog } from './ItemDialog'
import { usePrivateItems, usePrivateStatus } from './usePrivate'

/**
 * The private items an answer is about (#453). The chat keeps only which
 * they were, so what they say is read here, as they are now, and only while
 * they're unlocked.
 */
export function PrivateAnswer({ ids, askDelete }: { ids: string[]; askDelete?: boolean }) {
  const { t } = useTranslation('private')
  const queryClient = useQueryClient()
  const status = usePrivateStatus()
  const locked = status.data?.locked
  const items = usePrivateItems(locked === false)
  const [editing, setEditing] = useState<PrivateItem | null>(null)
  const [deleting, setDeleting] = useState<string | null>(null)
  // An answer just given may have changed what an earlier one shows.
  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: ['private-items'] })
  }, [queryClient])

  if (locked) {
    return (
      <p className="mt-2 text-sm text-ink-muted">
        {t('locked.title')}{' '}
        <Link to="/private" className="text-primary underline-offset-2 hover:underline">
          {t('open')}
        </Link>
      </p>
    )
  }
  const error = status.error ?? items.error
  if (error) return <ShownError {...shownError(error)} />
  if (!items.data) return null
  const shown = ids.flatMap((id) => items.data.find((item) => item.id === id) ?? [])
  if (shown.length === 0) return <p className="mt-2 text-sm text-ink-muted">{t('gone')}</p>
  return (
    <>
      <ul className="mt-2 grid max-w-xl gap-3">
        {shown.map((item) => (
          <ItemCard key={item.id} item={item} onEdit={() => setEditing(item)} onDelete={askDelete ? () => setDeleting(item.id) : undefined} />
        ))}
      </ul>
      {editing ? <ItemDialog item={editing} onClose={() => setEditing(null)} /> : null}
      {deleting ? <DeleteDialog ids={[deleting]} onClose={() => setDeleting(null)} onDeleted={() => setDeleting(null)} /> : null}
    </>
  )
}
