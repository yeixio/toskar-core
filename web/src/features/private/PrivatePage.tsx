import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/ui/LoadError'
import { RealmKicker } from '@/components/ui/Realm'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'
import { ChatMarkdown } from '@/features/chat/ChatMarkdown'
import { api } from '@/lib/api'
import { formatRelativeTime } from '@/i18n/format'
import type { PrivateItem, PrivateItemInput } from '@/types/api'
import { Dialog } from './Dialog'
import { ItemDialog } from './ItemDialog'
import { PassphraseDialog, UnlockCard } from './Passphrase'
import { matches, toInput } from './privateItems'

/**
 * A person's own notes and checklists (#453), encrypted on the computer and
 * readable by no one else on the same Toskar. With a passphrase they lock
 * by themselves, and the page then forgets what it showed.
 */
export function PrivatePage() {
  const { t } = useTranslation('private')
  // Asking whether they're locked doesn't keep them unlocked.
  const status = useQuery({ queryKey: ['private-status'], queryFn: () => api.getPrivateStatus(), refetchInterval: 30_000 })
  return (
    <div className="page-fill gap-5 overflow-y-auto p-4 sm:p-6">
      <div className="min-w-0 max-w-2xl">
        <RealmKicker path="/chat" />
        <h1 className="page-title">{t('title')}</h1>
        <p className="page-subtitle mt-1">{t('description')}</p>
      </div>
      {status.isLoading ? <Skeleton label={t('loading')} shape="cards" /> : null}
      {status.isError && !status.data ? (
        <LoadError error={status.error} onRetry={() => void status.refetch()} retrying={status.isFetching} />
      ) : null}
      {status.data?.locked ? <UnlockCard /> : null}
      {status.data && !status.data.locked ? <Items passphrase={status.data.passphrase} /> : null}
    </div>
  )
}

function Items({ passphrase }: { passphrase: boolean }) {
  const { t } = useTranslation('private')
  const queryClient = useQueryClient()
  // gcTime 0: once the items lock, or the page closes, nothing keeps them.
  const items = useQuery({
    queryKey: ['private-items'],
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      try {
        return await api.listPrivateItems()
      } catch (error) {
        if ((error as { code?: string }).code === 'PRIVATE_LOCKED') void queryClient.invalidateQueries({ queryKey: ['private-status'] })
        throw error
      }
    },
  })
  const [words, setWords] = useState('')
  const [editing, setEditing] = useState<PrivateItem | PrivateItem['kind'] | null>(null)
  const [setting, setSetting] = useState(false)
  // The items chosen to delete; null while not choosing.
  const [chosen, setChosen] = useState<string[] | null>(null)
  const [asking, setAsking] = useState(false)
  const lock = useMutation({
    mutationFn: () => api.lockPrivate(),
    onSuccess: (now) => queryClient.setQueryData(['private-status'], now),
  })
  const remove = useMutation({
    mutationFn: (ids: string[]) => api.deletePrivateItems(ids),
    onSuccess: () => {
      setAsking(false)
      setChosen(null)
      return queryClient.invalidateQueries({ queryKey: ['private-items'] })
    },
  })
  const all = items.data ?? []
  const shown = all.filter((item) => matches(item, words))
  const toggle = (id: string) => setChosen((ids) => (ids?.includes(id) ? ids.filter((i) => i !== id) : [...(ids ?? []), id]))

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {chosen ? (
          <>
            <p className="me-auto text-sm text-ink" aria-live="polite">
              {t('chosen', { count: chosen.length })}
            </p>
            <button type="button" className="btn-secondary btn-sm" onClick={() => setChosen(shown.map((i) => i.id))}>
              {t('chooseAll')}
            </button>
            <button type="button" className="btn-danger btn-sm" disabled={chosen.length === 0} onClick={() => setAsking(true)}>
              {t('delete')}
            </button>
            <button type="button" className="btn-secondary btn-sm" onClick={() => setChosen(null)}>
              {t('cancel')}
            </button>
          </>
        ) : (
          <>
            <button type="button" className="btn-primary btn-sm" onClick={() => setEditing('note')}>
              {t('newNote')}
            </button>
            <button type="button" className="btn-secondary btn-sm" onClick={() => setEditing('checklist')}>
              {t('newChecklist')}
            </button>
            {all.length > 0 ? (
              <>
                <input
                  type="search"
                  className="field min-w-[10rem] max-w-xs flex-1 !py-1.5"
                  value={words}
                  placeholder={t('search')}
                  aria-label={t('search')}
                  onChange={(event) => setWords(event.target.value)}
                />
                <button type="button" className="btn-secondary btn-sm" onClick={() => setChosen([])}>
                  {t('choose')}
                </button>
              </>
            ) : null}
            <span className="ms-auto flex flex-wrap gap-2">
              <button type="button" className="btn-secondary btn-sm" onClick={() => setSetting(true)}>
                {passphrase ? t('passphrase.change') : t('passphrase.add')}
              </button>
              {passphrase ? (
                <button type="button" className="btn-secondary btn-sm" disabled={lock.isPending} onClick={() => lock.mutate()}>
                  {t('lockNow')}
                </button>
              ) : null}
            </span>
          </>
        )}
      </div>
      {lock.error ? <ShownError {...shownError(lock.error)} role="alert" /> : null}
      {items.isLoading ? <Skeleton label={t('loading')} shape="cards" /> : null}
      {items.isError && !items.data ? (
        <LoadError error={items.error} onRetry={() => void items.refetch()} retrying={items.isFetching} />
      ) : null}
      {items.data && all.length === 0 ? <p className="max-w-2xl text-sm text-ink-muted">{t('none')}</p> : null}
      {all.length > 0 && shown.length === 0 ? <p className="text-sm text-ink-muted">{t('noMatch')}</p> : null}
      <ul className="grid items-start gap-4 md:grid-cols-2 xl:grid-cols-3">
        {shown.map((item) => (
          <ItemCard
            key={item.id}
            item={item}
            chosen={chosen ? chosen.includes(item.id) : undefined}
            onChoose={() => toggle(item.id)}
            onEdit={() => setEditing(item)}
          />
        ))}
      </ul>
      {editing ? <ItemDialog item={editing} onClose={() => setEditing(null)} /> : null}
      {setting ? <PassphraseDialog has={passphrase} onClose={() => setSetting(false)} /> : null}
      {asking && chosen ? (
        <Dialog title={t('deleteAsk', { count: chosen.length })} onClose={() => setAsking(false)}>
          <p className="text-sm text-ink-muted">{t('deleteForGood')}</p>
          {remove.error ? <ShownError {...shownError(remove.error)} role="alert" /> : null}
          <div className="flex flex-wrap justify-end gap-2">
            <button type="button" className="btn-secondary" data-autofocus onClick={() => setAsking(false)}>
              {t('cancel')}
            </button>
            <button type="button" className="btn-danger" disabled={remove.isPending} onClick={() => remove.mutate(chosen)}>
              {t('delete')}
            </button>
          </div>
        </Dialog>
      ) : null}
    </>
  )
}

/** One item, readable in place. A checklist is checked off here, without opening it. */
function ItemCard({ item, chosen, onChoose, onEdit }: { item: PrivateItem; chosen?: boolean; onChoose: () => void; onEdit: () => void }) {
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
      {save.error ? <ShownError {...shownError(save.error)} role="alert" /> : null}
      <p className="text-xs text-ink-muted">{t('changed', { when: formatRelativeTime(item.updated_at) })}</p>
    </li>
  )
}
