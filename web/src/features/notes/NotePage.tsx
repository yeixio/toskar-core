import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { LoadError } from '@/components/ui/LoadError'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'
import { formatDateTime, formatPercent } from '@/i18n/format'
import { api, artifactObjectUrl } from '@/lib/api'
import { useCapabilities } from '@/lib/capabilities'
import { copyText } from '@/lib/shareAnswer'
import { formatElapsed } from '@/lib/elapsed'
import { useDialog } from '@/lib/useDialog'
import type { Note, NotePatch } from '@/types/api'
import { noteMarkdown, speakerName, useNoteEvents, working } from './notes'
import {
  canRecord,
  discardRecording,
  finishRecording,
  MAX_MINUTES,
  pauseRecording,
  resumeRecording,
  saveRecording,
  startRecording,
  unsavedRecording,
  useRecorder,
} from './recorder'

const SAVE_AFTER_MS = 800

/** One note: its recording, what the person typed, and what a model made of them. */
export function NotePage() {
  const { t } = useTranslation('notes')
  const { id = '' } = useParams()
  useNoteEvents()
  const note = useQuery({
    queryKey: ['notes', id],
    queryFn: () => api.getNote(id),
    refetchInterval: (q) => (q.state.data && working(q.state.data) ? 5000 : false),
  })
  return (
    <div className="page-fill gap-5 overflow-y-auto p-4 sm:p-6">
      <Link to="/notes" className="self-start text-sm font-medium text-primary-active hover:underline">
        <span aria-hidden className="inline-block rtl:-scale-x-100">
          ←
        </span>{' '}
        {t('back')}
      </Link>
      {note.isLoading ? <Skeleton label={t('loading')} /> : null}
      {note.isError && !note.data ? (
        <LoadError error={note.error} onRetry={() => void note.refetch()} retrying={note.isFetching} />
      ) : null}
      {note.data ? <NoteView key={id} note={note.data} /> : null}
    </div>
  )
}

/** Saves what's typed shortly after the typing stops, and when the page is left. */
function useSaved(id: string) {
  const queryClient = useQueryClient()
  const pending = useRef<NotePatch>({})
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [state, setState] = useState<'' | 'saved'>('')
  const [error, setError] = useState<unknown>(null)
  const flush = useCallback(async () => {
    clearTimeout(timer.current)
    const patch = pending.current
    if (Object.keys(patch).length === 0) return
    pending.current = {}
    try {
      const saved = await api.updateNote(id, patch)
      queryClient.setQueryData(['notes', id], saved)
      void queryClient.invalidateQueries({ queryKey: ['notes', 'list'] })
      setError(null)
      setState('saved')
    } catch (err) {
      // What was typed since wins over what didn't save.
      pending.current = { ...patch, ...pending.current }
      setError(err)
      throw err
    }
  }, [id, queryClient])
  const save = useCallback(
    (patch: NotePatch) => {
      pending.current = { ...pending.current, ...patch }
      setState('')
      clearTimeout(timer.current)
      timer.current = setTimeout(() => void flush().catch(() => undefined), SAVE_AFTER_MS)
    },
    [flush],
  )
  useEffect(() => () => void flush().catch(() => undefined), [flush])
  return { save, flush, saved: state === 'saved', error }
}

