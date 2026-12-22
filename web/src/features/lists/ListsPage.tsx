import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/ui/LoadError'
import { RealmKicker } from '@/components/ui/Realm'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { useDialog } from '@/lib/useDialog'
import type { SharedList, SharedListItem } from '@/types/api'

/**
 * The lists every Member shares, such as the shopping list (#1364). They are
 * mostly changed by asking in a chat; this page shows them all, and puts
 * back what was checked off.
 */
export function ListsPage() {
  const { t } = useTranslation('lists')
  // Someone else may be adding to one right now.
  const lists = useQuery({ queryKey: ['lists'], queryFn: () => api.listSharedLists(), refetchInterval: 10_000 })
  return (
    <div className="page-fill gap-5 overflow-y-auto p-4 sm:p-6">
      <div className="min-w-0 max-w-2xl">
        <RealmKicker path="/chat" />
        <h1 className="page-title">{t('title')}</h1>
        <p className="page-subtitle mt-1">{t('description')}</p>
        <p className="mt-2 text-sm text-ink-muted">{t('tip')}</p>
      </div>
      {lists.isLoading ? <Skeleton label={t('loading')} /> : null}
      {lists.isError && !lists.data ? (
        <LoadError error={lists.error} onRetry={() => void lists.refetch()} retrying={lists.isFetching} />
      ) : null}
      {lists.data ? (
        <>
          <div className="grid items-start gap-5 lg:grid-cols-2">
            {lists.data.map((list) => (
              <ListCard key={list.id} list={list} />
            ))}
          </div>
          <NewList />
        </>
      ) : null}
    </div>
  )
}

function useRefreshLists() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: ['lists'] })
}

function ListCard({ list }: { list: SharedList }) {
  const { t } = useTranslation('lists')
  const refresh = useRefreshLists()
  const [text, setText] = useState('')
  const [asking, setAsking] = useState(false)
  const name = list.shopping ? t('shopping') : list.name
  const add = useMutation({
    mutationFn: () => api.addToSharedList(list.id, text.trim()),
    onSuccess: () => {
      setText('')
      return refresh()
    },
  })
  const removeDone = useMutation({ mutationFn: () => api.removeDoneFromSharedList(list.id), onSettled: refresh })
  const todo = list.items.filter((i) => !i.done)
  const done = list.items.filter((i) => i.done)
  const error = add.error ?? removeDone.error
  return (
    <section className="card space-y-3" aria-labelledby={`list-${list.id}`}>
      <div className="flex items-center justify-between gap-2">
        <h2 id={`list-${list.id}`} dir="auto" className="min-w-0 truncate font-display text-base font-semibold text-ink">
          {name}
        </h2>
        {list.can_delete ? (
          <button type="button" className="btn-secondary btn-sm shrink-0" onClick={() => setAsking(true)}>
            {t('delete')}
          </button>
        ) : null}
      </div>
      <form
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          if (text.trim()) add.mutate()
        }}
      >
        <input
          className="field min-w-0 flex-1"
          value={text}
          maxLength={200}
          placeholder={list.shopping ? t('placeholder') : undefined}
          aria-label={t('addTo', { list: name })}
          onChange={(event) => setText(event.target.value)}
        />
        <button type="submit" className="btn-primary shrink-0" disabled={!text.trim() || add.isPending}>
          {t('add')}
        </button>
      </form>
      {error ? <ShownError {...shownError(error)} role="alert" className="text-sm text-danger" /> : null}
      {todo.length > 0 ? (
        <ul className="space-y-1">
          {todo.map((item) => (
            <ListItem key={item.id} listId={list.id} item={item} />
          ))}
        </ul>
      ) : (
        <p className="text-sm text-ink-muted">{t('empty')}</p>
      )}
      {done.length > 0 ? (
        <div className="space-y-1 border-t border-line pt-3">
          <div className="flex items-center justify-between gap-2">
            <h3 className="label-caps">{t('doneHeading')}</h3>
            <button
              type="button"
              className="text-xs font-medium text-primary-active hover:underline"
              disabled={removeDone.isPending}
              onClick={() => removeDone.mutate()}
            >
              {t('removeDone')}
            </button>
          </div>
          <ul className="space-y-1">
            {done.map((item) => (
              <ListItem key={item.id} listId={list.id} item={item} />
            ))}
          </ul>
        </div>
      ) : null}
      {asking ? <DeleteListDialog list={list} onClose={() => setAsking(false)} /> : null}
    </section>
  )
}

