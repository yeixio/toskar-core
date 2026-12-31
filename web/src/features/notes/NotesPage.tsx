import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useDeferredValue, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { EmptyState } from '@/components/ui/EmptyState'
import { LoadError } from '@/components/ui/LoadError'
import { RealmKicker } from '@/components/ui/Realm'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'
import { formatDateTime, formatPercent } from '@/i18n/format'
import { api } from '@/lib/api'
import { useCapabilities } from '@/lib/capabilities'
import { formatElapsed } from '@/lib/elapsed'
import { AUDIO_ACCEPT, MAX_ATTACH_BYTES, readUpload } from '@/lib/upload'
import type { Note } from '@/types/api'
import { useNoteEvents, working } from './notes'
import { canRecord, startRecording, useRecorder } from './recorder'

/**
 * Notes: what someone records or types, written out and summed up by the
 * models on their own computers. One's private notes, which no model reads,
 * are PrivatePage.
 */
export function NotesPage() {
  const { t } = useTranslation('notes')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { allows } = useCapabilities()
  const recorder = useRecorder()
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim())
  const fileRef = useRef<HTMLInputElement>(null)
  // What went wrong before anything reached the service, as a key.
  const [problem, setProblem] = useState('')
  useNoteEvents()
  const notes = useQuery({
    queryKey: ['notes', 'list', query],
    queryFn: () => api.listNotes(query),
    placeholderData: (previous) => previous,
    refetchInterval: (q) => (q.state.data?.some(working) ? 5000 : false),
  })
  const open = (id: string) => {
    void queryClient.invalidateQueries({ queryKey: ['notes'] })
    void navigate(`/notes/${id}`)
  }
  const write = useMutation({ mutationFn: () => api.createNote(), onSuccess: (note) => open(note.id) })
  const record = useMutation({
    mutationFn: () => startRecording(async () => (await api.createNote()).id),
    onSuccess: open,
    onError: (error) => {
      if (error instanceof DOMException) setProblem('micBlocked')
    },
  })
  const upload = useMutation({
    mutationFn: async (file: File) => {
      const saved = await api.uploadArtifact(await readUpload(file))
      if (!saved) throw new Error('No answer')
      const note = await api.createNote()
      try {
        return await api.recordNote(note.id, saved.id)
      } catch (error) {
        await api.deleteNote(note.id).catch(() => undefined)
        throw error
      }
    },
    onSuccess: (note) => open(note.id),
  })
  const busy = write.isPending || record.isPending || upload.isPending
  const start = (action: () => void) => {
    setProblem('')
    write.reset()
    record.reset()
    upload.reset()
    action()
  }
  const error = write.error ?? upload.error ?? (record.error instanceof DOMException ? null : record.error)
  const voice = allows('voice')

  return (
    <div className="page-fill gap-5 overflow-y-auto p-4 sm:p-6">
      <div className="min-w-0 max-w-2xl">
        <RealmKicker />
        <h1 className="page-title">{t('title')}</h1>
        <p className="page-subtitle mt-1">{t('description')}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {voice && recorder.phase === 'idle' ? (
          <button
            type="button"
            className="btn-primary"
            disabled={busy}
            onClick={() => start(() => (canRecord() ? record.mutate() : setProblem('micInsecure')))}
          >
            {t('record')}
          </button>
        ) : null}
        {recorder.phase !== 'idle' && recorder.noteId ? (
          <Link to={`/notes/${recorder.noteId}`} className="btn-primary">
            {t(recorder.phase === 'recording' ? 'recording' : 'recordingFile')} <span dir="ltr">{formatElapsed(recorder.seconds * 1000)}</span>
          </Link>
        ) : null}
        <button type="button" className={voice ? 'btn-secondary' : 'btn-primary'} disabled={busy} onClick={() => start(() => write.mutate())}>
          {t('write')}
        </button>
        {voice ? (
          <>
            <button type="button" className="btn-secondary" disabled={busy} onClick={() => fileRef.current?.click()}>
              {upload.isPending ? t('saving') : t('upload')}
            </button>
            <input
              ref={fileRef}
              type="file"
              className="hidden"
              accept={AUDIO_ACCEPT}
              aria-label={t('upload')}
              onChange={(event) => {
                const file = event.target.files?.[0]
                event.target.value = ''
                if (file) start(() => (file.size > MAX_ATTACH_BYTES ? setProblem('tooLarge') : upload.mutate(file)))
              }}
            />
          </>
        ) : null}
      </div>
      {problem ? (
        <p role="alert" className="max-w-2xl text-sm text-danger">
          {t(problem)}
        </p>
      ) : null}
      {error ? <ShownError {...shownError(error)} role="alert" /> : null}

      {notes.isLoading ? <Skeleton label={t('loading')} /> : null}
      {notes.isError && !notes.data ? (
        <LoadError error={notes.error} onRetry={() => void notes.refetch()} retrying={notes.isFetching} />
      ) : null}
      {notes.data && (notes.data.length > 0 || search) ? (
        <div className="max-w-3xl space-y-4">
          <input
            type="search"
            className="field w-full"
            value={search}
            placeholder={t('search')}
            aria-label={t('search')}
            onChange={(event) => setSearch(event.target.value)}
          />
          {notes.data.length > 0 ? (
            <ul className="space-y-2">
              {notes.data.map((note) => (
                <NoteRow key={note.id} note={note} />
              ))}
            </ul>
          ) : (
            <p className="text-sm text-ink-muted">{t('noMatch')}</p>
          )}
        </div>
      ) : null}
      {notes.data?.length === 0 && !search ? <EmptyState title={t('none')} description={t('noneHint')} /> : null}
    </div>
  )
}

function NoteRow({ note }: { note: Note }) {
  const { t } = useTranslation('notes')
  const about = note.summary || note.text
  return (
    <li>
      <Link to={`/notes/${note.id}`} className="card block space-y-1 transition-colors hover:bg-raised">
        <span dir="auto" className="block break-words font-display text-base font-semibold text-ink">
          {note.title || t('untitled')}
        </span>
        {about ? (
          <span dir="auto" className="line-clamp-2 break-words text-sm text-ink-muted">
            {about}
          </span>
        ) : null}
        <span className="flex flex-wrap gap-x-3 text-xs text-ink-muted">
          <span>{formatDateTime(note.created_at)}</span>
          {note.seconds ? <span dir="ltr">{formatElapsed(note.seconds * 1000)}</span> : null}
          {note.status ? (
            <span className={note.status === 'failed' ? 'text-danger' : 'text-ink'}>
              {t(`status.${note.status}`)}
              {note.status === 'transcribing' && note.progress ? ` ${formatPercent(note.progress)}` : ''}
            </span>
          ) : null}
        </span>
      </Link>
    </li>
  )
}