function NoteView({ note }: { note: Note }) {
  const { t } = useTranslation('notes')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { allows } = useCapabilities()
  const recorder = useRecorder()
  const { save, flush, saved, error: saveError } = useSaved(note.id)
  // What's typed here shows until the page is left; else the title may still come from the model.
  const [title, setTitle] = useState<string>()
  const [text, setText] = useState<string>()
  const [asking, setAsking] = useState<'' | 'note' | 'recording' | 'discard'>('')
  const [copied, setCopied] = useState(false)
  const [problem, setProblem] = useState('')
  const audio = useRef<HTMLAudioElement>(null)

  const update = (next: Note) => {
    queryClient.setQueryData(['notes', note.id], next)
    void queryClient.invalidateQueries({ queryKey: ['notes', 'list'] })
  }
  const summarize = useMutation({
    mutationFn: async () => {
      await flush()
      return api.summarizeNote(note.id)
    },
    onSuccess: update,
  })
  const chat = useMutation({
    mutationFn: async () => {
      await flush()
      return api.chatAboutNote(note.id)
    },
    onSuccess: (conversation) => {
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
      void navigate(`/chat?c=${conversation.id}`)
    },
  })
  const check = useMutation({
    mutationFn: (index: number) =>
      api.updateNote(note.id, { action_items: note.action_items.map((a, i) => (i === index ? { ...a, done: !a.done } : a)) }),
    onSuccess: update,
  })
  const record = useMutation({
    mutationFn: () => startRecording(async () => note.id),
    onError: (error) => {
      if (error instanceof DOMException) setProblem('micBlocked')
    },
  })
  // The recorder saves the recording by itself; this page then shows what comes of it.
  const mine = recorder.noteId === note.id && recorder.phase !== 'idle'
  const wasMine = useRef(mine)
  useEffect(() => {
    if (wasMine.current && !mine) void queryClient.invalidateQueries({ queryKey: ['notes'] })
    wasMine.current = mine
  }, [mine, queryClient])

  const busy = working(note)
  const shownText = text ?? note.text
  const hasContent = Boolean(note.transcript?.length || shownText.trim())
  const hasSummary = Boolean(note.summary || note.key_points.length || note.action_items.length)
  const error = saveError ?? summarize.error ?? chat.error ?? check.error ?? (record.error instanceof DOMException ? null : record.error)

  return (
    <article className="max-w-3xl space-y-5" aria-labelledby="note-title">
      <div className="space-y-1">
        <h1 id="note-title" className="sr-only">
          {title ?? (note.title || t('untitled'))}
        </h1>
        <input
          dir="auto"
          className="field w-full font-display text-xl font-semibold"
          value={title ?? note.title}
          maxLength={200}
          placeholder={t('untitled')}
          aria-label={t('titleField')}
          onChange={(event) => {
            setTitle(event.target.value)
            save({ title: event.target.value })
          }}
        />
        <p className="flex flex-wrap gap-x-3 text-xs text-ink-muted">
          <span>{formatDateTime(note.created_at)}</span>
          {note.seconds ? <span dir="ltr">{formatElapsed(note.seconds * 1000)}</span> : null}
          <span role="status">{saved ? t('saved') : ''}</span>
        </p>
      </div>

      {mine ? <RecorderPanel onDiscard={() => setAsking('discard')} /> : null}
      {busy ? (
        <section className="card space-y-2" role="status">
          <p className="text-sm font-medium text-ink">
            {t(`status.${note.status}`)}
            {note.status === 'transcribing' && note.progress ? ` ${formatPercent(note.progress)}` : ''}
          </p>
          {note.status === 'transcribing' ? <progress className="h-1.5 w-full accent-primary" value={note.progress ?? 0} max={1} aria-hidden /> : null}
          <p className="text-sm text-ink-muted">{t('goesOn')}</p>
        </section>
      ) : null}
      {note.status === 'failed' && note.error ? (
        <section className="card space-y-3" role="alert">
          <ShownError error={note.error.message} code={note.error.code} details={note.error.details} />
          <button type="button" className="btn-secondary btn-sm" disabled={summarize.isPending} onClick={() => summarize.mutate()}>
            {t('tryAgain')}
          </button>
        </section>
      ) : null}
      {problem ? (
        <p role="alert" className="text-sm text-danger">
          {t(problem)}
        </p>
      ) : null}
      {error ? <ShownError {...shownError(error)} role="alert" /> : null}

      <div className="flex flex-wrap gap-2">
        {!note.recording_id && !note.transcript?.length && recorder.phase === 'idle' && !busy && allows('voice') ? (
          <button
            type="button"
            className={hasContent ? 'btn-secondary' : 'btn-primary'}
            disabled={record.isPending}
            onClick={() => {
              setProblem('')
              if (canRecord()) record.mutate()
              else setProblem('micInsecure')
            }}
          >
            {t('record')}
          </button>
        ) : null}
        {hasContent && !busy && !mine && note.status !== 'failed' ? (
          <button type="button" className={hasSummary ? 'btn-secondary' : 'btn-primary'} disabled={summarize.isPending} onClick={() => summarize.mutate()}>
            {t(hasSummary ? 'summarizeAgain' : 'summarize')}
          </button>
        ) : null}
        {hasContent ? (
          <>
            <button type="button" className={hasSummary ? 'btn-primary' : 'btn-secondary'} disabled={chat.isPending} onClick={() => chat.mutate()}>
              {t('ask')}
            </button>
            <button
              type="button"
              className="btn-secondary"
              onClick={() => void copyText(noteMarkdown({ ...note, title: title ?? note.title, text: shownText }, t)).then(() => setCopied(true))}
            >
              <span aria-live="polite">{t(copied ? 'copied' : 'copy')}</span>
            </button>
          </>
        ) : null}
        {mine ? null : (
          <button type="button" className="btn-secondary" onClick={() => setAsking('note')}>
            {t('delete')}
          </button>
        )}
      </div>

      {hasSummary ? (
        <section className="card space-y-4" aria-label={t('summary')}>
          {note.summary ? (
            <div className="space-y-1">
              <h2 className="label-caps">{t('summary')}</h2>
              <p dir="auto" className="whitespace-pre-line break-words text-[15px] leading-relaxed text-ink">
                {note.summary}
              </p>
            </div>
          ) : null}
          {note.key_points.length > 0 ? (
            <div className="space-y-1">
              <h2 className="label-caps">{t('keyPoints')}</h2>
              <ul className="list-disc space-y-1 ps-5 text-[15px] text-ink">
                {note.key_points.map((point, i) => (
                  <li key={i} dir="auto" className="break-words">
                    {point}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {note.action_items.length > 0 ? (
            <div className="space-y-1">
              <h2 className="label-caps">{t('actionItems')}</h2>
              <ul className="space-y-1">
                {note.action_items.map((item, i) => (
                  <li key={i}>
                    <label className="flex cursor-pointer items-start gap-3 py-0.5">
                      <input type="checkbox" className="mt-1" checked={item.done} disabled={check.isPending} onChange={() => check.mutate(i)} />
                      <span dir="auto" className={['min-w-0 break-words text-[15px]', item.done ? 'text-ink-muted line-through' : 'text-ink'].join(' ')}>
                        {item.text}
                      </span>
                    </label>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </section>
      ) : null}

      <label className="block space-y-1">
        <span className="label-caps">{t('text')}</span>
        <textarea
          dir="auto"
          className="field min-h-[8rem] w-full"
          value={shownText}
          placeholder={t('textHint')}
          onChange={(event) => {
            setText(event.target.value)
            save({ text: event.target.value })
          }}
        />
      </label>

      {note.recording_id ? (
        <section className="space-y-2" aria-label={t('recordingFile')}>
          <div className="flex items-center justify-between gap-2">
            <h2 className="label-caps">{t('recordingFile')}</h2>
            {busy ? null : (
              <button type="button" className="text-xs font-medium text-primary-active hover:underline" onClick={() => setAsking('recording')}>
                {t('deleteRecording')}
              </button>
            )}
          </div>
          <Player id={note.recording_id} ref={audio} />
        </section>
      ) : null}
      {note.transcript?.length ? (
        <section className="space-y-2" aria-label={t('transcript')}>
          <h2 className="label-caps">{t('transcript')}</h2>
          {note.speakers?.length ? <Speakers note={note} onNamed={update} /> : null}
          <ol className="space-y-3">
            {note.transcript.map((p, i) => (
              <li key={i} className="flex items-start gap-3">
                {note.recording_id ? (
                  <button
                    type="button"
                    dir="ltr"
                    className="w-14 shrink-0 pt-0.5 text-end text-xs text-primary-active hover:underline"
                    aria-label={t('playFrom', { time: formatElapsed(p.start * 1000) })}
                    onClick={() => {
                      if (!audio.current) return
                      audio.current.currentTime = p.start
                      void audio.current.play().catch(() => undefined)
                    }}
                  >
                    {formatElapsed(p.start * 1000)}
                  </button>
                ) : (
                  <span dir="ltr" className="w-14 shrink-0 pt-0.5 text-end text-xs text-ink-muted">
                    {formatElapsed(p.start * 1000)}
                  </span>
                )}
                <p dir="auto" className="min-w-0 break-words text-[15px] leading-relaxed text-ink">
                  {speakerName(note, p.speaker, t) ? (
                    <strong className="block text-sm font-semibold text-ink-muted">{speakerName(note, p.speaker, t)}</strong>
                  ) : null}
                  {p.text}
                </p>
              </li>
            ))}
          </ol>
        </section>
      ) : null}

      {asking === 'note' ? (
        <Confirm
          ask={t('deleteAsk')}
          yes={t('delete')}
          onClose={() => setAsking('')}
          action={() => api.deleteNote(note.id)}
          onDone={() => {
            void queryClient.invalidateQueries({ queryKey: ['notes', 'list'] })
            void navigate('/notes')
          }}
        />
      ) : null}
      {asking === 'recording' ? (
        <Confirm
          ask={t('deleteRecordingAsk')}
          yes={t('deleteRecording')}
          onClose={() => setAsking('')}
          action={() => api.deleteNoteRecording(note.id)}
          onDone={(next) => {
            if (next) update(next)
          }}
        />
      ) : null}
      {asking === 'discard' ? (
        <Confirm
          ask={t('discardAsk')}
          yes={t('discard')}
          onClose={() => setAsking('')}
          action={async () => {
            discardRecording()
            // Nothing is left of a note that was only this recording.
            if (hasContent || (title ?? note.title).trim()) return note
            await api.deleteNote(note.id)
            return null
          }}
          onDone={(left) => {
            if (left) return
            void queryClient.invalidateQueries({ queryKey: ['notes', 'list'] })
            void navigate('/notes')
          }}
        />
      ) : null}
    </article>
  )
}

/** Names for the voices in the recording, each saved when its field is left. */
function Speakers({ note, onNamed }: { note: Note; onNamed: (note: Note) => void }) {
  const { t } = useTranslation('notes')
  const names = note.speakers ?? []
  const [typed, setTyped] = useState<Record<number, string>>({})
  const name = useMutation({
    mutationFn: (speakers: string[]) => api.updateNote(note.id, { speakers }),
    onSuccess: (next) => {
      setTyped({})
      onNamed(next)
    },
  })
  const save = () => {
    const next = names.map((had, i) => (typed[i] ?? had).trim())
    if (next.some((n, i) => n !== names[i])) name.mutate(next)
  }
  return (
    <fieldset className="card space-y-2">
      <legend className="sr-only">{t('speakers')}</legend>
      <p className="text-sm font-medium text-ink" aria-hidden>
        {t('speakers')}
      </p>
      <p className="text-sm text-ink-muted">{t('speakersHint')}</p>
      <div className="grid gap-2 sm:grid-cols-2">
        {names.map((had, i) => (
          <input
            key={i}
            dir="auto"
            className="field w-full"
            value={typed[i] ?? had}
            maxLength={60}
            placeholder={t('speaker', { number: i + 1 })}
            aria-label={t('speaker', { number: i + 1 })}
            onChange={(event) => setTyped((all) => ({ ...all, [i]: event.target.value }))}
            onBlur={save}
            onKeyDown={(event) => {
              if (event.key === 'Enter') event.currentTarget.blur()
            }}
          />
        ))}
      </div>
      {name.error ? <ShownError {...shownError(name.error)} role="alert" /> : null}
    </fieldset>
  )
}

/** The recording under way: how long, pause, stop, and what to do when it didn't save. */
function RecorderPanel({ onDiscard }: { onDiscard: () => void }) {
  const { t } = useTranslation('notes')
  const { phase, paused, seconds, error } = useRecorder()
  if (phase === 'saving') {
    return (
      <p className="card text-sm text-ink" role="status">
        {t('saving')}
      </p>
    )
  }
  if (phase === 'unsaved') {
    return (
      <section className="card space-y-3" role="alert">
        <ShownError {...shownError(error)} />
        <p className="text-sm text-ink">{t('notSaved')}</p>
        <div className="flex flex-wrap gap-2">
          <button type="button" className="btn-primary" onClick={() => void saveRecording()}>
            {t('tryAgain')}
          </button>
          <button type="button" className="btn-secondary" onClick={downloadUnsaved}>
            {t('download')}
          </button>
          <button type="button" className="btn-secondary" onClick={onDiscard}>
            {t('discard')}
          </button>
        </div>
      </section>
    )
  }
  if (phase !== 'recording') return null
  return (
    <section className="card space-y-3" aria-label={t('recordingFile')}>
      <p className="flex items-center gap-2 text-sm font-medium text-ink">
        <span className={['h-2.5 w-2.5 rounded-full', paused ? 'bg-ink-faint' : 'bg-danger motion-safe:animate-pulse'].join(' ')} aria-hidden />
        <span role="status">{t(paused ? 'paused' : 'recording')}</span>
        <span dir="ltr" className="font-mono" role="timer">
          {formatElapsed(seconds * 1000)}
        </span>
      </p>
      <p className="text-sm text-ink-muted">
        {t('tellPeople', { minutes: MAX_MINUTES })} {t('keepOpen')}
      </p>
      <div className="flex flex-wrap gap-2">
        <button type="button" className="btn-primary" onClick={finishRecording}>
          {t('finish')}
        </button>
        <button type="button" className="btn-secondary" onClick={paused ? resumeRecording : pauseRecording}>
          {t(paused ? 'resume' : 'pause')}
        </button>
        <button type="button" className="btn-secondary" onClick={onDiscard}>
          {t('discard')}
        </button>
      </div>
    </section>
  )
}

function downloadUnsaved() {
  const file = unsavedRecording()
  if (!file) return
  const url = URL.createObjectURL(file)
  const link = document.createElement('a')
  link.href = url
  link.download = file.name
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/** Plays the recording, which is fetched with the person's sign-in. */
function Player({ id, ref }: { id: string; ref: React.RefObject<HTMLAudioElement | null> }) {
  const { t } = useTranslation('notes')
  const file = useQuery({ queryKey: ['note-recording', id], queryFn: () => artifactObjectUrl(id), staleTime: Infinity, gcTime: 0, retry: false })
  const url = file.data
  useEffect(() => () => (url ? URL.revokeObjectURL(url) : undefined), [url])
  if (file.error) return <ShownError {...shownError(file.error)} />
  return (
    <audio
      ref={ref}
      controls
      className="w-full"
      src={url}
      aria-label={t('recordingFile')}
      // A browser's own recording doesn't say how long it is; going to its end finds out.
      onLoadedMetadata={(event) => {
        const el = event.currentTarget
        if (el.duration !== Infinity) return
        el.addEventListener('durationchange', () => (el.currentTime = 0), { once: true })
        el.currentTime = Number.MAX_SAFE_INTEGER
      }}
    />
  )
}

function Confirm({
  ask,
  yes,
  action,
  onDone,
  onClose,
}: {
  ask: string
  yes: string
  action: () => Promise<Note | null>
  onDone: (note: Note | null) => void
  onClose: () => void
}) {
  const { t } = useTranslation('notes')
  const ref = useDialog(true, onClose)
  const run = useMutation({
    mutationFn: action,
    onSuccess: (note) => {
      onClose()
      onDone(note)
    },
  })
  return (
    <div
      ref={ref}
      className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center"
      role="dialog"
      aria-modal="true"
      aria-labelledby="note-confirm-title"
    >
      <div className="card w-full max-w-sm space-y-4 shadow-panel">
        <h2 id="note-confirm-title" className="font-display text-lg font-semibold text-ink">
          {ask}
        </h2>
        {run.error ? <ShownError {...shownError(run.error)} role="alert" /> : null}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" className="btn-secondary" data-autofocus onClick={onClose}>
            {t('cancel')}
          </button>
          <button type="button" className="btn-danger" disabled={run.isPending} onClick={() => run.mutate()}>
            {yes}
          </button>
        </div>
      </div>
    </div>
  )
}
