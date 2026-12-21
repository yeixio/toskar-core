import { ReportProblem } from '@/components/ui/ReportProblem'
import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { ShownError, shownOr } from '@/components/ui/ShownError'
import type { CloneStatus, VoiceSettings } from '@/types/api'

/** The shortest and longest recording a voice is made from, in seconds. */
export const minCloneSeconds = 3
export const maxCloneSeconds = 60

/** pcm, mono samples from -1 to 1, as a 16-bit WAV file. */
export function wavFrom(pcm: Float32Array, rate: number): Uint8Array {
  const out = new Uint8Array(44 + pcm.length * 2)
  const view = new DataView(out.buffer)
  const text = (at: number, s: string) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)))
  text(0, 'RIFF')
  view.setUint32(4, 36 + pcm.length * 2, true)
  text(8, 'WAVEfmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, rate, true)
  view.setUint32(28, rate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  text(36, 'data')
  view.setUint32(40, pcm.length * 2, true)
  pcm.forEach((v, i) => view.setInt16(44 + i * 2, Math.max(-1, Math.min(1, v)) * 0x7fff, true))
  return out
}

function base64(bytes: Uint8Array): string {
  let s = ''
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(s)
}

/** A recording in any format the browser plays, as a 24 kHz mono WAV in base64, and how long it is. */
async function recordingToWav(blob: Blob): Promise<{ audio: string; seconds: number }> {
  const rate = 24000
  const decoded = await new AudioContext().decodeAudioData(await blob.arrayBuffer())
  const seconds = decoded.duration
  const keep = Math.min(seconds, maxCloneSeconds)
  const offline = new OfflineAudioContext(1, Math.ceil(keep * rate), rate)
  const source = offline.createBufferSource()
  source.buffer = decoded
  source.connect(offline.destination)
  source.start()
  const mono = await offline.startRendering()
  return { audio: base64(wavFrom(mono.getChannelData(0), rate)), seconds }
}

/**
 * Voices made from a recording (#1319), for Admins: install voice cloning,
 * then upload or record someone speaking; the voice is then one to choose
 * in every language cloning speaks.
 */
export function ClonedVoices({ cloning, onUpdate }: { cloning: CloneStatus; onUpdate: (data: VoiceSettings | null) => void }) {
  const { t } = useTranslation('settings')
  const install = useMutation({ mutationFn: () => api.installCloning(), onSuccess: onUpdate })
  const remove = useMutation({ mutationFn: () => api.removeCloning(), onSuccess: onUpdate })
  const add = useMutation({
    mutationFn: async ({ name, blob }: { name: string; blob: Blob }) => {
      let wav: { audio: string; seconds: number }
      try {
        wav = await recordingToWav(blob)
      } catch {
        throw new Error(t('voice.cloning.unreadable'))
      }
      if (wav.seconds < minCloneSeconds) throw new Error(t('voice.cloning.tooShort'))
      return api.addClonedVoice(name, wav.audio)
    },
    onSuccess: (data) => {
      onUpdate(data)
      setName('')
      setRecording(null)
    },
  })
  const removeVoice = useMutation({ mutationFn: (id: string) => api.removeClonedVoice(id), onSuccess: onUpdate })
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState('')
  const [name, setName] = useState('')
  const [recording, setRecording] = useState<Blob | null>(null)
  const [recorder, setRecorder] = useState<MediaRecorder | null>(null)
  const fileRef = useRef<HTMLInputElement | null>(null)
  useEffect(() => () => recorder?.stream.getTracks().forEach((track) => track.stop()), [recorder])

  const record = async () => {
    const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
    const r = new MediaRecorder(stream)
    const chunks: Blob[] = []
    r.ondataavailable = (e) => chunks.push(e.data)
    r.onstop = () => {
      stream.getTracks().forEach((track) => track.stop())
      setRecording(new Blob(chunks, { type: r.mimeType }))
      setRecorder(null)
    }
    r.start()
    setRecorder(r)
  }

  const error = install.error ?? remove.error ?? add.error ?? removeVoice.error
  const installed = cloning.state === 'installed'

  return (
    <div className="rounded-lg border border-line p-3 space-y-3">
      <div className="flex items-start justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-ink">{t('voice.cloning.name')}</p>
          <p className="mt-0.5 text-xs text-ink-muted">{t('voice.cloning.description', { count: cloning.languages.length })}</p>
          <p className="mt-0.5 text-xs text-ink-faint">
            <a href={cloning.url} target="_blank" rel="noreferrer" className="underline">
              VoxCPM2
            </a>
            {' · '}
            {cloning.license}
          </p>
        </div>
        {installed ? (
          confirmRemove ? (
            <div className="flex shrink-0 gap-2">
              <button
                type="button"
                className="btn-danger px-3 py-1.5 text-sm"
                disabled={remove.isPending}
                onClick={() => {
                  setConfirmRemove(false)
                  remove.mutate()
                }}
              >
                {t('voice.cloning.removeConfirm')}
              </button>
              <button type="button" className="btn-secondary px-3 py-1.5 text-sm" onClick={() => setConfirmRemove(false)}>
                {t('voice.kitten.keep')}
              </button>
            </div>
          ) : (
            <button type="button" className="btn-secondary shrink-0 px-3 py-1.5 text-sm" disabled={remove.isPending} onClick={() => setConfirmRemove(true)}>
              {t('voice.kitten.remove')}
            </button>
          )
        ) : cloning.state === 'installing' ? (
          <span className="shrink-0 text-sm text-ink-muted" role="status">
            {cloning.stage === 'model' ? t('voice.cloning.downloading') : cloning.stage === 'warming' ? t('voice.cloning.warming') : t('voice.kitten.installing')}
          </span>
        ) : (
          <button
            type="button"
            className="btn-primary shrink-0 px-3 py-1.5 text-sm"
            disabled={Boolean(cloning.unavailable) || install.isPending}
            onClick={() => install.mutate()}
          >
            {cloning.state === 'failed' ? t('voice.kitten.retry') : t('voice.kitten.install')}
          </button>
        )}
      </div>
      {cloning.state === 'failed' && cloning.error ? (
        <p className="text-xs text-danger">
          {cloning.error}
          <ReportProblem error={cloning.error} className="ms-2 text-xs text-ink-faint underline hover:text-ink" />
        </p>
      ) : null}
      {cloning.unavailable ? <p className="text-xs text-ink-muted">{cloning.unavailable}</p> : null}
      {installed && cloning.speak_error ? (
        <p className="text-xs text-danger" role="status">
          {t('voice.cloning.speakError', { error: cloning.speak_error })}
          <ReportProblem error={cloning.speak_error} className="ms-2 text-xs text-ink-faint underline hover:text-ink" />
        </p>
      ) : null}
      {installed && cloning.pace && cloning.pace > 1.05 ? (
        <p className="text-xs text-warning" role="status">
          {t('voice.cloning.slow', { times: cloning.pace.toFixed(1) })}{' '}
          {cloning.device === 'gpu'
            ? t('voice.cloning.slowGpu')
            : cloning.device === 'mlx'
              ? t('voice.cloning.slowMlx')
              : t('voice.cloning.slowCpu')}
        </p>
      ) : null}

      {cloning.voices.length > 0 ? (
        <ul className="divide-y divide-line">
          {cloning.voices.map((v) => (
            <li key={v.id} className="flex items-center justify-between gap-3 py-2">
              <span className="text-sm text-ink">{v.name}</span>
              {confirmDelete === v.id ? (
                <button
                  type="button"
                  className="btn-danger px-3 py-1.5 text-sm"
                  disabled={removeVoice.isPending}
                  onClick={() => {
                    setConfirmDelete('')
                    removeVoice.mutate(v.id)
                  }}
                >
                  {t('voice.cloning.deleteConfirm', { name: v.name })}
                </button>
              ) : (
                <button type="button" className="btn-secondary px-3 py-1.5 text-sm" onClick={() => setConfirmDelete(v.id)}>
                  {t('voice.cloning.delete')}
                </button>
              )}
            </li>
          ))}
        </ul>
      ) : null}

      {installed ? (
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim() && recording) add.mutate({ name: name.trim(), blob: recording })
          }}
        >
          <p className="text-sm font-medium text-ink">{t('voice.cloning.add')}</p>
          <label className="block text-xs text-ink-muted" htmlFor="cloned-voice-name">
            {t('voice.cloning.nameLabel')}
          </label>
          <input id="cloned-voice-name" className="field w-full" maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
          <p className="text-xs text-ink-muted">{t('voice.cloning.recordingHint')}</p>
          <div className="flex flex-wrap items-center gap-2">
            <input
              ref={fileRef}
              type="file"
              accept="audio/*"
              className="sr-only"
              aria-label={t('voice.cloning.choose')}
              onChange={(e) => setRecording(e.target.files?.[0] ?? null)}
            />
            <button type="button" className="btn-secondary px-3 py-1.5 text-sm" onClick={() => fileRef.current?.click()}>
              {t('voice.cloning.choose')}
            </button>
            {recorder ? (
              <button type="button" className="btn-secondary px-3 py-1.5 text-sm" onClick={() => recorder.stop()}>
                {t('voice.cloning.stop')}
              </button>
            ) : typeof MediaRecorder !== 'undefined' ? (
              <button type="button" className="btn-secondary px-3 py-1.5 text-sm" onClick={() => void record()}>
                {t('voice.cloning.record')}
              </button>
            ) : null}
            {recording ? <span className="text-xs text-ink-muted">{t('voice.cloning.ready')}</span> : null}
            <button type="submit" className="btn-primary px-3 py-1.5 text-sm" disabled={!name.trim() || !recording || add.isPending || Boolean(recorder)}>
              {t('voice.cloning.save')}
            </button>
          </div>
        </form>
      ) : null}

      {error ? <ShownError {...shownOr(error, t('voice.failed'))} role="alert" /> : null}
    </div>
  )
}
