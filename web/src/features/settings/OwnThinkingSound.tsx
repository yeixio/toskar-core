import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'

/** A recording, decoded by the browser (WAV, MP3, M4A, OGG), as a mono 16-bit WAV for Toskar to shorten and soften. */
async function toWav(file: File): Promise<Blob> {
  const context = new AudioContext()
  try {
    const audio = await context.decodeAudioData(await file.arrayBuffer())
    const n = Math.min(audio.length, Math.floor(audio.sampleRate * 10))
    const mono = new Int16Array(n)
    for (let i = 0; i < n; i++) {
      let sum = 0
      for (let c = 0; c < audio.numberOfChannels; c++) sum += audio.getChannelData(c)[i]
      const v = Math.max(-1, Math.min(1, sum / audio.numberOfChannels))
      mono[i] = Math.round(v * 32767)
    }
    const header = new DataView(new ArrayBuffer(44))
    const text = (at: number, s: string) => [...s].forEach((ch, i) => header.setUint8(at + i, ch.charCodeAt(0)))
    text(0, 'RIFF')
    header.setUint32(4, 36 + mono.byteLength, true)
    text(8, 'WAVEfmt ')
    header.setUint32(16, 16, true)
    header.setUint16(20, 1, true)
    header.setUint16(22, 1, true)
    header.setUint32(24, audio.sampleRate, true)
    header.setUint32(28, audio.sampleRate * 2, true)
    header.setUint16(32, 2, true)
    header.setUint16(34, 16, true)
    text(36, 'data')
    header.setUint32(40, mono.byteLength, true)
    return new Blob([header.buffer, mono.buffer], { type: 'audio/wav' })
  } finally {
    void context.close()
  }
}

/** Upload, preview and remove a person's own thinking sound (#1484). */
export function OwnThinkingSound({ has }: { has: boolean }) {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const play = async () => {
    const wav = await api.getOwnThinkingSound().catch(() => null)
    if (!wav) return
    const context = new AudioContext()
    const buffer = await context.decodeAudioData(wav)
    const node = context.createBufferSource()
    node.buffer = buffer
    node.connect(context.destination)
    node.onended = () => void context.close()
    node.start()
  }

  const upload = async (file: File) => {
    setBusy(true)
    setError('')
    try {
      await api.setOwnThinkingSound(await toWav(file))
      await queryClient.invalidateQueries({ queryKey: ['settings'] })
      await play()
    } catch (e) {
      setError(e instanceof DOMException ? t('voice.ownSound.unreadable') : e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    setBusy(true)
    setError('')
    try {
      await api.forgetOwnThinkingSound()
      await queryClient.invalidateQueries({ queryKey: ['settings'] })
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-2">
      <p className="text-sm text-ink-muted">{has ? t('voice.ownSound.using') : t('voice.ownSound.hint')}</p>
      <div className="flex flex-wrap items-center gap-2">
        <input
          ref={input}
          type="file"
          accept="audio/wav,audio/x-wav,audio/mpeg,audio/mp4,audio/x-m4a,audio/ogg,.wav,.mp3,.m4a,.ogg"
          className="hidden"
          aria-label={t('voice.ownSound.upload')}
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (file) void upload(file)
          }}
        />
        <button type="button" className="btn-secondary" disabled={busy} onClick={() => input.current?.click()}>
          {has ? t('voice.ownSound.replace') : t('voice.ownSound.upload')}
        </button>
        {has ? (
          <>
            <button type="button" className="btn-secondary" disabled={busy} onClick={() => void play()}>
              {t('voice.ownSound.play')}
            </button>
            <button type="button" className="btn-ghost" disabled={busy} onClick={() => void remove()}>
              {t('voice.ownSound.remove')}
            </button>
          </>
        ) : null}
        {error ? <span className="text-sm text-danger">{error}</span> : null}
      </div>
    </div>
  )
}
