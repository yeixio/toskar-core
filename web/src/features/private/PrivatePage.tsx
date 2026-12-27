import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/ui/LoadError'
import { RealmKicker } from '@/components/ui/Realm'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import type { PrivateItem } from '@/types/api'
import { DeleteDialog, ItemCard } from './ItemCard'
import { ItemDialog } from './ItemDialog'
import { PassphraseDialog, UnlockCard } from './Passphrase'
import { allTags, hasTag, matches } from './privateItems'
import { usePrivateItems, usePrivateStatus } from './usePrivate'

/**
 * A person's own notes, checklists, and tables (#453), encrypted on the
 * computer and readable by no one else on the same Toskar. With a passphrase they lock
 * by themselves, and the page then forgets what it showed.
 */
export function PrivatePage() {
  const { t } = useTranslation('private')
  const status = usePrivateStatus()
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
  const items = usePrivateItems(true)
  const [words, setWords] = useState('')
  const [only, setOnly] = useState('')
  const [editing, setEditing] = useState<PrivateItem | PrivateItem['kind'] | null>(null)
  const [setting, setSetting] = useState(false)
  // The items chosen to delete; null while not choosing.
  const [chosen, setChosen] = useState<string[] | null>(null)
  const [asking, setAsking] = useState(false)
  const lock = useMutation({
    mutationFn: () => api.lockPrivate(),
    onSuccess: (now) => queryClient.setQueryData(['private-status'], now),
  })
  const all = items.data ?? []
  const tags = allTags(all)
  // A tag whose last item lost it, or was deleted, filters nothing.
  const tag = tags.find((one) => one.toLocaleLowerCase() === only.toLocaleLowerCase())
  const shown = all.filter((item) => matches(item, words) && (!tag || hasTag(item, tag)))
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
            <button type="button" className="btn-secondary btn-sm" onClick={() => setEditing('table')}>
              {t('newTable')}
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
      {tags.length > 0 ? (
        <div role="group" aria-label={t('onlyTag')} className="flex flex-wrap items-center gap-2">
          <span aria-hidden="true" className="text-sm text-ink-muted">
            {t('onlyTag')}
          </span>
          {tags.map((one) => (
            <button
              key={one}
              type="button"
              dir="auto"
              className={[one === tag ? 'btn-primary' : 'btn-secondary', 'btn-sm max-w-full break-words'].join(' ')}
              aria-pressed={one === tag}
              onClick={() => setOnly(one === tag ? '' : one)}
            >
              {one}
            </button>
          ))}
        </div>
      ) : null}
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
        <DeleteDialog
          ids={chosen}
          onClose={() => setAsking(false)}
          onDeleted={() => {
            setAsking(false)
            setChosen(null)
          }}
        />
      ) : null}
    </>
  )
}