function DeleteListDialog({ list, onClose }: { list: SharedList; onClose: () => void }) {
  const { t } = useTranslation('lists')
  const refresh = useRefreshLists()
  const ref = useDialog(true, onClose)
  const remove = useMutation({
    mutationFn: () => api.deleteSharedList(list.id),
    onSuccess: () => {
      onClose()
      return refresh()
    },
  })
  return (
    <div
      ref={ref}
      className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center"
      role="dialog"
      aria-modal="true"
      aria-labelledby="delete-list-title"
    >
      <div className="card w-full max-w-sm space-y-4 shadow-panel">
        <h2 id="delete-list-title" className="break-words font-display text-lg font-semibold text-ink">
          {t('deleteAsk', { list: list.name })}
        </h2>
        {remove.error ? <ShownError {...shownError(remove.error)} role="alert" className="text-sm text-danger" /> : null}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" className="btn-secondary" data-autofocus onClick={onClose}>
            {t('cancel')}
          </button>
          <button type="button" className="btn-danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
            {t('delete')}
          </button>
        </div>
      </div>
    </div>
  )
}

function ListItem({ listId, item }: { listId: string; item: SharedListItem }) {
  const { t } = useTranslation('lists')
  const refresh = useRefreshLists()
  const [draft, setDraft] = useState<string | null>(null)
  const update = useMutation({
    mutationFn: (patch: { text?: string; done?: boolean }) => api.updateSharedListItem(listId, item.id, patch),
    onSuccess: () => setDraft(null),
    onSettled: refresh,
  })
  const remove = useMutation({ mutationFn: () => api.removeFromSharedList(listId, item.id), onSettled: refresh })
  const error = update.error ?? remove.error
  const who = item.done ? item.done_by && t('doneBy', { name: item.done_by }) : item.added_by && t('addedBy', { name: item.added_by })
  return (
    <li className="py-1">
      {draft !== null ? (
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (draft.trim()) update.mutate({ text: draft.trim() })
          }}
        >
          <input
            className="field min-w-[10rem] flex-1"
            value={draft}
            maxLength={200}
            autoFocus
            aria-label={t('editItem', { item: item.text })}
            onChange={(event) => setDraft(event.target.value)}
          />
          <button type="submit" className="btn-primary btn-sm" disabled={!draft.trim() || update.isPending}>
            {t('save')}
          </button>
          <button type="button" className="btn-secondary btn-sm" onClick={() => setDraft(null)}>
            {t('cancel')}
          </button>
        </form>
      ) : (
        <div className="flex items-start gap-3">
          <label className="flex min-w-0 flex-1 cursor-pointer items-start gap-3">
            <input
              type="checkbox"
              className="mt-1"
              checked={item.done}
              disabled={update.isPending}
              onChange={() => update.mutate({ done: !item.done })}
            />
            <span className="min-w-0">
              <span dir="auto" className={['block break-words text-[15px]', item.done ? 'text-ink-muted line-through' : 'text-ink'].join(' ')}>
                {item.text}
              </span>
              {who ? <span className="block text-xs text-ink-faint">{who}</span> : null}
            </span>
          </label>
          {item.done ? null : (
            <button
              type="button"
              className="btn-secondary btn-sm shrink-0"
              aria-label={t('editItem', { item: item.text })}
              onClick={() => setDraft(item.text)}
            >
              {t('edit')}
            </button>
          )}
          <button
            type="button"
            className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-ink-muted hover:bg-raised hover:text-ink"
            title={t('remove', { item: item.text })}
            aria-label={t('remove', { item: item.text })}
            disabled={remove.isPending}
            onClick={() => remove.mutate()}
          >
            <svg viewBox="0 0 16 16" className="h-3.5 w-3.5" fill="none" stroke="currentColor" strokeWidth={1.6} strokeLinecap="round" aria-hidden>
              <path d="m4 4 8 8M12 4l-8 8" />
            </svg>
          </button>
        </div>
      )}
      {error ? <ShownError {...shownError(error)} role="alert" className="text-sm text-danger" /> : null}
    </li>
  )
}

function NewList() {
  const { t } = useTranslation('lists')
  const refresh = useRefreshLists()
  const [name, setName] = useState('')
  const create = useMutation({
    mutationFn: () => api.createSharedList(name.trim()),
    onSuccess: () => {
      setName('')
      return refresh()
    },
  })
  return (
    <form
      className="card flex max-w-2xl flex-wrap items-end gap-2"
      onSubmit={(event) => {
        event.preventDefault()
        if (name.trim()) create.mutate()
      }}
    >
      <label className="min-w-[12rem] flex-1 space-y-1">
        <span className="text-sm text-ink">{t('newList')}</span>
        <input
          className="field w-full"
          value={name}
          maxLength={60}
          placeholder={t('newListPlaceholder')}
          onChange={(event) => setName(event.target.value)}
        />
      </label>
      <button type="submit" className="btn-secondary" disabled={!name.trim() || create.isPending}>
        {t('create')}
      </button>
      {create.error ? <ShownError {...shownError(create.error)} role="alert" className="w-full text-sm text-danger" /> : null}
    </form>
  )
}
