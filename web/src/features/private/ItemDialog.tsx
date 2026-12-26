import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState, type SetStateAction } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { api } from '@/lib/api'
import type { PrivateItem } from '@/types/api'
import { Dialog } from './Dialog'
import { TableEditor } from './TableEditor'
import { fromLines, fromTags, newRows, toLines } from './privateItems'

/** Writes a new note, checklist, or table, or changes one. */
export function ItemDialog({ item, onClose }: { item: PrivateItem | PrivateItem['kind']; onClose: () => void }) {
  const { t } = useTranslation('private')
  const queryClient = useQueryClient()
  const old = typeof item === 'string' ? undefined : item
  const kind = old?.kind ?? (item as PrivateItem['kind'])
  const before = kind === 'note' ? (old?.text ?? '') : toLines(old?.entries ?? [])
  const [title, setTitle] = useState(old?.title ?? '')
  const [body, setBody] = useState(before)
  const oldTags = (old?.tags ?? []).join(', ')
  const [tags, setTags] = useState(oldTags)
  const [oldRows] = useState(() => (kind !== 'table' ? [] : old?.rows?.length ? old.rows : newRows()))
  const [rows, setRows] = useState(oldRows)
  const [leaving, setLeaving] = useState(false)
  const input = {
    kind,
    title: title.trim(),
    text: kind === 'note' ? body : old?.text,
    entries: kind === 'checklist' ? fromLines(body) : [],
    pinned: old?.pinned ?? false,
    tags: fromTags(tags),
    rows: kind === 'table' ? rows : undefined,
  }
  const written = Boolean(title.trim() || body.trim() || rows.some((row) => row.some((cell) => cell.trim())))
  const save = useMutation({
    mutationFn: () => (old ? api.updatePrivateItem(old.id, input) : api.createPrivateItem(input)),
    onSuccess: () => {
      onClose()
      return queryClient.invalidateQueries({ queryKey: ['private-items'] })
    },
  })
  // Writing isn't a request, so a long note would lock half-written: while
  // it goes on, read the items now and then, which keeps them unlocked.
  const wrote = useRef(false)
  useEffect(() => {
    const every = setInterval(() => {
      if (wrote.current) void queryClient.invalidateQueries({ queryKey: ['private-items'] })
      wrote.current = false
    }, 4 * 60_000)
    return () => clearInterval(every)
  }, [queryClient])
  const changed = title !== (old?.title ?? '') || body !== before || tags !== oldTags || rows !== oldRows
  const write = (change: () => void) => {
    wrote.current = true
    setLeaving(false)
    change()
  }
  // Always the same function, so typing in a table draws only its row again.
  const writeRows = useCallback((next: SetStateAction<string[][]>) => {
    wrote.current = true
    setLeaving(false)
    setRows(next)
  }, [])
  // Escape doesn't throw away what was written without asking.
  const close = () => (changed && !leaving ? setLeaving(true) : onClose())
  return (
    <Dialog wide={kind === 'table' ? 'table' : true} title={old ? t('editTitle') : t(({ note: 'newNote', checklist: 'newChecklist', table: 'newTable' } as const)[kind])} onClose={close}>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault()
          if (written) save.mutate()
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm text-ink">{t('fields.title')}</span>
          <input dir="auto" className="field w-full" value={title} maxLength={120} onChange={(event) => write(() => setTitle(event.target.value))} />
        </label>
        {kind === 'table' ? (
          <TableEditor rows={rows} setRows={writeRows} />
        ) : (
          <label className="block space-y-1">
            <span className="text-sm text-ink">{kind === 'note' ? t('fields.text') : t('fields.entries')}</span>
            <textarea
              dir="auto"
              rows={10}
              className="field w-full"
              value={body}
              maxLength={kind === 'note' ? 50_000 : undefined}
              data-autofocus
              aria-describedby={kind === 'checklist' ? 'private-lines' : undefined}
              onChange={(event) => write(() => setBody(event.target.value))}
            />
          </label>
        )}
        {kind === 'checklist' ? (
          <p id="private-lines" className="text-xs text-ink-muted">
            {t('fields.linesHint')}
          </p>
        ) : null}
        <label className="block space-y-1">
          <span className="text-sm text-ink">{t('fields.tags')}</span>
          <input
            dir="auto"
            className="field w-full"
            value={tags}
            aria-describedby="private-tags"
            onChange={(event) => write(() => setTags(event.target.value))}
          />
        </label>
        <p id="private-tags" className="text-xs text-ink-muted">
          {t('fields.tagsHint')}
        </p>
        {save.error ? <ShownError {...shownError(save.error)} role="alert" /> : null}
        {leaving ? (
          <p role="alert" className="text-sm text-warning">
            {t('unsaved')}
          </p>
        ) : null}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" className="btn-secondary" onClick={close}>
            {leaving ? t('discard') : t('cancel')}
          </button>
          <button type="submit" className="btn-primary" disabled={save.isPending || !written}>
            {t('save')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
