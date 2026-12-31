import { useSyncExternalStore } from 'react'
import { api } from '@/lib/api'
import { MAX_ATTACH_BYTES, readUpload } from '@/lib/upload'
import { canUseMicrophone, openMicrophone, readMicrophoneChoice } from '@/lib/voice/audio'

/** The longest recording: at 32 kbit/s it stays under the 25 MB a file can be. */
export const MAX_MINUTES = 100
const BITS_PER_SECOND = 32_000

/**
 * The note being recorded. It lives outside the pages, so recording goes on
 * while someone looks something up in a chat; one runs at a time.
 */
export interface RecorderState {
  phase: 'idle' | 'starting' | 'recording' | 'saving' | 'unsaved'
  noteId: string
  paused: boolean
  seconds: number
  /** Why the recording isn't saved; it's kept to try again. */
  error?: unknown
}

const idle: RecorderState = { phase: 'idle', noteId: '', paused: false, seconds: 0 }
let state = idle
const listeners = new Set<() => void>()

let recorder: MediaRecorder | null = null
let recording: File | null = null
/** What's recorded so far, in milliseconds, up to the last pause; and when it last went on. */
let before = 0
let since = 0
let clock: ReturnType<typeof setInterval> | undefined

function set(next: Partial<RecorderState>) {
  state = { ...state, ...next }
  listeners.forEach((l) => l())
}

export function useRecorder(): RecorderState {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => state,
  )
}

/** Whether this page can record: it needs https or localhost, as voice does. */
export function canRecord(): boolean {
  return canUseMicrophone() && typeof MediaRecorder !== 'undefined'
}

const warn = (event: BeforeUnloadEvent) => event.preventDefault()

function elapsed(): number {
  return before + (state.paused ? 0 : Date.now() - since)
}

/** The first kind of file the browser records, and its name's ending. */
function format(): { mimeType?: string; ext: string } {
  if (MediaRecorder.isTypeSupported('audio/webm;codecs=opus')) return { mimeType: 'audio/webm;codecs=opus', ext: 'webm' }
  if (MediaRecorder.isTypeSupported('audio/mp4')) return { mimeType: 'audio/mp4', ext: 'm4a' }
  return { ext: 'ogg' }
}

/** Asks for the microphone, then records into the note prepare names. */
export async function startRecording(prepare: () => Promise<string>): Promise<string> {
  if (state.phase !== 'idle') return state.noteId
  set({ ...idle, phase: 'starting' })
  let stream: MediaStream | undefined
  try {
    stream = await openMicrophone(readMicrophoneChoice())
    const noteId = await prepare()
    const { mimeType, ext } = format()
    const r = new MediaRecorder(stream, { mimeType, audioBitsPerSecond: BITS_PER_SECOND })
    const chunks: Blob[] = []
    let size = 0
    r.ondataavailable = (event) => {
      chunks.push(event.data)
      size += event.data.size
      // A browser that doesn't keep to the bit rate still ends with a file that can be saved.
      if (size > MAX_ATTACH_BYTES * 0.95) finishRecording()
    }
    // It also stops by itself when the microphone is unplugged.
    r.onstop = () => {
      r.stream.getTracks().forEach((track) => track.stop())
      clearInterval(clock)
      if (recorder !== r) return
      recorder = null
      recording = new File(chunks, `note.${ext}`, { type: r.mimeType })
      void saveRecording()
    }
    r.start(5000)
    recorder = r
    before = 0
    since = Date.now()
    clock = setInterval(() => {
      const seconds = Math.floor(elapsed() / 1000)
      if (seconds !== state.seconds) set({ seconds })
      if (seconds >= MAX_MINUTES * 60) finishRecording()
    }, 500)
    window.addEventListener('beforeunload', warn)
    set({ phase: 'recording', noteId })
    return noteId
  } catch (error) {
    stream?.getTracks().forEach((track) => track.stop())
    set(idle)
    throw error
  }
}

export function pauseRecording() {
  if (!recorder || state.paused) return
  recorder.pause()
  before = elapsed()
  set({ paused: true })
}

export function resumeRecording() {
  if (!recorder || !state.paused) return
  recorder.resume()
  since = Date.now()
  set({ paused: false })
}

/** Ends the recording and saves it. */
export function finishRecording() {
  if (recorder && recorder.state !== 'inactive') recorder.stop()
}

/** Saves the recording and has it written out; a failure keeps it to try again. */
export async function saveRecording() {
  if (!recording) return
  set({ phase: 'saving', error: undefined })
  try {
    const file = await api.uploadArtifact(await readUpload(recording))
    if (!file) throw new Error('No answer')
    await api.recordNote(state.noteId, file.id)
    reset()
  } catch (error) {
    set({ phase: 'unsaved', error })
  }
}

/** The recording that isn't saved, to download. */
export function unsavedRecording(): File | null {
  return recording
}

/** Drops the recording. */
export function discardRecording() {
  const r = recorder
  recorder = null
  if (r && r.state !== 'inactive') r.stop()
  reset()
}

function reset() {
  recording = null
  clearInterval(clock)
  window.removeEventListener('beforeunload', warn)
  set({ ...idle, error: undefined })
}
